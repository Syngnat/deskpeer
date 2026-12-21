//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"syngnat.top/deskpeer/internal/agentcfg"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/permission"
	"syngnat.top/deskpeer/internal/sessionstore"
	"syngnat.top/deskpeer/internal/winlock"
)

func (a *app) loadWindowsServiceSession() (sessionstore.Session, bool) {
	// Read C:\ProgramData\DeskPeer\service-session.json even while DeskPeerService
	// is START_PENDING, stopped, or mid-upgrade after an overwrite install: the
	// service rotates its refresh token periodically; when it is independent,
	// Desktop falls back to it only if Desktop's own session chain is lost/invalid.
	sess, err := sessionstore.LoadSession(serviceSessionPathFn())
	if err != nil || sess.RefreshToken == "" {
		return sessionstore.Session{}, false
	}
	return sess, true
}

func (a *app) clearWindowsServiceSession() {
	_ = sessionstore.Clear(serviceSessionPathFn())
	_ = winlock.ClearServiceAuthStatus(serviceAuthStatusPathFn())
	if !isWindowsServiceProcessRunningFn(a) && !a.isWindowsServiceRunning() {
		return
	}
	baseURL := ""
	if c := a.apiClient(); c != nil {
		baseURL = c.BaseURL()
	}
	go func() {
		if err := a.syncWindowsServiceConfigWithoutSession(baseURL, true); err != nil {
			log.Printf("clear windows service session config: %v", err)
		}
	}()
}

func windowsServiceConfigNeedsAccountSync(baseURL string) bool {
	data, err := os.ReadFile(winlock.ServiceConfigPath())
	return serviceConfigDataNeedsAccountSync(data, err, baseURL)
}

func (a *app) syncWindowsServiceSession(saved sessionstore.Session) {
	a.syncWindowsServiceSessionWithForce(saved, false)
}

func (a *app) syncWindowsServiceSessionWithForce(saved sessionstore.Session, force bool) {
	if !isWindowsServiceProcessRunningFn(a) || saved.RefreshToken == "" {
		return
	}
	// Do NOT block behind windowsServiceMatchesCurrentInstall(): even when an
	// unprivileged GUI cannot query full SCM config or a parallel install path
	// differs, the running service reads service-session.json and needs an
	// independent session whenever one is missing or marked auth-expired.
	// Callers holding a.refreshMu arrive here via persistSession(), so disable
	// allowDesktopRefresh to preserve lock ordering.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	fallbackNeeded := false
	if err := a.ensureWindowsServiceSession(ctx, saved, force, false); err != nil {
		log.Printf("sync service session: %v", err)
		fallbackNeeded = true
	}
	baseURL := ""
	if c := a.apiClient(); c != nil {
		baseURL = c.BaseURL()
	}
	if !fallbackNeeded && windowsServiceConfigNeedsAccountSync(baseURL) {
		if err := a.syncWindowsServiceConfigWithoutSession(baseURL, false); err != nil {
			log.Printf("sync windows service config: %v", err)
			a.setWinServiceSyncErr(err)
			fallbackNeeded = true
		}
	}
	matchedInstall := a.isWindowsServiceRunning()
	a.update(func() {
		if a.user.ID == "" {
			return
		}
		if fallbackNeeded {
			a.startManagedAgentWithReplaceMode("stale")
			return
		}
		if matchedInstall && !a.hostSessionActive && a.hasRunningUserManagedAgent() {
			a.stopUserManagedAgentForServiceDefer()
		}
	})
}

func (a *app) windowsServiceMatchesCurrentInstall() bool {
	svcCfg, err := winlock.QueryServiceBinaryConfig()
	if err != nil {
		log.Printf("query windows service config (%v); falling back to managed agent", err)
		return false
	}
	agentExe, err := managedAgentExecutable()
	if err != nil {
		agentExe = ""
	}
	if !serviceBinaryConfigMatchesCurrentInstall(svcCfg, nil, agentExe, winlock.ServiceConfigPath()) {
		log.Printf("DeskPeerService points to stale target (agent=%q config=%q); falling back to managed agent", svcCfg.AgentPath, svcCfg.ConfigPath)
		return false
	}
	return true
}

func (a *app) isWindowsServiceRunning() bool {
	return winlock.IsServiceRunning() && a.windowsServiceMatchesCurrentInstall()
}

func (a *app) refreshWindowsServiceStatus() winlock.ServiceStatus {
	status := winlock.QueryServiceStatus()
	a.winServiceStatus = status
	return status
}

