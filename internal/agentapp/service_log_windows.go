//go:build windows

package agentapp

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/winlock"
)

const (
	serviceAgentLogMaxBytes = 5 << 20 // 5 MiB
	serviceAgentLogSDDL     = "D:P(A;;FA;;;SY)(A;;FA;;;BA)"
)

func isWindowsReparsePoint(path string) bool {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return true
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func applyServiceAgentLogDACL(path string) {
	sd, err := windows.SecurityDescriptorFromString(serviceAgentLogSDDL)
	if err != nil {
		return
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return
	}
	_ = windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
}

// defaultServiceAgentLogPath returns the fixed ProgramData log path used when
// deskpeer-agent runs under DeskPeerService (LocalSystem), because
// ApplySystemSafe intentionally strips user-supplied DESKPEER_LOG_FILE values.
func defaultServiceAgentLogPath() string {
	if !winlock.IsRunningAsSystem() {
		return ""
	}
	programData := strings.TrimSpace(os.Getenv("ProgramData"))
	if programData == "" {
		return ""
	}
	dir := filepath.Join(programData, "DeskPeer")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	if isWindowsReparsePoint(dir) {
		return ""
	}
	logPath := filepath.Join(dir, "service-agent.log")
	if info, err := os.Lstat(logPath); err == nil {
		if info.IsDir() || info.Mode()&os.ModeSymlink != 0 || isWindowsReparsePoint(logPath) {
			return ""
		}
		if info.Size() > serviceAgentLogMaxBytes {
			prev := logPath + ".prev"
			if prevInfo, pErr := os.Lstat(prev); pErr == nil && (prevInfo.Mode()&os.ModeSymlink != 0 || isWindowsReparsePoint(prev)) {
				_ = os.Truncate(logPath, 0)
			} else {
				_ = os.Remove(prev)
				if os.Rename(logPath, prev) != nil {
					_ = os.Truncate(logPath, 0)
				}
			}
		}
	} else if !os.IsNotExist(err) {
		return ""
	}
	return logPath
}

func finalizeServiceAgentLogFile(path string) {
	if winlock.IsRunningAsSystem() && strings.EqualFold(filepath.Base(path), "service-agent.log") {
		applyServiceAgentLogDACL(path)
	}
}
