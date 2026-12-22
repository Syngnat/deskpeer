package updatecache

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"debug/elf"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/buildinfo"
)

// OpenWrtLuCIPaths describes the optional LuCI web management files installed
// alongside /usr/bin/deskpeer-agent on OpenWrt / iStoreOS routers.
type OpenWrtLuCIPaths struct {
	MenuPath       string
	ACLPath        string
	OverviewPath   string
	CacheGlob      string
	ModuleCacheDir string
	RPCDInitScript string
}

// DefaultOpenWrtLuCIPaths returns the standard OpenWrt / iStoreOS LuCI paths
// written by deploy/linux-agent/install-openwrt.sh.
func DefaultOpenWrtLuCIPaths() *OpenWrtLuCIPaths {
	return &OpenWrtLuCIPaths{
		MenuPath:       "/usr/share/luci/menu.d/luci-app-deskpeer-wol.json",
		ACLPath:        "/usr/share/rpcd/acl.d/luci-app-deskpeer-wol.json",
		OverviewPath:   "/www/luci-static/resources/view/deskpeer-wol/overview.js",
		CacheGlob:      "/tmp/luci-indexcache*",
		ModuleCacheDir: "/tmp/luci-modulecache",
		RPCDInitScript: "/etc/init.d/rpcd",
	}
}

// DefaultAgentManifestURL returns the GitHub Releases latest manifest URL for
// the lightweight standalone Linux Agent update archive (no bundled FFmpeg).
func DefaultAgentManifestURL(repo, goos, goarch string) string {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		repo = DefaultUpdatesRepo
	}
	return "https://github.com/" + repo + "/releases/latest/download/update-agent-" + goos + "-" + goarch + ".json"
}

// CheckSignedManifestForTarget checks the platform manifest like
// CheckSignedManifest, and when SourceAuto hits a lagging mirror whose version
// is older than targetVersion (or equal to currentVersion), retries directly
// against GitHub so newly published releases do not report a false up_to_date.
func CheckSignedManifestForTarget(ctx context.Context, src *ResumableSource, currentVersion, targetVersion string) (*SignedManifest, error) {
	m, err := CheckSignedManifest(ctx, src, currentVersion)
	if err != nil {
		return nil, err
	}
	wantVer := buildinfo.NormalizeVersion(targetVersion)
	if wantVer == "" || src == nil || src.currentSourceMode() != SourceAuto || strings.TrimSpace(src.mirrorBase) == "" {
		return m, nil
	}
	if m != nil && buildinfo.CompareVersions(m.Version, wantVer) >= 0 {
		return m, nil
	}
	src.SetSourceMode(SourceGitHub)
	ghM, ghErr := CheckSignedManifest(ctx, src, currentVersion)
	if ghErr == nil && ghM != nil && (m == nil || buildinfo.CompareVersions(ghM.Version, m.Version) > 0) {
		return ghM, nil
	}
	src.SetSourceMode(SourceAuto)
	return m, nil
}

// InstallSignedStandaloneBinary downloads manifest.URL via src, verifies exact
// byte length and Ed25519 signature over its SHA-256 digest using pubKeyB64,
// extracts the archive in a temporary workspace (such as /tmp tmpfs on OpenWrt),
// validates the extracted deskpeer-agent ELF64 binary (including target CPU
// architecture on Linux), stages it on the same filesystem as exePath, and
// atomically replaces exePath via os.Rename (avoiding ETXTBSY while the current
// process or OpenWrt rpcd is running).
//
// When luciPaths is non-nil and LuCI UI assets are already present on disk, any
// matching luci/{menu.json,acl.json,overview.js} files inside the verified
// archive are also atomically updated on a best-effort basis.
func InstallSignedStandaloneBinary(
	ctx context.Context,
	src *ResumableSource,
	manifest *SignedManifest,
	pubKeyB64 string,
	exePath string,
	luciPaths *OpenWrtLuCIPaths,
	onProgress func(downloaded, total int64),
) error {
	expectedArch := ""
	if runtime.GOOS == "linux" {
		expectedArch = runtime.GOARCH
	}
	return InstallSignedStandaloneBinaryForArch(ctx, src, manifest, pubKeyB64, exePath, expectedArch, luciPaths, onProgress)
}

