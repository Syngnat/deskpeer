package updatecache

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"debug/elf"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

func makeTestDynamicELF64(machine elf.Machine, interp string, includeDynamic bool) []byte {
	const (
		ehSize = 64
		phSize = 56
	)
	var phdrs []elf.Prog64
	payloadOffset := uint64(ehSize)
	phCount := 0
	if interp != "" {
		phCount++
	}
	if includeDynamic {
		phCount++
	}
	payloadOffset += uint64(phCount * phSize)
	payload := []byte{}
	if interp != "" {
		interpBytes := append([]byte(interp), 0)
		phdrs = append(phdrs, elf.Prog64{
			Type:   uint32(elf.PT_INTERP),
			Flags:  uint32(elf.PF_R),
			Off:    payloadOffset + uint64(len(payload)),
			Filesz: uint64(len(interpBytes)),
			Memsz:  uint64(len(interpBytes)),
			Align:  1,
		})
		payload = append(payload, interpBytes...)
	}
	if includeDynamic {
		// Minimal DT_NULL entry (16 bytes).
		dynBytes := make([]byte, 16)
		phdrs = append(phdrs, elf.Prog64{
			Type:   uint32(elf.PT_DYNAMIC),
			Flags:  uint32(elf.PF_R | elf.PF_W),
			Off:    payloadOffset + uint64(len(payload)),
			Filesz: uint64(len(dynBytes)),
			Memsz:  uint64(len(dynBytes)),
			Align:  8,
		})
		payload = append(payload, dynBytes...)
	}

	buf := make([]byte, ehSize+phCount*phSize+len(payload))
	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[4] = byte(elf.ELFCLASS64)
	buf[5] = byte(elf.ELFDATA2LSB)
	buf[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(buf[16:18], uint16(elf.ET_EXEC))
	binary.LittleEndian.PutUint16(buf[18:20], uint16(machine))
	binary.LittleEndian.PutUint32(buf[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint64(buf[32:40], ehSize) // e_phoff
	binary.LittleEndian.PutUint16(buf[52:54], ehSize) // e_ehsize
	binary.LittleEndian.PutUint16(buf[54:56], phSize) // e_phentsize
	binary.LittleEndian.PutUint16(buf[56:58], uint16(len(phdrs)))
	for i, ph := range phdrs {
		off := ehSize + i*phSize
		binary.LittleEndian.PutUint32(buf[off:off+4], ph.Type)
		binary.LittleEndian.PutUint32(buf[off+4:off+8], ph.Flags)
		binary.LittleEndian.PutUint64(buf[off+8:off+16], ph.Off)
		binary.LittleEndian.PutUint64(buf[off+16:off+24], ph.Vaddr)
		binary.LittleEndian.PutUint64(buf[off+24:off+32], ph.Paddr)
		binary.LittleEndian.PutUint64(buf[off+32:off+40], ph.Filesz)
		binary.LittleEndian.PutUint64(buf[off+40:off+48], ph.Memsz)
		binary.LittleEndian.PutUint64(buf[off+48:off+56], ph.Align)
	}
	copy(buf[ehSize+phCount*phSize:], payload)
	return buf
}

func buildStandaloneTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, data := range files {
		mode := int64(0o644)
		if filepath.Base(name) == "deskpeer-agent" {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data))}); err != nil {
			t.Fatalf("tar header %s: %v", name, err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatalf("tar write %s: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gz close: %v", err)
	}
	return buf.Bytes()
}

func TestDefaultAgentManifestURLAndMirrorRewrite(t *testing.T) {
	u := DefaultAgentManifestURL("", "linux", "arm64")
	want := "https://github.com/Syngnat/deskpeer-updates/releases/latest/download/update-agent-linux-arm64.json"
	if u != want {
		t.Fatalf("DefaultAgentManifestURL = %q, want %q", u, want)
	}
	mirrored, ok := MirrorURL(u, "https://mirror.example.com")
	if !ok || mirrored != "https://mirror.example.com/Syngnat/deskpeer-updates/releases/latest/download/update-agent-linux-arm64.json" {
		t.Fatalf("MirrorURL = (%q, %v)", mirrored, ok)
	}
}

func TestInstallSignedStandaloneBinaryReplacesTargetAndSyncsLuCI(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	newELF := makeTestELF64(elf.EM_AARCH64, "deskpeer-agent-v0.1.43")
	archive := buildStandaloneTarGz(t, map[string][]byte{
		"deskpeer-agent":   newELF,
		"luci/menu.json":   []byte(`{"title":"new-menu"}`),
		"luci/acl.json":    []byte(`{"acl":"new-acl"}`),
		"luci/overview.js": []byte(`// new overview v0.1.43`),
	})
	sum := sha256.Sum256(archive)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	root := t.TempDir()
	// Simulate symlink install layout (/bin/deskpeer-agent -> /lib/deskpeer/deskpeer-agent).
	realBinDir := filepath.Join(root, "lib", "deskpeer")
	linkBinDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(realBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(linkBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realBin := filepath.Join(realBinDir, "deskpeer-agent")
	if err := os.WriteFile(realBin, []byte("old-agent-v0.1.42"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkBin := filepath.Join(linkBinDir, "deskpeer-agent")
	targetExe := realBin
	if err := os.Symlink(realBin, linkBin); err == nil {
		targetExe = linkBin
	}

	// Simulate existing OpenWrt LuCI install + caches.
	luciMenu := filepath.Join(root, "luci", "menu.json")
	luciACL := filepath.Join(root, "luci", "acl.json")
	luciOverview := filepath.Join(root, "luci", "overview.js")
	luciCache := filepath.Join(root, "tmp", "luci-indexcache.en.json")
	luciModCache := filepath.Join(root, "tmp", "luci-modulecache")
	for _, p := range []string{luciMenu, luciACL, luciOverview, luciCache} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(luciModCache, 0o755); err != nil {
		t.Fatal(err)
	}

	src := NewResumableSource(Options{
		ManifestURL: srv.URL + "/update-agent-linux-arm64.json",
		CacheDir:    t.TempDir(),
		Client:      srv.Client(),
		SourceMode:  SourceGitHub,
	})
	manifest := &SignedManifest{
		Version:   "0.1.43",
		URL:       srv.URL + "/deskpeer-agent-lite-0.1.43-linux-arm64.tar.gz",
		Size:      int64(len(archive)),
		Signature: sig,
	}
	luciPaths := &OpenWrtLuCIPaths{
		MenuPath:       luciMenu,
		ACLPath:        luciACL,
		OverviewPath:   luciOverview,
		CacheGlob:      filepath.Join(root, "tmp", "luci-indexcache*"),
		ModuleCacheDir: luciModCache,
	}

	var sawProgress bool
	if err := InstallSignedStandaloneBinaryForArch(context.Background(), src, manifest, pubB64, targetExe, "arm64", luciPaths, func(dl, total int64) {
		if dl > 0 && total == int64(len(archive)) {
			sawProgress = true
		}
	}); err != nil {
		t.Fatalf("InstallSignedStandaloneBinaryForArch: %v", err)
	}
	if !sawProgress {
		t.Fatal("expected progress callback during standalone binary download")
	}
	gotBin, err := os.ReadFile(realBin)
	if err != nil || !bytes.Equal(gotBin, newELF) {
		t.Fatalf("realBin = %q (err=%v), want %q", gotBin, err, newELF)
	}
	// Verify no .update-staging or .mygo-files polluted the bin dir.
	if _, err := os.Stat(filepath.Join(realBinDir, mygoFileListName)); !os.IsNotExist(err) {
		t.Fatalf("standalone binary update must not write %s into bin dir", mygoFileListName)
	}
	if gotOverview, _ := os.ReadFile(luciOverview); string(gotOverview) != "// new overview v0.1.43" {
		t.Fatalf("luci overview.js = %q, want updated contents", string(gotOverview))
	}
	if _, err := os.Stat(luciCache); !os.IsNotExist(err) {
		t.Fatalf("expected luci index cache removed, stat err=%v", err)
	}
	if _, err := os.Stat(luciModCache); !os.IsNotExist(err) {
		t.Fatalf("expected luci module cache removed, stat err=%v", err)
	}
}

func TestInstallSignedStandaloneBinaryRejectsTamperedNonELFOrWrongArch(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	t.Run("bad-signature-preserves-old-binary", func(t *testing.T) {
		archive := buildStandaloneTarGz(t, map[string][]byte{
			"deskpeer-agent": makeTestELF64(elf.EM_AARCH64, "tampered"),
		})
		_, wrongPriv, _ := ed25519.GenerateKey(rand.Reader)
		sum := sha256.Sum256(archive)
		badSig := base64.StdEncoding.EncodeToString(ed25519.Sign(wrongPriv, sum[:]))

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(archive)
		}))
		defer srv.Close()

		exe := filepath.Join(t.TempDir(), "deskpeer-agent")
		if err := os.WriteFile(exe, []byte("original-good-binary"), 0o755); err != nil {
			t.Fatal(err)
		}
		src := NewResumableSource(Options{ManifestURL: srv.URL + "/m.json", CacheDir: t.TempDir(), Client: srv.Client(), SourceMode: SourceGitHub})
		err := InstallSignedStandaloneBinaryForArch(context.Background(), src, &SignedManifest{
			Version: "0.1.43", URL: srv.URL + "/a.tar.gz", Size: int64(len(archive)), Signature: badSig,
		}, pubB64, exe, "arm64", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "signature") {
			t.Fatalf("expected signature verification error, got %v", err)
		}
		if got, _ := os.ReadFile(exe); string(got) != "original-good-binary" {
			t.Fatalf("old binary was modified on bad signature: %q", string(got))
		}
	})

	t.Run("non-elf-payload-rejected-and-preserves-old-binary", func(t *testing.T) {
		archive := buildStandaloneTarGz(t, map[string][]byte{
			"deskpeer-agent": []byte("#!/bin/sh\necho not-elf\n"),
		})
		sum := sha256.Sum256(archive)
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(archive)
		}))
		defer srv.Close()

		exe := filepath.Join(t.TempDir(), "deskpeer-agent")
		if err := os.WriteFile(exe, []byte("original-good-binary"), 0o755); err != nil {
			t.Fatal(err)
		}
		src := NewResumableSource(Options{ManifestURL: srv.URL + "/m.json", CacheDir: t.TempDir(), Client: srv.Client(), SourceMode: SourceGitHub})
		err := InstallSignedStandaloneBinaryForArch(context.Background(), src, &SignedManifest{
			Version: "0.1.43", URL: srv.URL + "/a.tar.gz", Size: int64(len(archive)), Signature: sig,
		}, pubB64, exe, "arm64", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "ELF") {
			t.Fatalf("expected ELF validation error, got %v", err)
		}
		if got, _ := os.ReadFile(exe); string(got) != "original-good-binary" {
			t.Fatalf("old binary was modified on non-ELF payload: %q", string(got))
		}
	})

	t.Run("wrong-arch-elf-rejected-and-preserves-old-binary", func(t *testing.T) {
		// Signed valid amd64 ELF delivered to an arm64 target must be rejected
		// before touching the installed executable.
		archive := buildStandaloneTarGz(t, map[string][]byte{
			"deskpeer-agent": makeTestELF64(elf.EM_X86_64, "amd64-binary"),
		})
		sum := sha256.Sum256(archive)
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(archive)
		}))
		defer srv.Close()

		exe := filepath.Join(t.TempDir(), "deskpeer-agent")
		if err := os.WriteFile(exe, []byte("original-arm64-binary"), 0o755); err != nil {
			t.Fatal(err)
		}
		src := NewResumableSource(Options{ManifestURL: srv.URL + "/m.json", CacheDir: t.TempDir(), Client: srv.Client(), SourceMode: SourceGitHub})
		err := InstallSignedStandaloneBinaryForArch(context.Background(), src, &SignedManifest{
			Version: "0.1.43", URL: srv.URL + "/a.tar.gz", Size: int64(len(archive)), Signature: sig,
		}, pubB64, exe, "arm64", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "architecture mismatch") {
			t.Fatalf("expected ELF architecture mismatch error, got %v", err)
		}
		if got, _ := os.ReadFile(exe); string(got) != "original-arm64-binary" {
			t.Fatalf("old binary was modified on wrong-arch ELF: %q", string(got))
		}
	})

	t.Run("dynamic-elf-pt-interp-rejected-and-preserves-old-binary", func(t *testing.T) {
		archive := buildStandaloneTarGz(t, map[string][]byte{
			"deskpeer-agent": makeTestDynamicELF64(elf.EM_AARCH64, "/lib/ld-linux-aarch64.so.1", true),
		})
		sum := sha256.Sum256(archive)
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(archive)
		}))
		defer srv.Close()

		exe := filepath.Join(t.TempDir(), "deskpeer-agent")
		if err := os.WriteFile(exe, []byte("original-static-arm64"), 0o755); err != nil {
			t.Fatal(err)
		}
		src := NewResumableSource(Options{ManifestURL: srv.URL + "/m.json", CacheDir: t.TempDir(), Client: srv.Client(), SourceMode: SourceGitHub})
		err := InstallSignedStandaloneBinaryForArch(context.Background(), src, &SignedManifest{
			Version: "0.1.44", URL: srv.URL + "/a.tar.gz", Size: int64(len(archive)), Signature: sig,
		}, pubB64, exe, "arm64", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "PT_INTERP") || !strings.Contains(err.Error(), "/lib/ld-linux-aarch64.so.1") {
			t.Fatalf("expected PT_INTERP static-link rejection error, got %v", err)
		}
		if got, _ := os.ReadFile(exe); string(got) != "original-static-arm64" {
			t.Fatalf("old binary was modified on dynamic ELF: %q", string(got))
		}
	})

	t.Run("dynamic-elf-pt-dynamic-rejected-and-preserves-old-binary", func(t *testing.T) {
		archive := buildStandaloneTarGz(t, map[string][]byte{
			"deskpeer-agent": makeTestDynamicELF64(elf.EM_X86_64, "", true),
		})
		sum := sha256.Sum256(archive)
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(archive)
		}))
		defer srv.Close()

		exe := filepath.Join(t.TempDir(), "deskpeer-agent")
		if err := os.WriteFile(exe, []byte("original-static-amd64"), 0o755); err != nil {
			t.Fatal(err)
		}
		src := NewResumableSource(Options{ManifestURL: srv.URL + "/m.json", CacheDir: t.TempDir(), Client: srv.Client(), SourceMode: SourceGitHub})
		err := InstallSignedStandaloneBinaryForArch(context.Background(), src, &SignedManifest{
			Version: "0.1.44", URL: srv.URL + "/a.tar.gz", Size: int64(len(archive)), Signature: sig,
		}, pubB64, exe, "amd64", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "PT_DYNAMIC") {
			t.Fatalf("expected PT_DYNAMIC static-link rejection error, got %v", err)
		}
		if got, _ := os.ReadFile(exe); string(got) != "original-static-amd64" {
			t.Fatalf("old binary was modified on dynamic ELF: %q", string(got))
		}
	})

	t.Run("non-executable-elf-type-rejected", func(t *testing.T) {
		relObj := makeTestELF64(elf.EM_AARCH64, "relocatable-obj")
		binary.LittleEndian.PutUint16(relObj[16:18], uint16(elf.ET_REL))
		if err := VerifyLinuxAgentELFReader(bytes.NewReader(relObj), "arm64"); err == nil || !strings.Contains(err.Error(), "ET_EXEC") {
			t.Fatalf("expected ET_EXEC rejection error for ET_REL ELF, got %v", err)
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCheckSignedManifestForTargetFallsBackFromLaggingMirrorToGitHub(t *testing.T) {
	var hits []string
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			hits = append(hits, req.URL.Host)
			var payload SignedManifest
			if req.URL.Host == "mirror.example.com" {
				// Mirror has not yet synced v0.1.43; still serves v0.1.42.
				payload = SignedManifest{
					Version:   "0.1.42",
					URL:       "https://github.com/Syngnat/deskpeer-updates/releases/download/v0.1.42/deskpeer-agent-lite-0.1.42-linux-arm64.tar.gz",
					Size:      1024,
					Signature: "c2ln",
				}
			} else {
				payload = SignedManifest{
					Version:   "0.1.43",
					URL:       "https://github.com/Syngnat/deskpeer-updates/releases/download/v0.1.43/deskpeer-agent-lite-0.1.43-linux-arm64.tar.gz",
					Size:      2048,
					Signature: "c2ln",
				}
			}
			body, _ := json.Marshal(payload)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(bytes.NewReader(body)),
				Request:    req,
			}, nil
		}),
	}

	src := NewResumableSource(Options{
		ManifestURL: DefaultAgentManifestURL("", "linux", "arm64"),
		MirrorBase:  "https://mirror.example.com",
		SourceMode:  SourceAuto,
		CacheDir:    t.TempDir(),
		Client:      client,
	})
	m, err := CheckSignedManifestForTarget(context.Background(), src, "0.1.42", "0.1.43")
	if err != nil {
		t.Fatalf("CheckSignedManifestForTarget: %v", err)
	}
	if m == nil || m.Version != "0.1.43" {
		t.Fatalf("manifest = %+v, want version 0.1.43 from GitHub fallback", m)
	}
	if len(hits) != 2 || hits[0] != "mirror.example.com" || hits[1] != "github.com" {
		t.Fatalf("unexpected request host order = %v, want [mirror.example.com github.com]", hits)
	}
}
