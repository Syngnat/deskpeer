package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
)

const (
	clipboardPasteAcceptTimeout = 2 * time.Second
	clipboardPasteReadyTimeout  = 15 * time.Second
	clipboardPasteAutoReplayMax = 15 * time.Second
	clipboardAutoPullMaxBytes   = int64(100 << 20)
	clipboardCopyIntentWindow   = 5 * time.Second
	controllerClipStagingKeep   = 4
)

type clipboardPasteAck struct {
	ok      bool
	message string
}

type controllerClipboardPasteState struct {
	mu                   sync.Mutex
	localFiles           []string
	localFilesHash       [32]byte
	localFilesSeq        uint64
	localFilesHasSeq     bool
	lastPastedRemoteHash [32]byte
	pasteInFlightHash    [32]byte
	pasteInFlight        bool
	pendingAcceptBatchID string
	pendingAcceptCh      chan clipboardPasteAck
	pendingReadyBatchID  string
	pendingReadyCh       chan clipboardPasteAck
	pendingOfferID       string
	pendingOfferFiles    []protocol.ClipboardFileMeta
	pendingOfferTotal    int64
	pullCollector        filetransfer.ClipboardPasteBatch
	activePullBatchID    string
	activePullName       string
	activePullTotal      int64
	recentCopyAt         atomic.Int64
	interactionSeq       atomic.Uint64
	filesSendFn          func([]byte) error
	filesBufferedFn      func() uint64
}

func (cs *controllerSession) recordLocalClipboardFilesSnapshot(paths []string, hash [32]byte, seq uint64, hasSeq bool) {
	if cs == nil {
		return
	}
	cs.clipPaste.mu.Lock()
	cs.clipPaste.localFiles = append([]string(nil), paths...)
	cs.clipPaste.localFilesHash = hash
	cs.clipPaste.localFilesSeq = seq
	cs.clipPaste.localFilesHasSeq = hasSeq
	cs.clipPaste.mu.Unlock()
}

func (cs *controllerSession) clearLocalClipboardFilesSnapshot(seq uint64, hasSeq bool) {
	if cs == nil {
		return
	}
	cs.clipPaste.mu.Lock()
	cs.clipPaste.localFiles = nil
	cs.clipPaste.localFilesHash = [32]byte{}
	cs.clipPaste.localFilesSeq = seq
	cs.clipPaste.localFilesHasSeq = hasSeq
	cs.clipPaste.mu.Unlock()
}

func (cs *controllerSession) noteRemoteInteraction() {
	if cs == nil {
		return
	}
	cs.clipPaste.interactionSeq.Add(1)
}

func (cs *controllerSession) noteRemoteCopyIntent() {
	if cs == nil {
		return
	}
	cs.clipPaste.recentCopyAt.Store(time.Now().UnixMilli())
}

func (cs *controllerSession) wasRecentRemoteCopyIntent(window time.Duration) bool {
	if cs == nil {
		return false
	}
	ts := cs.clipPaste.recentCopyAt.Load()
	if ts <= 0 {
		return false
	}
	return time.Since(time.UnixMilli(ts)) <= window
}

func isPasteShortcutKey(ev ui.InputEvent, localOS, targetPlatform string, swapCmdCtrl bool) bool {
	if ev.Kind != ui.InputKeyDown || ev.Repeat {
		return false
	}
	key := ev.Key
	if key == ui.KeyUnknown {
		key = ev.PhysicalKey
	}
	mods := ev.Mods & (ui.Ctrl | ui.Alt | ui.Shift | ui.Super)
	if key == ui.KeyInsert && mods == ui.Shift && localOS != "darwin" {
		return true
	}
	if key != ui.KeyV && ev.Code != ui.CodeKeyV {
		return false
	}
	targetIsMac := strings.EqualFold(strings.TrimSpace(targetPlatform), "darwin")
	if localOS == "darwin" {
		if mods == ui.Super {
			return true
		}
		if !targetIsMac && mods == ui.Ctrl {
			return true
		}
		return false
	}
	if mods == ui.Ctrl {
		return true
	}
	if targetIsMac && swapCmdCtrl && mods == ui.Super {
		return true
	}
	return false
}

