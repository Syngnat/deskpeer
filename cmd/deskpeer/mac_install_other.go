//go:build !darwin

package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"syngnat.top/deskpeer/internal/updatecache"
)

func currentInstallIssue() macInstallIssue {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return classifyMacInstallPath(runtime.GOOS, "", mygo.IsDev(), false)
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil && strings.TrimSpace(real) != "" {
		exe = real
	}
	return classifyMacInstallPath(runtime.GOOS, exe, mygo.IsDev(), updatecache.CanWriteInstallDir(filepath.Dir(exe)))
}

func canMoveMacAppToApplications() bool {
	return false
}

func installMacAppToApplications() (string, error) {
	return "", errors.New("moving to Applications is only supported on macOS")
}
