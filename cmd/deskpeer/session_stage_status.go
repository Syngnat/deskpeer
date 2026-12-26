package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/protocol"
)

type sessionStageStatus struct {
	Visible       bool
	TargetName    string
	ForceRelay    bool
	TransportTag  string
	TransportTone badgeTone
	StatusTone    badgeTone
	Title         string
	Detail        string
	Warning       string
	PathLabel     string
	ShowProgress  bool
	ActionLabel   string
}

func buildSessionStageStatus(cs *controllerSession, appStatus, appErr string) sessionStageStatus {
	if cs != nil && (cs.firstFrameReady.Load() || cs.isHeadlessReady() || cs.isAgentReady() || cs.isFilesReady()) {
		return sessionStageStatus{Visible: false}
	}

	out := sessionStageStatus{
		Visible:       true,
		TargetName:    tr("Remote Desktop"),
		TransportTag:  "P2P",
		TransportTone: badgeNeutral,
		StatusTone:    badgeAccent,
		ShowProgress:  true,
		ActionLabel:   "Cancel connection",
	}

	if cs == nil {
		title := strings.TrimSpace(appStatus)
		if title == "" {
			title = tr("Connecting…")
		} else {
			title = tr(title)
		}
		out.Title = title
		out.Detail = tr("Preparing secure end-to-end connection…")
		if errText := strings.TrimSpace(appErr); errText != "" {
			out.Warning = errText
			out.StatusTone = badgeDanger
			out.ShowProgress = false
			out.ActionLabel = "Close window"
		}
		return out
	}

	if name := strings.TrimSpace(cs.targetName); name != "" {
		out.TargetName = name
	} else if cs.isFilesMode() {
		out.TargetName = tr("File Transfer")
	} else if cs.isShellMode() || cs.isHeadlessMode() {
		out.TargetName = tr("Remote Shell")
	} else if cs.isAgentMode() {
		out.TargetName = tr("AI Agent")
	}
	if cs.forceRelay || cs.videoRelayActive.Load() {
		out.ForceRelay = true
		out.TransportTag = "TURN"
		out.TransportTone = badgeAccent
	}
	cs.mu.Lock()
	pathLabel := strings.TrimSpace(cs.pathLabel)
	cs.mu.Unlock()
	out.PathLabel = pathLabel

	warnCode, remoteWarning := cs.activeRemoteWarning()
	out.Warning = strings.TrimSpace(remoteWarning)

	rawStatus := strings.TrimSpace(cs.status)
	if title, detail, tone, handled := buildModeAwareConnectingStage(cs, rawStatus); handled {
		out.Title = title
		out.Detail = detail
		out.StatusTone = tone
	} else {
		switch rawStatus {
		case "Connection lost", "Closed by peer":
			out.Title = tr(rawStatus)
			out.Detail = tr("The remote session has ended.")
			out.StatusTone = badgeDanger
			out.ShowProgress = false
			out.ActionLabel = "Close window"
		default:
			lower := strings.ToLower(rawStatus)
			isErrorStatus := strings.HasPrefix(rawStatus, tr("Remote error: ")) ||
				strings.HasPrefix(rawStatus, tr("Error: ")) ||
				strings.HasPrefix(rawStatus, tr("Declined: ")) ||
				strings.HasPrefix(lower, "remote error:") ||
				strings.HasPrefix(lower, "error:") ||
				strings.HasPrefix(lower, "declined:")
			if isErrorStatus {
				out.Title = rawStatus
				out.Detail = tr("The remote session has ended.")
				out.StatusTone = badgeDanger
				out.ShowProgress = false
				out.ActionLabel = "Close window"
			} else if cs.mediaConnected.Load() {
				out.Title = tr(rawStatus)
				out.Detail = sessionReadyDetailForMode(cs)
				out.StatusTone = badgeSuccess
			} else {
				out.Title = tr(rawStatus)
				out.Detail = sessionEstablishingDetailForMode(cs)
			}
		}
	}

	if out.Warning != "" && out.StatusTone != badgeDanger && warnCode != protocol.ErrorCodeDesktopUnavailable {
		out.StatusTone = badgeDanger
		out.ShowProgress = false
	}

	return out
}

func sessionReadyDetailForMode(cs *controllerSession) string {
	switch {
	case cs.isAgentMode():
		return tr("Encrypted channel is ready. Loading remote AI Agent workspace…")
	case cs.isShellMode() || cs.isHeadlessMode():
		return tr("Encrypted channel is ready. Starting remote shell…")
	case cs.isFilesMode():
		return tr("Encrypted channel is ready. Loading remote file system…")
	default:
		return tr("Encrypted channel is ready. Waiting for the remote host to send the screen.")
	}
}

