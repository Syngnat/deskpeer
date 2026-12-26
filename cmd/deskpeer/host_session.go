package main

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/privacycurtain"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/winlock"
)

const hostSessionNotificationID = "deskpeer-host-session"

var (
	privacyCurtainSupported = privacycurtain.Supported
	privacyCurtainUsesVDD   = privacycurtain.UsesVirtualDisplay
	privacyCurtainNeedsVDD  = privacycurtain.NeedsVirtualDisplayDriver
)

func (a *app) watchHostSession() {
	lastActive := false
	var lastState hostsession.State
	lastTick := time.Now().Unix()
	var lastUpdaterHeartbeat time.Time
	for !a.quitting.Load() {
		if lastUpdaterHeartbeat.IsZero() || time.Since(lastUpdaterHeartbeat) >= 5*time.Second {
			a.publishDesktopUpdaterState()
			lastUpdaterHeartbeat = time.Now()
		}
		a.pollRemoteHostUpdateCommand()
		state, err := hostsession.LoadState(hostsession.StatePath())
		active := err == nil && state.Live(time.Now())
		if !active {
			state = hostsession.State{}
		}
		secTick := time.Now().Unix()
		if active != lastActive || !reflect.DeepEqual(state, lastState) || (active && secTick != lastTick) {
			lastActive = active
			lastState = state
			lastTick = secTick
			a.update(func() {
				a.applyHostSessionState(state, active)
			})
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (a *app) applyHostSessionState(state hostsession.State, active bool) {
	if a.quitting.Load() {
		return
	}
	wasActive := a.hostSessionActive
	wasDisconnecting := a.hostSessionDisconnecting
	prevSessionID := a.hostSession.SessionID
	a.hostSessionActive = active
	a.hostSessionActiveAtomic.Store(active)
	a.hostSession = state
	if !active {
		a.hostSessionDisconnecting = false
		a.hostSessionOverlayHiddenID = ""
		a.lastNotifiedHostFileID = ""
		a.hostShieldExpanded = false
		a.hostOverlayExpanded = false
		a.hostOverlayVisible = false
		a.hostFilePickerOpen = false
		a.destroyHostSessionOverlay()
		a.closeHostSessionNotification()
	} else {
		if !wasActive || (state.SessionID != "" && prevSessionID != state.SessionID) {
			a.hostOverlayExpanded = false
			a.hostShieldExpanded = false
		}
		if !wasActive {
			a.showHostSessionNotification()
		}
		if state.LastReceivedFile != nil && state.LastReceivedFile.ID != "" && state.LastReceivedFile.ID != a.lastNotifiedHostFileID {
			a.lastNotifiedHostFileID = state.LastReceivedFile.ID
			a.notifyHostFileReceived(*state.LastReceivedFile)
		}
		if state.PrivacyCurtain {
			a.hideHostSessionOverlay()
		} else if a.hostSessionOverlayHiddenID != state.SessionID {
			a.showHostSessionOverlay()
		}
	}
	if !active && wasActive {
		if wasDisconnecting {
			a.status = tr("Remote session ended")
		}
		a.reconcileWindowsServiceAgentAsync()
	}
	if active && !state.PrivacyCurtain && a.hostSessionWin != nil {
		a.hostSessionWin.Update(func() {})
	}
}

func (a *app) loadLocalHostPolicy() {
	policy, err := hostsession.LoadPolicy(hostsession.PolicyPath())
	if err != nil {
		log.Printf("load host policy: %v", err)
		policy = hostsession.DefaultPolicy()
		policy.SetPortForwardEnabled(false)
		policy.PortForwardLoopbackOnly = true
	}
	a.hostPrivacyCurtain = policy.PrivacyCurtain && privacyCurtainSupported()
	a.hostAutoUnlock = policy.AutoUnlock
	a.hostPortForwardEnabled = policy.EffectivePortForwardEnabled()
	a.hostPortForwardLoopbackOnly = policy.PortForwardLoopbackOnly
	a.hostDefaultShell = strings.TrimSpace(policy.DefaultShell)
	a.hostShells = terminal.DiscoverShells(a.hostDefaultShell)
	a.unlockCredConfigured = winlock.HasCredential(winlock.CredentialPath())
	a.winServiceStatus = a.refreshWindowsServiceStatus()
	a.winVDDStatus = a.refreshWindowsVDDStatus()
}

func (a *app) setPersistentHostPrivacyCurtain(enable bool) {
	if enable && !privacyCurtainSupported() {
		a.hostPrivacyCurtain = false
		if policy, err := hostsession.LoadPolicy(hostsession.PolicyPath()); err == nil && policy.PrivacyCurtain {
			policy.PrivacyCurtain = false
			_ = hostsession.SavePolicy(hostsession.PolicyPath(), policy)
		}
		if privacyCurtainNeedsVDD() {
			a.showToast(tr("Install DeskPeer Virtual Display Driver below to enable privacy blackout on Windows 10 1803-1909 / LTSC 2019"), badgeDanger)
		} else {
			a.showToast(tr("Host privacy blackout requires Windows 10 2004 (Build 19041) or newer"), badgeDanger)
		}
		return
	}
	policy, err := hostsession.LoadPolicy(hostsession.PolicyPath())
	if err != nil {
		policy = hostsession.DefaultPolicy()
	}
	policy.PrivacyCurtain = enable
	if err := hostsession.SavePolicy(hostsession.PolicyPath(), policy); err != nil {
		a.showToast(readableError(err), badgeDanger)
		return
	}
	a.hostPrivacyCurtain = enable
	if a.hostSessionActive && a.hostSession.SessionID != "" {
		if err := hostsession.EnqueueSetPrivacyCurtain(hostsession.CommandQueueDir(hostsession.CommandPath()), a.hostSession.SessionID, enable); err != nil {
			a.showToast(readableError(err), badgeDanger)
			return
		}
	} else if !enable {
		_ = hostsession.EnqueueSetPrivacyCurtain(hostsession.CommandQueueDir(hostsession.CommandPath()), "", false)
	}
	if enable {
		if runtime.GOOS == "windows" && privacyCurtainUsesVDD() && a.winServiceStatus != winlock.ServiceRunning {
			a.showToast(tr("Host privacy screen enabled — please also enable DeskPeer System Service below for virtual display mode"), badgeAccent)
		} else {
			a.showToast(tr("Host privacy screen enabled"), badgeSuccess)
		}
	} else {
		a.showToast(tr("Host privacy screen disabled"), badgeNeutral)
	}
}

func (a *app) setPersistentHostAutoUnlock(enable bool) {
	policy, err := hostsession.LoadPolicy(hostsession.PolicyPath())
	if err != nil {
		policy = hostsession.DefaultPolicy()
	}
	policy.AutoUnlock = enable
	if err := hostsession.SavePolicy(hostsession.PolicyPath(), policy); err != nil {
		a.showToast(readableError(err), badgeDanger)
		return
	}
	a.hostAutoUnlock = enable
	a.syncWindowsServiceConfigIfRunning()
	if enable {
		a.showToast(tr("Trusted auto-unlock enabled"), badgeSuccess)
	} else {
		a.showToast(tr("Trusted auto-unlock disabled"), badgeNeutral)
	}
}

func (a *app) setPersistentHostPortForwardEnabled(enable bool) {
	policy, err := hostsession.LoadPolicy(hostsession.PolicyPath())
	if err != nil {
		policy = hostsession.DefaultPolicy()
	}
	policy.SetPortForwardEnabled(enable)
	if err := hostsession.SavePolicy(hostsession.PolicyPath(), policy); err != nil {
		a.showToast(readableError(err), badgeDanger)
		return
	}
	a.hostPortForwardEnabled = enable
	if enable {
		a.showToast(tr("Host port forwarding enabled"), badgeSuccess)
	} else {
		a.showToast(tr("Host port forwarding disabled"), badgeNeutral)
	}
}

func (a *app) setPersistentHostPortForwardLoopbackOnly(enable bool) {
	policy, err := hostsession.LoadPolicy(hostsession.PolicyPath())
	if err != nil {
		policy = hostsession.DefaultPolicy()
	}
	policy.PortForwardLoopbackOnly = enable
	if err := hostsession.SavePolicy(hostsession.PolicyPath(), policy); err != nil {
		a.showToast(readableError(err), badgeDanger)
		return
	}
	a.hostPortForwardLoopbackOnly = enable
	if enable {
		a.showToast(tr("Port forwarding restricted to 127.0.0.1 only"), badgeSuccess)
	} else {
		a.showToast(tr("Port forwarding can now reach remote LAN targets"), badgeNeutral)
	}
}

func (a *app) syncHostAutoLockPolicy(enable bool) {
	path := hostsession.PolicyPath()
	policy, err := hostsession.LoadPolicy(path)
	if err != nil {
		policy = hostsession.DefaultPolicy()
	}
	if policy.AutoLockOnDisconnect == enable {
		return
	}
	policy.AutoLockOnDisconnect = enable
	if err := hostsession.SavePolicy(path, policy); err != nil {
		log.Printf("save host auto-lock policy: %v", err)
	}
}

func (a *app) saveWindowsUnlockCredential() {
	if err := winlock.ValidateCredential(a.unlockPassword); err != nil {
		a.unlockCredErr = err.Error()
		return
	}
	if err := winlock.SaveCredential(winlock.CredentialPath(), a.unlockPassword); err != nil {
		a.unlockCredErr = readableError(err)
		return
	}
	a.unlockPassword = ""
	a.unlockCredErr = ""
	a.unlockCredConfigured = true
	if !a.hostAutoUnlock {
		policy, err := hostsession.LoadPolicy(hostsession.PolicyPath())
		if err != nil {
			policy = hostsession.DefaultPolicy()
		}
		policy.AutoUnlock = true
		if err := hostsession.SavePolicy(hostsession.PolicyPath(), policy); err != nil {
			log.Printf("enable host auto-unlock policy: %v", err)
		} else {
			a.hostAutoUnlock = true
		}
	}
	a.syncWindowsServiceConfigIfRunning()
	a.showToast(tr("Windows unlock credential saved locally"), badgeSuccess)
}

func (a *app) clearWindowsUnlockCredential() {
	if err := winlock.DeleteCredential(winlock.CredentialPath()); err != nil {
		a.showToast(readableError(err), badgeDanger)
		return
	}
	a.unlockCredConfigured = false
	a.unlockPassword = ""
	a.unlockCredErr = ""
	a.showToast(tr("Windows unlock credential cleared"), badgeNeutral)
}

func (a *app) hostSessionBanner(c *ui.Context, p palette) {
	if !a.hostSessionActive {
		return
	}
	caller := a.hostSession.ControllerName
	if caller == "" {
		caller = approvalShortID(a.hostSession.ControllerID)
	}
	elapsed := hostSessionElapsed(a.hostSession)
	isAgent := a.hostSession.IsAgentCLI()
	isShell := a.hostSession.IsShell()
	isFiles := a.hostSession.IsFiles()
	isPF := a.hostSession.IsPortForward()
	nonDesktop := isAgent || isShell || isFiles || isPF
	isAIMCP := !nonDesktop && a.hostIsAIMCP()
	if !nonDesktop {
		a.registerHostInputPauseShortcut(c)
	}
	bannerBG := p.DangerSoft
	bannerBorder := p.DangerBorder
	dotColor := p.Danger
	textColor := p.Danger
	if isAIMCP && a.hostSession.Paused {
		bannerBG = p.WarningSoft
		bannerBorder = p.WarningBorder
		dotColor = p.Warning
		textColor = p.Warning
	}
	banner := ui.Row(c).
		WidthPercent(100).
		Padding(7, 18).
		Gap(10).
		AlignItems(ui.Center).
		Background(bannerBG).
		Border(1, bannerBorder)
	motion.ApplyCollapseTransition(banner, "12t-host-session-banner", reduceMotion12T(c)).Children(func() {
		ui.Box(c).Width(8).Height(8).Radius(4).Background(dotColor).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			bannerTitle := tr("Remote session active")
			sub := tr("Another device is controlling this PC. You can stop it here.")
			if isAgent {
				bannerTitle = tr("Remote AI Agent active")
				sub = tr("Whitelisted AI Agents in allowed workspaces · No screen/input/shell")
			} else if isShell {
				bannerTitle = tr("Remote Shell active")
				sub = tr("Interactive command-line shell · No screen/mouse/keyboard/files")
			} else if isFiles {
				bannerTitle = tr("Remote File Transfer active")
				sub = tr("Browse and transfer files · No screen/mouse/keyboard/shell")
			} else if isPF {
				bannerTitle = tr("Port Forwarding active")
				sub = tr("Bidirectional TCP port forwarding · No screen/mouse/keyboard/files")
			} else if isAIMCP {
				bannerTitle, sub = a.hostAIMCPBannerCopy()
			} else if a.hostSession.Paused {
				sub = tr("Remote mouse & keyboard input paused")
			}
			ui.Row(c).WidthPercent(100).Height(20).Gap(6).AlignItems(ui.Center).Children(func() {
				if isAIMCP {
					hostAIMCPPill12T(c, p, a.hostSession.Paused)
				}
				ui.Text(c, bannerTitle+" · "+caller+" · "+elapsed).FontSize(12).FontWeight(650).TextColor(textColor).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
			})
			ui.Row(c).WidthPercent(100).Height(16).AlignItems(ui.Center).Children(func() {
				ui.Text(c, sub).FontSize(12).TextColor(textColor).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
			})
		})
		if transport := hostSessionTransport(a.hostSession.Transport); transport != "" {
			pillBadge(c, p, transport, badgeNeutral)
		}
		if !nonDesktop {
			pauseLabel := "Pause Remote Input"
			if a.hostSession.Paused {
				pauseLabel = "Resume Remote Input"
			}
			sessionToolButton(c, p, pauseLabel, a.hostSession.Paused, false, a.hostSessionDisconnecting, func() {
				a.toggleHostInputPause(!a.hostSession.Paused)
			}).Height(28).Tooltip(a.hostPauseButtonTooltip())
			sessionToolButton(c, p, "Send file…", false, false, a.hostSessionDisconnecting, a.chooseHostFileToSend).Height(28)
		}
		if a.hostSessionOverlayHiddenID == a.hostSession.SessionID && a.hostSession.SessionID != "" {
			sessionToolButton(c, p, "Show floating dock", false, false, false, a.restoreHostSessionOverlay).Height(28)
		}
		sessionToolButton(c, p, a.hostSessionDisconnectLabel(), false, true, a.hostSessionDisconnecting, a.disconnectHostSession).Height(28)
	})
}

func hostSessionElapsed(state hostsession.State) string {
	if state.StartedAt <= 0 {
		return "00:00"
	}
	d := time.Since(time.Unix(state.StartedAt, 0))
	if d < 0 {
		d = 0
	}
	secs := int(d.Seconds())
	h := secs / 3600
	m := (secs % 3600) / 60
	s := secs % 60
	if h > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func (a *app) hostIsAIMCP() bool {
	if a == nil || !a.hostSessionActive {
		return false
	}
	return a.hostSession.IsAIMCP()
}

func (a *app) hostLatestAIActivity() string {
	if a == nil || !a.hostSessionActive {
		return ""
	}
	st := a.hostSession
	st.Active = true
	return hostsession.LatestActivitySummary(st)
}

func (a *app) toggleHostInputPause(pause bool) {
	if !a.hostSessionActive || a.hostSessionDisconnecting || a.hostSession.SessionID == "" || a.hostSession.IsAgentCLI() || a.hostSession.IsShell() || a.hostSession.IsFiles() || a.hostSession.IsPortForward() {
		return
	}
	if err := hostsession.EnqueuePauseInput(hostsession.CommandQueueDir(hostsession.CommandPath()), a.hostSession.SessionID, pause); err != nil {
		a.showToast(readableError(err), badgeDanger)
		return
	}
	a.hostSession.Paused = pause
	a.refreshHostSessionSurfaces()
}

func (a *app) toggleHostPrivacyCurtain(enable bool) {
	if a.hostSession.IsAgentCLI() || a.hostSession.IsShell() || a.hostSession.IsFiles() || a.hostSession.IsPortForward() {
		return
	}
	if enable && !privacyCurtainSupported() {
		if privacyCurtainNeedsVDD() {
			a.showToast(tr("Install DeskPeer Virtual Display Driver below to enable privacy blackout on Windows 10 1803-1909 / LTSC 2019"), badgeDanger)
		} else {
			a.showToast(tr("Host privacy blackout requires Windows 10 2004 (Build 19041) or newer"), badgeDanger)
		}
		return
	}
	if !a.hostSessionActive || a.hostSession.SessionID == "" {
		return
	}
	if err := hostsession.EnqueueSetPrivacyCurtain(hostsession.CommandQueueDir(hostsession.CommandPath()), a.hostSession.SessionID, enable); err != nil {
		a.showToast(readableError(err), badgeDanger)
	}
}

func (a *app) toggleHostLocalPriority(enable bool) {
	if !a.hostSessionActive || a.hostSession.SessionID == "" || a.hostSession.IsAgentCLI() || a.hostSession.IsShell() || a.hostSession.IsFiles() || a.hostSession.IsPortForward() {
		return
	}
	if err := hostsession.EnqueueSetLocalPriority(hostsession.CommandQueueDir(hostsession.CommandPath()), a.hostSession.SessionID, enable); err != nil {
		a.showToast(readableError(err), badgeDanger)
	}
}

func (a *app) updateHostLivePermissions(perms protocol.Permissions) {
	if !a.hostSessionActive || a.hostSession.SessionID == "" || a.hostSession.IsAgentCLI() || a.hostSession.IsShell() || a.hostSession.IsFiles() || a.hostSession.IsPortForward() {
		return
	}
	if err := hostsession.EnqueueUpdatePermissions(hostsession.CommandQueueDir(hostsession.CommandPath()), a.hostSession.SessionID, perms); err != nil {
		a.showToast(readableError(err), badgeDanger)
	}
}

func (a *app) hostSessionDisconnectLabel() string {
	if a.hostSessionDisconnecting {
		return "Disconnecting…"
	}
	return "Kill Switch"
}

func hostSessionTransport(transport string) string {
	switch transport {
	case "p2p":
		return "Direct P2P"
	case "turn", "relay":
		return "TURN relay"
	default:
		return ""
	}
}

func (a *app) chooseHostFileToSend() {
	sessionID := a.hostSession.SessionID
	if !a.hostSessionActive || a.hostSessionDisconnecting || sessionID == "" || a.hostSession.IsAgentCLI() || a.hostSession.IsShell() || a.hostSession.IsFiles() || a.hostSession.IsPortForward() {
		return
	}
	parent := a.hostSessionWin
	if parent == nil {
		parent = a.win
	}
	a.hostFilePickerOpen = true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: tr("Send a file to the controller")})
		if err != nil {
			a.update(func() {
				a.hostFilePickerOpen = false
				a.err = tr("File picker: ") + err.Error()
			})
			return
		}
		if len(paths) == 0 {
			a.update(func() {
				a.hostFilePickerOpen = false
			})
			return
		}
		if err := hostsession.EnqueueSendFile(hostsession.CommandQueueDir(hostsession.CommandPath()), sessionID, paths[0]); err != nil {
			a.update(func() {
				a.hostFilePickerOpen = false
				a.err = tr("Could not send the file.")
			})
			return
		}
		a.update(func() {
			a.hostFilePickerOpen = false
			a.status = tr("File request sent.")
			a.err = ""
		})
	}()
}

