package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/permission"
	"syngnat.top/deskpeer/internal/winlock"
)

type localHostHealthReason string

const (
	hostHealthOK                    localHostHealthReason = "ok"
	hostHealthWinServiceStopped     localHostHealthReason = "win_service_stopped"
	hostHealthWinServiceOffline     localHostHealthReason = "win_service_offline"
	hostHealthWinServiceAuthExpired localHostHealthReason = "win_service_auth_expired"
	hostHealthWinServiceSyncFailed  localHostHealthReason = "win_service_sync_failed"
	hostHealthManagedAgentError     localHostHealthReason = "managed_agent_error"
	hostHealthManagedAgentOffline   localHostHealthReason = "managed_agent_offline"

	hostHealthGracePeriod = 12 * time.Second
)

type localHostHealthInput struct {
	SignedIn              bool
	GuestMode             bool
	SignalOnline          bool
	SignalPinged          bool
	HostSessionActive     bool
	DevicesLoaded         bool
	LocalTargetFound      bool
	LocalTargetOnline     bool
	LocalTargetName       string
	ManagedRunning        bool
	ManagedErr            string
	WinServiceStatus      winlock.ServiceStatus
	WinServiceBusy        bool
	WinServiceAuthExpired bool
	WinServiceSyncErr     string
	HostHealthBusy        bool
	GOOS                  string
	MacPerms              permission.Report
	GraceElapsed          bool
	LogPath               string
	DismissedReason       localHostHealthReason
	GuideOpen             bool
}

type localHostHealth struct {
	Offline              bool
	BannerVisible        bool
	GuideOpen            bool
	Busy                 bool
	Reason               localHostHealthReason
	Title                string
	Summary              string
	Detail               string
	PrimaryActionLabel   string
	SecondaryActionLabel string
	ShowMacPerms         bool
	LogPath              string
	Steps                []string
}

var (
	openHostLogFolderFn = openFolderInOS
	hostHealthNowFn     = time.Now
)

func evaluateLocalHostHealth(in localHostHealthInput) localHostHealth {
	if !in.SignedIn || in.GuestMode || in.HostSessionActive {
		return localHostHealth{Reason: hostHealthOK, LogPath: in.LogPath}
	}
	// If the PC itself cannot reach the signaling server, do not blame the local host agent.
	if in.SignalPinged && !in.SignalOnline {
		return localHostHealth{Reason: hostHealthOK, LogPath: in.LogPath}
	}
	if in.LocalTargetOnline {
		return localHostHealth{Reason: hostHealthOK, LogPath: in.LogPath}
	}
	if !in.GraceElapsed {
		return localHostHealth{Reason: hostHealthOK, LogPath: in.LogPath}
	}
	if !in.DevicesLoaded &&
		in.WinServiceStatus != winlock.ServiceStopped &&
		!in.WinServiceAuthExpired &&
		strings.TrimSpace(in.WinServiceSyncErr) == "" &&
		strings.TrimSpace(in.ManagedErr) == "" {
		return localHostHealth{Reason: hostHealthOK, LogPath: in.LogPath}
	}

	reason := classifyLocalHostOfflineReason(in)
	if reason == hostHealthOK {
		return localHostHealth{Reason: hostHealthOK, LogPath: in.LogPath}
	}

	out := buildLocalHostHealthCopy(reason, in)
	out.Offline = true
	out.Reason = reason
	out.Busy = in.WinServiceBusy || in.HostHealthBusy
	out.GuideOpen = in.GuideOpen
	out.BannerVisible = in.DismissedReason != reason
	out.LogPath = in.LogPath
	return out
}

func classifyLocalHostOfflineReason(in localHostHealthInput) localHostHealthReason {
	if in.GOOS == "windows" {
		if in.WinServiceStatus == winlock.ServiceStopped && !in.ManagedRunning {
			return hostHealthWinServiceStopped
		}
		if in.WinServiceStatus == winlock.ServiceRunning && !in.LocalTargetOnline {
			if in.WinServiceAuthExpired {
				return hostHealthWinServiceAuthExpired
			}
			if strings.TrimSpace(in.WinServiceSyncErr) != "" {
				return hostHealthWinServiceSyncFailed
			}
			return hostHealthWinServiceOffline
		}
		if !in.LocalTargetOnline && strings.TrimSpace(in.WinServiceSyncErr) != "" {
			return hostHealthWinServiceSyncFailed
		}
	}
	if strings.TrimSpace(in.ManagedErr) != "" {
		return hostHealthManagedAgentError
	}
	return hostHealthManagedAgentOffline
}

