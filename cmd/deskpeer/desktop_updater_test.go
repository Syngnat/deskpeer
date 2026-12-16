package main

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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/updatecache"
)

func buildDesktopUpdateTarGz(t *testing.T, files map[string]string) []byte {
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

func setupDesktopInDirUpdateFixture(t *testing.T, version string, archiveFiles map[string]string) (parentDir, installDir string, src *updatecache.ResumableSource) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	archive := buildDesktopUpdateTarGz(t, archiveFiles)
	sum := sha256.Sum256(archive)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update-windows-amd64.json":
			_ = json.NewEncoder(w).Encode(updatecache.SignedManifest{
				Version:   version,
				Notes:     "### 中文\n- 修复更新目录固定在安装目录内。\n",
				Date:      "2026-12-14T06:00:00Z",
				URL:       srvURL + "/deskpeer.tar.gz",
				Size:      int64(len(archive)),
				Signature: sig,
			})
		case "/deskpeer.tar.gz":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	srvURL = srv.URL

	parentDir = t.TempDir()
	installDir = filepath.Join(parentDir, "DeskPeer")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "DeskPeer.exe"), []byte("old-desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "deskpeer-agent.exe"), []byte("old-agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.Chmod(parentDir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(parentDir, 0o755) })
	}

	origGOOS, origExeFn, origPubKey := desktopUpdaterGOOS, desktopUpdaterStartExeFn, desktopUpdaterPubKey
	origIsDev, origVersion := appIsDev, appVersion
	desktopUpdaterGOOS = "windows"
	desktopUpdaterStartExeFn = func() string { return filepath.Join(installDir, "DeskPeer.exe") }
	desktopUpdaterPubKey = pubB64
	appIsDev = func() bool { return false }
	appVersion = func() string { return "0.1.23" }
	t.Cleanup(func() {
		desktopUpdaterGOOS = origGOOS
		desktopUpdaterStartExeFn = origExeFn
		desktopUpdaterPubKey = origPubKey
		appIsDev = origIsDev
		appVersion = origVersion
	})

	src = updatecache.NewResumableSource(updatecache.Options{
		ManifestURL: srvURL + "/update-windows-amd64.json",
		CacheDir:    t.TempDir(),
		Client:      srv.Client(),
		SourceMode:  updatecache.SourceGitHub,
	})
	return parentDir, installDir, src
}