func (a *app) disconnectHostSession() {
	if !a.hostSessionActive || a.hostSessionDisconnecting || a.hostSession.SessionID == "" {
		return
	}
	sessionID := a.hostSession.SessionID
	if err := hostsession.EnqueueDisconnect(hostsession.CommandQueueDir(hostsession.CommandPath()), sessionID); err != nil {
		log.Printf("request local session disconnect: %v", err)
		a.err = tr("Could not disconnect the remote controller.")
		a.update(func() {})
		return
	}
	a.hostSessionDisconnecting = true
	a.err = ""
	a.status = tr("Disconnecting remote session…")
	a.refreshHostSessionSurfaces()
	time.AfterFunc(5*time.Second, func() {
		a.update(func() {
			if a.hostSessionActive && a.hostSessionDisconnecting && a.hostSession.SessionID == sessionID {
				a.hostSessionDisconnecting = false
				a.refreshHostSessionSurfaces()
			}
		})
	})
}

func (a *app) refreshHostSessionSurfaces() {
	if a.hostSessionWin != nil {
		a.hostSessionWin.Update(func() {})
	}
	a.update(func() {})
}

func (a *app) showHostSessionNotification() {
	if a.showHostOverlayFn != nil || !mygo.NotificationsSupported() {
		return
	}
	a.closeHostSessionNotification()
	noteTitle := tr("Remote session active")
	noteBody := tr("Another device is controlling this PC. Open DeskPeer to stop it.")
	if a.hostSession.IsAgentCLI() {
		noteTitle = tr("Remote AI Agent active")
		noteBody = tr("Another device is running Remote AI Agent on this PC. Open DeskPeer to stop it.")
	} else if a.hostSession.IsShell() {
		noteTitle = tr("Remote Shell active")
		noteBody = tr("Another device is running a Remote Shell on this PC. Open DeskPeer to stop it.")
	} else if a.hostSession.IsFiles() {
		noteTitle = tr("Remote File Transfer active")
		noteBody = tr("Another device is browsing and transferring files on this PC. Open DeskPeer to stop it.")
	} else if a.hostSession.IsPortForward() {
		noteTitle = tr("Port Forwarding active")
		noteBody = tr("Another device is forwarding TCP ports through this PC. Open DeskPeer to stop it.")
	} else if a.hostSession.IsAIMCP() {
		noteTitle = tr("AI MCP controlling")
		noteBody = tr("An AI MCP client is controlling this PC. Press Ctrl+Alt+P in DeskPeer to pause input or open DeskPeer to stop it.")
	}
	note := mygo.NewNotification(mygo.NotificationOptions{
		ID:    hostSessionNotificationID,
		Title: noteTitle,
		Body:  noteBody,
		Group: "deskpeer-host-session",
	})
	note.OnClick(func() {
		a.update(func() {
			if a.hostSessionActive && !a.hostSession.PrivacyCurtain {
				a.restoreHostSessionOverlay()
				return
			}
			a.showMainWindow()
			if a.win != nil {
				a.win.Focus()
			}
		})
	})
	a.hostSessionNote = note
	go func() {
		if err := note.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
			log.Printf("show host session notification: %v", err)
		}
	}()
}