func windowsServiceExecutable() (string, error) {
	var candidates []string
	platformDir := runtime.GOOS + "-" + runtime.GOARCH
	if path := strings.TrimSpace(os.Getenv("DESKPEER_SERVICE_EXE")); path != "" {
		candidates = append(candidates, path)
	}
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil && strings.TrimSpace(dir) != "" {
		candidates = append(candidates,
			filepath.Join(dir, "deskpeer-service.exe"),
			filepath.Join(dir, "windows-amd64", "deskpeer-service.exe"),
		)
	}
	if executable, err := os.Executable(); err == nil {
		dir := filepath.Dir(executable)
		candidates = append(candidates,
			filepath.Join(dir, "deskpeer-service.exe"),
			filepath.Join(dir, "..", "Resources", "deskpeer-service.exe"),
		)
	}
	if appIsDev() {
		if cwd, err := os.Getwd(); err == nil {
			candidates = append(candidates,
				filepath.Join(cwd, "resources", platformDir, "deskpeer-service.exe"),
				filepath.Join(cwd, "resources", "windows-amd64", "deskpeer-service.exe"),
				filepath.Join(cwd, "build", platformDir, "deskpeer-service.exe"),
				filepath.Join(cwd, "build", "windows-amd64", "deskpeer-service.exe"),
			)
		}
	}
	seen := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		candidate = filepath.Clean(candidate)
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("deskpeer-service.exe is missing from the DeskPeer package")
}

func (a *app) syncWindowsServiceConfigIfRunning() {
	if !isWindowsServiceProcessRunningFn(a) && !a.isWindowsServiceRunning() {
		return
	}
	baseURL := ""
	if c := a.apiClient(); c != nil {
		baseURL = c.BaseURL()
	}
	shareOnly := a.user.ID == ""
	go func() {
		if err := a.syncWindowsServiceConfig(baseURL, shareOnly); err != nil {
			log.Printf("sync windows service config: %v", err)
			if !shareOnly {
				a.refreshLocalHostHealthAsync()
			}
			return
		}
		if !shareOnly {
			matchedInstall := a.isWindowsServiceRunning()
			a.update(func() {
				if matchedInstall && a.user.ID != "" && !a.hostSessionActive && a.hasRunningUserManagedAgent() {
					a.stopUserManagedAgentForServiceDefer()
				}
			})
			a.refreshLocalHostHealthAsync()
		}
	}()
}

func (a *app) syncWindowsServiceConfig(baseURL string, shareOnly bool) error {
	return a.syncWindowsServiceConfigWithForce(baseURL, shareOnly, false)
}

func (a *app) syncWindowsServiceConfigWithForce(baseURL string, shareOnly bool, force bool) error {
	if !shareOnly {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := a.ensureWindowsServiceSession(ctx, sessionstore.Session{}, force, true)
		cancel()
		if err != nil {
			return err
		}
	} else {
		if existingSvcSess, err := sessionstore.LoadSession(serviceSessionPathFn()); shouldPreserveExistingServiceSession(shareOnly, err == nil && existingSvcSess.RefreshToken != "") {
			return nil
		}
	}
	if err := a.syncWindowsServiceConfigWithoutSession(baseURL, shareOnly); err != nil {
		if !shareOnly {
			a.setWinServiceSyncErr(err)
		}
		return err
	}
	return nil
}

func (a *app) syncWindowsServiceConfigWithoutSession(baseURL string, shareOnly bool) error {
	baseURL = effectiveServerURL(baseURL)
	downloadDir := sessionDownloadDir()
	envMap := map[string]string{
		"DESKPEER_URL":                        baseURL,
		"DESKPEER_DPAPI_SCOPE":                "machine",
		"DESKPEER_SESSION_PATH":               serviceSessionPathFn(),
		"DESKPEER_IDENTITY_PATH":              managedAgentIdentityPath(),
		"DESKPEER_GUEST_CODE_PATH":            managedAgentGuestCodePath(),
		"DESKPEER_UNATTENDED_PATH":            unattendedStatePath(),
		"DESKPEER_DOWNLOAD_DIR":               downloadDir,
		"DESKPEER_HOST_SESSION_PATH":          hostsession.StatePath(),
		"DESKPEER_HOST_SESSION_COMMAND_PATH":  hostsession.CommandPath(),
		"DESKPEER_HOST_APPROVAL_PATH":         hostsession.ApprovalStatePath(),
		"DESKPEER_HOST_APPROVAL_COMMAND_PATH": hostsession.ApprovalCommandPath(),
		"DESKPEER_HOST_POLICY_PATH":           hostsession.PolicyPath(),
		"DESKPEER_PERMISSION_STATUS_PATH":     permission.StatusPath(),
		"DESKPEER_UNLOCK_CRED_PATH":           winlock.CredentialPath(),
		"DESKPEER_DEVICE_NAME":                managedTargetDeviceName(),
		"DESKPEER_REPLACE_LOCK_MODE":          windowsServiceReplaceLockMode(shareOnly),
	}
	if shareOnly {
		if existingSvcSess, err := sessionstore.LoadSession(serviceSessionPathFn()); shouldPreserveExistingServiceSession(shareOnly, err == nil && existingSvcSess.RefreshToken != "") {
			return nil
		}
		envMap["DESKPEER_SHARE_ONLY"] = "1"
	}

	cfg := agentcfg.Config{
		URL:            baseURL,
		DeviceName:     managedTargetDeviceName(),
		DownloadDir:    downloadDir,
		UnattendedPath: unattendedStatePath(),
		ForceTurn:      envFlag("DESKPEER_FORCE_TURN"),
		Env:            envMap,
	}
	cfgPath := winlock.ServiceConfigPath()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := writeFileIfChanged(cfgPath, data); err != nil {
		return fmt.Errorf("write service config: %w", err)
	}
	return nil
}

