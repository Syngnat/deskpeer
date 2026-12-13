package updatecache

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/buildinfo"
)

// OfficialUpdatePublicKey is the Ed25519 public key from mygo.json used to verify
// DeskPeer desktop update archives (verified against mygo.json by repoguard).
const OfficialUpdatePublicKey = "WHjMvUlIhFLTJbl4mw8T1xfrPN+Dsn6EEVnc9fMxD2w="

const maxSignedManifestBytes = 1 << 20 // 1 MiB

// SignedManifest matches mygo's update-<os>-<arch>.json manifest format.
type SignedManifest struct {
	Version   string `json:"version"`
	Notes     string `json:"notes,omitempty"`
	Date      string `json:"date,omitempty"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

// CanWriteInstallDir probes whether targetDir and its parent directory are writable
// so self-update can stage and atomically swap files next to targetDir.
func CanWriteInstallDir(targetDir string) bool {
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return false
	}
	info, err := os.Stat(targetDir)
	if err != nil || !info.IsDir() {
		return false
	}
	for _, dir := range []string{targetDir, filepath.Dir(targetDir)} {
		probe, err := os.MkdirTemp(dir, ".deskpeer-update-probe-")
		if err != nil {
			return false
		}
		_ = os.Remove(probe)
	}
	return true
}

// CheckSignedManifest fetches the platform update manifest through src and returns
// it when its version is strictly newer than currentVersion, or nil when up to date.
func CheckSignedManifest(ctx context.Context, src *ResumableSource, currentVersion string) (*SignedManifest, error) {
	if src == nil {
		return nil, errors.New("update source is required")
	}
	body, err := src.Manifest(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("fetch update manifest: %w", err)
	}
	defer body.Close()

	var m SignedManifest
	if err := json.NewDecoder(io.LimitReader(body, maxSignedManifestBytes)).Decode(&m); err != nil {
		return nil, fmt.Errorf("decode update manifest: %w", err)
	}
	m.Version = buildinfo.NormalizeVersion(m.Version)
	m.URL = strings.TrimSpace(m.URL)
	m.Signature = strings.TrimSpace(m.Signature)
	if m.Version == "" || m.URL == "" || m.Size <= 0 || m.Size > defaultMaxUpdateBytes || m.Signature == "" {
		return nil, errors.New("incomplete update manifest")
	}
	if currentVersion != "" && buildinfo.CompareVersions(m.Version, currentVersion) <= 0 {
		return nil, nil
	}
	return &m, nil
}

// InstallSignedArchive downloads manifest.URL via src, verifies exact byte length
// and Ed25519 signature over its SHA-256 digest using pubKeyB64, extracts the
// tar.gz archive safely, and atomically swaps its entries into targetDir.
func InstallSignedArchive(
	ctx context.Context,
	src *ResumableSource,
	manifest *SignedManifest,
	pubKeyB64 string,
	targetDir string,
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

	targetDir = filepath.Clean(strings.TrimSpace(targetDir))
	if targetDir == "" || targetDir == "." {
		return errors.New("target install directory is required")
	}
	work, err := os.MkdirTemp(filepath.Dir(targetDir), ".deskpeer-remote-update-")
	if err != nil {
		return fmt.Errorf("create staging directory next to install dir: %w", err)
	}
	defer os.RemoveAll(work)

	archivePath := filepath.Join(work, "update.tar.gz")
	if err := downloadAndVerifySignedArchive(ctx, src, manifest.URL, manifest.Size, pub, sigBytes, archivePath, onProgress); err != nil {
		return err
	}

	unpacked := filepath.Join(work, "app")
	if err := extractSignedTarGz(archivePath, unpacked); err != nil {
		return fmt.Errorf("extract update archive: %w", err)
	}
	if err := swapDirectoryEntries(unpacked, targetDir); err != nil {
		return fmt.Errorf("apply update files: %w", err)
	}
	return nil
}

func downloadAndVerifySignedArchive(
	ctx context.Context,
	src *ResumableSource,
	rawURL string,
	expectedSize int64,
	pub ed25519.PublicKey,
	sig []byte,
	destPath string,
	onProgress func(downloaded, total int64),
) error {
	body, err := src.Open(ctx, rawURL)
	if err != nil {
		return fmt.Errorf("download update archive: %w", err)
	}
	defer body.Close()

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create staging archive: %w", err)
	}
	hasher := sha256.New()
	var written int64
	lastReport := time.Time{}
	buf := make([]byte, 64<<10)
	limited := io.LimitReader(body, expectedSize+1)
	for {
		n, rerr := limited.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if _, werr := out.Write(chunk); werr != nil {
				_ = out.Close()
				return fmt.Errorf("write staging archive: %w", werr)
			}
			_, _ = hasher.Write(chunk)
			written += int64(n)
			if onProgress != nil && (lastReport.IsZero() || time.Since(lastReport) >= 150*time.Millisecond) {
				lastReport = time.Now()
				onProgress(written, expectedSize)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = out.Close()
			return fmt.Errorf("read update archive: %w", rerr)
		}
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close staging archive: %w", err)
	}
	if written != expectedSize {
		return fmt.Errorf("archive size mismatch: got %d bytes, want %d", written, expectedSize)
	}
	if onProgress != nil {
		onProgress(written, expectedSize)
	}
	digest := hasher.Sum(nil)
	if !ed25519.Verify(pub, digest, sig) {
		return errors.New("update archive signature verification failed")
	}
	return nil
}

func extractSignedTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	cleanRoot := filepath.Clean(destDir)
	tr := tar.NewReader(gz)
	var totalExtracted int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		cleanName := path.Clean(strings.ReplaceAll(hdr.Name, "\\", "/"))
		cleanName = strings.TrimPrefix(cleanName, "./")
		if cleanName == "." || cleanName == "" {
			continue
		}
		if strings.HasPrefix(cleanName, "/") || cleanName == ".." || strings.HasPrefix(cleanName, "../") {
			return fmt.Errorf("unsafe archive entry %q", hdr.Name)
		}
		target := filepath.Join(cleanRoot, filepath.FromSlash(cleanName))
		rel, err := filepath.Rel(cleanRoot, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("archive entry escapes target: %q", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if hdr.Size < 0 || hdr.Size > defaultMaxUpdateBytes {
				return fmt.Errorf("invalid archive entry size for %q", hdr.Name)
			}
			totalExtracted += hdr.Size
			if totalExtracted > defaultMaxUpdateBytes*2 {
				return errors.New("archive expanded size exceeds safety limit")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, io.LimitReader(tr, hdr.Size)); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			link := hdr.Linkname
			if filepath.IsAbs(link) {
				return fmt.Errorf("unsafe absolute symlink %q -> %q", hdr.Name, link)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(target), filepath.FromSlash(link)))
			relLink, err := filepath.Rel(cleanRoot, resolved)
			if err != nil || relLink == ".." || strings.HasPrefix(relLink, ".."+string(os.PathSeparator)) {
				return fmt.Errorf("symlink escapes root: %q -> %q", hdr.Name, link)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(link, target); err != nil {
				return err
			}
		default:
			// Ignore PAX headers / metadata entries safely.
			if hdr.Typeflag == tar.TypeXHeader || hdr.Typeflag == tar.TypeXGlobalHeader {
				continue
			}
			return fmt.Errorf("unsupported tar entry type %d for %q", hdr.Typeflag, hdr.Name)
		}
	}
	return nil
}

func swapDirectoryEntries(srcDir, targetDir string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return errors.New("extracted update is empty")
	}
	suffix := ".old-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	var moved, placed [][2]string
	undo := func() {
		for i := len(placed) - 1; i >= 0; i-- {
			if os.Rename(placed[i][1], placed[i][0]) != nil {
				_ = os.RemoveAll(placed[i][1])
			}
		}
		for i := len(moved) - 1; i >= 0; i-- {
			_ = os.Rename(moved[i][1], moved[i][0])
		}
	}

	for _, e := range entries {
		name := e.Name()
		src := filepath.Join(srcDir, name)
		dst := filepath.Join(targetDir, name)
		if _, err := os.Lstat(dst); err == nil {
			aside := filepath.Join(targetDir, "."+name+suffix)
			if err := os.Rename(dst, aside); err != nil {
				undo()
				return fmt.Errorf("move aside %s: %w", name, err)
			}
			moved = append(moved, [2]string{dst, aside})
		}
		if err := os.Rename(src, dst); err != nil {
			undo()
			return fmt.Errorf("place %s: %w", name, err)
		}
		placed = append(placed, [2]string{src, dst})
	}
	for _, m := range moved {
		_ = os.RemoveAll(m[1])
	}
	return nil
}
