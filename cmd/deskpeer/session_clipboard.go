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
		if cs.isNonDesktopMode() || cs.isHeadlessMode() || !cs.permissionSnapshot().Clipboard || !cs.clipboardSyncEnabled.Load() || !cs.sessionWinFocused.Load() {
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
		if validSeq {
			lastChange, hasLastChange = seq, true
		}
		if err != nil || len(data) == 0 || len(data) > clipboard.MaxBytes {
			continue
		}
		if kind == clipboard.KindFiles {
			// Never auto-upload local clipboard files in the background.
			sum := clipboardHash(kind, data)
			if paths, decErr := clipboard.DecodeFiles(data); decErr == nil {
				if fsum, hashErr := clipboard.FilesHash(paths); hashErr == nil {
					sum = fsum
				}
			}
			cs.clipboardMu.Lock()
			cs.clipboardHash = sum
			cs.clipboardMu.Unlock()
			continue
		}
		sum := clipboardHash(kind, data)
		cs.clipboardMu.Lock()
		same := sum == cs.clipboardHash
		cs.clipboardMu.Unlock()
		if same {
			continue
		}
		frame := session.EncodeFrame(byte(kind), data)
		var sendErr error
		if cs.clipboardSendFn != nil {
			sendErr = cs.clipboardSendFn(frame)
		} else {
			sendErr = cs.channels.Clipboard.Send(frame)
		}
		if sendErr != nil {
			continue
		}
		cs.clipboardMu.Lock()
		cs.clipboardHash = sum
		cs.clipboardMu.Unlock()
	}
}

func (cs *controllerSession) handleClipboard(data []byte) {
	if cs == nil || cs.isNonDesktopMode() || cs.isHeadlessMode() || !cs.permissionSnapshot().Clipboard || !cs.clipboardSyncEnabled.Load() {
		return
	}
	rawKind, payload, err := session.DecodeFrame(data)
	if err != nil {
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