// InstallSignedStandaloneBinaryForArch behaves like InstallSignedStandaloneBinary
// while allowing callers and tests to assert a specific target Linux GOARCH
// ("amd64" or "arm64") against the extracted binary's ELF e_machine header.
func InstallSignedStandaloneBinaryForArch(
	ctx context.Context,
	src *ResumableSource,
	manifest *SignedManifest,
	pubKeyB64 string,
	exePath string,
	expectedArch string,
	luciPaths *OpenWrtLuCIPaths,
	onProgress func(downloaded, total int64),
) error {
	if src == nil || manifest == nil {
		return errors.New("update source and manifest are required")
	}
	if manifest.Size <= 0 || manifest.Size > defaultMaxUpdateBytes {
		return fmt.Errorf("invalid archive size %d", manifest.Size)
	}
	pubBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return errors.New("invalid Ed25519 update public key")
	}
	pub := ed25519.PublicKey(pubBytes)

	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(manifest.Signature))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("invalid update signature encoding")
	}

	exePath = filepath.Clean(strings.TrimSpace(exePath))
	if exePath == "" || exePath == "." {
		return errors.New("target executable path is required")
	}
	if resolved, rerr := filepath.EvalSymlinks(exePath); rerr == nil && strings.TrimSpace(resolved) != "" {
		exePath = filepath.Clean(resolved)
	}
	targetDir := filepath.Dir(exePath)

	unlock := lockTargetInstallDir(targetDir)
	defer unlock()

	workDir, err := os.MkdirTemp("", "deskpeer-agent-update-*")
	if err != nil {
		return fmt.Errorf("create update temp directory: %w", err)
	}
	defer os.RemoveAll(workDir)

	archivePath := filepath.Join(workDir, stagingArchiveName)
	if err := downloadAndVerifySignedArchive(ctx, src, manifest.URL, manifest.Size, pub, sigBytes, archivePath, onProgress); err != nil {
		return err
	}

	unpackedDir := filepath.Join(workDir, stagingAppSubdir)
	extracted, err := extractSignedTarGz(archivePath, unpackedDir)
	if err != nil {
		return fmt.Errorf("extract update archive: %w", err)
	}
	if err := verifyExtractedFiles(unpackedDir, extracted); err != nil {
		return err
	}

	binRec, binPath, err := findStandaloneAgentBinary(unpackedDir, extracted)
	if err != nil {
		return err
	}
	if err := VerifyLinuxAgentELF(binPath, expectedArch); err != nil {
		return err
	}
	if err := atomicReplaceFile(binPath, exePath, 0o755, binRec.sha256); err != nil {
		return fmt.Errorf("replace standalone binary: %w", err)
	}

	if luciPaths != nil {
		syncOpenWrtLuCIAssets(unpackedDir, luciPaths)
	}
	return nil
}

func findStandaloneAgentBinary(unpackedDir string, records []extractedFileRecord) (extractedFileRecord, string, error) {
	// Prefer top-level deskpeer-agent (the canonical lite archive layout).
	for _, rec := range records {
		if rec.relPath == "deskpeer-agent" {
			return rec, filepath.Join(unpackedDir, "deskpeer-agent"), nil
		}
	}
	// Fallback: accept single-prefix archive (<dir>/deskpeer-agent).
	for _, rec := range records {
		parts := strings.Split(rec.relPath, "/")
		if len(parts) == 2 && parts[1] == "deskpeer-agent" {
			return rec, filepath.Join(unpackedDir, filepath.FromSlash(rec.relPath)), nil
		}
	}
	return extractedFileRecord{}, "", errors.New("update archive does not contain deskpeer-agent binary")
}

// VerifyLinuxAgentELF validates that path is a 64-bit Linux ELF executable
// matching expectedArch ("amd64" or "arm64"; when empty, either supported
// 64-bit architecture is accepted).
func VerifyLinuxAgentELF(path, expectedArch string) error {
	f, err := elf.Open(path)
	if err != nil {
		return fmt.Errorf("extracted deskpeer-agent is not a valid Linux ELF binary: %w", err)
	}
	defer f.Close()
	return validateLinuxAgentELFFile(f, expectedArch)
}

// VerifyLinuxAgentELFReader validates a 64-bit Linux ELF executable from an
// io.ReaderAt (used by release signing tools to verify archives before signing).
func VerifyLinuxAgentELFReader(r io.ReaderAt, expectedArch string) error {
	f, err := elf.NewFile(r)
	if err != nil {
		return fmt.Errorf("deskpeer-agent is not a valid Linux ELF binary: %w", err)
	}
	return validateLinuxAgentELFFile(f, expectedArch)
}