func (a *app) enableWindowsService() {
	a.enableWindowsServiceWithMode(false)
}

func (a *app) enableWindowsServiceWithMode(autoTriggered bool) {
	if a.winServiceBusy {
		return
	}
	a.winServiceBusy = true
	baseURL := a.client.BaseURL()
	shareOnly := a.user.ID == ""
	go func() {
		serviceExe, installErr := windowsServiceExecutable()
		var agentExe string
		if installErr == nil {
			agentExe, installErr = managedAgentExecutable()
		}
		var postSyncErr error
		if installErr == nil {
			a.stopManagedAgentAndWait()
			preSyncErr := a.syncWindowsServiceConfigWithForce(baseURL, shareOnly, !shareOnly)
			installErr = winlock.InstallServiceElevated(serviceExe, agentExe, winlock.ServiceConfigPath(), winlock.CurrentUserSIDString())
			if installErr == nil {
				// Always re-sync after InstallServiceElevated because healing
				// ProgramData\DeskPeer DACLs can allow writing service-session.json
				// and switch winlock.CredentialPath() from %AppData% to ProgramData.
				// Only force minting again if pre-install sync failed (e.g. DACL denied).
				postSyncErr = a.syncWindowsServiceConfigWithForce(baseURL, shareOnly, !shareOnly && preSyncErr != nil)
			}
		}
		a.refreshWinServiceAuthStatusFromDisk()
		status := queryWindowsServiceStatusFn(a)
		credOK := winlock.HasCredential(winlock.CredentialPath())
		a.handleWindowsServiceEnableResult(autoTriggered, status, installErr, postSyncErr, credOK)
		a.refreshLocalHostHealthAsync()
	}()
}

func (a *app) repairWindowsServiceSession() {
	if a.winServiceBusy {
		return
	}
	a.winServiceBusy = true
	baseURL := ""
	if c := a.apiClient(); c != nil {
		baseURL = c.BaseURL()
	}
	shareOnly := a.user.ID == ""
	go func() {
		var err error
		if isWindowsServiceProcessRunningFn(a) {
			err = a.syncWindowsServiceConfigWithForce(baseURL, shareOnly, !shareOnly)
		} else {
			err = errors.New("windows service is not running")
		}
		if err != nil && (!isWindowsServiceProcessRunningFn(a) || errors.Is(err, os.ErrPermission) || strings.Contains(strings.ToLower(err.Error()), "access is denied")) {
			a.update(func() {
				a.winServiceBusy = false
				a.enableWindowsService()
			})
			return
		}
		if err != nil {
			a.setWinServiceSyncErr(err)
		} else {
			a.setWinServiceSyncErr(nil)
		}
		a.refreshWinServiceAuthStatusFromDisk()
		status := winlock.QueryServiceStatus()
		credOK := winlock.HasCredential(winlock.CredentialPath())
		a.update(func() {
			a.winServiceBusy = false
			a.winServiceStatus = status
			a.unlockCredConfigured = credOK
			if err != nil {
				a.showToast(readableError(err), badgeDanger)
				a.startManagedAgentWithReplaceMode("stale")
			} else {
				a.showToast(tr("Synced DeskPeer System Service credentials"), badgeSuccess)
			}
		})
		a.refreshLocalHostHealthAsync()
	}()
}

func (a *app) uninstallWindowsService() {
	if a.winServiceBusy {
		return
	}
	a.winServiceBusy = true
	go func() {
		serviceExe, err := windowsServiceExecutable()
		if err == nil {
			err = winlock.UninstallServiceElevated(serviceExe)
		}
		status := winlock.QueryServiceStatus()
		a.update(func() {
			a.winServiceBusy = false
			a.winServiceStatus = status
			if err != nil {
				a.showToast(readableError(err), badgeDanger)
				return
			}
			a.winServiceMatchesInstall = false
			a.winServiceAutoRecoverAttempted.Store(true)
			a.syncTrayHealthToolTip()
			a.showToast(tr("DeskPeer System Service removed"), badgeNeutral)
			a.startManagedAgentWithReplaceMode("force")
		})
	}()
}

func (a *app) stopWindowsService() error {
	if !winlock.IsServiceRunning() {
		return nil
	}
	if err := winlock.StopService(); err == nil {
		if !winlock.IsServiceRunning() {
			return nil
		}
	}
	serviceExe, err := windowsServiceExecutable()
	if err != nil {
		return err
	}
	if err := winlock.StopServiceElevated(serviceExe); err != nil {
		return err
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !winlock.IsServiceRunning() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	if winlock.IsServiceRunning() {
		return errors.New("DeskPeer System Service is still running")
	}
	return nil
}
