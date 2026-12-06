//go:build darwin

package filetransfer

import (
	"os"
	"path/filepath"
	"strings"
)

func listOSDrives() []FSRoot {
	out := []FSRoot{
		{ID: "vol:/", Label: "Root (/)", Path: "/", Kind: "drive"},
	}
	entries, err := os.ReadDir("/Volumes")
	if err != nil {
		return out
	}
	for _, entry := range entries {
		rawName := entry.Name()
		label := strings.TrimSpace(rawName)
		if rawName == "" || label == "" || strings.HasPrefix(rawName, ".") {
			continue
		}
		full := filepath.Join("/Volumes", rawName)
		// Skip the symlink pointing back to "/" (typically "Macintosh HD"),
		// while promoting its friendlier volume name onto the "/" entry.
		if target, err := os.Readlink(full); err == nil && filepath.Clean(target) == "/" {
			out[0].Label = label + " (/)"
			continue
		}
		info, err := os.Stat(full)
		if err != nil || !info.IsDir() {
			continue
		}
		out = append(out, FSRoot{
			ID:    "vol:" + full,
			Label: label,
			Path:  full,
			Kind:  "drive",
		})
	}
	return out
}
