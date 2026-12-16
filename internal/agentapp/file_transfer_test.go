package agentapp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func TestResolveDownloadDir(t *testing.T) {
	t.Run("explicit env wins", func(t *testing.T) {
		got := resolveDownloadDir("/custom/downloads", "windows", true, func() (string, error) {
			return `C:\Users\Alice`, nil
		}, func() (string, error) {
			return `C:\Windows\System32\config\systemprofile`, nil
		}, `C:\Users\Public`)
		if got != "/custom/downloads" {
			t.Fatalf("got %q, want /custom/downloads", got)
		}
	})

	t.Run("windows LocalSystem falls back to active console user profile", func(t *testing.T) {
		got := resolveDownloadDir("", "windows", true, func() (string, error) {
			return `C:\Users\Alice`, nil
		}, func() (string, error) {
			return `C:\Windows\System32\config\systemprofile`, nil
		}, `C:\Users\Public`)
		want := filepath.Join(`C:\Users\Alice`, "Downloads", "DeskPeer")
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("windows systemprofile home falls back to PUBLIC when no console user", func(t *testing.T) {
		got := resolveDownloadDir("", "windows", false, func() (string, error) {
			return "", errors.New("no console session")
		}, func() (string, error) {
			return `C:\Windows\System32\config\systemprofile`, nil
		}, `C:\Users\Public`)
		want := filepath.Join(`C:\Users\Public`, "Downloads", "DeskPeer")
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("standard user uses own home Downloads DeskPeer", func(t *testing.T) {
		got := resolveDownloadDir("", "darwin", false, nil, func() (string, error) {
			return "/Users/bob", nil
		}, "")
		want := filepath.Join("/Users/bob", "Downloads", "DeskPeer")
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func newConnectedControlPair(t *testing.T) (*webrtc.DataChannel, <-chan protocol.ControlMessage) {
	t.Helper()
	me := &webrtc.MediaEngine{}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(me))
	pc1, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	pc2, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		_ = pc1.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = pc1.Close()
		_ = pc2.Close()
	})

	msgs := make(chan protocol.ControlMessage, 16)
	openCh := make(chan struct{})
	var openOnce sync.Once
	dc1, err := pc1.CreateDataChannel(protocol.DataChannelControl, nil)
	if err != nil {
		t.Fatal(err)
	}
	dc1.OnOpen(func() {
		openOnce.Do(func() { close(openCh) })
	})
	pc2.OnDataChannel(func(dc2 *webrtc.DataChannel) {
		dc2.OnMessage(func(msg webrtc.DataChannelMessage) {
			var cm protocol.ControlMessage
			if err := json.Unmarshal(msg.Data, &cm); err == nil {
				msgs <- cm
			}
		})
	})

	var mux sync.Mutex
	pc1.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			mux.Lock()
			_ = pc2.AddICECandidate(c.ToJSON())
			mux.Unlock()
		}
	})
	pc2.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			mux.Lock()
			_ = pc1.AddICECandidate(c.ToJSON())
			mux.Unlock()
		}
	})

	offer, err := pc1.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc1.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	if err := pc2.SetRemoteDescription(offer); err != nil {
		t.Fatal(err)
	}
	answer, err := pc2.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc2.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	if err := pc1.SetRemoteDescription(answer); err != nil {
		t.Fatal(err)
	}

	select {
	case <-openCh:
	case <-time.After(5 * time.Second):
		t.Fatal("control channel did not open in time")
	}
	return dc1, msgs
}

func TestHandleFileReportsDisabledPermissionAndWritesCompletionACKAndHostState(t *testing.T) {
	dc, msgs := newConnectedControlPair(t)
	tmpDir := t.TempDir()
	downloadDirPath := filepath.Join(tmpDir, "downloads")
	t.Setenv("DESKPEER_DOWNLOAD_DIR", downloadDirPath)

	hostStatePath := filepath.Join(tmpDir, "host-session.json")
	ag := &agent{
		log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		hostStatePath: hostStatePath,
	}
	s := &liveSession{
		agent:       ag,
		id:          "sess-file-1",
		permissions: protocol.Permissions{Screen: true, Files: false},
		channels:    session.Channels{Control: dc},
		done:        make(chan struct{}),
	}
	ag.current = s

	content := []byte("hello from mac")
	sum := sha256.Sum256(content)
	fileID := strings.Repeat("d", 32)
	manifestFrame, _ := filetransfer.EncodeManifest(filetransfer.Manifest{
		ID:     fileID,
		Name:   "note.txt",
		Size:   int64(len(content)),
		SHA256: hex.EncodeToString(sum[:]),
	})

	// 1. Disabled permission emits ErrorCodeFileTransfer instead of silent drop.
	s.handleFile(manifestFrame)
	select {
	case msg := <-msgs:
		if msg.Type != protocol.ControlError || msg.Code != protocol.ErrorCodeFileTransfer {
			t.Fatalf("unexpected control message when disabled: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("expected ControlError when files permission disabled")
	}

	// 2. Enabling permission completes receive, sends FileDone + FilePath ACK, and records host state.
	s.permsMu.Lock()
	s.permissions.Files = true
	s.permsMu.Unlock()

	s.handleFile(manifestFrame)
	chunkFrame, _ := filetransfer.EncodeChunk(fileID, 0, content)
	s.handleFile(chunkFrame)
	completeFrame, _ := filetransfer.EncodeComplete(filetransfer.Complete{ID: fileID})
	s.handleFile(completeFrame)

	var ack protocol.ControlMessage
	deadline := time.After(3 * time.Second)
	for {
		select {
		case msg := <-msgs:
			if msg.Type == protocol.ControlFileProgress && msg.FileDone {
				ack = msg
				goto gotACK
			}
		case <-deadline:
			t.Fatal("expected FileDone completion ACK")
		}
	}
gotACK:
	if ack.FileID != fileID || ack.FileName != "note.txt" || !strings.HasPrefix(ack.FilePath, downloadDirPath) {
		t.Fatalf("unexpected completion ACK: %+v", ack)
	}

	state, err := hostsession.LoadState(hostStatePath)
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	if state.LastReceivedFile == nil || state.LastReceivedFile.ID != fileID || state.LastReceivedFile.Path != ack.FilePath {
		t.Fatalf("unexpected LastReceivedFile in host state: %+v", state.LastReceivedFile)
	}
	if len(state.AuditEvents) == 0 || state.AuditEvents[0].Kind != "file" {
		t.Fatalf("expected file audit event, got %+v", state.AuditEvents)
	}
}