func (a *app) notifyHostFileReceived(rf hostsession.ReceivedFile) {
	dir := filepath.Dir(rf.Path)
	body := fmt.Sprintf(tr("Saved %s to %s"), rf.Name, dir)
	a.showToast(body, badgeSuccess)
	if !mygo.NotificationsSupported() {
		return
	}
	note := mygo.NewNotification(mygo.NotificationOptions{
		ID:    "deskpeer-file-" + rf.ID,
		Title: tr("File received"),
		Body:  body,
		Group: "deskpeer-file-transfer",
	})
	note.OnClick(func() {
		a.update(func() {
			if a.hostSessionActive && !a.hostSession.PrivacyCurtain {
				a.restoreHostSessionOverlay()
				return
			}
			a.showMainWindow()
			if a.win != nil {
				a.win.Focus()
			}
		})
	})
	go func() {
		if err := note.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
			log.Printf("show host file notification: %v", err)
		}
	}()
}

func (a *app) closeHostSessionNotification() {
	if a.hostSessionNote == nil {
		return
	}
	a.hostSessionNote.Close()
	a.hostSessionNote = nil
}

func (a *app) showHostSessionOverlay() {
	if a.quitting.Load() {
		return
	}
	if a.showHostOverlayFn != nil {
		a.showHostOverlayFn()
		a.hostOverlayVisible = true
		return
	}
	a.ensureHostSessionOverlayWindow()
	a.syncHostOverlayWindowTheme()
	if !a.hostOverlayVisible {
		a.hostSessionWin.ShowInactive()
		a.hostOverlayVisible = true
	}
}

