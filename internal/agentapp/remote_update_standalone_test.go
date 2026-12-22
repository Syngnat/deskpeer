package agentapp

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
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/updatecache"
)

func makeTestELF64ForAgent(machine elf.Machine, tag string) []byte {
	hdr := make([]byte, 64)
	copy(hdr[0:4], []byte{0x7f, 'E', 'L', 'F'})
	hdr[4] = byte(elf.ELFCLASS64)
	hdr[5] = byte(elf.ELFDATA2LSB)
	hdr[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(hdr[16:18], uint16(elf.ET_EXEC))
	binary.LittleEndian.PutUint16(hdr[18:20], uint16(machine))
	binary.LittleEndian.PutUint32(hdr[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint16(hdr[52:54], 64)
	return append(hdr, []byte(tag)...)
}

func testTargetELFMachine() elf.Machine {
	if runtime.GOARCH == "amd64" {
		return elf.EM_X86_64
	}
	return elf.EM_AARCH64
}

func TestStandaloneUpdateCacheDirLivesUnderTempDirNotHome(t *testing.T) {
	t.Setenv("HOME", "/etc/deskpeer")
	dir := standaloneUpdateCacheDir()
	tmp := filepath.Clean(os.TempDir())
	if !strings.HasPrefix(filepath.Clean(dir), tmp) {
		t.Fatalf("standaloneUpdateCacheDir() = %q, must stay under os.TempDir() (%q)", dir, tmp)
	}
	if strings.Contains(dir, "/etc/deskpeer") {
		t.Fatalf("standaloneUpdateCacheDir() = %q must not write to /etc/deskpeer flash", dir)
	}
}

func TestWoLRelayAdvertisesRemoteUpdateAppliesAndPurgesCache(t *testing.T) {
	t.Setenv("DESKPEER_WOL_RELAY", "1")
	t.Setenv("DESKPEER_DISABLE_REMOTE_UPDATE", "0")

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	newELF := makeTestELF64ForAgent(testTargetELFMachine(), "deskpeer-agent-wol-v0.1.43")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	writeEntry := func(name string, mode int64, data []byte) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data))})
		_, _ = tw.Write(data)
	}
	writeEntry("deskpeer-agent", 0o755, newELF)
	writeEntry("luci/overview.js", 0o644, []byte("// updated-wol-luci-v0.1.43"))
	_ = tw.Close()
	_ = gz.Close()
	archive := buf.Bytes()
	sum := sha256.Sum256(archive)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update-agent-linux-arm64.json":
			_ = json.NewEncoder(w).Encode(updatecache.SignedManifest{
				Version:   "0.1.43",
				URL:       srvURL + "/deskpeer-agent-lite-0.1.43-linux-arm64.tar.gz",
				Size:      int64(len(archive)),
				Signature: sig,
			})
		case "/deskpeer-agent-lite-0.1.43-linux-arm64.tar.gz":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	root := t.TempDir()
	cacheDir := filepath.Join(root, "tmp-cache")
	binPath := filepath.Join(root, "usr", "bin", "deskpeer-agent")
	if err := os.MkdirAll(filepath.Dir(binPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binPath, []byte("old-wol-binary-v0.1.42"), 0o755); err != nil {
		t.Fatal(err)
	}
	luciOverview := filepath.Join(root, "www", "overview.js")
	if err := os.MkdirAll(filepath.Dir(luciOverview), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(luciOverview, []byte("// old-luci"), 0o644); err != nil {
		t.Fatal(err)
	}

	restarted := false
	var statuses []protocol.DeviceUpdateStatusPayload
	a := &agent{
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		remoteUpdateStandaloneExeFn: func() (string, bool) {
			return binPath, true
		},
		remoteUpdateLuCIPaths: &updatecache.OpenWrtLuCIPaths{
			OverviewPath: luciOverview,
		},
		remoteUpdateSourceFn: func() (*updatecache.ResumableSource, string, string) {
			src := updatecache.NewResumableSource(updatecache.Options{
				ManifestURL: srvURL + "/update-agent-linux-arm64.json",
				CacheDir:    cacheDir,
				Client:      srv.Client(),
				SourceMode:  updatecache.SourceGitHub,
			})
			return src, pubB64, "0.1.42"
		},
		remoteUpdateExitFn: func() {
			restarted = true
		},
		remoteUpdateStatusSink: func(p protocol.DeviceUpdateStatusPayload) {
			statuses = append(statuses, p)
		},
	}

	if !a.canRemoteSelfUpdate() {
		t.Fatal("expected wol_relay with writable standalone binary to support remote self-update")
	}
	caps := a.helloCapabilitiesForRun()
	if !slices.Contains(caps, protocol.CapabilityWoLRelay) || !slices.Contains(caps, protocol.CapabilityRemoteUpdate) {
		t.Fatalf("wol_relay hello caps = %v, want wol_relay + remote_update", caps)
	}
	if slices.Contains(caps, "screen") {
		t.Fatalf("wol_relay must not advertise screen capability: %v", caps)
	}

	reqEnv, err := protocol.NewEnvelope(protocol.TypeDeviceUpdateRequest, "", "", "router-1", protocol.DeviceUpdateRequestPayload{
		RequestID:     "req-wol-1",
		TargetVersion: "0.1.43",
	})
	if err != nil {
		t.Fatal(err)
	}
	a.handleRemoteUpdateRequest(context.Background(), reqEnv)

	if !restarted {
		t.Fatal("expected standalone wol_relay update to trigger restart hook")
	}
	gotBin, err := os.ReadFile(binPath)
	if err != nil || !bytes.Equal(gotBin, newELF) {
		t.Fatalf("updated binary = %q (err=%v), want %q", gotBin, err, newELF)
	}
	gotLuCI, err := os.ReadFile(luciOverview)
	if err != nil || string(gotLuCI) != "// updated-wol-luci-v0.1.43" {
		t.Fatalf("updated luci overview = %q (err=%v)", gotLuCI, err)
	}
	if len(statuses) == 0 || statuses[len(statuses)-1].Phase != protocol.RemoteUpdatePhaseRestarting {
		t.Fatalf("final status = %+v, want restarting", statuses)
	}
	// Verify temporary download cache (.part / .meta.json) was purged after install.
	if entries, err := os.ReadDir(cacheDir); err == nil && len(entries) != 0 {
		t.Fatalf("expected update cache dir purged after install, leftover=%d", len(entries))
	}
}

func TestStandaloneUpdatePurgesCacheOnSignatureFailure(t *testing.T) {
	t.Setenv("DESKPEER_WOL_RELAY", "1")
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	_, wrongPriv, _ := ed25519.GenerateKey(rand.Reader)
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	newELF := makeTestELF64ForAgent(testTargetELFMachine(), "bad-sig")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "deskpeer-agent", Mode: 0o755, Size: int64(len(newELF))})
	_, _ = tw.Write(newELF)
	_ = tw.Close()
	_ = gz.Close()
	archive := buf.Bytes()
	sum := sha256.Sum256(archive)
	badSig := base64.StdEncoding.EncodeToString(ed25519.Sign(wrongPriv, sum[:]))

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/m.json":
			_ = json.NewEncoder(w).Encode(updatecache.SignedManifest{
				Version: "0.1.43", URL: srvURL + "/a.tar.gz", Size: int64(len(archive)), Signature: badSig,
			})
		case "/a.tar.gz":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	root := t.TempDir()
	cacheDir := filepath.Join(root, "cache")
	binPath := filepath.Join(root, "deskpeer-agent")
	if err := os.WriteFile(binPath, []byte("keep-old"), 0o755); err != nil {
		t.Fatal(err)
	}

	var statuses []protocol.DeviceUpdateStatusPayload
	a := &agent{
		log:                         slog.New(slog.NewTextHandler(io.Discard, nil)),
		remoteUpdateStandaloneExeFn: func() (string, bool) { return binPath, true },
		remoteUpdateSourceFn: func() (*updatecache.ResumableSource, string, string) {
			return updatecache.NewResumableSource(updatecache.Options{
				ManifestURL: srvURL + "/m.json",
				CacheDir:    cacheDir,
				Client:      srv.Client(),
				SourceMode:  updatecache.SourceGitHub,
			}), pubB64, "0.1.42"
		},
		remoteUpdateStatusSink: func(p protocol.DeviceUpdateStatusPayload) { statuses = append(statuses, p) },
	}
	reqEnv, _ := protocol.NewEnvelope(protocol.TypeDeviceUpdateRequest, "", "", "router-1", protocol.DeviceUpdateRequestPayload{
		RequestID: "req-bad-sig", TargetVersion: "0.1.43",
	})
	a.handleRemoteUpdateRequest(context.Background(), reqEnv)

	if len(statuses) == 0 || statuses[len(statuses)-1].Phase != protocol.RemoteUpdatePhaseFailed {
		t.Fatalf("expected failed status on bad signature, got %+v", statuses)
	}
	if entries, err := os.ReadDir(cacheDir); err == nil && len(entries) != 0 {
		t.Fatalf("expected corrupt cache purged after signature failure, leftover=%d", len(entries))
	}
	if got, _ := os.ReadFile(binPath); string(got) != "keep-old" {
		t.Fatalf("old binary modified on failed signature: %q", string(got))
	}
}
