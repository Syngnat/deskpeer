//go:build !windows

package filetransfer

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

func movePathToOSTrash(absPath, homeDir string) error {
	if strings.TrimSpace(homeDir) == "" {
		homeDir, _ = os.UserHomeDir()
	}
	if strings.TrimSpace(homeDir) == "" {
		return errors.New("home directory unavailable for trash")
	}
	var trashDir string
	if runtime.GOOS == "darwin" {
		trashDir = filepath.Join(homeDir, ".Trash")
	} else {
		trashDir = filepath.Join(homeDir, ".local", "share", "Trash", "files")
	}
	if err := os.MkdirAll(trashDir, 0o700); err != nil {
		return err
	}
	base := filepath.Base(absPath)
	dst := filepath.Join(trashDir, base)
	if _, err := os.Lstat(dst); err == nil {
		dst = filepath.Join(trashDir, fmt.Sprintf("%s-%d", base, time.Now().UTC().UnixNano()))
	}
	if err := os.Rename(absPath, dst); err != nil {
		if !errors.Is(err, syscall.EXDEV) {
			return err
		}
		if cErr := copyPathToTrashCrossDevice(absPath, dst); cErr != nil {
			_ = os.RemoveAll(dst)
			return cErr
		}
		return os.RemoveAll(absPath)
	}
	return nil
}

func copyPathToTrashCrossDevice(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errors.New("refusing to copy symlink into trash")
	}
	if !info.IsDir() {
		return copyFileNoFollow(src, dst, info.Mode().Perm())
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return errors.New("refusing to copy symlink inside directory into trash")
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := dst
		if rel != "." {
			target = filepath.Join(dst, rel)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		return copyFileNoFollow(p, target, fi.Mode().Perm())
	})
}

func copyFileNoFollow(src, dst string, perm fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
