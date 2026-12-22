package main

import (
	"crypto/sha256"
	"fmt"
	"time"

	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func (cs *controllerSession) clipboardBackendOrDefault() clipboard.Backend {
	if cs != nil && cs.clipboardBackend != nil {
		return cs.clipboardBackend
	}
	return clipboard.New()
}

func (cs *controllerSession) sendControlMsg(msg protocol.ControlMessage) error {
	if cs == nil {
		return nil
	}
	if cs.controlSendFn != nil {
		return cs.controlSendFn(msg)
	}
	if cs.channels.Control == nil {
		return nil
	}
	return session.SendControl(cs.channels.Control, msg)
}

func (cs *controllerSession) wakeClipboardSync() {
	if cs == nil || cs.clipboardWakeCh == nil {
		return
	}
	select {
	case cs.clipboardWakeCh <- struct{}{}:
	default:
	}
}

func (cs *controllerSession) setClipboardSyncEnabled(on bool) {
	if cs == nil {
		return
	}
	if cs.isNonDesktopMode() || !cs.permissionSnapshot().Clipboard {
		on = false
	}
	cs.clipboardSyncEnabled.Store(on)
	enabled := on
	_ = cs.sendControlMsg(protocol.ControlMessage{
		Type:    protocol.ControlClipboardState,
		Enabled: &enabled,
	})
	if !on {
		cs.cancelClipboardFiles()
		cs.cancelIncomingClipboardPaste()
	} else if cs.sessionWinFocused.Load() {
		cs.wakeClipboardSync()
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) cancelClipboardFiles() {
	if cs == nil {
		return
	}
	cs.clipboardFileMu.Lock()
	cancel := cs.clipboardFileCancel
	cs.clipboardFileCancel = nil
	cs.clipboardFileSeq++
	cs.clipboardFileMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (cs *controllerSession) setClipboardFiles(paths []string) {
	if cs == nil || !cs.isActiveTab() {
		return
	}
	data, err := clipboard.EncodeFiles(paths)
	if err != nil {
		cs.updateSessionUI(func() {
			cs.status = tr("Clipboard update failed")
		})
		return
	}
	sum, err := clipboard.FilesHash(paths)
	if err != nil {
		cs.updateSessionUI(func() {
			cs.status = tr("Clipboard update failed")
		})
		return
	}
	cs.clipboardMu.Lock()
	cs.clipboardHash = sum
	cs.clipboardMu.Unlock()
	if err := cs.clipboardBackendOrDefault().Write(clipboard.KindFiles, data); err != nil {
		cs.updateSessionUI(func() {
			cs.status = tr("Clipboard update failed")
		})
		return
	}
	cs.updateSessionUI(func() {
		cs.status = fmt.Sprintf(tr("Clipboard files ready to paste: %d"), len(paths))
	})
}

func (cs *controllerSession) clipboardLoop() {
	pollInterval := 500 * time.Millisecond
	if _, ok := cs.clipboardBackendOrDefault().(clipboard.ChangeCounter); ok {
		pollInterval = 150 * time.Millisecond
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-cs.done:
			return
		case <-ticker.C:
		case <-cs.clipboardWakeCh:
		}
		if cs.closed.Load() {
			return
		}
		// Gate local-to-remote clipboard reads strictly on focus + permission + toggle.
		// Checking sessionWinFocused BEFORE ChangeCount()/Read() guarantees that local
		// copies or PixPin screenshots taken while unfocused send nothing and still
		// sync immediately when the user focuses the DeskPeer session window.
		_ = cs.syncLocalClipboardOnce()
	}
}

func (cs *controllerSession) handleClipboard(data []byte) {
	if cs == nil || !cs.isActiveTab() || cs.isNonDesktopMode() || cs.isHeadlessMode() || !cs.permissionSnapshot().Clipboard || !cs.clipboardSyncEnabled.Load() {
		return
	}
	rawKind, payload, ok := cs.clipChunks.Add(data, clipboard.MaxBytes)
	if !ok {
		return
	}
	kind := clipboard.Kind(rawKind)
	if err := clipboard.ValidateWire(kind, payload); err != nil {
		return
	}
	sum := clipboardHash(kind, payload)
	cs.clipSync.syncMu.Lock()
	defer cs.clipSync.syncMu.Unlock()
	cs.clipboardMu.Lock()
	cs.clipboardHash = sum
	cs.clipboardMu.Unlock()
	backend := cs.clipboardBackendOrDefault()
	if err := backend.Write(kind, payload); err != nil {
		cs.updateSessionUI(func() {
			cs.status = tr("Clipboard update failed")
		})
		return
	}
	cs.noteRemoteClipboardWrittenLocally(backend, sum)
}

func clipboardHash(kind clipboard.Kind, data []byte) [32]byte {
	hash := sha256.New()
	hash.Write([]byte{byte(kind)})
	hash.Write(data)
	var out [32]byte
	copy(out[:], hash.Sum(nil))
	return out
}
