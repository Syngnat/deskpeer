package filetransfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeNameRejectsTraversalAndReservedNames(t *testing.T) {
	bad := []string{
		"", ".", "..", "../secret.txt", `..\\secret.txt`, `C:\\Windows\\win.ini`,
		"CON", "nul.txt", "CON.tar.gz", "CON .txt", "a/b.txt",
		"COM¹", "COM²", "COM³", "LPT¹", "LPT²", "LPT³",
	}
	for _, name := range bad {
		if _, err := SafeName(name); err == nil {
			t.Fatalf("SafeName(%q) was accepted", name)
		}
	}
	for _, name := range []string{"report.txt", "a..b.txt", "屏幕截图.png", "COM鹿.txt"} {
		if got, err := SafeName(name); err != nil || got != name {
			t.Fatalf("SafeName(%q) = %q, %v", name, got, err)
		}
	}
}

func TestFileTransferRoundTrip(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()
	content := bytes.Repeat([]byte("DeskPeer file transfer\n"), 40000)
	source := filepath.Join(sourceDir, "sample.txt")
	if err := os.WriteFile(source, content, 0o600); err != nil {
		t.Fatal(err)
	}
	receiver, err := NewReceiver(destDir)
	if err != nil {
		t.Fatal(err)
	}
	receiver.SetAllowClipboardFiles(true)
	var frames [][]byte
	var progress int64
	done := make(chan struct{})
	manifest, err := SendFile(done, source, func(data []byte) error {
		frames = append(frames, append([]byte(nil), data...))
		return nil
	}, func() uint64 { return 0 }, func(event Event) {
		progress = event.Sent
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) < 2 || progress != int64(len(content)) {
		t.Fatalf("frames=%d progress=%d", len(frames), progress)
	}
	var completed Event
	for _, frame := range frames {
		event, err := receiver.Handle(frame)
		if err != nil {
			t.Fatal(err)
		}
		if event.Type == "complete" {
			completed = event
		}
	}
	if completed.Type != "complete" {
		t.Fatal("transfer did not complete")
	}
	got, err := os.ReadFile(completed.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, content) {
		t.Fatal("received file differs")
	}
	sum := sha256.Sum256(content)
	if manifest.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal("manifest checksum differs")
	}
}

