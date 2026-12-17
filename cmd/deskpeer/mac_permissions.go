package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/autostart"
	"syngnat.top/deskpeer/internal/permission"
)

func (a *app) loadMacPermissionReport() {
	if runtime.GOOS != "darwin" {
		return
	}
	staleWarning := staleDevMacAgentWarning()
	report, err := permission.ReadReport(permission.StatusPath())
	if err != nil {
		if !os.IsNotExist(err) {
			a.update(func() {
				a.macPermissionsErr = err.Error()
			})
		} else if staleWarning != "" {
			a.update(func() {
				a.macPermissionsErr = tr(staleWarning)
			})
		}
		return
	}
	a.update(func() {
		a.macPermissions = report
		a.macPermissionsErr = ""
		if staleWarning != "" {
			a.macPermissionsErr = tr(staleWarning)
		}
		a.macPermissionsLoaded = true
	})
}

var openMacPermissionSettings = permission.OpenSettings

func missingMacSettingsTarget(report permission.Report) (permission.Kind, string) {
	if macScreenStatus(report) != permission.StatusGranted {
		return permission.KindScreenRecording, "Opened Screen Recording settings. Enable DeskPeer, then click Check again."
	}
	if macInputStatus(report) != permission.StatusGranted {
		return permission.KindAccessibility, "Opened Accessibility settings. Enable DeskPeer, then click Check again."
	}
	if report.InputMonitoring != permission.StatusGranted {
		return permission.KindInputMonitoring, "Opened Input Monitoring settings. Enable DeskPeer, then click Check again."
	}
	if report.FullDiskAccess != permission.StatusGranted {
		return permission.KindFullDiskAccess, "macOS has no system popup for Full Disk Access. Opened System Settings so you can enable DeskPeer manually."
	}
	return "", ""
}

func (a *app) checkMacPermissions(request bool) {
	if runtime.GOOS != "darwin" || a.macPermissionsBusy {
		return
	}
	if a.macLaunchHost != "" {
		a.macPermissionsErr = tr("Relaunch DeskPeer from Finder before checking macOS permissions.")
		return
	}
	executable, err := managedAgentExecutable()
	if err != nil {
		a.macPermissionsErr = err.Error()
		return
	}
	probePath, err := newPermissionProbePath()
	if err != nil {
		a.macPermissionsErr = err.Error()
		return
	}
	a.macPermissionsBusy = true
	a.macPermissionsErr = ""
	go func() {
		defer os.Remove(probePath)
		timeout := 10 * time.Second
		if request {
			timeout = 60 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		args := permissionDoctorCommandArgs(executable, request, probePath)
		command := exec.CommandContext(ctx, executable, args...)
		command.Env = append(os.Environ(), "DESKPEER_PARENT_BUNDLE_ID="+permission.BundleIdentifier())
		output, commandErr := command.CombinedOutput()
		report, reportErr := permission.ReadReport(probePath)
		message := ""
		if reportErr != nil {
			message = strings.TrimSpace(string(output))
			if message == "" && commandErr != nil {
				message = commandErr.Error()
			}
			if message == "" {
				message = reportErr.Error()
			}
		}
		a.update(func() {
			a.macPermissionsBusy = false
			staleWarning := staleDevMacAgentWarning()
			if reportErr == nil {
				a.macPermissions = report
				a.macPermissionsLoaded = true
				a.macPermissionsErr = ""
				if staleWarning != "" {
					a.macPermissionsErr = tr(staleWarning)
				}
				_ = permission.WriteReport(permission.StatusPath(), report)
				if request {
					if kind, hint := missingMacSettingsTarget(report); kind != "" {
						_ = openMacPermissionSettings(kind)
						a.showToast(tr(hint), badgeAccent)
					}
				}
				return
			}
			a.macPermissionsErr = message
		})
		if reportErr == nil && macPermissionReportReady(report) {
			a.update(func() {
				a.restartManagedAgent()
			})
		}
	}()
}

func permissionDoctorArgs(request bool, statusPath string) []string {
	args := []string{"doctor", "--json", "--capture=true", "--input=false", "--write-status", statusPath}
	if request {
		args = []string{"doctor", "--request", "--repair", "--json", "--capture=true", "--input=false", "--write-status", statusPath}
	}
	return args
}

func permissionDoctorCommandArgs(executable string, request bool, statusPath string) []string {
	args := permissionDoctorArgs(request, statusPath)
	if autostart.IsEmbeddedAgentExecutable(executable) {
		return append([]string{"--agent"}, args...)
	}
	return args
}

func newPermissionProbePath() (string, error) {
	statusPath := permission.StatusPath()
	if statusPath == "" {
		return "", fmt.Errorf("macOS permission report path is unavailable")
	}
	dir := filepath.Dir(statusPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create permission report directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".permission-probe-*.json")
	if err != nil {
		return "", fmt.Errorf("create permission probe: %w", err)
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close permission probe: %w", err)
	}
	if err := os.Remove(path); err != nil {
		return "", fmt.Errorf("prepare permission probe: %w", err)
	}
	return path, nil
}

func macPermissionStatusLabel(status permission.Status) string {
	switch status {
	case permission.StatusGranted:
		return "Granted"
	case permission.StatusDenied:
		return "Not granted"
	case permission.StatusNotDetermined:
		return "Not requested"
	case permission.StatusRestricted:
		return "Restricted"
	case permission.StatusUnsupported:
		return "Unavailable"
	default:
		return "Unknown"
	}
}

func (a *app) macPermissionsReady() bool {
	return a.macLaunchHost == "" &&
		a.macPermissionsLoaded &&
		macPermissionReportReady(a.macPermissions)
}

func (a *app) macScreenStatus() permission.Status {
	return macScreenStatus(a.macPermissions)
}

func (a *app) macInputStatus() permission.Status {
	return macInputStatus(a.macPermissions)
}

func macPermissionReportReady(report permission.Report) bool {
	return macScreenStatus(report) == permission.StatusGranted &&
		macInputStatus(report) == permission.StatusGranted
}

func macScreenStatus(report permission.Report) permission.Status {
	if report.CaptureOK || strings.TrimSpace(report.CaptureError) != "" {
		if report.CaptureOK {
			return permission.StatusGranted
		}
		return permission.StatusDenied
	}
	return report.ScreenRecording
}

func macInputStatus(report permission.Report) permission.Status {
	if report.InputOK || strings.TrimSpace(report.InputError) != "" {
		if report.InputOK {
			return permission.StatusGranted
		}
		return permission.StatusDenied
	}
	return report.Accessibility
}

func macTerminalLaunchHost(bundleID, cfBundleID, termProgram string) string {
	host := strings.TrimSpace(cfBundleID)
	current := strings.TrimSpace(bundleID)
	if host != "" {
		if current != "" && host == current {
			return ""
		}
		return host
	}
	return strings.TrimSpace(termProgram)
}

func shouldRelaunchMacAppFromFinder(launchHost string, isDev, alreadyRelaunched bool, relaunchEnv string) bool {
	if strings.TrimSpace(launchHost) == "" || alreadyRelaunched {
		return false
	}
	if !isDev {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(relaunchEnv)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
