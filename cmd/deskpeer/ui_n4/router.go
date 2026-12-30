package uin4

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/auth"
	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/devices"
	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/host"
	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/lanshare"
	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/portforward"
	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/remotecode"
	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/session"
	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/settings"
	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/updater"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// RenderMainWindow draws the N4 Soft Monochrome Ceramic desktop workspace directly on the breathing canvas.
func RenderMainWindow(c *ui.Context, st uibridge.AppState, rawActions uibridge.Actions) {
	act := rawActions.Safe()
	tok := styles.Resolve(st.Dark, st.HighContrast)
	reduceMotion := st.ReduceMotion || c.Preferences().ReduceMotion

	ui.Column(c).Fill().Background(tok.ColorCanvasBG).Children(func() {
		if st.BiometricLock.Locked {
			kit.TopBar(c, tok, kit.TopBarConfig{
				Version:      st.Version,
				Subtitle:     act.Translate("Locked"),
				SignalLabel:  st.Signal.ServerLabel,
				SignalOnline: st.Signal.Online,
				SignalRTTMs:  st.Signal.RTTMs,
				ReduceMotion: reduceMotion,
			})
			auth.RenderBiometricLock(c, tok, st, act, reduceMotion)
			return
		}
		renderUnifiedTopBar(c, tok, st, act, reduceMotion)
		host.RenderActiveBanner(c, tok, st.Host, act, reduceMotion)
		host.RenderHealthBanner(c, tok, st.HostHealth, act, reduceMotion)
		host.RenderPostGuestBanner(c, tok, st, act, reduceMotion)

		pageKey := fmt.Sprintf("tab-%d-%v", st.ActiveTab, st.SignedIn)
		stage := ui.Column(c).WidthPercent(100).Grow(1).MinHeight(0)
		motion.ApplyPageTransition(stage, pageKey, reduceMotion).Children(func() {
			switch st.ActiveTab {
			case uibridge.TabRemoteCode:
				remotecode.Render(c, tok, st, act, reduceMotion)
			case uibridge.TabSettings:
				settings.Render(c, tok, st, act, reduceMotion)
			default:
				if st.SignedIn {
					devices.Render(c, tok, st, act, reduceMotion)
				} else {
					auth.Render(c, tok, st, act, reduceMotion)
				}
			}
		})
	})

	kit.OverlayHost(c, func() {
		host.RenderApprovalModal(c, tok, st.Host, act, reduceMotion)
		if !st.BiometricLock.Locked {
			host.RenderClosePromptModal(c, tok, st.ClosePromptOpen, act, reduceMotion)
			host.RenderHealthGuideModal(c, tok, st.HostHealth, act, reduceMotion)
			updater.RenderMacInstallModal(c, tok, st.MacInstall, act, reduceMotion)
			host.RenderOnboardingModal(c, tok, st, act, reduceMotion)
			host.RenderAddExternalModal(c, tok, st, act, reduceMotion)
			if st.PortForward.Owner == "" || st.PortForward.Owner == "main" {
				portforward.RenderModal(c, tok, st.PortForward, act.PortForward, act.Translate, reduceMotion)
			}
			lanshare.RenderModal(c, tok, st.LANShare, act.LANShare, act.Translate, reduceMotion)
			updater.RenderDrawer(c, tok, st.Update, act, reduceMotion)
		}
		if st.ToastText != "" {
			kit.ToastOverlay(c, tok, st.ToastText, mapToastTone(st.ToastTone))
		}
	})
}

// RenderMainWindowAgentCLIPreview renders the full N4 main window chrome (top bar +
// settings sidebar) with the Remote Agent CLI host settings card focused at the top.
func RenderMainWindowAgentCLIPreview(c *ui.Context, st uibridge.AppState, rawActions uibridge.Actions) {
	act := rawActions.Safe()
	tok := styles.Resolve(st.Dark, st.HighContrast)
	reduceMotion := st.ReduceMotion || c.Preferences().ReduceMotion

	ui.Column(c).Fill().Background(tok.ColorCanvasBG).Children(func() {
		renderUnifiedTopBar(c, tok, st, act, reduceMotion)
		settings.RenderAgentCLIPreview(c, tok, st, act, reduceMotion)
	})
}

// RenderMainWindowCustomICEPreview renders the full N4 main window chrome (top bar +
// settings sidebar) with the Custom STUN / TURN Relay card focused at the top.
func RenderMainWindowCustomICEPreview(c *ui.Context, st uibridge.AppState, rawActions uibridge.Actions) {
	act := rawActions.Safe()
	tok := styles.Resolve(st.Dark, st.HighContrast)
	reduceMotion := st.ReduceMotion || c.Preferences().ReduceMotion

	ui.Column(c).Fill().Background(tok.ColorCanvasBG).Children(func() {
		renderUnifiedTopBar(c, tok, st, act, reduceMotion)
		settings.RenderCustomICEPreview(c, tok, st, act, reduceMotion)
	})
}

