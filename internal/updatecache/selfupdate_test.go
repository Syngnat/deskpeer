package updatecache

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name: name,
			Mode: 0o755,
			Size: int64(len(body)),
		}); err != nil {
			t.Fatalf("tar header %s: %v", name, err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatalf("tar write %s: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func TestInstallSignedArchiveVerifiesEd25519AndAtomicallySwaps(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	archive := buildTestTarGz(t, map[string]string{
		"deskpeer-agent.exe":   "new-agent-v0.1.19",
		"deskpeer-service.exe": "new-service-v0.1.19",
		"sub/helper.txt":       "helper-ok",
	})
	sum := sha256.Sum256(archive)
	validSig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update-windows-amd64.json":
			_ = json.NewEncoder(w).Encode(SignedManifest{
				Version:   "0.1.19",
				URL:       srvURL + "/deskpeer-0.1.19.tar.gz",
				Size:      int64(len(archive)),
				Signature: validSig,
			})
		case "/deskpeer-0.1.19.tar.gz":
			w.Header().Set("Content-Length", "0")
			w.Header().Del("Content-Length")
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	src := NewResumableSource(Options{
		ManifestURL: srvURL + "/update-windows-amd64.json",
		CacheDir:    t.TempDir(),
		Client:      srv.Client(),
		SourceMode:  SourceGitHub,
	})

	// Up-to-date check returns nil.
	mSame, err := CheckSignedManifest(context.Background(), src, "0.1.19")
	if err != nil || mSame != nil {
		t.Fatalf("CheckSignedManifest(same) = (%+v, %v), want (nil, nil)", mSame, err)
	}

	// Outdated check returns manifest.
	m, err := CheckSignedManifest(context.Background(), src, "0.1.18")
	if err != nil || m == nil || m.Version != "0.1.19" {
		t.Fatalf("CheckSignedManifest(outdated) = (%+v, %v), want 0.1.19", m, err)
	}

	// Tampered signature MUST fail closed without touching targetDir.
	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "deskpeer-agent.exe"), []byte("old-agent-v0.1.18"), 0o755); err != nil {
		t.Fatal(err)
	}
	badManifest := *m
	badSigBytes := make([]byte, ed25519.SignatureSize)
	badManifest.Signature = base64.StdEncoding.EncodeToString(badSigBytes)
	if err := InstallSignedArchive(context.Background(), src, &badManifest, pubB64, installDir, nil); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("expected signature verification error, got %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(installDir, "deskpeer-agent.exe")); string(got) != "old-agent-v0.1.18" {
		t.Fatalf("tampered update modified installDir: got %q", string(got))
	}

	// Valid signature succeeds and swaps files atomically.
	var sawProgress bool
	if err := InstallSignedArchive(context.Background(), src, m, pubB64, installDir, func(dl, tot int64) {
		if dl > 0 && tot == int64(len(archive)) {
			sawProgress = true
		}
	}); err != nil {
		t.Fatalf("InstallSignedArchive(valid): %v", err)
	}
	if !sawProgress {
		t.Fatal("expected progress callback during archive download")
	}
	if got, _ := os.ReadFile(filepath.Join(installDir, "deskpeer-agent.exe")); string(got) != "new-agent-v0.1.19" {
		t.Fatalf("agent binary after update = %q, want new-agent-v0.1.19", string(got))
	}
	if got, _ := os.ReadFile(filepath.Join(installDir, "sub", "helper.txt")); string(got) != "helper-ok" {
		t.Fatalf("sub/helper.txt after update = %q, want helper-ok", string(got))
	}
}