func TestFileTransferRejectsChecksumMismatch(t *testing.T) {
	receiver, err := NewReceiver(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{ID: strings.Repeat("a", 32), Name: "bad.txt", Size: 3, SHA256: strings.Repeat("0", 64)}
	frame, _ := EncodeManifest(manifest)
	if _, err := receiver.Handle(frame); err != nil {
		t.Fatal(err)
	}
	chunk, _ := EncodeChunk(manifest.ID, 0, []byte("bad"))
	if _, err := receiver.Handle(chunk); err != nil {
		t.Fatal(err)
	}
	complete, _ := EncodeComplete(Complete{ID: manifest.ID})
	if _, err := receiver.Handle(complete); err == nil {
		t.Fatal("checksum mismatch was accepted")
	}
}
func TestClipboardBatchRoundTrip(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()
	paths := []string{
		filepath.Join(sourceDir, "one.txt"),
		filepath.Join(sourceDir, "two.txt"),
	}
	for i, path := range paths {
		if err := os.WriteFile(path, []byte(strings.Repeat("clipboard file\n", i+1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var frames [][]byte
	done := make(chan struct{})
	if err := SendClipboardBatch(done, paths, func(data []byte) error {
		frames = append(frames, append([]byte(nil), data...))
		return nil
	}, func() uint64 { return 0 }, nil); err != nil {
		t.Fatal(err)
	}
	receiver, err := NewReceiver(destDir)
	if err != nil {
		t.Fatal(err)
	}
	receiver.SetAllowClipboardFiles(true)
	var batch ClipboardBatch
	var ready []string
	for _, frame := range frames {
		event, err := receiver.Handle(frame)
		if err != nil {
			t.Fatal(err)
		}
		if paths, complete := batch.Add(event); complete {
			ready = paths
		}
	}
	if len(ready) != len(paths) {
		t.Fatalf("ready paths = %#v", ready)
	}
	for _, path := range ready {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("clipboard file missing: %v", err)
		}
	}
}
func TestReceiverCloseRemovesPartialFiles(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(t.TempDir(), "partial.txt")
	if err := os.WriteFile(source, []byte(strings.Repeat("x", 1024)), 0o600); err != nil {
		t.Fatal(err)
	}
	var frames [][]byte
	done := make(chan struct{})
	if _, err := SendFile(done, source, func(data []byte) error {
		frames = append(frames, append([]byte(nil), data...))
		return nil
	}, func() uint64 { return 0 }, nil); err != nil {
		t.Fatal(err)
	}
	receiver, err := NewReceiver(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) < 2 {
		t.Fatal("not enough file frames")
	}
	if _, err := receiver.Handle(frames[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := receiver.Handle(frames[1]); err != nil {
		t.Fatal(err)
	}
	if err := receiver.Close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("partial files remain: %d", len(entries))
	}
}

func TestReceiverCapsAndCleanupAndUppercaseSHA256(t *testing.T) {
	dir := t.TempDir()
	receiver, err := NewReceiver(dir)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("hello-upper")
	sum := sha256.Sum256(content)
	upperHex := strings.ToUpper(hex.EncodeToString(sum[:]))
	id := strings.Repeat("b", 32)
	mFrame, _ := EncodeManifest(Manifest{ID: id, Name: "upper.txt", Size: int64(len(content)), SHA256: upperHex})
	if _, err := receiver.Handle(mFrame); err != nil {
		t.Fatal(err)
	}
	cFrame, _ := EncodeChunk(id, 0, content)
	if _, err := receiver.Handle(cFrame); err != nil {
		t.Fatal(err)
	}
	doneFrame, _ := EncodeComplete(Complete{ID: id})
	ev, err := receiver.Handle(doneFrame)
	if err != nil || ev.Type != "complete" {
		t.Fatalf("uppercase sha256 complete = %#v, err=%v", ev, err)
	}

	// Out-of-order chunk cleans up incoming file entry and temp file immediately.
	badID := strings.Repeat("c", 32)
	mBad, _ := EncodeManifest(Manifest{ID: badID, Name: "badchunk.txt", Size: 10, SHA256: strings.Repeat("0", 64)})
	if _, err := receiver.Handle(mBad); err != nil {
		t.Fatal(err)
	}
	cBad, _ := EncodeChunk(badID, 5, []byte("xx"))
	if _, err := receiver.Handle(cBad); err == nil {
		t.Fatal("expected out-of-order chunk error")
	}
	if _, err := receiver.Handle(cBad); err == nil || !strings.Contains(err.Error(), "unknown file id") {
		t.Fatalf("expected cleaned state after chunk error, got %v", err)
	}

	// Enforce maxActiveTransfers.
	for i := 0; i < maxActiveTransfers; i++ {
		tid := strings.Repeat(string(rune('a'+i%16)), 30) + "00"
		if i >= 16 {
			break
		}
		tid = hex.EncodeToString([]byte{byte(i), 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15})
		mf, _ := EncodeManifest(Manifest{ID: tid, Name: "m.txt", Size: 10, SHA256: strings.Repeat("0", 64)})
		if _, err := receiver.Handle(mf); err != nil {
			t.Fatalf("start transfer %d failed: %v", i, err)
		}
	}
	overID := strings.Repeat("f", 32)
	mfOver, _ := EncodeManifest(Manifest{ID: overID, Name: "over.txt", Size: 10, SHA256: strings.Repeat("0", 64)})
	if _, err := receiver.Handle(mfOver); err == nil {
		t.Fatal("expected concurrent transfer cap error")
	}
	_ = receiver.Close()
}

func TestSendFileCancelOnErrorAndClipboardBatchMismatch(t *testing.T) {
	source := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(source, bytes.Repeat([]byte("a"), ChunkSize+10), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var cancelSeen bool
	sentCount := 0
	_, err := SendFile(done, source, func(data []byte) error {
		kind, _, _, _, _, _, _, decErr := Decode(data)
		if decErr != nil {
			t.Fatal(decErr)
		}
		if kind == "cancel" {
			cancelSeen = true
			return nil
		}
		sentCount++
		if sentCount == 2 {
			close(done)
		}
		return nil
	}, func() uint64 { return 0 }, nil)
	if err == nil {
		t.Fatal("expected cancel error")
	}
	if !cancelSeen {
		t.Fatal("expected EncodeCancel frame after SendFile cancellation")
	}

	var batch ClipboardBatch
	batchID := strings.Repeat("1", 32)
	if _, ok := batch.Add(Event{
		Type:     "complete",
		Path:     "/tmp/a",
		Manifest: Manifest{Purpose: PurposeClipboard, BatchID: batchID, BatchIndex: 0, BatchCount: 2},
	}); ok {
		t.Fatal("completed prematurely")
	}
	if _, ok := batch.Add(Event{
		Type:     "complete",
		Path:     "/tmp/b",
		Manifest: Manifest{Purpose: PurposeClipboard, BatchID: batchID, BatchIndex: 1, BatchCount: 3},
	}); ok {
		t.Fatal("accepted inconsistent BatchCount")
	}
}

func TestLinkOrRenameUniqueAndCloseCleanup(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "doc.txt")
	if err := os.WriteFile(existing, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, ".deskpeer-tmp.part")
	if err := os.WriteFile(tmp, []byte("new-copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	dest, err := linkOrRenameUnique(tmp, dir, "doc.txt")
	if err != nil {
		t.Fatalf("linkOrRenameUnique: %v", err)
	}
	if filepath.Base(dest) != "doc (1).txt" {
		t.Fatalf("dest = %q, want doc (1).txt", dest)
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "original" {
		t.Fatalf("existing overwritten or unreadable: %q err=%v", data, err)
	}
	if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp file removed, stat err = %v", err)
	}

	rx, err := NewReceiver(dir)
	if err != nil {
		t.Fatal(err)
	}
	tid := strings.Repeat("a", 32)
	mf, _ := EncodeManifest(Manifest{ID: tid, Name: "partial.bin", Size: 100, SHA256: strings.Repeat("0", 64)})
	if _, err := rx.Handle(mf); err != nil {
		t.Fatal(err)
	}
	if err := rx.Close(); err != nil {
		t.Fatalf("Receiver.Close: %v", err)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, ".deskpeer-*.part"))
	if len(matches) != 0 {
		t.Fatalf("leftover temp files after Close: %v", matches)
	}
}

func TestChunkFrameFitsUnderDefaultSCTPLimitAndEmptyFileEmitsStart(t *testing.T) {
	if MaxChunkFrameSize >= 65536 {
		t.Fatalf("MaxChunkFrameSize = %d, want < 65536", MaxChunkFrameSize)
	}
	source := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(source, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	receiver, err := NewReceiver(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()

	var frames [][]byte
	var events []string
	manifest, err := SendFile(make(chan struct{}), source, func(data []byte) error {
		frames = append(frames, append([]byte(nil), data...))
		return nil
	}, func() uint64 { return 0 }, func(event Event) {
		events = append(events, event.Type)
	})
	if err != nil {
		t.Fatalf("SendFile(empty): %v", err)
	}
	if manifest.Size != 0 || len(events) == 0 || events[0] != "start" {
		t.Fatalf("unexpected empty send manifest=%+v events=%v", manifest, events)
	}
	var completed Event
	for _, frame := range frames {
		ev, err := receiver.Handle(frame)
		if err != nil {
			t.Fatalf("receiver.Handle: %v", err)
		}
		if ev.Type == "complete" {
			completed = ev
		}
	}
	if completed.Type != "complete" || completed.Total != 0 {
		t.Fatalf("empty complete = %+v", completed)
	}
}

func TestReceiverRejectsClipboardFilesByDefaultAndWritesNoFiles(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()
	srcPath := filepath.Join(sourceDir, "PixPin_2026.png")
	if err := os.WriteFile(srcPath, []byte("fake-screenshot-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	var frames [][]byte
	if err := SendClipboardBatch(make(chan struct{}), []string{srcPath}, func(data []byte) error {
		frames = append(frames, append([]byte(nil), data...))
		return nil
	}, func() uint64 { return 0 }, nil); err != nil {
		t.Fatal(err)
	}
	if len(frames) == 0 {
		t.Fatal("expected clipboard batch frames")
	}

	receiver, err := NewReceiver(destDir)
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()

	// Default NewReceiver must fail closed on ALL pipelined PurposeClipboard frames
	// (manifest, chunk(s), and complete) without returning "unknown file id" or touching disk.
	if len(frames) < 3 {
		t.Fatalf("expected manifest + chunk + complete frames, got %d", len(frames))
	}
	for i, f := range frames {
		ev, err := receiver.Handle(f)
		if !errors.Is(err, ErrClipboardFilesDisabled) {
			t.Fatalf("Handle(clipboard frame %d) = (%+v, %v), want ErrClipboardFilesDisabled", i, ev, err)
		}
	}
	// After complete evicts the rejected ID, a cancel-terminated rejected clipboard transfer must also return ErrClipboardFilesDisabled.
	cancelID := strings.Repeat("d", 32)
	cancelManifest, _ := EncodeManifest(Manifest{
		ID:         cancelID,
		Name:       "cancelled.png",
		Size:       10,
		SHA256:     strings.Repeat("0", 64),
		Purpose:    PurposeClipboard,
		BatchID:    strings.Repeat("e", 32),
		BatchIndex: 0,
		BatchCount: 1,
	})
	cancelChunk, _ := EncodeChunk(cancelID, 0, []byte("0123456789"))
	cancelFrame, _ := EncodeCancel(Cancel{ID: cancelID, Reason: "aborted"})
	for i, f := range [][]byte{cancelManifest, cancelChunk, cancelFrame} {
		if _, err := receiver.Handle(f); !errors.Is(err, ErrClipboardFilesDisabled) {
			t.Fatalf("Handle(cancelled clipboard frame %d) err = %v, want ErrClipboardFilesDisabled", i, err)
		}
	}
	entries, err := os.ReadDir(destDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected zero files written when clipboard files disabled, found %d", len(entries))
	}

	// Verify rejectedClipboard tracking stays bounded at maxRejectedClipboardIDs.
	for i := 0; i < maxRejectedClipboardIDs+20; i++ {
		id := hex.EncodeToString([]byte{byte(i >> 8), byte(i), 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15})
		mf, _ := EncodeManifest(Manifest{
			ID:         id,
			Name:       "cap.png",
			Size:       4,
			SHA256:     strings.Repeat("0", 64),
			Purpose:    PurposeClipboard,
			BatchID:    strings.Repeat("f", 32),
			BatchIndex: 0,
			BatchCount: 1,
		})
		if _, err := receiver.Handle(mf); !errors.Is(err, ErrClipboardFilesDisabled) {
			t.Fatalf("Handle(cap manifest %d) err = %v", i, err)
		}
	}
	if len(receiver.rejectedClipboard) > maxRejectedClipboardIDs || len(receiver.rejectedOrder) > maxRejectedClipboardIDs {
		t.Fatalf("rejectedClipboard tracking exceeded cap %d: map=%d order=%d", maxRejectedClipboardIDs, len(receiver.rejectedClipboard), len(receiver.rejectedOrder))
	}

	// Regular explicit file transfers (Purpose == "") must remain allowed even when clipboard files are disabled.
	var regularFrames [][]byte
	if _, err := SendFile(make(chan struct{}), srcPath, func(data []byte) error {
		regularFrames = append(regularFrames, append([]byte(nil), data...))
		return nil
	}, func() uint64 { return 0 }, nil); err != nil {
		t.Fatal(err)
	}
	for _, f := range regularFrames {
		if _, err := receiver.Handle(f); err != nil {
			t.Fatalf("regular file transfer failed while clipboard files disabled: %v", err)
		}
	}

	// Explicit opt-in enables PurposeClipboard, and toggling back off disables it again.
	receiver.SetAllowClipboardFiles(true)
	for _, f := range frames {
		if _, err := receiver.Handle(f); err != nil {
			t.Fatalf("clipboard transfer failed after SetAllowClipboardFiles(true): %v", err)
		}
	}
	receiver.SetAllowClipboardFiles(false)
	if _, err := receiver.Handle(frames[0]); !errors.Is(err, ErrClipboardFilesDisabled) {
		t.Fatalf("expected ErrClipboardFilesDisabled after disabling again, got %v", err)
	}
}