func sessionEstablishingDetailForMode(cs *controllerSession) string {
	switch {
	case cs.isAgentMode():
		return tr("Establishing encrypted AI Agent session…")
	case cs.isShellMode() || cs.isHeadlessMode():
		return tr("Establishing encrypted Remote Shell session…")
	case cs.isFilesMode():
		return tr("Establishing encrypted File Transfer session…")
	default:
		return tr("Waiting for the remote screen to render…")
	}
}

func sessionNegotiatingDetailForMode(cs *controllerSession) string {
	switch {
	case cs.isAgentMode():
		return tr("Negotiating peer-to-peer path and encrypted AI Agent channel…")
	case cs.isShellMode() || cs.isHeadlessMode():
		return tr("Negotiating peer-to-peer path and encrypted Remote Shell channel…")
	case cs.isFilesMode():
		return tr("Negotiating peer-to-peer path and encrypted file transfer channel…")
	default:
		return tr("Negotiating peer-to-peer network path and DTLS-SRTP media channel…")
	}
}

func buildModeAwareConnectingStage(cs *controllerSession, rawStatus string) (title, detail string, tone badgeTone, ok bool) {
	tone = badgeAccent
	switch rawStatus {
	case "", "Negotiating…":
		switch {
		case cs.isFilesMode():
			return tr("Connecting File Transfer…"), sessionNegotiatingDetailForMode(cs), tone, true
		case cs.isShellMode() || cs.isHeadlessMode():
			return tr("Connecting Remote Shell…"), sessionNegotiatingDetailForMode(cs), tone, true
		case cs.isAgentMode():
			return tr("Connecting AI Agent…"), sessionNegotiatingDetailForMode(cs), tone, true
		default:
			return tr("Negotiating…"), sessionNegotiatingDetailForMode(cs), tone, true
		}
	case "Waiting for remote approval…":
		switch {
		case cs.isFilesMode():
			return tr("Waiting for remote approval…"), tr("Confirm the file transfer request on the remote computer. Remote folders will open automatically once approved."), tone, true
		case cs.isShellMode() || cs.isHeadlessMode():
			return tr("Waiting for remote approval…"), tr("Confirm the Remote Shell request on the remote computer. The terminal will start automatically once approved."), tone, true
		case cs.isAgentMode():
			return tr("Waiting for remote approval…"), tr("Confirm the AI Agent request on the remote computer. The workspace will load automatically once approved."), tone, true
		default:
			return tr("Waiting for remote approval…"), tr("Confirm the request on the remote computer. The screen will appear automatically once approved."), tone, true
		}
	case "Negotiating unattended access…":
		switch {
		case cs.isFilesMode():
			return tr("Negotiating unattended access…"), tr("Verifying encrypted unattended PIN and opening File Transfer…"), tone, true
		case cs.isShellMode() || cs.isHeadlessMode():
			return tr("Negotiating unattended access…"), tr("Verifying encrypted unattended PIN and starting Remote Shell…"), tone, true
		case cs.isAgentMode():
			return tr("Negotiating unattended access…"), tr("Verifying encrypted unattended PIN and starting AI Agent…"), tone, true
		default:
			return tr("Negotiating unattended access…"), tr("Verifying encrypted unattended PIN and establishing the session…"), tone, true
		}
	case "Connecting directly…":
		switch {
		case cs.isFilesMode():
			return tr("Connecting directly…"), tr("Trusted same-account session detected. Opening File Transfer without manual approval…"), tone, true
		case cs.isShellMode() || cs.isHeadlessMode():
			return tr("Connecting directly…"), tr("Trusted same-account session detected. Opening Remote Shell without manual approval…"), tone, true
		case cs.isAgentMode():
			return tr("Connecting directly…"), tr("Trusted same-account session detected. Opening AI Agent without manual approval…"), tone, true
		default:
			return tr("Connecting directly…"), tr("Trusted same-account session detected. Connecting without manual approval…"), tone, true
		}
	case "Accepted":
		switch {
		case cs.isFilesMode():
			return tr("Request accepted"), tr("Building encrypted file transfer channel…"), tone, true
		case cs.isShellMode() || cs.isHeadlessMode():
			return tr("Request accepted"), tr("Building encrypted Remote Shell channel…"), tone, true
		case cs.isAgentMode():
			return tr("Request accepted"), tr("Building encrypted AI Agent channel…"), tone, true
		default:
			return tr("Request accepted"), tr("Building encrypted WebRTC media path…"), tone, true
		}
	case "Exchanging ICE candidates…":
		return tr("Exchanging ICE candidates…"), sessionNegotiatingDetailForMode(cs), tone, true
	case "Connecting media…":
		switch {
		case cs.isFilesMode():
			return tr("Connecting file transfer channel…"), tr("Establishing encrypted File Transfer session…"), tone, true
		case cs.isShellMode() || cs.isHeadlessMode():
			return tr("Connecting Remote Shell channel…"), tr("Establishing encrypted Remote Shell session…"), tone, true
		case cs.isAgentMode():
			return tr("Connecting AI Agent channel…"), tr("Establishing encrypted AI Agent session…"), tone, true
		default:
			return tr("Connecting media…"), tr("Establishing encrypted media stream…"), tone, true
		}
	case "Connected; waiting for screen…":
		switch {
		case cs.isFilesMode():
			return tr("Connected — loading remote files…"), sessionReadyDetailForMode(cs), badgeSuccess, true
		case cs.isShellMode() || cs.isHeadlessMode():
			return tr("Connected — starting remote shell…"), sessionReadyDetailForMode(cs), badgeSuccess, true
		case cs.isAgentMode():
			return tr("Connected — loading AI Agent…"), sessionReadyDetailForMode(cs), badgeSuccess, true
		default:
			return tr("Connected — waiting for first video frame…"), sessionReadyDetailForMode(cs), badgeSuccess, true
		}
	default:
		return "", "", tone, false
	}
}