func TestDesktopInDirUpdaterInstallsIntoFixedStagingDirWithoutTouchingParent(t *testing.T) {
	parentDir, installDir, src := setupDesktopInDirUpdateFixture(t, "0.1.24", map[string]string{
		"DeskPeer.exe":       "new-desktop-v0.1.24",
		"deskpeer-agent.exe": "new-agent-v0.1.24",
		".mygo-files":        "DeskPeer.exe\ndeskpeer-agent.exe\n",
	})

	a := &app{}
	a.updates.source.Store(src)
	if !a.desktopUpdaterEnabled() {
		t.Fatal("desktopUpdaterEnabled() = false when installDir is writable and parentDir is read-only")
	}

	rel, manifest, err := a.checkDesktopUpdate(context.Background())
	if err != nil {
		t.Fatalf("checkDesktopUpdate: %v", err)
	}
	if rel == nil || manifest == nil || rel.Version != "0.1.24" {
		t.Fatalf("checkDesktopUpdate = (%+v, %+v), want 0.1.24", rel, manifest)
	}

	var uiMu sync.Mutex
	ready := make(chan updatePhase, 8)
	a.updates.dispatchUI = func(fn func()) {
		uiMu.Lock()
		fn()
		p := a.updates.phase
		uiMu.Unlock()
		if p == updateReady || p == updateError {
			select {
			case ready <- p:
			default:
			}
		}
	}

	uiMu.Lock()
	a.applyUpdateCheckWithManifest(rel, manifest, nil)
	a.downloadUpdate()
	uiMu.Unlock()

	select {
	case p := <-ready:
		if p != updateReady {
			uiMu.Lock()
			errText := a.updates.errorText
			uiMu.Unlock()
			t.Fatalf("downloadUpdate ended in phase %v (err=%q), want updateReady", p, errText)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for desktop in-dir update")
	}

	if got, _ := os.ReadFile(filepath.Join(installDir, "DeskPeer.exe")); string(got) != "new-desktop-v0.1.24" {
		t.Fatalf("DeskPeer.exe = %q, want new-desktop-v0.1.24", string(got))
	}
	if got, _ := os.ReadFile(filepath.Join(installDir, "deskpeer-agent.exe")); string(got) != "new-agent-v0.1.24" {
		t.Fatalf("deskpeer-agent.exe = %q, want new-agent-v0.1.24", string(got))
	}
	parentEntries, err := os.ReadDir(parentDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(parentEntries) != 1 || parentEntries[0].Name() != "DeskPeer" {
		t.Fatalf("parentDir entries = %v, want only [DeskPeer]", parentEntries)
	}
}

func TestDesktopRemoteHostUpdateUsesInDirStagingOnWindows(t *testing.T) {
	t.Setenv("DESKPEER_HOST_SESSION_PATH", filepath.Join(t.TempDir(), "host-session.json"))
	parentDir, installDir, src := setupDesktopInDirUpdateFixture(t, "0.1.24", map[string]string{
		"DeskPeer.exe":       "remote-desktop-v0.1.24",
		"deskpeer-agent.exe": "remote-agent-v0.1.24",
		".mygo-files":        "DeskPeer.exe\ndeskpeer-agent.exe\n",
	})

	var restarted atomic.Bool
	a := &app{
		remoteHostRestartFn: func() { restarted.Store(true) },
	}
	a.updates.source.Store(src)
	a.updates.dispatchUI = func(fn func()) { fn() }

	if err := hostsession.SaveRemoteUpdateCommand(hostsession.RemoteUpdateCommandPath(), hostsession.RemoteUpdateCommand{
		RequestID:     "req-win-indir-1",
		TargetVersion: "0.1.24",
		RequestedAt:   time.Now().UTC().Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	a.pollRemoteHostUpdateCommand()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if restarted.Load() && !a.remoteHostUpdateBusy.Load() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !restarted.Load() {
		st, _ := hostsession.LoadRemoteUpdateStatus(hostsession.RemoteUpdateStatusPath())
		t.Fatalf("remote host update did not restart cleanly; status=%+v", st)
	}
	st, err := hostsession.LoadRemoteUpdateStatus(hostsession.RemoteUpdateStatusPath())
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != protocol.RemoteUpdatePhaseRestarting || st.TargetVersion != "0.1.24" {
		t.Fatalf("final status = %+v, want restarting/0.1.24", st)
	}
	if got, _ := os.ReadFile(filepath.Join(installDir, "DeskPeer.exe")); string(got) != "remote-desktop-v0.1.24" {
		t.Fatalf("DeskPeer.exe = %q, want remote-desktop-v0.1.24", string(got))
	}
	parentEntries, err := os.ReadDir(parentDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(parentEntries) != 1 || parentEntries[0].Name() != "DeskPeer" {
		t.Fatalf("parentDir entries = %v, want only [DeskPeer]", parentEntries)
	}
}

func TestRestartForUpdateRecoversMissingExeInsteadOfRelaunching(t *testing.T) {
	_, installDir, _ := setupDesktopInDirUpdateFixture(t, "0.1.36", map[string]string{
		"DeskPeer.exe": "new-desktop-v0.1.36",
		".mygo-files":  "DeskPeer.exe\n",
	})

	// Simulate antivirus quarantining the newly placed DeskPeer.exe after the
	// update finished, while the previous binary backup still lives in .update-staging/old/.
	oldDir := filepath.Join(installDir, ".update-staging", "old")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "DeskPeer.exe.old-12345"), []byte("previous-working-desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(installDir, "DeskPeer.exe")); err != nil {
		t.Fatal(err)
	}

	a := &app{}
	a.updates.phase = updateReady
	a.updates.busyPhase.Store(true)

	// Must NOT call mygo.App.Relaunch(); instead recover DeskPeer.exe and surface updateError.
	a.restartForUpdate()

	if a.updates.phase != updateError {
		t.Fatalf("phase = %v, want updateError", a.updates.phase)
	}
	if a.updates.busyPhase.Load() {
		t.Fatal("busyPhase should be false after recovery error")
	}
	if !strings.Contains(strings.ToLower(a.updates.errorText), "antivirus") {
		t.Fatalf("errorText = %q, want antivirus guidance", a.updates.errorText)
	}
	got, err := os.ReadFile(filepath.Join(installDir, "DeskPeer.exe"))
	if err != nil {
		t.Fatalf("DeskPeer.exe was not restored: %v", err)
	}
	if string(got) != "previous-working-desktop" {
		t.Fatalf("restored DeskPeer.exe = %q, want previous-working-desktop", string(got))
	}
}
