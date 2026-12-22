package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/updatecache"
)

type signOptions struct {
	ArchivePath   string
	Version       string
	DownloadURL   string
	OutPath       string
	ExpectedArch  string
	MyGoConfig    string
	ChangelogPath string
	PrivateKeyB64 string
	Now           time.Time
}

func main() {
	archivePath := flag.String("archive", "", "path to the update tar.gz archive to sign")
	version := flag.String("version", "", "release version (e.g. 0.1.43)")
	downloadURL := flag.String("url", "", "canonical https:// download URL for the archive")
	outPath := flag.String("out", "", "output manifest JSON path (e.g. update-agent-linux-amd64.json)")
	expectedArch := flag.String("arch", "", "optional Linux GOARCH (amd64 or arm64) to validate deskpeer-agent ELF header before signing")
	mygoConfig := flag.String("mygo-config", "mygo.json", "path to mygo.json for public key verification")
	changelogPath := flag.String("changelog", "CHANGELOG.md", "optional CHANGELOG.md path for release notes")
	keyEnv := flag.String("key-env", "MYGO_UPDATER_PRIVATE_KEY", "environment variable holding base64 Ed25519 private key")
	flag.Parse()

	opts := signOptions{
		ArchivePath:   strings.TrimSpace(*archivePath),
		Version:       strings.TrimSpace(*version),
		DownloadURL:   strings.TrimSpace(*downloadURL),
		OutPath:       strings.TrimSpace(*outPath),
		ExpectedArch:  strings.TrimSpace(*expectedArch),
		MyGoConfig:    strings.TrimSpace(*mygoConfig),
		ChangelogPath: strings.TrimSpace(*changelogPath),
		PrivateKeyB64: strings.TrimSpace(os.Getenv(strings.TrimSpace(*keyEnv))),
		Now:           time.Now().UTC(),
	}
	if _, err := signAgentUpdate(opts); err != nil {
		log.Fatal(err)
	}
}

func signAgentUpdate(opts signOptions) (*updatecache.SignedManifest, error) {
	if opts.ArchivePath == "" || opts.OutPath == "" {
		return nil, errors.New("-archive and -out are required")
	}
	ver := buildinfo.NormalizeVersion(opts.Version)
	if ver == "" {
		return nil, fmt.Errorf("invalid version %q", opts.Version)
	}
	dlURL := strings.TrimSpace(opts.DownloadURL)
	if !strings.HasPrefix(dlURL, "https://") {
		return nil, fmt.Errorf("-url must start with https://, got %q", dlURL)
	}
	if strings.TrimSpace(opts.PrivateKeyB64) == "" {
		return nil, errors.New("signing private key is empty (set MYGO_UPDATER_PRIVATE_KEY)")
	}

	privBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(opts.PrivateKeyB64))
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid Ed25519 private key (expected 64-byte base64 key)")
	}
	priv := ed25519.PrivateKey(privBytes)
	pub := priv.Public().(ed25519.PublicKey)
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	if opts.MyGoConfig != "" {
		wantPub, err := readExpectedUpdatePublicKey(opts.MyGoConfig)
		if err != nil {
			return nil, err
		}
		if wantPub != "" && pubB64 != wantPub {
			return nil, fmt.Errorf("signing key public key does not match updates.publicKey in %s", opts.MyGoConfig)
		}
	}

	if err := verifyArchiveContainsValidAgentELF(opts.ArchivePath, opts.ExpectedArch); err != nil {
		return nil, err
	}

	size, digest, err := hashArchiveFile(opts.ArchivePath)
	if err != nil {
		return nil, err
	}
	if size <= 0 {
		return nil, fmt.Errorf("archive %s is empty", opts.ArchivePath)
	}
	sig := ed25519.Sign(priv, digest[:])
	if !ed25519.Verify(pub, digest[:], sig) {
		return nil, errors.New("internal error: generated signature failed self-verification")
	}

	notes := ""
	if opts.ChangelogPath != "" {
		if raw, rerr := os.ReadFile(opts.ChangelogPath); rerr == nil {
			notes = extractChangelogSection(string(raw), ver)
		}
	}

	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	manifest := &updatecache.SignedManifest{
		Version:   ver,
		Notes:     notes,
		Date:      now.UTC().Format(time.RFC3339),
		URL:       dlURL,
		Size:      size,
		Signature: base64.StdEncoding.EncodeToString(sig),
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode manifest: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(opts.OutPath), 0o755); err != nil {
		return nil, fmt.Errorf("create output directory: %w", err)
	}
	if err := os.WriteFile(opts.OutPath, append(raw, '\n'), 0o644); err != nil {
		return nil, fmt.Errorf("write manifest %s: %w", opts.OutPath, err)
	}
	return manifest, nil
}

func readExpectedUpdatePublicKey(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	var cfg struct {
		Updates struct {
			PublicKey string `json:"publicKey"`
		} `json:"updates"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return "", fmt.Errorf("parse %s: %w", path, err)
	}
	return strings.TrimSpace(cfg.Updates.PublicKey), nil
}

func hashArchiveFile(path string) (int64, [sha256.Size]byte, error) {
	var zero [sha256.Size]byte
	f, err := os.Open(path)
	if err != nil {
		return 0, zero, fmt.Errorf("open archive %s: %w", path, err)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, zero, fmt.Errorf("hash archive %s: %w", path, err)
	}
	var sum [sha256.Size]byte
	copy(sum[:], h.Sum(nil))
	return n, sum, nil
}

func extractChangelogSection(changelog, version string) string {
	heading := "## " + strings.TrimSpace(version)
	lines := strings.Split(strings.ReplaceAll(changelog, "\r\n", "\n"), "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == heading {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return ""
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "## ") {
			end = i
			break
		}
	}
	return strings.TrimSpace(strings.Join(lines[start:end], "\n"))
}

func verifyArchiveContainsValidAgentELF(archivePath, expectedArch string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open archive %s: %w", archivePath, err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("read gzip archive %s: %w", archivePath, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar archive %s: %w", archivePath, err)
		}
		clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(hdr.Name, "\\", "/")), "./")
		parts := strings.Split(clean, "/")
		if hdr.Typeflag == tar.TypeReg && (clean == "deskpeer-agent" || (len(parts) == 2 && parts[1] == "deskpeer-agent")) {
			// Read the ELF header prefix (first 64 KiB is plenty for elf.NewFile header/sections inspection;
			// fall back to full binary if section headers sit at the end of the file).
			data, rerr := io.ReadAll(tr)
			if rerr != nil {
				return fmt.Errorf("read deskpeer-agent from archive: %w", rerr)
			}
			return updatecache.VerifyLinuxAgentELFReader(bytes.NewReader(data), expectedArch)
		}
	}
	return fmt.Errorf("archive %s does not contain a deskpeer-agent binary", archivePath)
}
