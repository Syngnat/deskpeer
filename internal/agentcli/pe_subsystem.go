package agentcli

import (
	"debug/pe"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const (
	peSubsystemWindowsGUI = 2 // IMAGE_SUBSYSTEM_WINDOWS_GUI
	peSubsystemWindowsCUI = 3 // IMAGE_SUBSYSTEM_WINDOWS_CUI

	windowsGUIBinaryProbeReason = "Windows GUI app is not a CLI executable"
)

var (
	// ErrWindowsGUIBinary reports that a Windows PE executable targets
	// IMAGE_SUBSYSTEM_WINDOWS_GUI (2) and therefore must never be probed or
	// launched as a CLI tool.
	ErrWindowsGUIBinary = errors.New(windowsGUIBinaryProbeReason)

	// ErrWindowsUNCExecutable reports that a Windows executable path points to
	// a network share / UNC / device path, which must not be opened or probed
	// automatically (prevents outbound SMB/Net-NTLMv2 auth and indefinite hangs).
	ErrWindowsUNCExecutable = errors.New("Windows network/UNC executable paths are not supported")
)

func isWindowsUNCPath(raw string) bool {
	trimmed := stripWindowsVerbatimPrefix(strings.TrimSpace(raw))
	if trimmed == "" {
		return false
	}
	slashed := strings.ReplaceAll(trimmed, `\`, "/")
	return strings.HasPrefix(slashed, "//")
}

// inspectWindowsPEExecutable inspects the PE OptionalHeader.Subsystem of path
// (when it is a local .exe/.com file on disk) and reports whether it targets
// IMAGE_SUBSYSTEM_WINDOWS_GUI (2).
//
// Probing a Windows GUI desktop application (such as OpenCode Desktop at
// %LOCALAPPDATA%\Programs\OpenCode\OpenCode.exe, Kiro.exe, or Claude.exe) with
// `--version` ignores CREATE_NO_WINDOW, wakes up the desktop GUI window, blocks
// until versionProbeTimeout, and then kills it.
//
// Security/fail-closed guarantees:
//   - UNC / network share paths are rejected before os.Open so inspection never
//     initiates outbound SMB/Net-NTLMv2 traffic or blocks without timeout.
//   - Impersonation failures or non-ENOENT open errors fail closed (err != nil)
//     so callers do not blindly execute an unverified .exe/.com.
//   - Non-existent paths and non-PE files (scripts/mocks) return (false, nil).
func inspectWindowsPEExecutable(path string) (bool, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return false, nil
	}
	if isWindowsUNCPath(trimmed) {
		return false, ErrWindowsUNCExecutable
	}
	ext := strings.ToLower(filepath.Ext(trimmed))
	if ext != ".exe" && ext != ".com" {
		return false, nil
	}
	var isGUI bool
	err := withConsoleUserImpersonation(func() error {
		f, openErr := os.Open(trimmed)
		if openErr != nil {
			if errors.Is(openErr, os.ErrNotExist) {
				return nil
			}
			return openErr
		}
		defer f.Close()
		pf, peErr := pe.NewFile(f)
		if peErr != nil {
			return nil
		}
		defer pf.Close()
		switch hdr := pf.OptionalHeader.(type) {
		case *pe.OptionalHeader32:
			isGUI = hdr.Subsystem == peSubsystemWindowsGUI
		case *pe.OptionalHeader64:
			isGUI = hdr.Subsystem == peSubsystemWindowsGUI
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return isGUI, nil
}

func isWindowsGUISubsystemExecutable(path string) bool {
	isGUI, err := inspectWindowsPEExecutable(path)
	return err == nil && isGUI
}

func validateWindowsLaunchExecutable(path string) error {
	isGUI, err := inspectWindowsPEExecutable(path)
	if err != nil {
		return err
	}
	if isGUI {
		return ErrWindowsGUIBinary
	}
	return nil
}

// validateWindowsCandidateExecutable unwraps standard npm .cmd/.bat shims (if
// applicable) and validates that the actual target executable is neither a UNC
// path nor an IMAGE_SUBSYSTEM_WINDOWS_GUI desktop application.
func validateWindowsCandidateExecutable(path string, searchDirs []string) error {
	target := path
	if isWindowsBatchExt(path) {
		resolvedExe, _, err := ResolveWindowsNpmShim(path, searchDirs)
		if err != nil {
			return err
		}
		target = resolvedExe
	}
	return validateWindowsLaunchExecutable(target)
}
