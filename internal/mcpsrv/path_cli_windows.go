//go:build windows

package mcpsrv

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	wmSettingChange  = 0x001A
	hwndBroadcast    = 0xFFFF
	smtoAbortIfHung  = 0x0002
)

var (
	modUser32PathCLI         = syscall.NewLazyDLL("user32.dll")
	procSendMessageTimeoutW  = modUser32PathCLI.NewProc("SendMessageTimeoutW")
)

// EnsureCLIOnPath registers the current DeskPeer.exe install directory at the
// end of HKCU\Environment\Path (no admin/UAC required and zero extra binaries)
// so `"command": "deskpeer", "args": ["--mcp"]` resolves natively on Windows.
func EnsureCLIOnPath(opts PathCLIOptions) (PathCLIStatus, error) {
	pathCLIMu.Lock()
	defer pathCLIMu.Unlock()

	opts, explicitExe := resolvePathCLIOptions(opts)
	status := PathCLIStatus{
		Command:   PortableCommandName,
		TargetExe: opts.Executable,
	}
	if strings.TrimSpace(opts.Executable) == "" {
		return status, nil
	}
	if !explicitExe && isEphemeralOrDevExecutable(opts.Executable) {
		return status, nil
	}
	if !strings.EqualFold(filepath.Base(opts.Executable), "DeskPeer.exe") {
		return status, nil
	}
	targetDir := filepath.Dir(opts.Executable)
	if strings.TrimSpace(targetDir) == "" {
		return status, nil
	}

	prevDir := readCLIPathMarker(opts.ConfigDir)
	existing, valType, err := readWindowsUserPathReg()
	if err != nil {
		return status, err
	}
	updated, changed := mergeWindowsUserPath(existing, targetDir, prevDir)
	if changed {
		if err := writeWindowsUserPathReg(updated, valType); err != nil {
			return status, err
		}
		broadcastEnvironmentChange()
		status.Changed = true
	}
	writeCLIPathMarker(opts.ConfigDir, targetDir)
	appendDirToProcessPath(targetDir)

	status.Available = true
	status.InstalledPath = opts.Executable
	status.LinkedPaths = []string{targetDir}
	return status, nil
}

// InspectCLIOnPath checks whether DeskPeer.exe's install directory is present
// in HKCU\Environment\Path or the current process PATH.
func InspectCLIOnPath(opts PathCLIOptions) PathCLIStatus {
	opts, _ = resolvePathCLIOptions(opts)
	status := PathCLIStatus{
		Command:   PortableCommandName,
		TargetExe: opts.Executable,
	}
	if opts.MatchAnyDeskPeer && strings.TrimSpace(opts.Executable) == "" {
		if foundDir, foundExe, ok := findDeskPeerExeInWindowsPaths(os.Getenv("PATH"), readWindowsUserPathRegValue()); ok {
			status.Available = true
			status.TargetExe = foundExe
			status.InstalledPath = foundExe
			status.LinkedPaths = []string{foundDir}
		}
		return status
	}
	if strings.TrimSpace(opts.Executable) == "" {
		return status
	}
	if !strings.EqualFold(filepath.Base(opts.Executable), "DeskPeer.exe") {
		return status
	}
	targetDir := filepath.Dir(opts.Executable)
	if windowsPathContainsDir(os.Getenv("PATH"), targetDir) {
		status.Available = true
		status.InstalledPath = opts.Executable
		status.LinkedPaths = []string{targetDir}
		return status
	}
	if regPath, _, err := readWindowsUserPathReg(); err == nil && windowsPathContainsDir(regPath, targetDir) {
		status.Available = true
		status.InstalledPath = opts.Executable
		status.LinkedPaths = []string{targetDir}
	}
	return status
}

func readWindowsUserPathRegValue() string {
	val, _, err := readWindowsUserPathReg()
	if err != nil {
		return ""
	}
	return val
}

func findDeskPeerExeInWindowsPaths(pathEnvs ...string) (string, string, bool) {
	expand := func(s string) string {
		if expanded, err := registry.ExpandString(s); err == nil {
			return expanded
		}
		return s
	}
	return findDeskPeerExeInPathList(expand, fileExists, pathEnvs...)
}

// RemoveCLIFromPath removes DeskPeer's install directory from HKCU\Environment\Path
// (called during Windows uninstallation).
func RemoveCLIFromPath(opts PathCLIOptions) (bool, error) {
	pathCLIMu.Lock()
	defer pathCLIMu.Unlock()

	opts, explicitExe := resolvePathCLIOptions(opts)
	if !explicitExe && isEphemeralOrDevExecutable(opts.Executable) {
		return false, nil
	}
	targetDir := ""
	if strings.TrimSpace(opts.Executable) != "" {
		targetDir = filepath.Dir(opts.Executable)
	}
	prevDir := readCLIPathMarker(opts.ConfigDir)
	if targetDir == "" && prevDir == "" {
		return false, nil
	}
	existing, valType, err := readWindowsUserPathReg()
	if err != nil {
		return false, err
	}
	updated, changed := removeWindowsUserPath(existing, targetDir, prevDir)
	if changed {
		if err := writeWindowsUserPathReg(updated, valType); err != nil {
			return false, err
		}
		broadcastEnvironmentChange()
	}
	if marker := cliPathMarkerFile(opts.ConfigDir); marker != "" {
		_ = os.Remove(marker)
	}
	return changed, nil
}

func readWindowsUserPathReg() (string, uint32, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", registry.EXPAND_SZ, nil
		}
		return "", registry.EXPAND_SZ, err
	}
	defer k.Close()

	val, valType, err := k.GetStringValue("Path")
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", registry.EXPAND_SZ, nil
		}
		return "", registry.EXPAND_SZ, err
	}
	if valType != registry.SZ && valType != registry.EXPAND_SZ {
		valType = registry.EXPAND_SZ
	}
	return val, valType, nil
}

func writeWindowsUserPathReg(val string, valType uint32) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Environment`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if valType == registry.SZ {
		return k.SetStringValue("Path", val)
	}
	return k.SetExpandStringValue("Path", val)
}

func broadcastEnvironmentChange() {
	envPtr, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	_, _, _ = procSendMessageTimeoutW.Call(
		hwndBroadcast,
		wmSettingChange,
		0,
		uintptr(unsafe.Pointer(envPtr)),
		smtoAbortIfHung,
		2000,
		uintptr(unsafe.Pointer(&result)),
	)
}

func appendDirToProcessPath(dir string) {
	cur := os.Getenv("PATH")
	if windowsPathContainsDir(cur, dir) {
		return
	}
	if strings.TrimSpace(cur) == "" {
		_ = os.Setenv("PATH", dir)
		return
	}
	_ = os.Setenv("PATH", cur+";"+dir)
}

func readCLIPathMarker(configDir string) string {
	marker := cliPathMarkerFile(configDir)
	if marker == "" {
		return ""
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func writeCLIPathMarker(configDir, dir string) {
	marker := cliPathMarkerFile(configDir)
	if marker == "" || strings.TrimSpace(dir) == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(marker), 0o700)
	_ = atomicWriteFile(marker, []byte(strings.TrimSpace(dir)+"\n"), 0o600)
}
