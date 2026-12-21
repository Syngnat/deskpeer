package uibridge

import (
	"os"
	"strings"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// TryPasteAgentClipboardMedia inspects the OS clipboard via MyGo's transfer
// backend for copied files or images (including macOS TIFF and Windows DIB
// converted to PNG). When media or files are found, it invokes the appropriate
// attachment callback and returns true so the text input skips plain-text paste.
// Plain-text clipboards return false so normal text insertion runs untouched.
func TryPasteAgentClipboardMedia(
	svc ui.Services,
	attachImage func([]byte),
	attachFiles func([]string),
) bool {
	d := svc.ReadClipboardData(transfer.FileList, transfer.PNG)
	if len(d.Items()) == 0 {
		return false
	}
	if paths, err := d.Files(); err == nil && len(paths) > 0 {
		var existing []string
		var sawDir bool
		for _, p := range paths {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			info, statErr := os.Stat(trimmed)
			if statErr != nil {
				continue
			}
			if info.IsDir() {
				sawDir = true
				continue
			}
			existing = append(existing, trimmed)
		}
		if len(existing) > 0 {
			if attachFiles != nil {
				attachFiles(existing)
			}
			return true
		}
		if sawDir {
			if attachFiles != nil {
				attachFiles(paths)
			}
			return true
		}
	}
	if pngBytes, err := d.Read(transfer.PNG); err == nil && len(pngBytes) > 0 {
		if attachImage != nil {
			attachImage(pngBytes)
		}
		return true
	}
	return false
}
