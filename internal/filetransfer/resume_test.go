package filetransfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLargeFileCapsAndDiskSpaceEnforcement(t *testing.T) {
	dir := t.TempDir()
	rx, err := NewReceiver(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()

	// 1. > 2 GiB normal streaming manifest is accepted when volume reports enough free space.
	rx.SetFreeSpaceFunc(func(string) (int64, error) {
		return int64(20) << 30, nil
	})
	fp := ResumeFingerprintPrefix + strings.Repeat("a", 64)
	bigID := strings.Repeat("1", 32)
	bigManifest := Manifest{
		ID:          bigID,
		Name:        "movie.mkv",
		Size:        int64(3) << 30,
		Fingerprint: fp,
	}
	mf, err := EncodeManifest(bigManifest)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := rx.Handle(mf)
	if err != nil || ev.Type != "start" {
		t.Fatalf("3 GiB manifest start failed: ev=%+v err=%v", ev, err)
	}

	// 2. Second concurrent 3 GiB manifest succeeds (proves old 2 GiB active-bytes cap no longer applies to normal files).
	bigID2 := strings.Repeat("2", 32)
	mf2, _ := EncodeManifest(Manifest{
		ID:          bigID2,
		Name:        "movie2.mkv",
		Size:        int64(3) << 30,
		Fingerprint: ResumeFingerprintPrefix + strings.Repeat("b", 64),
	})
	if _, err := rx.Handle(mf2); err != nil {
		t.Fatalf("second 3 GiB manifest failed: %v", err)
	}

	// 3. Insufficient free space rejects new transfer with ErrInsufficientDiskSpace.
	rx.SetFreeSpaceFunc(func(string) (int64, error) {
		return int64(1) << 30, nil // less than 6 GiB active + 1 GiB new + 128 MiB headroom
	})
	mf3, _ := EncodeManifest(Manifest{
		ID:          strings.Repeat("3", 32),
		Name:        "tight.bin",
		Size:        int64(1) << 30,
		Fingerprint: ResumeFingerprintPrefix + strings.Repeat("c", 64),
	})
	if _, err := rx.Handle(mf3); !errors.Is(err, ErrInsufficientDiskSpace) {
		t.Fatalf("low disk space err = %v, want ErrInsufficientDiskSpace", err)
	}

	// 4. > 64 GiB single file rejected by manifest validation.
	if err := validateManifest(Manifest{
		ID:   strings.Repeat("4", 32),
		Name: "huge.bin",
		Size: MaxFileSize + 1,
	}); err == nil {
		t.Fatal("expected >64 GiB manifest to be rejected")
	}

	// 5. Clipboard transfers stay capped at 2 GiB and cannot use resume fields.
	if err := validateManifest(Manifest{
		ID:         strings.Repeat("5", 32),
		Name:       "clip.bin",
		Size:       MaxClipboardBatchBytes + 1,
		SHA256:     strings.Repeat("0", 64),
		Purpose:    PurposeClipboard,
		BatchID:    strings.Repeat("9", 32),
		BatchCount: 1,
		BatchIndex: 0,
	}); err == nil {
		t.Fatal("expected >2 GiB clipboard manifest to be rejected")
	}
	if err := validateManifest(Manifest{
		ID:          strings.Repeat("6", 32),
		Name:        "clip.bin",
		Size:        1024,
		SHA256:      strings.Repeat("0", 64),
		Purpose:     PurposeClipboard,
		BatchID:     strings.Repeat("9", 32),
		BatchCount:  1,
		BatchIndex:  0,
		ResumeKey:   strings.Repeat("a", 32),
		Fingerprint: fp,
	}); err == nil {
		t.Fatal("expected clipboard manifest with resume metadata to be rejected")
	}
}

func TestStreamingSHA256FreshTransferRoundTripAndMismatch(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	content := bytes.Repeat([]byte("DeskPeer-Streaming-SHA256-Payload-0123456789\n"), 8000)
	srcPath := filepath.Join(srcDir, "stream.bin")
	if err := os.WriteFile(srcPath, content, 0o600); err != nil {
		t.Fatal(err)
	}
	fp, size, err := FastFingerprintFile(srcPath)
	if err != nil || size != int64(len(content)) {
		t.Fatalf("FastFingerprintFile: size=%d err=%v", size, err)
	}

	var frames [][]byte
	manifest, err := SendFileWithOptions(make(chan struct{}), srcPath, func(data []byte) error {
		frames = append(frames, append([]byte(nil), data...))
		return nil
	}, func() uint64 { return 0 }, nil, SendOptions{
		StreamingSHA256: true,
		Fingerprint:     fp,
	})
	if err != nil {
		t.Fatalf("SendFileWithOptions streaming: %v", err)
	}
	// Verify wire Manifest omitted SHA256 and wire Complete carried SHA256.
	kind, wireManifest, _, _, _, _, _, err := Decode(frames[0])
	if err != nil || kind != "manifest" || wireManifest.SHA256 != "" {
		t.Fatalf("wire manifest expected empty sha256, got kind=%q sha256=%q err=%v", kind, wireManifest.SHA256, err)
	}
	kind, _, wireComp, _, _, _, _, err := Decode(frames[len(frames)-1])
	if err != nil || kind != "complete" || wireComp.SHA256 == "" || wireComp.RangeSHA256 != "" {
		t.Fatalf("wire complete mismatch: kind=%q comp=%+v err=%v", kind, wireComp, err)
	}
	expectedSum := sha256.Sum256(content)
	if manifest.SHA256 != hex.EncodeToString(expectedSum[:]) || wireComp.SHA256 != manifest.SHA256 {
		t.Fatalf("streaming digest mismatch: manifest=%q complete=%q", manifest.SHA256, wireComp.SHA256)
	}

	rx, err := NewReceiver(dstDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()
	var completed Event
	for _, f := range frames {
		ev, err := rx.Handle(f)
		if err != nil {
			t.Fatalf("rx.Handle: %v", err)
		}
		if ev.Type == "complete" {
			completed = ev
		}
	}
	if completed.Type != "complete" {
		t.Fatal("streaming transfer did not complete")
	}
	got, err := os.ReadFile(completed.Path)
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("received file differs: err=%v len=%d want=%d", err, len(got), len(content))
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dstDir, ".deskpeer-resume-*")); len(leftovers) != 0 {
		t.Fatalf("expected .part/.meta cleaned after completion, got %v", leftovers)
	}

	// Tampered Complete.SHA256 must fail and remove .part/.meta.
	badDst := t.TempDir()
	rxBad, err := NewReceiver(badDst)
	if err != nil {
		t.Fatal(err)
	}
	defer rxBad.Close()
	for i, f := range frames {
		if i == len(frames)-1 {
			badComp, _ := EncodeComplete(Complete{ID: wireManifest.ID, SHA256: strings.Repeat("0", 64)})
			if _, err := rxBad.Handle(badComp); err == nil {
				t.Fatal("expected tampered streaming complete checksum to fail")
			}
			continue
		}
		if _, err := rxBad.Handle(f); err != nil {
			t.Fatalf("rxBad.Handle(%d): %v", i, err)
		}
	}
	if leftovers, _ := filepath.Glob(filepath.Join(badDst, ".deskpeer-resume-*")); len(leftovers) != 0 {
		t.Fatalf("expected corrupt .part/.meta removed on checksum mismatch, got %v", leftovers)
	}
}