// RenderHostOverlay draws the standalone D09 floating host shield pill window.
func RenderHostOverlay(c *ui.Context, st uibridge.HostState, dark, highContrast, reduceMotion bool, rawActions uibridge.Actions) {
	act := rawActions.Safe()
	tok := styles.Resolve(dark, highContrast)
	ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(tok.ColorCanvasBG).Children(func() {
		host.RenderFloatingOverlay(c, tok, st, act, reduceMotion || c.Preferences().ReduceMotion)
	})
}

// RenderSessionWindow draws the standalone D07–D08 remote session window around the shared native video canvas.
func RenderSessionWindow(c *ui.Context, st uibridge.SessionState, rawAct uibridge.SessionActions, renderVideoStage func()) {
	act := rawAct.Safe()
	tok := styles.Resolve(st.Dark, st.HighContrast)
	reduceMotion := st.ReduceMotion || c.Preferences().ReduceMotion
	ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(tok.ColorCanvasBG).Children(func() {
		session.RenderWindow(c, st, act, renderVideoStage)
		kit.OverlayHost(c, func() {
			if st.PortForward.Owner == "session:"+st.SessionID {
				portforward.RenderModal(c, tok, st.PortForward, act.PortForward, act.Translate, reduceMotion)
			}
		})
	})
}

func renderUnifiedTopBar(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	primaryLabel := act.Translate("Sign in")
	primaryBadge := ""
	if st.SignedIn {
		primaryLabel = act.Translate("My devices")
		if st.TotalDeviceCount > 0 {
			primaryBadge = fmt.Sprintf("%d", st.TotalDeviceCount)
		}
	}

	kit.TopBar(c, tok, kit.TopBarConfig{
		Version:      st.Version,
		Subtitle:     st.Signal.TransportLabel,
		SignalLabel:  st.Signal.ServerLabel,
		SignalOnline: st.Signal.Online,
		SignalRTTMs:  st.Signal.RTTMs,
		ReduceMotion: reduceMotion,
		Tabs: []kit.SegmentItem{
			{Label: primaryLabel, Icon: icons.Monitor, Badge: primaryBadge},
			{Label: act.Translate("Remote code"), Icon: icons.Link},
			{Label: act.Translate("Settings"), Icon: icons.Settings},
		},
		ActiveTab: int(st.ActiveTab),
		OnSelectTab: func(idx int) {
			act.SelectTab(uibridge.TopTab(idx))
		},
		RightSlot: func() {
			host.RenderHealthTopPill(c, tok, st.HostHealth, act, reduceMotion)
			if st.ActiveSessionsCount > 0 {
				kit.PrimaryButton(c, tok, fmt.Sprintf("%s (%d)", act.Translate("Sessions"), st.ActiveSessionsCount), kit.ButtonOpts{
					Icon:         icons.Monitor,
					Height:       30,
					ReduceMotion: reduceMotion,
				}, act.FocusSessions)
			}
			if st.SignedIn && st.ActiveTab == uibridge.TabPrimary {
				searchW := float32(184)
				if st.ActiveSessionsCount > 0 && st.Update.HasUpdate {
					searchW = 112
				} else if st.ActiveSessionsCount > 0 || st.Update.HasUpdate {
					searchW = 136
				}
				kit.SearchPill(c, tok, st.DeviceQuery, act.Translate("Search devices…"), searchW, act.SetDeviceQuery)
			}
			if st.Update.HasUpdate {
				avail := strings.TrimLeft(strings.TrimSpace(st.Update.AvailableVersion), "vV")
				kit.KeycapButton(c, tok, "v"+avail, kit.ButtonOpts{
					Icon:         icons.Download,
					Height:       30,
					ReduceMotion: reduceMotion,
				}, act.Update.Open)
			}
			kit.IconKeycap(c, tok, icons.Help, act.Translate("Quick start guide"), 30, false, st.OnboardingOpen, reduceMotion, act.OpenOnboarding)
			if st.SignedIn {
				kit.UserAvatarKeycap(c, tok, st.UserEmail, reduceMotion, func() {
					act.SelectTab(uibridge.TabSettings)
				})
			}
		},
	})
}

func mapToastTone(t uibridge.ToastTone) styles.Tone {
	switch t {
	case uibridge.ToastSuccess:
		return styles.ToneSuccess
	case uibridge.ToastWarning:
		return styles.ToneWarning
	case uibridge.ToastDanger:
		return styles.ToneDanger
	default:
		return styles.ToneNeutral
	}
}