func renderSessionStageOverlay(c *ui.Context, p palette, st sessionStageStatus, onAction func(), onRetryTURN func()) {
	if !st.Visible {
		return
	}
	dotColor := p.Accent
	switch st.StatusTone {
	case badgeSuccess:
		dotColor = p.Success
	case badgeDanger:
		dotColor = p.Danger
	case badgeNeutral:
		dotColor = p.TextMuted
	}
	backdrop := ui.RGBA(246, 242, 249, 0.86)
	cardShadow := ui.RGBA(40, 24, 58, 0.14)
	if p.Dark {
		backdrop = ui.RGBA(9, 11, 14, 0.88)
		cardShadow = ui.RGBA(0, 0, 0, 0.48)
	}
	ui.Column(c).
		Absolute().
		Top(0).
		Right(0).
		Bottom(0).
		Left(0).
		Center().
		Padding(24, 24).
		Background(backdrop).
		Children(func() {
			card := ui.Column(c).
				Width(440).
				MaxWidthPercent(92).
				Background(p.CardBG).
				Border(1, p.Border).
				Radius(16).
				Padding(22, 24).
				Gap(14).
				Shadow(0, 12, 32, 0, cardShadow)
			card.InsetShadow(0, 1, 0, 0, p.InsetBevel)
			card.Children(func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Box(c).Width(10).Height(10).Radius(5).Background(dotColor).Shrink(0)
					ui.Text(c, st.TargetName).FontSize(14.5).FontWeight(600).TextColor(p.Text).Grow(1).Shrink(1).MinWidth(0)
					rawPillBadge(c, p, st.TransportTag, st.TransportTone)
				})
				ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
					ui.Text(c, st.Title).FontSize(16.5).FontWeight(600).LineHeight(1.35).TextColor(p.Text)
					if st.Detail != "" {
						ui.Text(c, st.Detail).FontSize(12.5).LineHeight(1.45).TextColor(p.TextMuted)
					}
				})
				if st.ShowProgress {
					ui.Progress(c, -1).WidthPercent(100).Height(4).Label(st.Title)
				}
				if st.PathLabel != "" {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
						tText(c, "Network path").FontSize(11.5).TextColor(p.TextMuted)
						ui.Text(c, st.PathLabel).FontSize(11.5).FontWeight(500).TextColor(p.Text)
					})
				}
				if st.Warning != "" {
					ui.Row(c).
						WidthPercent(100).
						Padding(10, 12).
						Gap(8).
						Radius(10).
						AlignItems(ui.Center).
						Background(p.DangerSoft).
						Border(1, p.DangerBorder).
						Children(func() {
							ui.Icon(c, alertSVG).Size(15, 15).TextColor(p.Danger).Shrink(0)
							ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
								ui.Text(c, st.Warning).FontSize(12).LineHeight(1.4).TextColor(p.Danger)
							})
						})
				}
				if onAction != nil || (!st.ForceRelay && onRetryTURN != nil) {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Padding(4, 0, 0, 0).Children(func() {
						ui.Box(c).Grow(1)
						if !st.ForceRelay && onRetryTURN != nil {
							primaryButton(c, p, "Retry via TURN", nil, false, onRetryTURN)
						}
						if onAction != nil {
							secondaryButton(c, p, st.ActionLabel, nil, false, onAction)
						}
					})
				}
			})
		})
}
