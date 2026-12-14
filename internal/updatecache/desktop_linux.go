//go:build linux

package updatecache

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// RefreshLinuxDesktopEntry updates the user's XDG .desktop entry and MIME
// package when install.sh previously registered this app directory, keeping
// parity with mygo.Updater on Linux.
func RefreshLinuxDesktopEntry(dir, name string) error {
	dir = strings.TrimSpace(dir)
	name = strings.TrimSpace(name)
	if dir == "" || name == "" {
		return nil
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		data = filepath.Join(home, ".local", "share")
	}
	entryPath := filepath.Join(data, "applications", name+".desktop")
	registered, err := os.ReadFile(entryPath)
	if err != nil {
		return nil
	}
	exe := registeredDesktopExec(string(registered))
	if exe == "" || filepath.Base(exe) != name || !samePathStat(exe, filepath.Join(dir, name)) {
		return nil
	}
	dir = filepath.Dir(exe)
	packaged, err := os.ReadFile(filepath.Join(dir, name+".desktop"))
	if err != nil {
		return err
	}
	if entry := formatDesktopEntry(string(packaged), dir, name); entry != string(registered) {
		if err := os.WriteFile(entryPath, []byte(entry), 0o644); err != nil {
			return err
		}
		runDesktopTool("update-desktop-database", filepath.Join(data, "applications"))
	}

	mimePath := filepath.Join(data, "mime", "packages", name+".xml")
	mime, err := os.ReadFile(filepath.Join(dir, name+".xml"))
	old, oldErr := os.ReadFile(mimePath)
	switch {
	case err == nil && (oldErr != nil || !bytes.Equal(mime, old)):
		if err := os.MkdirAll(filepath.Dir(mimePath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(mimePath, mime, 0o644); err != nil {
			return err
		}
	case errors.Is(err, fs.ErrNotExist) && oldErr == nil:
		if err := os.Remove(mimePath); err != nil {
			return err
		}
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	default:
		return nil
	}
	runDesktopTool("update-mime-database", filepath.Join(data, "mime"))
	return nil
}

func formatDesktopEntry(packaged, dir, name string) string {
	icon := dir + "/" + name + ".png"
	_, err := os.Stat(icon)
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimSuffix(packaged, "\n"), "\n") {
		if rest, ok := strings.CutPrefix(line, "Exec="+name); ok && (rest == "" || rest[0] == ' ') {
			line = `Exec="` + dir + "/" + name + `"` + rest
		} else if line == "Icon="+name && err == nil {
			line = "Icon=" + icon
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func registeredDesktopExec(entry string) string {
	for _, line := range strings.Split(entry, "\n") {
		if rest, ok := strings.CutPrefix(line, `Exec="`); ok {
			if exe, _, ok := strings.Cut(rest, `"`); ok && filepath.IsAbs(exe) {
				return exe
			}
		}
	}
	return ""
}

func samePathStat(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

func runDesktopTool(name string, args ...string) {
	if toolPath, err := exec.LookPath(name); err == nil {
		_ = exec.Command(toolPath, args...).Run()
	}
}