func isCopyOrCutShortcutKey(ev ui.InputEvent, localOS, targetPlatform string, swapCmdCtrl bool) bool {
	if ev.Kind != ui.InputKeyDown || ev.Repeat {
		return false
	}
	key := ev.Key
	if key == ui.KeyUnknown {
		key = ev.PhysicalKey
	}
	if key != ui.KeyC && key != ui.KeyX && ev.Code != ui.CodeKeyC && ev.Code != ui.CodeKeyX {
		return false
	}
	mods := ev.Mods & (ui.Ctrl | ui.Alt | ui.Shift | ui.Super)
	targetIsMac := strings.EqualFold(strings.TrimSpace(targetPlatform), "darwin")
	if localOS == "darwin" {
		return mods == ui.Super || (!targetIsMac && mods == ui.Ctrl)
	}
	return mods == ui.Ctrl || (targetIsMac && swapCmdCtrl && mods == ui.Super)
}

func (cs *controllerSession) readLocalClipboardFilesForPaste() ([]string, [32]byte, bool) {
	if cs == nil {
		return nil, [32]byte{}, false
	}
	backend := cs.clipboardBackendOrDefault()
	if backend == nil {
		return nil, [32]byte{}, false
	}
	if counter, ok := backend.(clipboard.ChangeCounter); ok {
		if seq, valid := counter.ChangeCount(); valid {
			cs.clipPaste.mu.Lock()
			cachedValid := cs.clipPaste.localFilesHasSeq && cs.clipPaste.localFilesSeq == seq
			cachedPaths := append([]string(nil), cs.clipPaste.localFiles...)
			cachedHash := cs.clipPaste.localFilesHash
			cs.clipPaste.mu.Unlock()
			if cachedValid {
				return cachedPaths, cachedHash, len(cachedPaths) > 0
			}
			kind, data, err := backend.Read()
			if err != nil {
				return nil, [32]byte{}, false
			}
			if kind != clipboard.KindFiles {
				cs.clearLocalClipboardFilesSnapshot(seq, true)
				return nil, [32]byte{}, false
			}
			paths, decErr := clipboard.DecodeFiles(data)
			if decErr != nil || len(paths) == 0 {
				cs.clearLocalClipboardFilesSnapshot(seq, true)
				return nil, [32]byte{}, false
			}
			sum := clipboardHash(clipboard.KindFiles, data)
			cs.recordLocalClipboardFilesSnapshot(paths, sum, seq, true)
			return paths, sum, true
		}
	}
	kind, data, err := backend.Read()
	if err != nil || kind != clipboard.KindFiles {
		return nil, [32]byte{}, false
	}
	paths, decErr := clipboard.DecodeFiles(data)
	if decErr != nil || len(paths) == 0 {
		return nil, [32]byte{}, false
	}
	return paths, clipboardHash(clipboard.KindFiles, data), true
}

func (cs *controllerSession) canPasteLocalFilesToRemote() bool {
	if cs == nil || cs.closed.Load() || cs.ended.Load() || cs.localViewOnly.Load() || cs.isNonDesktopMode() || cs.isHeadlessMode() {
		return false
	}
	perms := cs.permissionSnapshot()
	if !perms.Clipboard || !perms.Files || !perms.Keyboard || !cs.clipboardSyncEnabled.Load() {
		return false
	}
	cs.clipPaste.mu.Lock()
	hasSendHook := cs.clipPaste.filesSendFn != nil
	cs.clipPaste.mu.Unlock()
	return hasSendHook || cs.filesAvailable()
}

