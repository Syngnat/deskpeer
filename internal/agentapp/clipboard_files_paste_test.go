package agentapp

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func TestHostClipboardPastePrepareAcceptWriteAndNoEcho(t *testing.T) {
	dcCtrl, ctrlMsgs := newConnectedControlPair(t)
	downloadRoot := filepath.Join(t.TempDir(), "downloads")
	t.Setenv("DESKPEER_DOWNLOAD_DIR", downloadRoot)

	srcDir := t.TempDir()
	docPath := filepath.Join(srcDir, "design.txt")
	if err := os.WriteFile(docPath, []byte("hello paste"), 0o600); err != nil {
		t.Fatal(err)
	}
	folderPath := filepath.Join(srcDir, "assets")
	if err := os.MkdirAll(folderPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folderPath, "icon.txt"), []byte("svg-data"), 0o600); err != nil {
		t.Fatal(err)
	}

	backend := &fakeClipboardBackend{}
	ag := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := &liveSession{
		agent: ag,
		id:    "sess-paste-in",
		permissions: protocol.Permissions{
			Screen:    true,
			Clipboard: true,
			Files:     true,
		},
		channels: session.Channels{Control: dcCtrl},
		done:     make(chan struct{}),
	}
	s.clipboardEnabled.Store(true)
	s.filesReady.Store(true)
	s.clipPaste.clipboardBackend = backend

	batchID := filetransfer.NewClipboardBatchID()
	s.handleControlClipboardFilesPrepare(protocol.ControlMessage{
		Type:             protocol.ControlClipboardFilesPrepare,
		ClipboardBatchID: batchID,
		FileCount:        2,
		Total:            19,
	})

	select {
	case msg := <-ctrlMsgs:
		if msg.Type != protocol.ControlClipboardFilesAccept || msg.ClipboardBatchID != batchID || msg.Enabled == nil || !*msg.Enabled {
			t.Fatalf("expected accept for %s, got %+v", batchID, msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ControlClipboardFilesAccept")
	}

	var frames [][]byte
	if err := filetransfer.SendClipboardPasteBatchWithOpener(nil, batchID, []string{docPath, folderPath}, nil, func(b []byte) error {
		frames = append(frames, append([]byte(nil), b...))
		return nil
	}, nil, nil); err != nil {
		t.Fatalf("SendClipboardPasteBatchWithOpener: %v", err)
	}
	for _, f := range frames {
		s.handleFile(f)
	}

	select {
	case msg := <-ctrlMsgs:
		if msg.Type != protocol.ControlClipboardFilesReady || msg.ClipboardBatchID != batchID || msg.Enabled == nil || !*msg.Enabled {
			t.Fatalf("expected ready for %s, got %+v", batchID, msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ControlClipboardFilesReady")
	}

	if backend.writeCount() != 1 {
		t.Fatalf("expected 1 OS clipboard write, got %d", backend.writeCount())
	}
	backend.mu.Lock()
	written := backend.writes[0]
	backend.mu.Unlock()
	if written.kind != clipboard.KindFiles {
		t.Fatalf("written kind = %d, want KindFiles", written.kind)
	}
	writtenPaths, err := clipboard.DecodeFiles(written.data)
	if err != nil || len(writtenPaths) != 2 {
		t.Fatalf("writtenPaths = %#v, err=%v", writtenPaths, err)
	}
	if filepath.Base(writtenPaths[0]) != "design.txt" || filepath.Base(writtenPaths[1]) != "assets" {
		t.Fatalf("unexpected staged top paths: %#v", writtenPaths)
	}
	if !strings.Contains(writtenPaths[0], filetransfer.ClipboardStagingSubdir) {
		t.Fatalf("expected file to be staged under %s, got %s", filetransfer.ClipboardStagingSubdir, writtenPaths[0])
	}

	// Next clipboard poll reading the same written files must NOT echo a new offer back.
	backend.set(clipboard.KindFiles, written.data)
	var lastChange uint64
	var hasLastChange bool
	s.pollClipboardOnce(backend, backend, true, &lastChange, &hasLastChange)
	select {
	case unexpected := <-ctrlMsgs:
		t.Fatalf("expected zero echoed offers after writing pasted files, got %+v", unexpected)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestHostClipboardOfferMetadataOnlyAndPullOnDemand(t *testing.T) {
	dcCtrl, ctrlMsgs := newConnectedControlPair(t)
	dcClip, dcFiles, _, fileMsgs := newConnectedClipboardAndFilesPair(t)

	srcDir := t.TempDir()
	secretPath := filepath.Join(srcDir, "contract.pdf")
	if err := os.WriteFile(secretPath, []byte("pdf-payload-123"), 0o600); err != nil {
		t.Fatal(err)
	}
	encoded, err := clipboard.EncodeFiles([]string{secretPath})
	if err != nil {
		t.Fatal(err)
	}

	backend := &fakeClipboardBackend{}
	backend.set(clipboard.KindFiles, encoded)

	ag := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := &liveSession{
		agent: ag,
		id:    "sess-paste-out",
		permissions: protocol.Permissions{
			Screen:    true,
			Clipboard: true,
			Files:     true,
		},
		channels: session.Channels{Control: dcCtrl, Clipboard: dcClip, Files: dcFiles},
		done:     make(chan struct{}),
	}
	s.clipboardEnabled.Store(true)
	s.filesReady.Store(true)

	var lastChange uint64
	var hasLastChange bool
	s.pollClipboardOnce(backend, backend, true, &lastChange, &hasLastChange)

	// 1. Poll emits metadata offer ONLY (no absolute host path leaked, zero file bytes sent).
	var offerID string
	select {
	case msg := <-ctrlMsgs:
		if msg.Type != protocol.ControlClipboardFilesOffer || msg.ClipboardOfferID == "" || len(msg.ClipboardFiles) != 1 {
			t.Fatalf("unexpected control message: %+v", msg)
		}
		if msg.ClipboardFiles[0].Name != "contract.pdf" || strings.Contains(msg.ClipboardFiles[0].Name, string(filepath.Separator)) {
			t.Fatalf("offer name must be sanitized basename, got %q", msg.ClipboardFiles[0].Name)
		}
		if msg.Total != int64(len("pdf-payload-123")) {
			t.Fatalf("offer total = %d, want %d", msg.Total, len("pdf-payload-123"))
		}
		offerID = msg.ClipboardOfferID
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ControlClipboardFilesOffer")
	}

	select {
	case frame := <-fileMsgs:
		t.Fatalf("expected ZERO file bytes before explicit pull, got %d bytes", len(frame))
	case <-time.After(120 * time.Millisecond):
	}

	// 2. Controller sends explicit Pull -> Host streams authorized PurposeClipboardPaste batch.
	batchID := filetransfer.NewClipboardBatchID()
	s.handleControlClipboardFilesPull(protocol.ControlMessage{
		Type:             protocol.ControlClipboardFilesPull,
		ClipboardOfferID: offerID,
		ClipboardBatchID: batchID,
	})

	rxBase := t.TempDir()
	stageDir, err := filetransfer.ClipboardStagingDir(rxBase, batchID)
	if err != nil {
		t.Fatal(err)
	}
	rx, err := filetransfer.NewReceiver(rxBase)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rx.Close() }()
	if err := rx.AuthorizeClipboardPasteBatch(batchID, stageDir); err != nil {
		t.Fatal(err)
	}

	var collector filetransfer.ClipboardPasteBatch
	deadline := time.After(4 * time.Second)
	for {
		select {
		case frame := <-fileMsgs:
			ev, herr := rx.Handle(frame)
			if herr != nil {
				t.Fatalf("rx.Handle: %v", herr)
			}
			if paths, ok := collector.Add(ev, stageDir); ok {
				if len(paths) != 1 || filepath.Base(paths[0]) != "contract.pdf" {
					t.Fatalf("pulled paths = %#v", paths)
				}
				got, rerr := os.ReadFile(paths[0])
				if rerr != nil || string(got) != "pdf-payload-123" {
					t.Fatalf("pulled file = (%q, %v)", string(got), rerr)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for pulled clipboard paste file")
		}
	}
}
