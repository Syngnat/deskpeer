package agentapp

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
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/updatecache"
)

func TestAgentRemoteUpdateSkipsDuringActiveSessionAndStreamsDesktopProgress(t *testing.T) {
	dir := t.TempDir()
	hostStatePath := filepath.Join(dir, "host-session.json")

	var mu sync.Mutex
	var statuses []protocol.DeviceUpdateStatusPayload
	a := &agent{
		hostStatePath: hostStatePath,
		sessions:      map[string]*liveSession{"sess-1": {}},
		remoteUpdateStatusSink: func(p protocol.DeviceUpdateStatusPayload) {
			mu.Lock()
			statuses = append(statuses, p)
			mu.Unlock()
		},
	}

	// 1. Active session must return skipped rather than cutting off the active user.
	reqEnv, err := protocol.NewEnvelope(protocol.TypeDeviceUpdateRequest, "", "", "dev-1", protocol.DeviceUpdateRequestPayload{
		RequestID:     "req-busy",
		TargetVersion: "0.1.19",
	})
	if err != nil {
		t.Fatal(err)
	}
	a.handleRemoteUpdateRequest(context.Background(), reqEnv)
	mu.Lock()
	if len(statuses) != 1 || statuses[0].Phase != protocol.RemoteUpdatePhaseSkipped {
		mu.Unlock()
		t.Fatalf("active session statuses = %+v, want single skipped", statuses)
	}
	statuses = nil
	mu.Unlock()

	// 2. Idle agent with live Desktop UI heartbeat delegates via hostsession IPC and relays status.
	a.sessions = nil
	if err := hostsession.SaveDesktopUpdaterState(a.desktopUpdaterStatePath(), hostsession.DesktopUpdaterState{
		PID:        os.Getpid(),
		AppVersion: "0.1.18",
		Enabled:    true,
		UpdatedAt:  time.Now().UTC().Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	if !a.canRemoteSelfUpdate() {
		t.Fatal("expected canRemoteSelfUpdate() == true when live desktop updater enabled")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		reqEnv2, _ := protocol.NewEnvelope(protocol.TypeDeviceUpdateRequest, "", "", "dev-1", protocol.DeviceUpdateRequestPayload{
			RequestID:     "req-desktop",
			TargetVersion: "0.1.19",
		})
		a.handleRemoteUpdateRequest(context.Background(), reqEnv2)
	}()

	// Wait for agent to write command file, then simulate Desktop UI reporting downloading -> restarting.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cmd, err := hostsession.LoadRemoteUpdateCommand(a.remoteUpdateCommandPath()); err == nil && cmd.RequestID == "req-desktop" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = hostsession.SaveRemoteUpdateStatus(a.remoteUpdateStatusPath(), hostsession.RemoteUpdateStatus{
		RequestID:     "req-desktop",
		Phase:         protocol.RemoteUpdatePhaseDownloading,
		TargetVersion: "0.1.19",
		Progress:      50,
	})
	time.Sleep(350 * time.Millisecond)
	_ = hostsession.SaveRemoteUpdateStatus(a.remoteUpdateStatusPath(), hostsession.RemoteUpdateStatus{
		RequestID:     "req-desktop",
		Phase:         protocol.RemoteUpdatePhaseRestarting,
		TargetVersion: "0.1.19",
		Progress:      100,
	})

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("handleRemoteUpdateRequest did not finish after restarting status")
	}

	mu.Lock()
	defer mu.Unlock()
	sawDownloading, sawRestarting := false, false
	for _, s := range statuses {
		if s.Phase == protocol.RemoteUpdatePhaseDownloading && s.Progress == 50 {
			sawDownloading = true
		}
		if s.Phase == protocol.RemoteUpdatePhaseRestarting {
			sawRestarting = true
		}
	}
	if !sawDownloading || !sawRestarting {
		t.Fatalf("expected downloading+restarting statuses, got %+v", statuses)
	}
}

func TestAgentRemoteUpdateHeadlessSignedArchiveAppliesAndSignalsRestart(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	payload := []byte("new-agent-binary-v0.1.19")
	_ = tw.WriteHeader(&tar.Header{Name: "deskpeer-agent.exe", Mode: 0o755, Size: int64(len(payload))})
	_, _ = tw.Write(payload)
	_ = tw.Close()
	_ = gz.Close()
	archive := buf.Bytes()
	sum := sha256.Sum256(archive)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update.json":
			_ = json.NewEncoder(w).Encode(updatecache.SignedManifest{
				Version:   "0.1.19",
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
	defer srv.Close()
	srvURL = srv.URL

	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(installDir, "deskpeer-agent.exe"), []byte("old-agent-v0.1.18"), 0o755)

	exited := false
	var statuses []protocol.DeviceUpdateStatusPayload
	a := &agent{
		hostStatePath: filepath.Join(t.TempDir(), "host-session.json"),
		remoteUpdateDirFn: func() (string, bool) {
			return installDir, true
		},
		remoteUpdateSourceFn: func() (*updatecache.ResumableSource, string, string) {
			src := updatecache.NewResumableSource(updatecache.Options{
				ManifestURL: srvURL + "/update.json",
				CacheDir:    t.TempDir(),
				Client:      srv.Client(),
				SourceMode:  updatecache.SourceGitHub,
			})
			return src, pubB64, "0.1.18"
		},
		remoteUpdateExitFn: func() {
			exited = true
		},
		remoteUpdateStatusSink: func(p protocol.DeviceUpdateStatusPayload) {
			statuses = append(statuses, p)
		},
	}

	reqEnv, _ := protocol.NewEnvelope(protocol.TypeDeviceUpdateRequest, "", "", "dev-win", protocol.DeviceUpdateRequestPayload{
		RequestID:     "req-win",
		TargetVersion: "0.1.19",
	})
	a.handleRemoteUpdateRequest(context.Background(), reqEnv)

	if !exited {
		t.Fatal("expected headless signed update to trigger exit for service restart")
	}
	gotBin, err := os.ReadFile(filepath.Join(installDir, "deskpeer-agent.exe"))
	if err != nil || string(gotBin) != string(payload) {
		t.Fatalf("updated binary = %q, err=%v", string(gotBin), err)
	}
	if len(statuses) == 0 || statuses[len(statuses)-1].Phase != protocol.RemoteUpdatePhaseRestarting {
		t.Fatalf("final status = %+v, want restarting", statuses)
	}
}