// tryHandleClipboardFileKey intercepts local file paste shortcuts (Ctrl+V / Cmd+V)
// to transfer local clipboard files on demand before pasting into the remote OS,
// and tracks remote copy/cut intents for Host -> Controller file copy-paste.
func (cs *controllerSession) tryHandleClipboardFileKey(ev ui.InputEvent) bool {
	if cs == nil || ev.Kind != ui.InputKeyDown {
		return false
	}
	if isCopyOrCutShortcutKey(ev, runtime.GOOS, cs.targetPlatform, cs.swapCmdCtrl) {
		cs.noteRemoteCopyIntent()
		return false
	}
	if !isPasteShortcutKey(ev, runtime.GOOS, cs.targetPlatform, cs.swapCmdCtrl) {
		cs.noteRemoteInteraction()
		return false
	}
	return cs.tryHandleLocalPaste(resolveInputKeyCode(ev))
}

func (cs *controllerSession) tryStartLocalFilePaste(suppressCode uint32) bool {
	if !cs.canPasteLocalFilesToRemote() {
		return false
	}
	paths, hash, ok := cs.readLocalClipboardFilesForPaste()
	if !ok || len(paths) == 0 {
		return false
	}
	cs.clipPaste.mu.Lock()
	alreadySynced := hash == cs.clipPaste.lastPastedRemoteHash
	inFlightSame := cs.clipPaste.pasteInFlight && hash == cs.clipPaste.pasteInFlightHash
	cs.clipPaste.mu.Unlock()
	if alreadySynced {
		// Remote OS clipboard already holds this exact batch; let Ctrl+V/Cmd+V pass through.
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

func (cs *controllerSession) filesSendAndBuffered() (filetransfer.SendFunc, filetransfer.BufferedFunc) {
	cs.clipPaste.mu.Lock()
	sendFn := cs.clipPaste.filesSendFn
	bufFn := cs.clipPaste.filesBufferedFn
	cs.clipPaste.mu.Unlock()
	if sendFn != nil {
		return sendFn, bufFn
	}
	cs.mu.Lock()
	dc := cs.channels.Files
	cs.mu.Unlock()
	if dc == nil {
		return nil, nil
	}
	return dc.Send, dc.BufferedAmount
}

func (cs *controllerSession) startPasteLocalFilesToRemote(paths []string, hash [32]byte, interactionSeq uint64) {
	ctx, cancel := context.WithCancel(context.Background())
	cs.clipboardFileMu.Lock()
	prev := cs.clipboardFileCancel
	seq := cs.clipboardFileSeq + 1
	cs.clipboardFileSeq = seq
	cs.clipboardFileCancel = cancel
	cs.clipboardFileMu.Unlock()
	if prev != nil {
		prev()
	}

	batchID := filetransfer.NewClipboardBatchID()
	acceptCh := make(chan clipboardPasteAck, 1)
	readyCh := make(chan clipboardPasteAck, 1)
	cs.clipPaste.mu.Lock()
	cs.clipPaste.pasteInFlight = true
	cs.clipPaste.pasteInFlightHash = hash
	cs.clipPaste.pendingAcceptBatchID = batchID
	cs.clipPaste.pendingAcceptCh = acceptCh
	cs.clipPaste.pendingReadyBatchID = batchID
	cs.clipPaste.pendingReadyCh = readyCh
	cs.clipPaste.mu.Unlock()

	go func() {
		select {
		case <-cs.done:
			cancel()
		case <-ctx.Done():
		}
	}()

	displayName := filepath.Base(paths[0])
	if len(paths) > 1 {
		displayName = fmt.Sprintf(tr("%s and %d more"), displayName, len(paths)-1)
	}
	cs.updateFileTransferWithAction("send", batchID, displayName, tr("Preparing clipboard files…"), 0, -1, true, badgeAccent, 0, tr("Cancel"), func() {
		cancel()
		cs.dismissFileTransferCard()
	})

	go func() {
		startedAt := time.Now()
		defer func() {
			cs.clipPaste.mu.Lock()
			if cs.clipPaste.pendingAcceptBatchID == batchID {
				cs.clipPaste.pendingAcceptBatchID = ""
				cs.clipPaste.pendingAcceptCh = nil
			}
			if cs.clipPaste.pendingReadyBatchID == batchID {
				cs.clipPaste.pendingReadyBatchID = ""
				cs.clipPaste.pendingReadyCh = nil
			}
			cs.clipPaste.pasteInFlight = false
			cs.clipPaste.mu.Unlock()
			cs.clipboardFileMu.Lock()
			if cs.clipboardFileSeq == seq {
				cs.clipboardFileCancel = nil
			}
			cs.clipboardFileMu.Unlock()
			cancel()
		}()

		items, totalBytes, err := filetransfer.CollectClipboardPasteItems(paths)
		if err != nil {
			cs.updateFileTransfer("send", batchID, displayName, localizeFileTransferError(err), 0, 0, false, badgeDanger, 0)
			return
		}
		if err := cs.sendControlMsg(protocol.ControlMessage{
			Type:             protocol.ControlClipboardFilesPrepare,
			ClipboardBatchID: batchID,
			FileCount:        len(items),
			Total:            totalBytes,
		}); err != nil {
			cs.updateFileTransfer("send", batchID, displayName, err.Error(), 0, 0, false, badgeDanger, 0)
			return
		}

		select {
		case ack := <-acceptCh:
			if !ack.ok {
				msg := strings.TrimSpace(ack.message)
				if msg == "" {
					msg = tr("Remote device rejected clipboard file paste")
				}
				cs.updateFileTransfer("send", batchID, displayName, msg, 0, 0, false, badgeNeutral, 6*time.Second)
				return
			}
		case <-ctx.Done():
			return
		case <-time.After(clipboardPasteAcceptTimeout):
			cs.updateFileTransfer("send", batchID, displayName, tr("Remote device needs an update for clipboard file paste (try drag-and-drop instead)"), 0, 0, false, badgeNeutral, 8*time.Second)
			return
		}

		sendFn, bufFn := cs.filesSendAndBuffered()
		if sendFn == nil {
			cs.updateFileTransfer("send", batchID, displayName, tr("File transfer channel disconnected"), 0, 0, false, badgeDanger, 0)
			return
		}

		cs.sendFilesMu.Lock()
		sendErr := filetransfer.SendCollectedClipboardPasteBatchWithOpener(ctx.Done(), batchID, items, totalBytes, nil, sendFn, bufFn, func(ev filetransfer.Event) {
			if ev.Type == "start" || cs.shouldEmitFileTransferProgressUI(ev.Sent, ev.Total, false) {
				cs.updateFileTransferWithAction("send", batchID, displayName, fmt.Sprintf(tr("Pasting · %s"), formatTransferProgress(ev.Sent, ev.Total)), ev.Sent, ev.Total, true, badgeAccent, 0, tr("Cancel"), func() {
					cancel()
					cs.dismissFileTransferCard()
				})
			}
		})
		cs.sendFilesMu.Unlock()
		if sendErr != nil {
			if ctx.Err() != nil {
				return
			}
			cs.updateFileTransfer("send", batchID, displayName, localizeFileTransferError(sendErr), 0, 0, false, badgeDanger, 0)
			return
		}

		cs.updateFileTransfer("send", batchID, displayName, tr("Syncing to remote clipboard…"), totalBytes, totalBytes, true, badgeAccent, 0)
		select {
		case ready := <-readyCh:
			if !ready.ok {
				msg := strings.TrimSpace(ready.message)
				if msg == "" {
					msg = tr("Could not write files to remote clipboard")
				}
				cs.updateFileTransfer("send", batchID, displayName, msg, 0, 0, false, badgeDanger, 0)
				return
			}
		case <-ctx.Done():
			return
		case <-time.After(clipboardPasteReadyTimeout):
			cs.updateFileTransfer("send", batchID, displayName, tr("Timed out waiting for remote clipboard"), 0, 0, false, badgeNeutral, 6*time.Second)
			return
		}

		cs.clipPaste.mu.Lock()
		cs.clipPaste.lastPastedRemoteHash = hash
		cs.clipPaste.mu.Unlock()

		canReplay := time.Since(startedAt) <= clipboardPasteAutoReplayMax &&
			cs.clipPaste.interactionSeq.Load() == interactionSeq &&
			cs.sessionWinFocused.Load() &&
			cs.isActiveTab() &&
			!cs.localViewOnly.Load() &&
			cs.permissionSnapshot().Keyboard
		if canReplay {
			cs.synthesizeRemotePasteChord()
			cs.updateFileTransfer("send", batchID, displayName, tr("Pasted to remote device"), totalBytes, totalBytes, false, badgeSuccess, 5*time.Second)
			return
		}
		cs.updateFileTransfer("send", batchID, displayName, tr("Ready in remote clipboard — press Ctrl+V / Cmd+V to paste"), totalBytes, totalBytes, false, badgeSuccess, 8*time.Second)
	}()
}

func (cs *controllerSession) synthesizeRemotePasteChord() {
	if cs == nil {
		return
	}
	modKey := "ctrl"
	modCode := uint32(ui.CodeControlLeft)
	if strings.EqualFold(strings.TrimSpace(cs.targetPlatform), "darwin") {
		modKey = "super"
		modCode = uint32(ui.CodeSuperLeft)
	}
	cs.sendInput(input.Event{Type: "key", Action: "down", Code: modCode, Key: modKey})
	cs.sendInput(input.Event{Type: "key", Action: "down", Code: uint32(ui.CodeKeyV), Key: "v"})
	cs.sendInput(input.Event{Type: "key", Action: "up", Code: uint32(ui.CodeKeyV), Key: "v"})
	cs.sendInput(input.Event{Type: "key", Action: "up", Code: modCode, Key: modKey})
}

func (cs *controllerSession) handleControlClipboardFilesAccept(msg protocol.ControlMessage) {
	if cs == nil {
		return
	}
	ok := msg.Enabled != nil && *msg.Enabled
	cs.clipPaste.mu.Lock()
	var ch chan clipboardPasteAck
	if cs.clipPaste.pendingAcceptBatchID != "" && cs.clipPaste.pendingAcceptBatchID == msg.ClipboardBatchID {
		ch = cs.clipPaste.pendingAcceptCh
	}
	cs.clipPaste.mu.Unlock()
	if ch != nil {
		select {
		case ch <- clipboardPasteAck{ok: ok, message: msg.Message}:
		default:
		}
	}
}

func (cs *controllerSession) handleControlClipboardFilesReady(msg protocol.ControlMessage) {
	if cs == nil {
		return
	}
	ok := msg.Enabled != nil && *msg.Enabled
	cs.clipPaste.mu.Lock()
	var ch chan clipboardPasteAck
	if cs.clipPaste.pendingReadyBatchID != "" && cs.clipPaste.pendingReadyBatchID == msg.ClipboardBatchID {
		ch = cs.clipPaste.pendingReadyCh
	}
	cs.clipPaste.mu.Unlock()
	if ch != nil {
		select {
		case ch <- clipboardPasteAck{ok: ok, message: msg.Message}:
		default:
		}
	}
}

func (cs *controllerSession) handleControlClipboardFilesOffer(msg protocol.ControlMessage) {
	if cs == nil || cs.closed.Load() || cs.ended.Load() || cs.isNonDesktopMode() || cs.isHeadlessMode() {
		return
	}
	offerID := strings.TrimSpace(msg.ClipboardOfferID)
	if offerID == "" || len(msg.ClipboardFiles) == 0 {
		return
	}
	perms := cs.permissionSnapshot()
	if !perms.Clipboard || !perms.Files || !cs.clipboardSyncEnabled.Load() || !clipboard.SupportsFiles() {
		return
	}

	cs.clipPaste.mu.Lock()
	cs.clipPaste.lastPastedRemoteHash = [32]byte{}
	cs.clipPaste.pendingOfferID = offerID
	cs.clipPaste.pendingOfferFiles = append([]protocol.ClipboardFileMeta(nil), msg.ClipboardFiles...)
	cs.clipPaste.pendingOfferTotal = msg.Total
	cs.clipPaste.mu.Unlock()

	if cs.sessionWinFocused.Load() && cs.isActiveTab() && msg.Total >= 0 && msg.Total <= clipboardAutoPullMaxBytes && cs.wasRecentRemoteCopyIntent(clipboardCopyIntentWindow) {
		cs.pullRemoteClipboardFilesOffer(offerID)
		return
	}

	displayName := msg.ClipboardFiles[0].Name
	if len(msg.ClipboardFiles) > 1 {
		displayName = fmt.Sprintf(tr("%s and %d more"), displayName, len(msg.ClipboardFiles)-1)
	}
	detail := tr("Copied on remote device")
	if msg.Total > 0 {
		detail = fmt.Sprintf(tr("Copied on remote device (%s)"), formatTransferBytes(msg.Total))
	}
	capturedOffer := offerID
	cs.updateFileTransferWithAction("receive", capturedOffer, displayName, detail, 0, msg.Total, false, badgeAccent, 20*time.Second, tr("Copy to clipboard"), func() {
		cs.pullRemoteClipboardFilesOffer(capturedOffer)
	})
}

func (cs *controllerSession) pullRemoteClipboardFilesOffer(offerID string) {
	if cs == nil || cs.closed.Load() || cs.ended.Load() {
		return
	}
	perms := cs.permissionSnapshot()
	if !perms.Clipboard || !perms.Files || !cs.clipboardSyncEnabled.Load() || !clipboard.SupportsFiles() {
		cs.showSessionToast(tr("Clipboard or file transfer is disabled"), badgeNeutral)
		return
	}
	cs.clipPaste.mu.Lock()
	if cs.clipPaste.pendingOfferID != offerID || len(cs.clipPaste.pendingOfferFiles) == 0 {
		cs.clipPaste.mu.Unlock()
		return
	}
	files := append([]protocol.ClipboardFileMeta(nil), cs.clipPaste.pendingOfferFiles...)
	total := cs.clipPaste.pendingOfferTotal
	cs.clipPaste.mu.Unlock()

	receiver := cs.fileReceiver()
	if receiver == nil {
		return
	}
	batchID := filetransfer.NewClipboardBatchID()
	baseDir := sessionDownloadDir()
	stageDir, err := filetransfer.ClipboardStagingDir(baseDir, batchID)
	if err != nil {
		cs.updateFileTransfer("receive", batchID, files[0].Name, err.Error(), 0, 0, false, badgeDanger, 0)
		return
	}
	filetransfer.PruneClipboardStagingDirs(baseDir, controllerClipStagingKeep)
	if err := receiver.AuthorizeClipboardPasteBatch(batchID, stageDir); err != nil {
		cs.updateFileTransfer("receive", batchID, files[0].Name, err.Error(), 0, 0, false, badgeDanger, 0)
		return
	}

	displayName := files[0].Name
	if len(files) > 1 {
		displayName = fmt.Sprintf(tr("%s and %d more"), displayName, len(files)-1)
	}
	cs.clipPaste.mu.Lock()
	prevBatch := cs.clipPaste.activePullBatchID
	cs.clipPaste.activePullBatchID = batchID
	cs.clipPaste.activePullName = displayName
	cs.clipPaste.activePullTotal = total
	cs.clipPaste.mu.Unlock()
	if prevBatch != "" && prevBatch != batchID {
		receiver.RevokeClipboardPasteBatch(prevBatch)
	}

	cs.updateFileTransferWithAction("receive", batchID, displayName, tr("Syncing copied files from remote…"), 0, total, true, badgeAccent, 0, tr("Cancel"), func() {
		receiver.RevokeClipboardPasteBatch(batchID)
		cs.dismissFileTransferCard()
	})
	_ = cs.sendControlMsg(protocol.ControlMessage{
		Type:             protocol.ControlClipboardFilesPull,
		ClipboardOfferID: offerID,
		ClipboardBatchID: batchID,
	})
}

func (cs *controllerSession) handleIncomingClipboardPasteProgress(event filetransfer.Event) {
	if cs == nil || event.Manifest.Purpose != filetransfer.PurposeClipboardPaste {
		return
	}
	cs.clipPaste.mu.Lock()
	matches := cs.clipPaste.activePullBatchID == event.Manifest.BatchID
	name := cs.clipPaste.activePullName
	cs.clipPaste.mu.Unlock()
	if !matches {
		return
	}
	if name == "" {
		name = event.Manifest.Name
	}
	if event.Type == "start" || cs.shouldEmitFileTransferProgressUI(event.Sent, event.Total, false) {
		cs.updateFileTransfer("receive", event.Manifest.BatchID, name, fmt.Sprintf(tr("Copying to clipboard · %s"), formatTransferProgress(event.Sent, event.Total)), event.Sent, event.Total, true, badgeAccent, 0)
	}
}

func (cs *controllerSession) handleCompletedRemoteClipboardPaste(receiver *filetransfer.Receiver, event filetransfer.Event) {
	if cs == nil {
		return
	}
	batchID := event.Manifest.BatchID
	stageDir := ""
	if receiver != nil {
		stageDir = receiver.ClipboardPasteStageDir(batchID)
	}
	paths, ready := cs.clipPaste.pullCollector.Add(event, stageDir)
	if !ready {
		return
	}
	perms := cs.permissionSnapshot()
	if !perms.Clipboard || !perms.Files || !cs.clipboardSyncEnabled.Load() {
		return
	}
	data, err := clipboard.EncodeFiles(paths)
	if err != nil {
		cs.updateFileTransfer("receive", batchID, event.Manifest.Name, tr("Clipboard update failed"), 0, 0, false, badgeDanger, 0)
		return
	}
	sum := clipboardHash(clipboard.KindFiles, data)
	cs.clipboardMu.Lock()
	cs.clipboardHash = sum
	cs.clipboardMu.Unlock()
	cs.clipPaste.mu.Lock()
	cs.clipPaste.localFiles = append([]string(nil), paths...)
	cs.clipPaste.localFilesHash = sum
	cs.clipPaste.lastPastedRemoteHash = sum
	displayName := cs.clipPaste.activePullName
	total := cs.clipPaste.activePullTotal
	if cs.clipPaste.activePullBatchID == batchID {
		cs.clipPaste.activePullBatchID = ""
	}
	cs.clipPaste.mu.Unlock()

	if err := cs.clipboardBackendOrDefault().Write(clipboard.KindFiles, data); err != nil {
		cs.updateFileTransfer("receive", batchID, displayName, tr("Clipboard update failed"), 0, 0, false, badgeDanger, 0)
		return
	}
	if counter, ok := cs.clipboardBackendOrDefault().(clipboard.ChangeCounter); ok {
		if seq, valid := counter.ChangeCount(); valid {
			cs.recordLocalClipboardFilesSnapshot(paths, sum, seq, true)
		}
	}
	if displayName == "" {
		displayName = filepath.Base(paths[0])
		if len(paths) > 1 {
			displayName = fmt.Sprintf(tr("%s and %d more"), displayName, len(paths)-1)
		}
	}
	hint := tr("Ready in local clipboard — press Ctrl+V to paste")
	if runtime.GOOS == "darwin" {
		hint = tr("Ready in local clipboard — press Cmd+V to paste")
	}
	cs.updateFileTransfer("receive", batchID, displayName, hint, total, total, false, badgeSuccess, 8*time.Second)
}

func (cs *controllerSession) cancelIncomingClipboardPaste() {
	if cs == nil {
		return
	}
	cs.clipPaste.mu.Lock()
	cs.clipPaste.pendingOfferID = ""
	cs.clipPaste.pendingOfferFiles = nil
	cs.clipPaste.activePullBatchID = ""
	cs.clipPaste.mu.Unlock()
	cs.fileMu.Lock()
	rx := cs.fileRx
	cs.fileMu.Unlock()
	if rx != nil {
		rx.CancelAllClipboardPaste()
	}
}
