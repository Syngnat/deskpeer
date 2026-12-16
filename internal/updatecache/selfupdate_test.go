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
	"runtime"
	"strings"
	"testing"
	"time"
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

func TestCanWriteInstallDirDoesNotRequireWritableParent(t *testing.T) {
	parentDir := t.TempDir()
	installDir := filepath.Join(parentDir, "DeskPeer")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.Chmod(parentDir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(parentDir, 0o755) })
	}

	if !CanWriteInstallDir(installDir) {
		t.Fatal("CanWriteInstallDir returned false when installDir is writable and parentDir is read-only")
	}
	entries, err := os.ReadDir(parentDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "DeskPeer" {
		t.Fatalf("parentDir entries = %v, want only [DeskPeer]", entries)
	}
}

func TestInstallSignedArchiveStagesInsideFixedSubdirAndNeverTouchesParent(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	archive1 := buildTestTarGz(t, map[string]string{
		"DeskPeer.exe":       "desktop-v0.1.23",
		"deskpeer-agent.exe": "agent-v0.1.23",
		".mygo-files":        "DeskPeer.exe\ndeskpeer-agent.exe\n",
	})
	sum1 := sha256.Sum256(archive1)
	sig1 := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum1[:]))

	archive2 := buildTestTarGz(t, map[string]string{
		"DeskPeer.exe":       "desktop-v0.1.24",
		"deskpeer-agent.exe": "agent-v0.1.24",
		".mygo-files":        "DeskPeer.exe\ndeskpeer-agent.exe\n",
	})
	sum2 := sha256.Sum256(archive2)
	sig2 := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum2[:]))

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.tar.gz":
			_, _ = w.Write(archive1)
		case "/v2.tar.gz":
			_, _ = w.Write(archive2)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	parentDir := t.TempDir()
	installDir := filepath.Join(parentDir, "DeskPeer")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"DeskPeer.exe":       "desktop-v0.1.22",
		"deskpeer-agent.exe": "agent-v0.1.22",
		"legacy.dll":         "obsolete-dll",
		"portable-notes.txt": "keep-user-file",
		".mygo-files":        "DeskPeer.exe\ndeskpeer-agent.exe\nlegacy.dll\n",
	} {
		if err := os.WriteFile(filepath.Join(installDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.Chmod(parentDir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(parentDir, 0o755) })
	}

	var observedStages []string
	var observedUnpacked []string
	prevHook := testHookAfterExtract
	testHookAfterExtract = func(stageDir, unpackedDir string) {
		observedStages = append(observedStages, stageDir)
		observedUnpacked = append(observedUnpacked, unpackedDir)
		// Verify parent directory remains untouched mid-install (zero .DeskPeer.update-* siblings).
		parentEntries, rerr := os.ReadDir(parentDir)
		if rerr != nil {
			t.Errorf("ReadDir(parentDir): %v", rerr)
			return
		}
		if len(parentEntries) != 1 || parentEntries[0].Name() != "DeskPeer" {
			t.Errorf("parentDir was modified during update staging: %v", parentEntries)
		}
		// Verify extracted binaries sit at fixed predictable paths inside installDir/.update-staging/app.
		if _, serr := os.Stat(filepath.Join(unpackedDir, "DeskPeer.exe")); serr != nil {
			t.Errorf("expected DeskPeer.exe inside %s: %v", unpackedDir, serr)
		}
		if _, serr := os.Stat(filepath.Join(unpackedDir, "deskpeer-agent.exe")); serr != nil {
			t.Errorf("expected deskpeer-agent.exe inside %s: %v", unpackedDir, serr)
		}
	}
	t.Cleanup(func() { testHookAfterExtract = prevHook })

	src := NewResumableSource(Options{
		CacheDir:   t.TempDir(),
		Client:     srv.Client(),
		SourceMode: SourceGitHub,
	})

	m1 := &SignedManifest{Version: "0.1.23", URL: srvURL + "/v1.tar.gz", Size: int64(len(archive1)), Signature: sig1}
	if err := InstallSignedArchive(context.Background(), src, m1, pubB64, installDir, nil); err != nil {
		t.Fatalf("InstallSignedArchive(v1): %v", err)
	}
	m2 := &SignedManifest{Version: "0.1.24", URL: srvURL + "/v2.tar.gz", Size: int64(len(archive2)), Signature: sig2}
	if err := InstallSignedArchive(context.Background(), src, m2, pubB64, installDir, nil); err != nil {
		t.Fatalf("InstallSignedArchive(v2): %v", err)
	}

	wantStage := filepath.Join(installDir, StagingDirName)
	wantUnpacked := filepath.Join(wantStage, "app")
	if len(observedStages) != 2 || observedStages[0] != wantStage || observedStages[1] != wantStage {
		t.Fatalf("observed stageDirs = %v, want [%q %q]", observedStages, wantStage, wantStage)
	}
	if len(observedUnpacked) != 2 || observedUnpacked[0] != wantUnpacked || observedUnpacked[1] != wantUnpacked {
		t.Fatalf("observed unpackedDirs = %v, want [%q %q]", observedUnpacked, wantUnpacked, wantUnpacked)
	}
	if got, _ := os.ReadFile(filepath.Join(installDir, "DeskPeer.exe")); string(got) != "desktop-v0.1.24" {
		t.Fatalf("DeskPeer.exe = %q, want desktop-v0.1.24", string(got))
	}
	if _, err := os.Stat(filepath.Join(installDir, "legacy.dll")); !os.IsNotExist(err) {
		t.Fatalf("expected obsolete legacy.dll removed via .mygo-files, stat err=%v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(installDir, "portable-notes.txt")); string(got) != "keep-user-file" {
		t.Fatalf("unmanaged user file modified: got %q", string(got))
	}
	if _, err := os.Stat(filepath.Join(wantStage, stagingAppSubdir)); !os.IsNotExist(err) {
		t.Fatalf("expected staging app subdir cleaned after swap, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(wantStage, stagingActiveMarker)); !os.IsNotExist(err) {
		t.Fatalf("expected staging active marker cleaned after swap, stat err=%v", err)
	}
	if !keepOldExeBackupsUntilRestart {
		if _, err := os.Stat(wantStage); !os.IsNotExist(err) {
			t.Fatalf("expected empty staging dir cleaned after swap, stat err=%v", err)
		}
	} else {
		// On Windows, core exe backups stay under .update-staging/old until the
		// updated process boots and calls CleanStagingLeftovers.
		if !CleanStagingLeftovers(installDir) {
			t.Fatalf("CleanStagingLeftovers(installDir) returned false after swap")
		}
		if _, err := os.Stat(wantStage); !os.IsNotExist(err) {
			t.Fatalf("expected staging dir cleaned after CleanStagingLeftovers, stat err=%v", err)
		}
	}
}

func TestCleanStagingLeftoversRespectsActiveMarkerAndCleansOldFiles(t *testing.T) {
	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	stageDir := StagingDir(installDir)
	oldDir := filepath.Join(stageDir, stagingOldSubdir)
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldBin := filepath.Join(oldDir, "DeskPeer.exe.old-999")
	liveBin := filepath.Join(installDir, "DeskPeer.exe")
	legacyOld := filepath.Join(installDir, ".DeskPeer.exe.old-888")
	marker := filepath.Join(stageDir, stagingActiveMarker)
	for _, p := range []string{liveBin, oldBin, legacyOld, marker} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// While a fresh .in-progress marker exists, CleanStagingLeftovers must not touch old/.
	if CleanStagingLeftovers(installDir) {
		t.Fatal("CleanStagingLeftovers returned true while active marker is fresh")
	}
	if _, err := os.Stat(oldBin); err != nil {
		t.Fatalf("oldBin was deleted despite fresh active marker: %v", err)
	}
	if _, err := os.Stat(legacyOld); !os.IsNotExist(err) {
		t.Fatalf("expected legacy top-level .old file cleaned, stat err=%v", err)
	}

	// Once the active marker ages past stagingActiveStaleAge (or is removed), cleanup sweeps old/ and stageDir.
	staleTime := time.Now().Add(-20 * time.Minute)
	if err := os.Chtimes(marker, staleTime, staleTime); err != nil {
		t.Fatal(err)
	}
	if !CleanStagingLeftovers(installDir) {
		t.Fatal("CleanStagingLeftovers returned false after marker became stale")
	}
	if _, err := os.Stat(stageDir); !os.IsNotExist(err) {
		t.Fatalf("expected staging dir removed after cleanup, stat err=%v", err)
	}
}

func TestInstallSignedArchiveRejectsReservedStagingEntry(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	badArchive := buildTestTarGz(t, map[string]string{
		StagingDirName + "/evil.txt": "bad",
	})
	sum := sha256.Sum256(badArchive)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(badArchive)
	}))
	defer srv.Close()

	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := NewResumableSource(Options{CacheDir: t.TempDir(), Client: srv.Client(), SourceMode: SourceGitHub})
	m := &SignedManifest{Version: "0.1.24", URL: srv.URL + "/bad.tar.gz", Size: int64(len(badArchive)), Signature: sig}
	if err := InstallSignedArchive(context.Background(), src, m, pubB64, installDir, nil); err == nil || !strings.Contains(err.Error(), "reserved staging") {
		t.Fatalf("expected reserved staging entry error, got %v", err)
	}
}
