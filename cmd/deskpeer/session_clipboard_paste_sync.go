package main

import (
	"encoding/hex"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

const (
	clipboardInitialApplyWait   = 300 * time.Millisecond
	clipboardAckedApplyWait     = 2500 * time.Millisecond
	clipboardPasteReplayMaxWait = 4 * time.Second
)

type controllerClipboardSyncState struct {
	// syncMu serializes local clipboard reads/sends and remote->local writes so
	// background polling and paste-triggered sync never race or emit duplicates.
	syncMu sync.Mutex

	mu                sync.Mutex
	syncedSeq         uint64
	hasSyncedSeq      bool
	syncedHash        [32]byte
	appliedHash       [32]byte
	failedHash        [32]byte
	inFlight          bool
	pasteWaitInFlight bool
	appliedNotify     chan struct{}

	remoteSupportsAck atomic.Bool

	// Optional test overrides; zero uses production constants.
	initialApplyWait time.Duration
	ackedApplyWait   time.Duration
}

type localClipboardSyncResult struct {
	kind       clipboard.Kind
	hash       [32]byte
	files      []string
	sentOrSync bool
	err        error
}

func (cs *controllerSession) wakeClipboardSyncIfFocused() {
	if cs != nil && cs.sessionWinFocused.Load() && cs.clipboardSyncEnabled.Load() {
		cs.wakeClipboardSync()
	}
}

func (cs *controllerSession) clipboardInitialWaitDuration() time.Duration {
	if cs != nil && cs.clipSync.initialApplyWait > 0 {
		return cs.clipSync.initialApplyWait
	}
	return clipboardInitialApplyWait
}

func (cs *controllerSession) clipboardAckedWaitDuration() time.Duration {
	if cs != nil && cs.clipSync.ackedApplyWait > 0 {
		return cs.clipSync.ackedApplyWait
	}
	return clipboardAckedApplyWait
}

func (cs *controllerSession) noteRemoteClipboardWrittenLocally(backend clipboard.Backend, sum [32]byte) {
	var seq uint64
	var validSeq bool
	if counter, ok := backend.(clipboard.ChangeCounter); ok {
		seq, validSeq = counter.ChangeCount()
	}
	cs.clipSync.mu.Lock()
	if validSeq {
		cs.clipSync.syncedSeq = seq
		cs.clipSync.hasSyncedSeq = true
	}
	cs.clipSync.syncedHash = sum
	cs.clipSync.appliedHash = sum
	cs.clipSync.failedHash = [32]byte{}
	cs.clipSync.mu.Unlock()
}

func (cs *controllerSession) handleControlClipboardApplied(msg protocol.ControlMessage) {
	if cs == nil {
		return
	}
	cs.clipSync.remoteSupportsAck.Store(true)
	raw, err := hex.DecodeString(msg.ClipboardHash)
	if err != nil || len(raw) != 32 {
		return
	}
	var sum [32]byte
	copy(sum[:], raw)
	appliedOK := msg.Enabled == nil || *msg.Enabled

	cs.clipSync.mu.Lock()
	if appliedOK {
		cs.clipSync.appliedHash = sum
		if cs.clipSync.failedHash == sum {
			cs.clipSync.failedHash = [32]byte{}
		}
	} else {
		cs.clipSync.failedHash = sum
	}
	if cs.clipSync.appliedNotify != nil {
		close(cs.clipSync.appliedNotify)
		cs.clipSync.appliedNotify = nil
	}
	cs.clipSync.mu.Unlock()
}

// syncLocalClipboardOnce reads the local clipboard when changed and sends any
// fresh text or PNG frame over the clipboard DataChannel. Both clipboardLoop
// and the Ctrl+V / Cmd+V paste barrier share this serialized implementation.
func (cs *controllerSession) syncLocalClipboardOnce() localClipboardSyncResult {
	if cs == nil || cs.closed.Load() {
		return localClipboardSyncResult{}
	}
	if cs.isNonDesktopMode() || cs.isHeadlessMode() || !cs.permissionSnapshot().Clipboard || !cs.clipboardSyncEnabled.Load() || !cs.isActiveTab() || !cs.sessionWinFocused.Load() {
		return localClipboardSyncResult{}
	}
	if cs.clipboardSendFn == nil && (cs.channels.Clipboard == nil || cs.channels.Clipboard.BufferedAmount() > 2<<20) {
		return localClipboardSyncResult{}
	}

	cs.clipSync.syncMu.Lock()
	defer cs.clipSync.syncMu.Unlock()

	cs.clipSync.mu.Lock()
	cs.clipSync.inFlight = true
	cs.clipSync.mu.Unlock()
	defer func() {
		cs.clipSync.mu.Lock()
		cs.clipSync.inFlight = false
		cs.clipSync.mu.Unlock()
	}()

	backend := cs.clipboardBackendOrDefault()
	counter, hasCounter := backend.(clipboard.ChangeCounter)
	var seq uint64
	var validSeq bool
	if hasCounter {
		seq, validSeq = counter.ChangeCount()
		cs.clipSync.mu.Lock()
		sameSeq := validSeq && cs.clipSync.hasSyncedSeq && seq == cs.clipSync.syncedSeq
		prevHash := cs.clipSync.syncedHash
		cs.clipSync.mu.Unlock()
		if sameSeq {
			return localClipboardSyncResult{hash: prevHash, sentOrSync: prevHash != [32]byte{}}
		}
	}

	kind, data, err := backend.Read()
	if err != nil {
		if !errors.Is(err, clipboard.ErrBusy) && validSeq {
			cs.clipSync.mu.Lock()
			cs.clipSync.syncedSeq = seq
			cs.clipSync.hasSyncedSeq = true
			cs.clipSync.mu.Unlock()
		}
		return localClipboardSyncResult{err: err}
	}
	if len(data) == 0 || len(data) > clipboard.MaxBytes {
		if validSeq {
			cs.clipSync.mu.Lock()
			cs.clipSync.syncedSeq = seq
			cs.clipSync.hasSyncedSeq = true
			cs.clipSync.mu.Unlock()
		}
		return localClipboardSyncResult{}
	}
	if kind == clipboard.KindFiles {
		// Never auto-upload local clipboard files in the background (L-053).
		sum := clipboardHash(kind, data)
		var decoded []string
		if paths, decErr := clipboard.DecodeFiles(data); decErr == nil && len(paths) > 0 {
			cs.recordLocalClipboardFilesSnapshot(paths, sum, seq, validSeq)
			decoded = paths
		} else {
			cs.clearLocalClipboardFilesSnapshot(seq, validSeq)
		}
		cs.clipboardMu.Lock()
		cs.clipboardHash = sum
		cs.clipboardMu.Unlock()
		cs.clipSync.mu.Lock()
		if validSeq {
			cs.clipSync.syncedSeq = seq
			cs.clipSync.hasSyncedSeq = true
		}
		cs.clipSync.syncedHash = [32]byte{}
		cs.clipSync.appliedHash = [32]byte{}
		cs.clipSync.failedHash = [32]byte{}
		cs.clipSync.mu.Unlock()
		return localClipboardSyncResult{kind: clipboard.KindFiles, hash: sum, files: decoded}
	}

	cs.clearLocalClipboardFilesSnapshot(seq, validSeq)
	cs.clipPaste.mu.Lock()
	cs.clipPaste.lastPastedRemoteHash = [32]byte{}
	cs.clipPaste.mu.Unlock()

	sum := clipboardHash(kind, data)
	cs.clipboardMu.Lock()
	same := sum == cs.clipboardHash
	cs.clipboardMu.Unlock()
	if same {
		cs.clipSync.mu.Lock()
		if validSeq {
			cs.clipSync.syncedSeq = seq
			cs.clipSync.hasSyncedSeq = true
		}
		if cs.clipSync.syncedHash != sum {
			cs.clipSync.syncedHash = sum
			cs.clipSync.appliedHash = sum
		}
		cs.clipSync.mu.Unlock()
		return localClipboardSyncResult{kind: kind, hash: sum, sentOrSync: true}
	}

	var sendErr error
	if cs.clipboardSendFn != nil {
		sendErr = cs.clipboardSendFn(session.EncodeFrame(byte(kind), data))
	} else {
		sendErr = session.SendBoundedFrame(cs.channels.Clipboard, byte(kind), data)
	}
	if sendErr != nil {
		return localClipboardSyncResult{kind: kind, hash: sum, err: sendErr}
	}

	cs.clipboardMu.Lock()
	cs.clipboardHash = sum
	cs.clipboardMu.Unlock()
	cs.clipSync.mu.Lock()
	if validSeq {
		cs.clipSync.syncedSeq = seq
		cs.clipSync.hasSyncedSeq = true
	}
	cs.clipSync.syncedHash = sum
	if cs.clipSync.failedHash == sum {
		cs.clipSync.failedHash = [32]byte{}
	}
	cs.clipSync.mu.Unlock()
	return localClipboardSyncResult{kind: kind, hash: sum, sentOrSync: true}
}

func (cs *controllerSession) canSyncLocalClipboardForPaste() bool {
	if cs == nil || cs.closed.Load() || cs.ended.Load() || cs.localViewOnly.Load() || cs.isNonDesktopMode() || cs.isHeadlessMode() {
		return false
	}
	perms := cs.permissionSnapshot()
	if !perms.Clipboard || !perms.Keyboard || !cs.clipboardSyncEnabled.Load() || !cs.isActiveTab() || !cs.sessionWinFocused.Load() {
		return false
	}
	return cs.clipboardSendFn != nil || cs.channels.Clipboard != nil
}

func (cs *controllerSession) needsClipboardSyncBarrierForPaste() bool {
	if !cs.canSyncLocalClipboardForPaste() {
		return false
	}
	backend := cs.clipboardBackendOrDefault()
	counter, hasCounter := backend.(clipboard.ChangeCounter)
	var curSeq uint64
	var validSeq bool
	if hasCounter {
		curSeq, validSeq = counter.ChangeCount()
	}

	cs.clipSync.mu.Lock()
	inFlight := cs.clipSync.inFlight
	hasSyncedSeq := cs.clipSync.hasSyncedSeq
	syncedSeq := cs.clipSync.syncedSeq
	syncedHash := cs.clipSync.syncedHash
	appliedHash := cs.clipSync.appliedHash
	failedHash := cs.clipSync.failedHash
	cs.clipSync.mu.Unlock()

	if inFlight {
		return true
	}
	if validSeq {
		if !hasSyncedSeq || curSeq != syncedSeq {
			return true
		}
	} else {
		// Platforms without a fast ChangeCounter must flush on paste so fresh
		// copies/screenshots never lose the race with Ctrl+V.
		return true
	}
	if syncedHash != [32]byte{} && appliedHash != syncedHash && failedHash != syncedHash {
		return true
	}
	return false
}

func (cs *controllerSession) waitForClipboardApplied(target [32]byte) {
	if cs == nil || target == [32]byte{} {
		return
	}
	timeout := cs.clipboardInitialWaitDuration()
	if cs.clipSync.remoteSupportsAck.Load() {
		timeout = cs.clipboardAckedWaitDuration()
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		cs.clipSync.mu.Lock()
		done := cs.clipSync.appliedHash == target || cs.clipSync.failedHash == target
		var notify chan struct{}
		if !done {
			if cs.clipSync.appliedNotify == nil {
				cs.clipSync.appliedNotify = make(chan struct{})
			}
			notify = cs.clipSync.appliedNotify
		}
		cs.clipSync.mu.Unlock()
		if done {
			return
		}
		select {
		case <-notify:
		case <-timer.C:
			// Legacy remote agents do not emit ControlClipboardApplied; mark
			// this hash applied after the bounded grace window so subsequent
			// pastes of the same content pass through with zero delay.
			cs.clipSync.mu.Lock()
			if cs.clipSync.syncedHash == target && cs.clipSync.appliedHash != target {
				cs.clipSync.appliedHash = target
			}
			cs.clipSync.mu.Unlock()
			return
		case <-cs.done:
			return
		}
	}
}

// tryStartCachedLocalFilePaste handles local clipboard file paste with zero
// synchronous backend.Read() when clipboardLoop already cached KindFiles for
// the current clipboard change sequence.
func (cs *controllerSession) tryStartCachedLocalFilePaste(suppressCode uint32) bool {
	if !cs.canPasteLocalFilesToRemote() {
		return false
	}
	counter, ok := cs.clipboardBackendOrDefault().(clipboard.ChangeCounter)
	if !ok {
		return false
	}
	seq, valid := counter.ChangeCount()
	if !valid {
		return false
	}
	cs.clipPaste.mu.Lock()
	cached := cs.clipPaste.localFilesHasSeq && cs.clipPaste.localFilesSeq == seq && len(cs.clipPaste.localFiles) > 0
	var paths []string
	var hash [32]byte
	var alreadySynced, inFlightSame bool
	if cached {
		paths = append([]string(nil), cs.clipPaste.localFiles...)
		hash = cs.clipPaste.localFilesHash
		alreadySynced = hash == cs.clipPaste.lastPastedRemoteHash
		inFlightSame = cs.clipPaste.pasteInFlight && hash == cs.clipPaste.pasteInFlightHash
	}
	cs.clipPaste.mu.Unlock()
	if !cached || alreadySynced {
		return false
	}
	if suppressCode != 0 {
		cs.suppressShortcutCode(suppressCode)
	}
	cs.releaseHeldKeys()
	if inFlightSame {
		return true
	}
	interactionSeq := cs.clipPaste.interactionSeq.Load()
	cs.startPasteLocalFilesToRemote(paths, hash, interactionSeq)
	return true
}

// tryHandleLocalPaste intercepts local paste actions (Ctrl+V / Cmd+V / Edit->Paste):
// cached files take the on-demand file-transfer path immediately, while fresh local
// text/screenshot/file updates run one off-thread read/sync and wait for remote write
// confirmation before replaying the paste shortcut.
func (cs *controllerSession) tryHandleLocalPaste(suppressCode uint32) bool {
	if cs.tryStartCachedLocalFilePaste(suppressCode) {
		return true
	}
	if cs.trySyncLocalClipboardBeforePaste(suppressCode) {
		return true
	}
	return cs.tryStartLocalFilePaste(suppressCode)
}

func (cs *controllerSession) trySyncLocalClipboardBeforePaste(suppressCode uint32) bool {
	if !cs.needsClipboardSyncBarrierForPaste() {
		return false
	}
	if suppressCode != 0 {
		cs.suppressShortcutCode(suppressCode)
	}
	cs.releaseHeldKeys()

	cs.clipSync.mu.Lock()
	if cs.clipSync.pasteWaitInFlight {
		cs.clipSync.mu.Unlock()
		return true
	}
	cs.clipSync.pasteWaitInFlight = true
	cs.clipSync.mu.Unlock()

	interactionSeq := cs.clipPaste.interactionSeq.Load()
	startedAt := time.Now()
	go func() {
		defer func() {
			cs.clipSync.mu.Lock()
			cs.clipSync.pasteWaitInFlight = false
			cs.clipSync.mu.Unlock()
		}()

		res := cs.syncLocalClipboardOnce()
		if cs.closed.Load() || cs.ended.Load() {
			return
		}
		if res.kind == clipboard.KindFiles && len(res.files) > 0 && cs.canPasteLocalFilesToRemote() {
			cs.clipPaste.mu.Lock()
			alreadySynced := res.hash == cs.clipPaste.lastPastedRemoteHash
			inFlightSame := cs.clipPaste.pasteInFlight && res.hash == cs.clipPaste.pasteInFlightHash
			cs.clipPaste.mu.Unlock()
			if inFlightSame {
				return
			}
			if !alreadySynced {
				cs.startPasteLocalFilesToRemote(res.files, res.hash, interactionSeq)
				return
			}
		}
		if res.sentOrSync && res.hash != [32]byte{} {
			cs.waitForClipboardApplied(res.hash)
		}
		if cs.closed.Load() || cs.ended.Load() {
			return
		}
		canReplay := time.Since(startedAt) <= clipboardPasteReplayMaxWait &&
			cs.clipPaste.interactionSeq.Load() == interactionSeq &&
			cs.sessionWinFocused.Load() &&
			cs.isActiveTab() &&
			!cs.localViewOnly.Load() &&
			cs.permissionSnapshot().Keyboard
		if canReplay {
			cs.synthesizeRemotePasteChord()
		}
	}()
	return true
}
