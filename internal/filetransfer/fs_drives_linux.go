//go:build !windows && !darwin

package filetransfer

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

func listOSDrives() []FSRoot {
	out := []FSRoot{
		{ID: "vol:/", Label: "Root (/)", Path: "/", Kind: "drive"},
	}
	scanMountRoot := func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			rawName := entry.Name()
			label := strings.TrimSpace(rawName)
			if rawName == "" || label == "" || strings.HasPrefix(rawName, ".") {
				continue
			}
			full := filepath.Join(dir, rawName)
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
	}
	scanMountRoot("/mnt")
	username := strings.TrimSpace(os.Getenv("USER"))
	if username == "" {
		if u, err := user.Current(); err == nil && u != nil {
			username = strings.TrimSpace(u.Username)
		}
	}
	if username != "" {
		scanMountRoot(filepath.Join("/media", username))
		scanMountRoot(filepath.Join("/run/media", username))
	}
	return out
}
