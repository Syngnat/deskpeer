package main

import (
	"crypto/sha256"
	"errors"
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
	backend := cs.clipboardBackendOrDefault()
	counter, hasCounter := backend.(clipboard.ChangeCounter)
	var lastChange uint64
	var hasLastChange bool
	ticker := time.NewTicker(500 * time.Millisecond)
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
		if cs.isNonDesktopMode() || cs.isHeadlessMode() || !cs.permissionSnapshot().Clipboard || !cs.clipboardSyncEnabled.Load() || !cs.isActiveTab() || !cs.sessionWinFocused.Load() {
			continue
		}
		if cs.clipboardSendFn == nil && (cs.channels.Clipboard == nil || cs.channels.Clipboard.BufferedAmount() > 2<<20) {
			continue
		}
		var seq uint64
		var validSeq bool
		if hasCounter {
			seq, validSeq = counter.ChangeCount()
			if validSeq && hasLastChange && seq == lastChange {
				continue
			}
		}
		kind, data, err := backend.Read()
		if err != nil {
			if !errors.Is(err, clipboard.ErrBusy) && validSeq {
				lastChange, hasLastChange = seq, true
			}
			continue
		}
		if len(data) == 0 || len(data) > clipboard.MaxBytes {
			if validSeq {
				lastChange, hasLastChange = seq, true
			}
			continue
		}
		if kind == clipboard.KindFiles {
			// Never auto-upload local clipboard files in the background (L-053).
			// Cache the local file snapshot so Ctrl+V / Cmd+V inside the remote
			// desktop can transfer them on demand without extra polling reads.
			sum := clipboardHash(kind, data)
			if paths, decErr := clipboard.DecodeFiles(data); decErr == nil && len(paths) > 0 {
				cs.recordLocalClipboardFilesSnapshot(paths, sum, seq, validSeq)
			} else {
				cs.clearLocalClipboardFilesSnapshot(seq, validSeq)
			}
			cs.clipboardMu.Lock()
			cs.clipboardHash = sum
			cs.clipboardMu.Unlock()
			if validSeq {
				lastChange, hasLastChange = seq, true
			}
			continue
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
			if validSeq {
				lastChange, hasLastChange = seq, true
			}
			continue
		}
		var sendErr error
		if cs.clipboardSendFn != nil {
			sendErr = cs.clipboardSendFn(session.EncodeFrame(byte(kind), data))
		} else {
			sendErr = session.SendBoundedFrame(cs.channels.Clipboard, byte(kind), data)
		}
		if sendErr != nil {
			continue
		}
		if validSeq {
			lastChange, hasLastChange = seq, true
		}
		cs.clipboardMu.Lock()
		cs.clipboardHash = sum
		cs.clipboardMu.Unlock()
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
	cs.clipboardMu.Lock()
	cs.clipboardHash = clipboardHash(kind, payload)
	cs.clipboardMu.Unlock()
	if err := cs.clipboardBackendOrDefault().Write(kind, payload); err != nil {
		cs.updateSessionUI(func() {
			cs.status = tr("Clipboard update failed")
		})
	}
}

func clipboardHash(kind clipboard.Kind, data []byte) [32]byte {
	hash := sha256.New()
	hash.Write([]byte{byte(kind)})
	hash.Write(data)
	var out [32]byte
	copy(out[:], hash.Sum(nil))
	return out
}