func buildLocalHostHealthCopy(reason localHostHealthReason, in localHostHealthInput) localHostHealth {
	missingMacPerms := in.GOOS == "darwin" &&
		((in.MacPerms.ScreenRecording != "" && in.MacPerms.ScreenRecording != permission.StatusGranted) ||
			(in.MacPerms.Accessibility != "" && in.MacPerms.Accessibility != permission.StatusGranted))

	switch reason {
	case hostHealthWinServiceStopped:
		return localHostHealth{
			Title:                "Background host service is stopped",
			Summary:              "DeskPeerService is stopped on this PC, so your phone and other devices will see this computer as offline.",
			Detail:               "You can still control other devices, but incoming connections to this PC require DeskPeerService or the local host agent to run.",
			PrimaryActionLabel:   "Start Service",
			SecondaryActionLabel: "Start Temporarily",
			Steps: []string{
				"Click \"Start Service\" to start DeskPeerService (administrator approval required).",
				"If you prefer not to elevate right now, click \"Start Temporarily\" to bring this PC online in standard user mode.",
				"If the service stops again immediately, check Windows Defender or antivirus quarantine for DeskPeer.exe and deskpeer-service.exe.",
			},
		}
	case hostHealthWinServiceOffline:
		return localHostHealth{
			Title:                "Background host service is offline",
			Summary:              "DeskPeerService is running, but this PC's host agent is not connected to the server. Other devices cannot see this PC online.",
			Detail:               "This usually happens after a token refresh mismatch, antivirus blocking DeskPeer.exe, or a stale service configuration.",
			PrimaryActionLabel:   "Restart Service",
			SecondaryActionLabel: "Refresh Status",
			Steps: []string{
				"Click \"Restart Service\" to re-sync your account session and restart DeskPeerService.",
				"Check antivirus or firewall rules to make sure DeskPeer.exe is allowed to connect outbound.",
				"If it remains offline, click \"Open Log Folder\" and check service-agent.log for the exact error.",
			},
		}
	case hostHealthWinServiceAuthExpired:
		detail := strings.TrimSpace(in.WinServiceSyncErr)
		if detail == "" {
			detail = "DeskPeerService now uses an independent account session. Click Sync Service Session to issue a fresh credential without signing out this window."
		}
		return localHostHealth{
			Title:                "Background service session expired",
			Summary:              "DeskPeerService released its background lock because its saved session expired, so this PC appears offline to other devices.",
			Detail:               detail,
			PrimaryActionLabel:   "Sync Service Session",
			SecondaryActionLabel: "Open Log Folder",
			Steps: []string{
				"Click \"Sync Service Session\" to issue a fresh independent credential for DeskPeerService.",
				"If permission repair is needed, approve the Windows administrator prompt so ProgramData access can be restored.",
				"If the PC stays offline after syncing, click \"Open Log Folder\" and inspect service-agent.log.",
			},
		}
	case hostHealthWinServiceSyncFailed:
		detail := strings.TrimSpace(in.WinServiceSyncErr)
		if detail == "" {
			detail = "Writing or refreshing C:\\ProgramData\\DeskPeer\\service-session.json failed."
		}
		return localHostHealth{
			Title:                "Failed to sync service credentials",
			Summary:              "DeskPeer could not update the Windows background service session file, so DeskPeerService cannot authenticate.",
			Detail:               detail,
			PrimaryActionLabel:   "Sync Service Session",
			SecondaryActionLabel: "Open Log Folder",
			Steps: []string{
				"Click \"Sync Service Session\" to retry credential sync or repair ProgramData permissions.",
				"Make sure antivirus software is not blocking access to ProgramData\\DeskPeer\\service-session.json.",
				"If syncing keeps failing, click \"Open Log Folder\" and check managed-agent.log and service-agent.log.",
			},
		}
	case hostHealthManagedAgentError:
		detail := strings.TrimSpace(in.ManagedErr)
		return localHostHealth{
			Title:                "Local host agent failed to start",
			Summary:              "The background host process exited unexpectedly, so other devices currently see this computer as offline.",
			Detail:               detail,
			PrimaryActionLabel:   "Restart Host Agent",
			SecondaryActionLabel: "Open Log Folder",
			ShowMacPerms:         missingMacPerms,
			Steps: []string{
				"Click \"Restart Host Agent\" to relaunch the background host process.",
				"Verify that deskpeer-agent is not blocked by antivirus software or system security settings.",
				"If the problem persists, open the log folder and inspect managed-agent.log or managed-agent-stderr.log.",
			},
		}
	default:
		summary := "This computer's background host agent is not connected to the server, so other devices will see it as offline."
		steps := []string{
			"Click \"Restart Host Agent\" to reconnect this computer to the signaling server.",
			"Confirm your firewall or proxy allows deskpeer-agent to reach the signaling server.",
			"If this computer stays offline, open the log folder and inspect managed-agent.log.",
		}
		if missingMacPerms {
			summary = "The local host agent is offline and required macOS permissions (Screen Recording / Accessibility) are not fully granted."
			steps = []string{
				"Click \"Check Permissions\" and enable DeskPeer under Screen Recording and Accessibility in System Settings.",
				"Click \"Restart Host Agent\" after granting permissions so this Mac comes online.",
				"If it remains offline, open the log folder and inspect managed-agent.log.",
			}
		}
		return localHostHealth{
			Title:                "Background host agent is offline",
			Summary:              summary,
			Detail:               "Controlling other devices still works normally, while incoming remote control to this computer is unavailable until the host agent reconnects.",
			PrimaryActionLabel:   "Restart Host Agent",
			SecondaryActionLabel: "Open Log Folder",
			ShowMacPerms:         missingMacPerms,
			Steps:                steps,
		}
	}
}