func TestResumableDisconnectAndResumeRoundTrip(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()

	// Build deterministic 5.2 MiB payload (> 4 MiB ResumeCheckpointBytes) so both
	// mid-transfer checkpointing and disconnect flush are exercised.
	const payloadSize = (5 << 20) + 200*1024
	content := make([]byte, payloadSize)
	for i := range content {
		content[i] = byte((i*31 + (i>>8)*17 + (i>>16)*13) & 0xff)
	}
	srcPath := filepath.Join(srcDir, "archive.tar")
	if err := os.WriteFile(srcPath, content, 0o600); err != nil {
		t.Fatal(err)
	}
	fp, size, err := FastFingerprintFile(srcPath)
	if err != nil || size != payloadSize {
		t.Fatalf("FastFingerprintFile: size=%d err=%v", size, err)
	}

	// Phase 1: probe finds no partial yet, returns canonical ResumeKey.
	probe0, err := ProbeResume(dstDir, "backups/archive.tar", "archive.tar", size, fp)
	if err != nil {
		t.Fatalf("ProbeResume initial: %v", err)
	}
	if probe0.ResumeOffset != 0 || !IsValidResumeKey(probe0.ResumeKey) {
		t.Fatalf("initial probe = %+v, want offset=0 valid key", probe0)
	}

	// Phase 2: send first ~4.6 MiB then simulate sudden disconnect (rx1.Close()).
	rx1, err := NewReceiver(dstDir)
	if err != nil {
		t.Fatal(err)
	}
	var sentBytes int64
	const disconnectAt = (4 << 20) + 600*1024
	disconnectErr := errors.New("connection dropped")
	_, sendErr := SendFileWithOptions(make(chan struct{}), srcPath, func(data []byte) error {
		if sentBytes >= disconnectAt {
			return disconnectErr
		}
		ev, herr := rx1.Handle(data)
		if herr != nil {
			return herr
		}
		if ev.Type == "progress" {
			sentBytes = ev.Sent
		}
		return nil
	}, func() uint64 { return 0 }, nil, SendOptions{
		RelPath:         "backups/archive.tar",
		StreamingSHA256: true,
		ResumeKey:       probe0.ResumeKey,
		Fingerprint:     fp,
		CancelReason:    func() string { return CancelReasonDisconnect },
	})
	if !errors.Is(sendErr, disconnectErr) {
		t.Fatalf("expected disconnectErr, got %v", sendErr)
	}
	if err := rx1.Close(); err != nil {
		t.Fatalf("rx1.Close: %v", err)
	}

	// Phase 3: reconnect -> ProbeResume discovers preserved checkpoint and matching TailSHA256.
	probe1, err := ProbeResume(dstDir, "backups/archive.tar", "archive.tar", size, fp)
	if err != nil {
		t.Fatalf("ProbeResume after disconnect: %v", err)
	}
	if probe1.ResumeKey != probe0.ResumeKey || probe1.ResumeOffset < 4<<20 || probe1.ResumeOffset >= size || probe1.TailSHA256 == "" {
		t.Fatalf("post-disconnect probe unexpected: %+v", probe1)
	}
	srcFile, err := os.Open(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	srcTail, err := TailSHA256(srcFile, probe1.ResumeOffset)
	_ = srcFile.Close()
	if err != nil || srcTail != probe1.TailSHA256 {
		t.Fatalf("source TailSHA256 = %q (err=%v), want %q", srcTail, err, probe1.TailSHA256)
	}

	// Phase 4: resume from probe1.ResumeOffset on a fresh Receiver and verify exact final file.
	rx2, err := NewReceiver(dstDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rx2.Close()
	var completed Event
	var firstChunkOffset int64 = -1
	_, err = SendFileWithOptions(make(chan struct{}), srcPath, func(data []byte) error {
		kind, _, _, _, _, off, _, decErr := Decode(data)
		if decErr == nil && kind == "chunk" && firstChunkOffset < 0 {
			firstChunkOffset = off
		}
		ev, herr := rx2.Handle(data)
		if herr != nil {
			return herr
		}
		if ev.Type == "complete" {
			completed = ev
		}
		return nil
	}, func() uint64 { return 0 }, nil, SendOptions{
		RelPath:         "backups/archive.tar",
		StreamingSHA256: true,
		ResumeOffset:    probe1.ResumeOffset,
		ResumeKey:       probe1.ResumeKey,
		Fingerprint:     fp,
	})
	if err != nil {
		t.Fatalf("resumed SendFileWithOptions: %v", err)
	}
	if firstChunkOffset != probe1.ResumeOffset {
		t.Fatalf("first resumed chunk offset = %d, want %d", firstChunkOffset, probe1.ResumeOffset)
	}
	if completed.Type != "complete" {
		t.Fatal("resumed transfer did not complete")
	}
	got, err := os.ReadFile(completed.Path)
	if err != nil {
		t.Fatalf("read final file: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("resumed file content mismatch (len=%d want=%d)", len(got), len(content))
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dstDir, "backups", ".deskpeer-resume-*")); len(leftovers) != 0 {
		t.Fatalf("leftover resume artifacts after completion: %v", leftovers)
	}
}

func TestResumeDirtyCrashTailCorruptionAndSourceMutation(t *testing.T) {
	dstDir := t.TempDir()
	content := bytes.Repeat([]byte("ABCDEFGH12345678"), 20000) // 320 KiB
	srcPath := filepath.Join(t.TempDir(), "data.bin")
	if err := os.WriteFile(srcPath, content, 0o600); err != nil {
		t.Fatal(err)
	}
	fp, size, err := FastFingerprintFile(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	probe0, err := ProbeResume(dstDir, "", "data.bin", size, fp)
	if err != nil {
		t.Fatal(err)
	}
	partPath, _ := resumePartPath(dstDir, probe0.ResumeKey)
	metaPath, _ := resumeMetaPath(dstDir, probe0.ResumeKey)

	// Write valid 128 KiB prefix + 10 KiB uncommitted dirty crash tail.
	const committed = 128 << 10
	dirty := append(append([]byte(nil), content[:committed]...), bytes.Repeat([]byte{0xFF}, 10<<10)...)
	if err := os.WriteFile(partPath, dirty, 0o600); err != nil {
		t.Fatal(err)
	}
	tailSum := sha256.Sum256(content[committed-ResumeTailVerifyBytes : committed])
	if err := writeResumeMetaAtomic(metaPath, ResumeMeta{
		Version:     resumeMetaVersion,
		ResumeKey:   probe0.ResumeKey,
		Name:        "data.bin",
		Size:        size,
		Fingerprint: fp,
		Received:    committed,
		TailSHA256:  hex.EncodeToString(tailSum[:]),
		UpdatedAt:   time.Now().UTC().Unix(),
	}); err != nil {
		t.Fatal(err)
	}

	// ProbeResume truncates dirty tail back to committed offset and succeeds.
	probe1, err := ProbeResume(dstDir, "", "data.bin", size, fp)
	if err != nil {
		t.Fatalf("ProbeResume dirty tail: %v", err)
	}
	if probe1.ResumeOffset != committed || probe1.TailSHA256 != hex.EncodeToString(tailSum[:]) {
		t.Fatalf("dirty tail probe = %+v, want offset=%d", probe1, committed)
	}
	if info, err := os.Stat(partPath); err != nil || info.Size() != committed {
		t.Fatalf("expected .part truncated to %d, got info=%v err=%v", committed, info, err)
	}

	// Source mutation (different fingerprint) maps to a new key with offset 0.
	otherFP := ResumeFingerprintPrefix + strings.Repeat("f", 64)
	probeMut, err := ProbeResume(dstDir, "", "data.bin", size, otherFP)
	if err != nil || probeMut.ResumeOffset != 0 || probeMut.ResumeKey == probe0.ResumeKey {
		t.Fatalf("source mutation probe = %+v, err=%v", probeMut, err)
	}

	// Corrupt byte inside committed tail causes ProbeResume to wipe partial and reset to 0.
	corrupt := append([]byte(nil), content[:committed]...)
	corrupt[committed-1] ^= 0xFF
	if err := os.WriteFile(partPath, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	probeCorrupt, err := ProbeResume(dstDir, "", "data.bin", size, fp)
	if err != nil {
		t.Fatalf("ProbeResume corrupt: %v", err)
	}
	if probeCorrupt.ResumeOffset != 0 {
		t.Fatalf("corrupt partial offset = %d, want 0", probeCorrupt.ResumeOffset)
	}
	if _, err := os.Stat(partPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected corrupt .part deleted, stat err = %v", err)
	}
}

func TestResumeCancelVsDisconnectAndConcurrentKeyConflict(t *testing.T) {
	dstDir := t.TempDir()
	rx, err := NewReceiver(dstDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()

	fp := ResumeFingerprintPrefix + strings.Repeat("e", 64)
	key := ComputeResumeKey(dstDir, "video.mp4", 200000, fp)

	id1 := strings.Repeat("1", 32)
	mf1, _ := EncodeManifest(Manifest{
		ID:          id1,
		Name:        "video.mp4",
		Size:        200000,
		TransferID:  "tx-1",
		ResumeKey:   key,
		Fingerprint: fp,
	})
	if _, err := rx.Handle(mf1); err != nil {
		t.Fatalf("start 1: %v", err)
	}
	ch1, _ := EncodeChunk(id1, 0, bytes.Repeat([]byte("a"), 1000))
	if _, err := rx.Handle(ch1); err != nil {
		t.Fatalf("chunk 1: %v", err)
	}

	// Second concurrent transfer targeting the same ResumeKey must fail with ErrResumeConflict.
	id2 := strings.Repeat("2", 32)
	mf2, _ := EncodeManifest(Manifest{
		ID:          id2,
		Name:        "video.mp4",
		Size:        200000,
		TransferID:  "tx-2",
		ResumeKey:   key,
		Fingerprint: fp,
	})
	if _, err := rx.Handle(mf2); !errors.Is(err, ErrResumeConflict) {
		t.Fatalf("concurrent resume key err = %v, want ErrResumeConflict", err)
	}

	// Cancel with CancelReasonDisconnect preserves .part and .meta.
	discFrame, _ := EncodeCancel(Cancel{ID: id1, Reason: CancelReasonDisconnect})
	if _, err := rx.Handle(discFrame); err != nil {
		t.Fatalf("disconnect cancel: %v", err)
	}
	partPath, _ := resumePartPath(dstDir, key)
	metaPath, _ := resumeMetaPath(dstDir, key)
	if _, err := os.Stat(partPath); err != nil {
		t.Fatalf("expected .part preserved after disconnect cancel: %v", err)
	}
	if _, err := os.Stat(metaPath); err != nil {
		t.Fatalf("expected .meta preserved after disconnect cancel: %v", err)
	}

	// Restart and explicitly cancel via CancelByTransferID -> deletes .part and .meta.
	id3 := strings.Repeat("3", 32)
	mf3, _ := EncodeManifest(Manifest{
		ID:          id3,
		Name:        "video.mp4",
		Size:        200000,
		TransferID:  "tx-3",
		Offset:      1000,
		ResumeKey:   key,
		Fingerprint: fp,
	})
	if _, err := rx.Handle(mf3); err != nil {
		t.Fatalf("resume 3: %v", err)
	}
	if err := rx.CancelByTransferID("tx-3"); err != nil {
		t.Fatalf("CancelByTransferID: %v", err)
	}
	if _, err := os.Stat(partPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected .part deleted on explicit cancel, stat err=%v", err)
	}
	if _, err := os.Stat(metaPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected .meta deleted on explicit cancel, stat err=%v", err)
	}
}

func TestSweepStaleResumesVirtualClock(t *testing.T) {
	dir := t.TempDir()
	baseNow := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	staleKey := strings.Repeat("1", 32)
	freshKey := strings.Repeat("2", 32)
	activeKey := strings.Repeat("3", 32)

	writePair := func(key string, updated time.Time) {
		partPath, _ := resumePartPath(dir, key)
		metaPath, _ := resumeMetaPath(dir, key)
		if err := os.WriteFile(partPath, []byte("part"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := writeResumeMetaAtomic(metaPath, ResumeMeta{
			Version:   resumeMetaVersion,
			ResumeKey: key,
			Name:      "f.bin",
			Size:      100,
			Received:  4,
			UpdatedAt: updated.Unix(),
		}); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(partPath, updated, updated)
		_ = os.Chtimes(metaPath, updated, updated)
	}

	writePair(staleKey, baseNow.Add(-73*time.Hour))
	writePair(freshKey, baseNow.Add(-12*time.Hour))
	writePair(activeKey, baseNow.Add(-100*time.Hour))

	removed := SweepStaleResumes(dir, baseNow, ResumeTTL, map[string]struct{}{activeKey: {}})
	if removed != 1 {
		t.Fatalf("SweepStaleResumes removed = %d, want 1", removed)
	}
	if p, _ := resumePartPath(dir, staleKey); func() bool { _, err := os.Stat(p); return err == nil }() {
		t.Fatal("stale partial should have been deleted")
	}
	if p, _ := resumePartPath(dir, freshKey); func() bool { _, err := os.Stat(p); return err != nil }() {
		t.Fatal("fresh partial should have been preserved")
	}
	if p, _ := resumePartPath(dir, activeKey); func() bool { _, err := os.Stat(p); return err != nil }() {
		t.Fatal("active partial should have been preserved")
	}
}

func TestProbeResumeWithActiveKeysRejectsInFlightWriteWithoutTouchingPart(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(t.TempDir(), "active.bin")
	payload := bytes.Repeat([]byte("ACTIVE-KEY-CONFLICT-0123456789\n"), 4096)
	if err := os.WriteFile(srcPath, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	fp, size, err := FastFingerprintFile(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	key := ComputeResumeKey(dir, "active.bin", size, fp)
	partPath, err := resumePartPath(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	metaPath, err := resumeMetaPath(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	dirtyBytes := []byte("in-flight-partial-bytes-do-not-truncate")
	if err := os.WriteFile(partPath, dirtyBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeResumeMetaAtomic(metaPath, ResumeMeta{
		Version:     resumeMetaVersion,
		ResumeKey:   key,
		Name:        "active.bin",
		Size:        size,
		Fingerprint: fp,
		Received:    int64(len(dirtyBytes)),
		UpdatedAt:   time.Now().Unix(),
	}); err != nil {
		t.Fatal(err)
	}

	_, err = ProbeResumeWithActiveKeys(dir, "", "active.bin", size, fp, map[string]struct{}{key: {}})
	if !errors.Is(err, ErrResumeConflict) {
		t.Fatalf("ProbeResumeWithActiveKeys err = %v, want ErrResumeConflict", err)
	}
	got, rerr := os.ReadFile(partPath)
	if rerr != nil || !bytes.Equal(got, dirtyBytes) {
		t.Fatalf("active .part file was modified or removed: err=%v len=%d", rerr, len(got))
	}
}

func TestReceiverCancelPropagatesCancelReason(t *testing.T) {
	dir := t.TempDir()
	rx, err := NewReceiver(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()

	fp := ResumeFingerprintPrefix + strings.Repeat("a", 64)
	key := ComputeResumeKey(dir, "cut.bin", 128<<10, fp)
	m := Manifest{
		ID:          strings.Repeat("1", 32),
		Name:        "cut.bin",
		Size:        128 << 10,
		ResumeKey:   key,
		Fingerprint: fp,
	}
	mf, err := EncodeManifest(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rx.Handle(mf); err != nil {
		t.Fatal(err)
	}
	cf, err := EncodeChunk(m.ID, 0, bytes.Repeat([]byte("z"), 4096))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rx.Handle(cf); err != nil {
		t.Fatal(err)
	}
	cancelFrame, err := EncodeCancel(Cancel{ID: m.ID, Reason: CancelReasonDisconnect})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := rx.Handle(cancelFrame)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Type != "cancel" || ev.CancelReason != CancelReasonDisconnect {
		t.Fatalf("cancel event = %+v, want Type=cancel CancelReason=%q", ev, CancelReasonDisconnect)
	}
}

func TestResumeQueryBrokerTimeoutConflictCancelAndFailAll(t *testing.T) {
	broker := &ResumeQueryBroker{Timeout: 40 * time.Millisecond}

	// 1. Timeout returns ErrResumeProbeTransient.
	_, err := broker.Query(nil, nil, FSMessage{RequestID: "rq-timeout"}, func(FSMessage) error { return nil })
	if !errors.Is(err, ErrResumeProbeTransient) {
		t.Fatalf("timeout err = %v, want ErrResumeProbeTransient", err)
	}

	// 2. resume_conflict ack returns ErrResumeConflict.
	_, err = broker.Query(nil, nil, FSMessage{RequestID: "rq-conflict"}, func(req FSMessage) error {
		go broker.DeliverAck(FSMessage{
			Type:      FSMsgResumeAck,
			RequestID: req.RequestID,
			OK:        false,
			Error:     "busy",
			ErrorCode: "resume_conflict",
		})
		return nil
	})
	if !errors.Is(err, ErrResumeConflict) {
		t.Fatalf("conflict err = %v, want ErrResumeConflict", err)
	}

	// 3. ctxDone returns context.Canceled.
	ctxDone := make(chan struct{})
	close(ctxDone)
	_, err = broker.Query(ctxDone, nil, FSMessage{RequestID: "rq-cancel"}, func(FSMessage) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ctxDone err = %v, want context.Canceled", err)
	}

	// 4. FailAll wakes pending waiter with ErrResumeProbeTransient.
	brokerLong := &ResumeQueryBroker{Timeout: 2 * time.Second}
	_, err = brokerLong.Query(nil, nil, FSMessage{RequestID: "rq-failall"}, func(FSMessage) error {
		go func() {
			time.Sleep(15 * time.Millisecond)
			brokerLong.FailAll()
		}()
		return nil
	})
	if !errors.Is(err, ErrResumeProbeTransient) {
		t.Fatalf("FailAll err = %v, want ErrResumeProbeTransient", err)
	}
}

func TestPrepareStreamingSendOptionsRejectsNonRegularAndPropagatesTailError(t *testing.T) {
	caps := DefaultFSCapabilities()

	// 1. Directory handle must return an error, never nil.
	dirHandle, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dirHandle.Close()
	if _, err := PrepareStreamingSendOptions(dirHandle, caps, SendOptions{}, nil); err == nil {
		t.Fatal("expected PrepareStreamingSendOptions to reject directory handle")
	}

	// 2. Local I/O error during TailSHA256 must return error instead of downgrading to Offset=0.
	srcPath := filepath.Join(t.TempDir(), "tail-err.bin")
	if err := os.WriteFile(srcPath, bytes.Repeat([]byte("T"), 128<<10), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = PrepareStreamingSendOptions(f, caps, SendOptions{}, func(size int64, fp string) (ResumeProbeResult, error) {
		// Force TailSHA256 to hit an I/O error on the opened handle.
		_ = f.Close()
		return ResumeProbeResult{
			ResumeKey:    strings.Repeat("a", 32),
			ResumeOffset: 64 << 10,
			TailSHA256:   strings.Repeat("b", 64),
		}, nil
	})
	if err == nil {
		t.Fatal("expected PrepareStreamingSendOptions to propagate TailSHA256 I/O error instead of silently resetting offset to 0")
	}
}

func TestReceiverSynchronizedProbeResumeAndRecursiveSweep(t *testing.T) {
	dir := t.TempDir()
	rx, err := NewReceiver(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()

	// Active transfer blocks rx.ProbeResume with ErrResumeConflict.
	fp := ResumeFingerprintPrefix + strings.Repeat("d", 64)
	subDir := filepath.Join(dir, "project", "sub")
	if err := os.MkdirAll(subDir, 0o700); err != nil {
		t.Fatal(err)
	}
	activeKey := ComputeResumeKey(subDir, "active.bin", 128<<10, fp)
	mf, _ := EncodeManifest(Manifest{
		ID:          strings.Repeat("5", 32),
		Name:        "active.bin",
		RelPath:     "project/sub/active.bin",
		Size:        128 << 10,
		ResumeKey:   activeKey,
		Fingerprint: fp,
	})
	if _, err := rx.Handle(mf); err != nil {
		t.Fatal(err)
	}
	if _, err := rx.ProbeResume(dir, "project/sub/active.bin", "active.bin", 128<<10, fp); !errors.Is(err, ErrResumeConflict) {
		t.Fatalf("rx.ProbeResume on active key = %v, want ErrResumeConflict", err)
	}

	// Place a stale partial in nested directory project/sub alongside the active key.
	staleKey := strings.Repeat("e", 32)
	stalePart, _ := resumePartPath(subDir, staleKey)
	staleMeta, _ := resumeMetaPath(subDir, staleKey)
	oldTime := time.Now().Add(-96 * time.Hour)
	if err := os.WriteFile(stalePart, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeResumeMetaAtomic(staleMeta, ResumeMeta{
		Version:     resumeMetaVersion,
		ResumeKey:   staleKey,
		Name:        "old.bin",
		Size:        1024,
		Fingerprint: fp,
		Received:    5,
		UpdatedAt:   oldTime.UTC().Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(stalePart, oldTime, oldTime)
	_ = os.Chtimes(staleMeta, oldTime, oldTime)

	removed := rx.SweepStaleResumes(dir, time.Now(), ResumeTTL)
	if removed != 1 {
		t.Fatalf("recursive SweepStaleResumes removed %d, want 1", removed)
	}
	if _, err := os.Stat(stalePart); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected nested stale .part removed, err=%v", err)
	}
	activePart, _ := resumePartPath(subDir, activeKey)
	if _, err := os.Stat(activePart); err != nil {
		t.Fatalf("expected active nested .part preserved, err=%v", err)
	}
}
