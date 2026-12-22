package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"debug/elf"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/updatecache"
)

func makeTestELF64(machine elf.Machine, tag string) []byte {
	hdr := make([]byte, 64)
	copy(hdr[0:4], []byte{0x7f, 'E', 'L', 'F'})
	hdr[4] = byte(elf.ELFCLASS64)
	hdr[5] = byte(elf.ELFDATA2LSB)
	hdr[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(hdr[16:18], uint16(elf.ET_EXEC))
	binary.LittleEndian.PutUint16(hdr[18:20], uint16(machine))
	binary.LittleEndian.PutUint32(hdr[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint16(hdr[52:54], 64) // ehsize
	return append(hdr, []byte(tag)...)
}

func makeTestDynamicELF64(machine elf.Machine, interp string) []byte {
	const (
		ehSize = 64
		phSize = 56
	)
	interpBytes := append([]byte(interp), 0)
	buf := make([]byte, ehSize+phSize+len(interpBytes))
	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[4] = byte(elf.ELFCLASS64)
	buf[5] = byte(elf.ELFDATA2LSB)
	buf[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(buf[16:18], uint16(elf.ET_EXEC))
	binary.LittleEndian.PutUint16(buf[18:20], uint16(machine))
	binary.LittleEndian.PutUint32(buf[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint64(buf[32:40], ehSize)
	binary.LittleEndian.PutUint16(buf[52:54], ehSize)
	binary.LittleEndian.PutUint16(buf[54:56], phSize)
	binary.LittleEndian.PutUint16(buf[56:58], 1)
	off := ehSize
	binary.LittleEndian.PutUint32(buf[off:off+4], uint32(elf.PT_INTERP))
	binary.LittleEndian.PutUint32(buf[off+4:off+8], uint32(elf.PF_R))
	binary.LittleEndian.PutUint64(buf[off+8:off+16], ehSize+phSize)
	binary.LittleEndian.PutUint64(buf[off+32:off+40], uint64(len(interpBytes)))
	binary.LittleEndian.PutUint64(buf[off+40:off+48], uint64(len(interpBytes)))
	binary.LittleEndian.PutUint64(buf[off+48:off+56], 1)
	copy(buf[ehSize+phSize:], interpBytes)
	return buf
}

func buildTestLiteArchive(t *testing.T, binPayload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	writeFile := func(name string, mode int64, data []byte) {
		t.Helper()
		if err := tw.WriteHeader(&tar.Header{
			Name: name,
			Mode: mode,
			Size: int64(len(data)),
		}); err != nil {
			t.Fatalf("tar header %s: %v", name, err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatalf("tar write %s: %v", name, err)
		}
	}
	writeFile("deskpeer-agent", 0o755, binPayload)
	writeFile("luci/menu.json", 0o644, []byte(`{"menu":true}`))
	writeFile("luci/acl.json", 0o644, []byte(`{"acl":true}`))
	writeFile("luci/overview.js", 0o644, []byte(`// luci v0.1.43`))
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}

func TestSignAgentUpdateRoundTripAndKeyVerification(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	privB64 := base64.StdEncoding.EncodeToString(priv)

	dir := t.TempDir()
	mygoPath := filepath.Join(dir, "mygo.json")
	if err := os.WriteFile(mygoPath, []byte(`{"updates":{"publicKey":"`+pubB64+`"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	changelogPath := filepath.Join(dir, "CHANGELOG.md")
	if err := os.WriteFile(changelogPath, []byte("# Changelog\n\n## 0.1.43\n\n### 中文\n- 新增：支持一键升级唤醒网关。\n\n## 0.1.42\n- 旧版本\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	newBin := makeTestELF64(elf.EM_AARCH64, "-deskpeer-agent-v0.1.43")
	archiveBytes := buildTestLiteArchive(t, newBin)
	archivePath := filepath.Join(dir, "deskpeer-agent-lite-0.1.43-linux-arm64.tar.gz")
	if err := os.WriteFile(archivePath, archiveBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(dir, "update-agent-linux-arm64.json")

	// Reject mismatched signing key before writing manifest.
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := signAgentUpdate(signOptions{
		ArchivePath:   archivePath,
		Version:       "0.1.43",
		DownloadURL:   "https://github.com/Syngnat/deskpeer-updates/releases/download/v0.1.43/deskpeer-agent-lite-0.1.43-linux-arm64.tar.gz",
		OutPath:       manifestPath,
		ExpectedArch:  "arm64",
		MyGoConfig:    mygoPath,
		PrivateKeyB64: base64.StdEncoding.EncodeToString(otherPriv),
	}); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("expected public key mismatch error, got %v", err)
	}

	// Reject wrong-architecture binary before signing.
	if _, err := signAgentUpdate(signOptions{
		ArchivePath:   archivePath,
		Version:       "0.1.43",
		DownloadURL:   "https://github.com/Syngnat/deskpeer-updates/releases/download/v0.1.43/deskpeer-agent-lite-0.1.43-linux-amd64.tar.gz",
		OutPath:       manifestPath,
		ExpectedArch:  "amd64",
		MyGoConfig:    mygoPath,
		PrivateKeyB64: privB64,
	}); err == nil || !strings.Contains(err.Error(), "architecture mismatch") {
		t.Fatalf("expected ELF architecture mismatch error, got %v", err)
	}

	// Reject dynamically linked ELF (PT_INTERP) before signing so musl/OpenWrt routers cannot receive a glibc binary.
	dynArchive := buildTestLiteArchive(t, makeTestDynamicELF64(elf.EM_AARCH64, "/lib/ld-linux-aarch64.so.1"))
	dynArchivePath := filepath.Join(dir, "deskpeer-agent-lite-0.1.43-linux-arm64-dyn.tar.gz")
	if err := os.WriteFile(dynArchivePath, dynArchive, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := signAgentUpdate(signOptions{
		ArchivePath:   dynArchivePath,
		Version:       "0.1.43",
		DownloadURL:   "https://github.com/Syngnat/deskpeer-updates/releases/download/v0.1.43/deskpeer-agent-lite-0.1.43-linux-arm64.tar.gz",
		OutPath:       manifestPath,
		ExpectedArch:  "arm64",
		MyGoConfig:    mygoPath,
		PrivateKeyB64: privB64,
	}); err == nil || !strings.Contains(err.Error(), "statically linked") {
		t.Fatalf("expected static ELF validation error, got %v", err)
	}

	// Sign with matching key and verify round-trip through updatecache.
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update-agent-linux-arm64.json":
			raw, err := os.ReadFile(manifestPath)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			_, _ = w.Write(raw)
		case "/archive.tar.gz":
			_, _ = w.Write(archiveBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	m, err := signAgentUpdate(signOptions{
		ArchivePath:   archivePath,
		Version:       "v0.1.43",
		DownloadURL:   "https://github.com/Syngnat/deskpeer-updates/releases/download/v0.1.43/deskpeer-agent-lite-0.1.43-linux-arm64.tar.gz",
		OutPath:       manifestPath,
		ExpectedArch:  "arm64",
		MyGoConfig:    mygoPath,
		ChangelogPath: changelogPath,
		PrivateKeyB64: privB64,
		Now:           time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("signAgentUpdate: %v", err)
	}
	if m.Version != "0.1.43" || m.Size != int64(len(archiveBytes)) || !strings.Contains(m.Notes, "一键升级唤醒网关") {
		t.Fatalf("unexpected manifest: %+v", m)
	}

	// Rewrite URL to local test server while keeping the exact signature so
	// updatecache verifies the real Ed25519 signature end-to-end.
	m.URL = srvURL + "/archive.tar.gz"
	rawManifest, _ := json.Marshal(m)
	if err := os.WriteFile(manifestPath, rawManifest, 0o644); err != nil {
		t.Fatal(err)
	}

	src := updatecache.NewResumableSource(updatecache.Options{
		ManifestURL: srvURL + "/update-agent-linux-arm64.json",
		CacheDir:    t.TempDir(),
		Client:      srv.Client(),
		SourceMode:  updatecache.SourceGitHub,
	})
	gotManifest, err := updatecache.CheckSignedManifest(context.Background(), src, "0.1.42")
	if err != nil || gotManifest == nil {
		t.Fatalf("CheckSignedManifest = (%v, %v), want non-nil manifest", gotManifest, err)
	}
	targetExe := filepath.Join(t.TempDir(), "deskpeer-agent")
	if err := os.WriteFile(targetExe, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := updatecache.InstallSignedStandaloneBinaryForArch(context.Background(), src, gotManifest, pubB64, targetExe, "arm64", nil, nil); err != nil {
		t.Fatalf("InstallSignedStandaloneBinaryForArch: %v", err)
	}
	gotBytes, err := os.ReadFile(targetExe)
	if err != nil || !bytes.Equal(gotBytes, newBin) {
		t.Fatalf("replaced binary = %q (err=%v), want %q", gotBytes, err, newBin)
	}
}