func findLocalTargetStatus(devices []client.Device, isLocal func(client.Device) bool) (found bool, online bool, name string) {
	for _, d := range devices {
		if strings.EqualFold(strings.TrimSpace(d.Role), "controller") || isWoLRelayDevice(d) {
			continue
		}
		if isLocal(d) {
			found = true
			if name == "" {
				name = d.Name
			}
			if d.Online {
				return true, true, d.Name
			}
		}
	}
	return found, false, name
}

func (a *app) localHostLogPath() string {
	if runtime.GOOS == "windows" && (a.winServiceStatus == winlock.ServiceRunning || a.winServiceStatus == winlock.ServiceStopped) {
		return filepath.Join(filepath.Dir(winlock.ServiceConfigPath()), "service-agent.log")
	}
	return managedAgentLogPath()
}

func (a *app) currentLocalHostHealth() localHostHealth {
	if a == nil {
		return localHostHealth{Reason: hostHealthOK}
	}
	found, online, name := findLocalTargetStatus(a.devices, a.isLocalDevice)
	if online && a.hostHealthDismissedFor != "" {
		a.hostHealthDismissedFor = ""
	}
	a.managed.mu.Lock()
	managedRunning := a.managed.cmd != nil
	managedErr := a.managed.err
	a.managed.mu.Unlock()

	graceElapsed := !a.hostHealthSince.IsZero() && hostHealthNowFn().Sub(a.hostHealthSince) >= hostHealthGracePeriod
	return evaluateLocalHostHealth(localHostHealthInput{
		SignedIn:          a.user.ID != "",
		GuestMode:         a.guestMode,
		SignalOnline:      a.signalOnline,
		SignalPinged:      a.signalingPinged.Load(),
		HostSessionActive: a.hostSessionActive,
		DevicesLoaded:     a.devicesLoaded,
		LocalTargetFound:  found,
		LocalTargetOnline: online,
		LocalTargetName:   name,
		ManagedRunning:    managedRunning,
		ManagedErr:        managedErr,
		WinServiceStatus:      a.winServiceStatus,
		WinServiceBusy:        a.winServiceBusy,
		WinServiceAuthExpired: a.getWinServiceAuthExpired(),
		WinServiceSyncErr:     a.getWinServiceSyncErr(),
		HostHealthBusy:        a.hostHealthBusy,
		GOOS:              runtime.GOOS,
		MacPerms:          a.macPermissions,
		GraceElapsed:      graceElapsed,
		LogPath:           a.localHostLogPath(),
		DismissedReason:   a.hostHealthDismissedFor,
		GuideOpen:         a.hostHealthGuideOpen,
	})
}