func (a *app) hideCurrentHostSessionOverlay() {
	if a.hostSession.SessionID != "" {
		a.hostSessionOverlayHiddenID = a.hostSession.SessionID
	}
	a.hostOverlayExpanded = false
	a.hostShieldExpanded = false
	a.hideHostSessionOverlay()
	a.refreshHostSessionSurfaces()
}

func (a *app) restoreHostSessionOverlay() {
	a.hostSessionOverlayHiddenID = ""
	if a.hostSessionActive {
		a.hostOverlayExpanded = true
		a.showHostSessionOverlay()
		a.applyHostOverlayBounds()
		if a.hostSessionWin != nil {
			a.hostSessionWin.Focus()
		}
	}
	a.refreshHostSessionSurfaces()
}

func (a *app) hideHostSessionOverlay() {
	a.hostOverlayVisible = false
	if a.hostSessionWin != nil {
		a.hostSessionWin.Hide()
	}
}

func (a *app) destroyHostSessionOverlay() {
	a.hostOverlayVisible = false
	if a.destroyHostOverlayFn != nil {
		a.destroyHostOverlayFn()
	}
	if a.hostSessionWin != nil {
		win := a.hostSessionWin
		a.hostSessionWin = nil
		win.Destroy()
	}
}

func (a *app) clearHostSessionUI() {
	a.hostSessionActive = false
	a.hostSession = hostsession.State{}
	a.hostSessionDisconnecting = false
	a.hostSessionOverlayHiddenID = ""
	a.lastNotifiedHostFileID = ""
	a.hostShieldExpanded = false
	a.hostOverlayExpanded = false
	a.hostOverlayVisible = false
	a.hostFilePickerOpen = false
	a.destroyHostSessionOverlay()
	a.closeHostSessionNotification()
}