func validateLinuxAgentELFFile(f *elf.File, expectedArch string) error {
	if f.Class != elf.ELFCLASS64 {
		return fmt.Errorf("deskpeer-agent ELF class %s is unsupported (want ELF64)", f.Class)
	}
	if f.Type != elf.ET_EXEC {
		return fmt.Errorf("deskpeer-agent ELF type %s is unsupported (want ET_EXEC static executable)", f.Type)
	}
	arch := strings.ToLower(strings.TrimSpace(expectedArch))
	switch arch {
	case "":
		if f.Machine != elf.EM_X86_64 && f.Machine != elf.EM_AARCH64 {
			return fmt.Errorf("deskpeer-agent ELF machine %s is unsupported (want x86_64 or aarch64)", f.Machine)
		}
	case "amd64":
		if f.Machine != elf.EM_X86_64 {
			return fmt.Errorf("deskpeer-agent ELF architecture mismatch: got %s, want %s (amd64)", f.Machine, elf.EM_X86_64)
		}
	case "arm64":
		if f.Machine != elf.EM_AARCH64 {
			return fmt.Errorf("deskpeer-agent ELF architecture mismatch: got %s, want %s (arm64)", f.Machine, elf.EM_AARCH64)
		}
	default:
		return fmt.Errorf("unsupported target architecture %q", expectedArch)
	}
	for _, p := range f.Progs {
		switch p.Type {
		case elf.PT_INTERP:
			interp := ""
			if p.Filesz > 0 {
				limit := p.Filesz
				if limit > 256 {
					limit = 256
				}
				if raw, err := io.ReadAll(io.LimitReader(p.Open(), int64(limit))); err == nil {
					interp = strings.TrimRight(string(raw), "\x00 \t\r\n")
				}
			}
			if interp != "" {
				return fmt.Errorf("deskpeer-agent must be statically linked (found PT_INTERP %q; dynamic binaries fail on OpenWrt/musl)", interp)
			}
			return errors.New("deskpeer-agent must be statically linked (found PT_INTERP; dynamic binaries fail on OpenWrt/musl)")
		case elf.PT_DYNAMIC:
			return errors.New("deskpeer-agent must be statically linked (found PT_DYNAMIC segment; dynamic binaries fail on OpenWrt/musl)")
		}
	}
	libs, err := f.ImportedLibraries()
	if err != nil && !errors.Is(err, elf.ErrNoSymbols) {
		return fmt.Errorf("inspect deskpeer-agent ELF dynamic imports: %w", err)
	}
	if len(libs) > 0 {
		return fmt.Errorf("deskpeer-agent must be statically linked (imports shared libraries: %s)", strings.Join(libs, ", "))
	}
	return nil
}

func atomicReplaceFile(srcPath, dstPath string, mode os.FileMode, wantSHA [sha256.Size]byte) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	dstDir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	stagedPath := filepath.Join(dstDir, fmt.Sprintf(".%s.new-%d-%s", filepath.Base(dstPath), os.Getpid(), strconv.FormatInt(time.Now().UnixNano(), 36)))
	out, err := os.OpenFile(stagedPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode|0o200)
	if err != nil {
		return err
	}
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(stagedPath)
		}
	}()

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Chmod(mode); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}

	var gotSHA [sha256.Size]byte
	copy(gotSHA[:], h.Sum(nil))
	if gotSHA != wantSHA {
		return fmt.Errorf("staged file digest mismatch (%s != %s)",
			hex.EncodeToString(gotSHA[:8]), hex.EncodeToString(wantSHA[:8]))
	}
	if err := os.Rename(stagedPath, dstPath); err != nil {
		return err
	}
	renamed = true

	placedSHA, err := hashFileSHA256(dstPath)
	if err != nil {
		return fmt.Errorf("verify replaced file: %w", err)
	}
	if placedSHA != wantSHA {
		return fmt.Errorf("replaced file digest mismatch (%s != %s)",
			hex.EncodeToString(placedSHA[:8]), hex.EncodeToString(wantSHA[:8]))
	}
	return nil
}

func syncOpenWrtLuCIAssets(unpackedDir string, p *OpenWrtLuCIPaths) {
	if p == nil {
		return
	}
	installed := false
	for _, probe := range []string{p.OverviewPath, p.MenuPath} {
		if strings.TrimSpace(probe) == "" {
			continue
		}
		if _, err := os.Stat(probe); err == nil {
			installed = true
			break
		}
	}
	if !installed {
		return
	}
	luciRoot := filepath.Join(unpackedDir, "luci")
	if info, err := os.Stat(luciRoot); err != nil || !info.IsDir() {
		return
	}
	updated := false
	pairs := [][2]string{
		{filepath.Join(luciRoot, "menu.json"), p.MenuPath},
		{filepath.Join(luciRoot, "acl.json"), p.ACLPath},
		{filepath.Join(luciRoot, "overview.js"), p.OverviewPath},
	}
	for _, pair := range pairs {
		src, dst := pair[0], strings.TrimSpace(pair[1])
		if dst == "" {
			continue
		}
		sum, err := hashFileSHA256(src)
		if err != nil {
			continue
		}
		if err := atomicReplaceFile(src, dst, 0o644, sum); err == nil {
			updated = true
		}
	}
	if !updated {
		return
	}
	if strings.TrimSpace(p.CacheGlob) != "" {
		if matches, err := filepath.Glob(p.CacheGlob); err == nil {
			for _, m := range matches {
				_ = os.RemoveAll(m)
			}
		}
	}
	if strings.TrimSpace(p.ModuleCacheDir) != "" {
		_ = os.RemoveAll(p.ModuleCacheDir)
	}
	if script := strings.TrimSpace(p.RPCDInitScript); script != "" {
		if info, err := os.Stat(script); err == nil && !info.IsDir() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = exec.CommandContext(ctx, script, "reload").Run()
		}
	}
}