func (a *app) refreshLocalHostHealthAsync() {
	if a == nil || a.quitting.Load() || runtime.GOOS != "windows" {
		return
	}
	go func() {
		status := winlock.QueryServiceStatus()
		a.refreshWinServiceAuthStatusFromDisk()
		a.update(func() {
			a.winServiceStatus = status
		})
	}()
}

func (a *app) openLocalHostGuide() {
	a.hostHealthGuideOpen = true
	a.refreshLocalHostHealthAsync()
}

func (a *app) closeLocalHostGuide() {
	a.hostHealthGuideOpen = false
}

func (a *app) openMacPermissionsModal() {
	a.showMacPermissions = true
	a.selectNav(navSettings)
}

func (a *app) dismissLocalHostBanner() {
	h := a.currentLocalHostHealth()
	if h.Offline {
		a.hostHealthDismissedFor = h.Reason
	}
}

func (a *app) repairLocalHostPrimary() {
	h := a.currentLocalHostHealth()
	switch h.Reason {
	case hostHealthWinServiceStopped:
		a.hostHealthGuideOpen = false
		a.hostHealthSince = hostHealthNowFn()
		a.enableWindowsService()
		time.AfterFunc(4*time.Second, func() {
			if !a.quitting.Load() {
				a.update(a.requestDeviceRefresh)
			}
		})
	case hostHealthWinServiceOffline, hostHealthWinServiceAuthExpired, hostHealthWinServiceSyncFailed:
		a.hostHealthGuideOpen = false
		a.hostHealthSince = hostHealthNowFn()
		a.repairWindowsServiceSession()
		time.AfterFunc(4*time.Second, func() {
			if !a.quitting.Load() {
				a.update(a.requestDeviceRefresh)
			}
		})
	default:
		a.restartManagedHostAgent()
	}
}

func (a *app) repairLocalHostSecondary() {
	h := a.currentLocalHostHealth()
	switch h.Reason {
	case hostHealthWinServiceStopped:
		a.startLocalHostTemporaryFallback()
	case hostHealthWinServiceOffline:
		a.refreshLocalHostHealthAsync()
		a.requestDeviceRefresh()
		a.showToast(tr("Refreshing host service status…"), badgeNeutral)
	default:
		a.openLocalHostLogFolder()
	}
}

func (a *app) startLocalHostTemporaryFallback() {
	if a.hostHealthBusy {
		return
	}
	a.hostHealthGuideOpen = false
	a.hostHealthSince = hostHealthNowFn()
	a.restartManagedHostAgent()
}

func (a *app) restartManagedHostAgent() {
	if a.hostHealthBusy || a.quitting.Load() {
		return
	}
	a.hostHealthBusy = true
	a.hostHealthSince = hostHealthNowFn()
	a.hostHealthDismissedFor = ""
	a.showToast(tr("Restarting local host agent…"), badgeNeutral)
	go func() {
		a.stopManagedAgentAndWait()
		a.update(func() {
			a.hostHealthBusy = false
			a.refreshLocalAgentState()
			a.startManagedAgentWithReplaceMode("force")
		})
		time.Sleep(3 * time.Second)
		if !a.quitting.Load() {
			a.update(a.requestDeviceRefresh)
		}
	}()
}

func (a *app) openLocalHostLogFolder() {
	logPath := a.localHostLogPath()
	dir := filepath.Dir(logPath)
	if dir == "" || dir == "." {
		a.showToast(tr("Log directory is unavailable"), badgeDanger)
		return
	}
	_ = os.MkdirAll(dir, 0o700)
	if err := openHostLogFolderFn(dir); err != nil {
		a.showToast(fmt.Sprintf("%s: %v", tr("Could not open log folder"), err), badgeDanger)
		return
	}
	a.showToast(tr("Opened host log folder"), badgeSuccess)
}

func openFolderInOS(dir string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", dir).Start()
	case "windows":
		return exec.Command("explorer.exe", dir).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
}
