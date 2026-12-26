package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/autostart"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

const (
	settingsCatAppearance     = iota // Appearance & Language
	settingsCatShortcuts             // Shortcuts & Keyboard
	settingsCatNetwork               // Network & Window
	settingsCatSecurity              // Security & Host
	settingsCatPortForward           // Port forwarding
	settingsCatAIAgent               // AI Agent & MCP
	settingsCatMacPermissions        // macOS permissions (darwin only)
)

var currentSettingsOS = func() string { return runtime.GOOS }

func isDarwinSettings() bool {
	return currentSettingsOS() == "darwin"
}

type settingsCategoryMeta struct {
	id       int
	title    string
	subtitle string
	icon     *ui.SVG
}

var settingsCategoryList = []settingsCategoryMeta{
	{settingsCatAppearance, "Appearance & Language", "Configure account theme preset, color mode, and display language.", settingsSVG},
	{settingsCatShortcuts, "Shortcuts & Keyboard", "Customize remote session hotkeys, cross-OS key mapping, and local interception.", keyboardSVG},
	{settingsCatNetwork, "Network & Window", "Configure signaling server, custom relay, update proxy, and tray behavior.", serverSVG},
	{settingsCatSecurity, "Security & Host", "Manage node identity key, unattended PIN, privacy blackout, and startup options.", shieldSVG},
	{settingsCatPortForward, "Port forwarding", "Manage host forwarding permissions, active tunnels, and global mapping rules.", icons.SVG(icons.PortForward)},
	{settingsCatAIAgent, "AI Agent", "Configure DeskPeer MCP server, official Agent Skill, and local host AI Agents.", icons.SVG(icons.Cpu)},
	{settingsCatMacPermissions, "macOS permissions", "Check and authorize Screen Recording, Accessibility, Input Monitoring, and Full Disk Access.", shieldSVG},
}

func normalizeSettingsCategory(cat int) int {
	if cat == settingsCatMacPermissions && isDarwinSettings() {
		return settingsCatMacPermissions
	}
	if cat < settingsCatAppearance || cat > settingsCatAIAgent {
		return settingsCatAppearance
	}
	return cat
}

func settingsCategoryInfo(cat int) settingsCategoryMeta {
	return settingsCategoryList[normalizeSettingsCategory(cat)]
}

// settingsView implements D08 (Global Settings & Account Theme Sync) including the macOS permissions category.
func (a *app) settingsView(c *ui.Context, p palette) {
	if a.showMacPermissions {
		if isDarwinSettings() {
			a.settingsCategory = settingsCatMacPermissions
		}
		a.showMacPermissions = false
	}

	cat := normalizeSettingsCategory(a.settingsCategory)
	a.pfGlobalUI.settingsOpenAtomic.Store(cat == settingsCatPortForward)
	autoBitrateMbps := a.effectiveAutoBitrateMbps()

	autoStatus, autoErr := a.autostartSnapshot()
	autostartOn := autoErr == nil && strings.TrimSpace(autoStatus) != ""

	fp := "UNVERIFIED"
	if a.identity != nil {
		if pub, err := a.identity.PublicBundle(); err == nil && pub != "" {
			fp = client.FormatPublicKeyFingerprint(pub)
		}
	}

	ui.Row(c).Fill().Background(p.WindowBG).Children(func() {
		a.settingsSidebar(c, p, cat, fp)
		a.settingsDetailPane(c, p, cat, autoBitrateMbps, fp, autoStatus, autoErr, autostartOn)
	})
}

func (a *app) settingsSidebar(c *ui.Context, p palette, activeCat int, fp string) {
	preset := ResolveThemePreset(a.accountPrefs.ThemePreset)

	netMeta := "P2P"
	netTone := badgeNeutral
	if a.signalOnline && a.signalRTTMs > 0 {
		netMeta = fmt.Sprintf("%dms", a.signalRTTMs)
		netTone = badgeSuccess
	} else if a.accountPrefs.DefaultTurn {
		netMeta = "TURN"
	}

	secMeta := tr("Disabled")
	secTone := badgeNeutral
	if a.localUnattendedEnabled {
		secMeta = tr("Enabled")
		secTone = badgeSuccess
	}

	pfMeta, pfTone := a.portForwardSidebarMeta()

	ui.Column(c).
		Width(240).HeightPercent(100).Shrink(0).
		Padding(14, 12).Gap(8).
		Background(p.SidebarBG).Border(1, p.Border).
		Children(func() {
			ui.Column(c).WidthPercent(100).Gap(8).Shrink(0).Children(func() {
				if !a.isMinimalActive() {
					tText(c, "Settings").FontSize(13).FontWeight(700).TextColor(p.Text).Padding(2, 6)
				}
				a.settingsAccountNodeCard(c, p, fp)
			})

			ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).Children(func() {
				ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
					ui.Column(c).WidthPercent(100).Gap(3).Children(func() {
						tText(c, "Preferences").FontSize(10).FontWeight(700).TextColor(p.TextMuted).Padding(2, 6)
						settingsNavItem(c, p, settingsSVG, "Appearance & Language", strings.ToUpper(preset.ID), badgeAccent, activeCat == settingsCatAppearance, func() {
							a.settingsCategory = settingsCatAppearance
							a.recordingShortcutID = ""
							a.shortcutEditErr = ""
						})
						scMeta := tr("Off")
						scTone := badgeNeutral
						if a.shortcutPrefs().IsEnabled() {
							scMeta = tr("On")
							scTone = badgeSuccess
						}
						settingsNavItem(c, p, keyboardSVG, "Shortcuts & Keyboard", scMeta, scTone, activeCat == settingsCatShortcuts, func() {
							a.settingsCategory = settingsCatShortcuts
						})
					})

					ui.Column(c).WidthPercent(100).Gap(3).Children(func() {
						tText(c, "Connection & System").FontSize(10).FontWeight(700).TextColor(p.TextMuted).Padding(4, 6, 2, 6)
						settingsNavItem(c, p, serverSVG, "Network & Window", netMeta, netTone, activeCat == settingsCatNetwork, func() {
							a.settingsCategory = settingsCatNetwork
							a.recordingShortcutID = ""
							a.shortcutEditErr = ""
							a.probeUpdateSourcesAsync(false)
						})
						settingsNavItem(c, p, shieldSVG, "Security & Host", secMeta, secTone, activeCat == settingsCatSecurity, func() {
							a.settingsCategory = settingsCatSecurity
							a.recordingShortcutID = ""
							a.shortcutEditErr = ""
							a.refreshHostShellOptions()
						})
						settingsNavItem(c, p, icons.SVG(icons.PortForward), "Port forwarding", pfMeta, pfTone, activeCat == settingsCatPortForward, func() {
							a.settingsCategory = settingsCatPortForward
							a.recordingShortcutID = ""
							a.shortcutEditErr = ""
							a.pfGlobalUI.settingsOpenAtomic.Store(true)
							if mgr := a.portForwardManagerIfCreated(); mgr != nil && len(mgr.activeTunnelOverviews()) > 0 {
								mgr.startMetricsPoller()
							}
						})
						aiMeta, aiTone := a.aiAgentSidebarMeta()
						settingsNavItem(c, p, icons.SVG(icons.Cpu), "AI Agent", aiMeta, aiTone, activeCat == settingsCatAIAgent, func() {
							a.settingsCategory = settingsCatAIAgent
							a.recordingShortcutID = ""
							a.shortcutEditErr = ""
							a.refreshMCPSettingsAsync()
							a.detectAgentCLIsAsync(false)
						})
						if isDarwinSettings() {
							permMeta, permTone := a.macPermissionSidebarMeta()
							settingsNavItem(c, p, shieldSVG, "macOS permissions", permMeta, permTone, activeCat == settingsCatMacPermissions, func() {
								a.settingsCategory = settingsCatMacPermissions
								a.recordingShortcutID = ""
								a.shortcutEditErr = ""
								a.loadMacPermissionReport()
							})
						}
					})
				})
			})

			ui.Box(c).Height(1).WidthPercent(100).Background(p.Border).Shrink(0)
			ui.Column(c).WidthPercent(100).Gap(7).Shrink(0).Children(func() {
				secondaryButton(c, p, "Check for updates", refreshSVG, false, a.openUpdateDrawer).WidthPercent(100).Height(32)
				if a.user.ID == "" {
					primaryButton(c, p, "Sign in", arrowRightSVG, false, func() { a.selectNav(navWorkspace) }).WidthPercent(100).Height(32)
				} else {
					dangerButton(c, p, "Sign out", logOutSVG, false, a.signOut).WidthPercent(100).Height(32)
				}
			})
		})
}

func (a *app) macPermissionSidebarMeta() (string, badgeTone) {
	if a.macLaunchHost != "" {
		return tr("Terminal"), badgeDanger
	}
	if !a.macPermissionsLoaded {
		return tr("Not checked"), badgeNeutral
	}
	if a.macPermissionsReady() {
		return tr("Ready"), badgeSuccess
	}
	return tr("Needs attention"), badgeAccent
}

func (a *app) settingsAccountNodeCard(c *ui.Context, p palette, fp string) {
	ui.Column(c).WidthPercent(100).Padding(10).Radius(10).Background(p.CardBG).Border(1, p.Border).Gap(5).Children(func() {
		tText(c, "Account & Node").FontSize(9.5).FontWeight(700).TextColor(p.TextMuted)
		acctName := tr("Guest mode")
		if a.user.ID != "" && strings.TrimSpace(a.user.Email) != "" {
			acctName = strings.TrimSpace(a.user.Email)
		}
		ui.Text(c, acctName).FontSize(11).FontWeight(650).TextColor(p.Text).SingleLine().TruncateMiddle()
		baseURL := defaultServerURL
		if cli := a.apiClient(); cli != nil {
			baseURL = cli.BaseURL()
		}
		hostLabel := signalingDisplayHost(baseURL)
		sigDot := p.Warning
		sigText := hostLabel + tr(" · offline")
		if a.signalOnline && a.signalRTTMs > 0 {
			sigDot = p.Success
			sigText = fmt.Sprintf("%s · %dms", hostLabel, a.signalRTTMs)
			if a.signalEdgePOP != "" {
				sigText += " · " + a.signalEdgePOP
			}
		}
		ui.Row(c).WidthPercent(100).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(6).Height(6).Radius(3).Background(sigDot).Shrink(0)
			ui.Text(c, sigText).FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle().Grow(1)
		})
		ui.Text(c, "Ed25519 "+fp).FontSize(9.5).TextColor(p.Amethyst).SingleLine().TruncateMiddle()
	})
}

func settingsNavItem(c *ui.Context, p palette, icon *ui.SVG, label, metaText string, metaTone badgeTone, active bool, onClick func()) ui.Element {
	translated := tr(label)
	hc := c.Preferences().HighContrast
	rm := reduceMotion12T(c)

	btn := ui.ButtonBase(c).
		Label(translated).
		WidthPercent(100).
		Height(38).
		Radius(8).
		Padding(0, 10, 0, 6).
		AlignItems(ui.Center).
		Gap(8)

	iconColor := p.TextMuted
	textColor := p.TextMuted

	if active {
		btn.Border(1, ui.Transparent)
		iconColor = p.AccentOnSurface
		textColor = p.Text
	} else {
		btn.Border(1, ui.Transparent)
		if btn.Pressed() {
			btn.Background(p.SurfacePressed)
			textColor = p.Text
		} else if btn.Hovered() {
			btn.Background(p.FlatNavHoverBG)
			textColor = p.Text
		}
	}
	apply12TMatchedItemZ(btn, active)
	apply12TButtonMotion(c, btn, false)

	btn.Children(func() {
		if active {
			bdr := p.AccentSoftBorder
			if hc {
				bdr = p.ControlBorder
			}
			render12TMatchedThumb(c, "12t-settings-nav-bg", 8, p.FlatNavActiveBG, bdr, true)
		}
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).ZIndex(1).Children(func() {
			if active {
				render12TMatchedAccentRail(c, "12t-settings-nav-bar", 3, 18, 2, p.Accent, false)
			} else {
				ui.Box(c).Width(3).Height(18).Radius(2).Background(ui.Transparent).Shrink(0)
			}
			if icon != nil {
				ui.Icon(c, icon).Size(15, 15).TextColor(iconColor).Shrink(0)
			}
			ui.Text(c, translated).FontSize(12).FontWeight(600).TextColor(textColor).Grow(1).MinWidth(0).SingleLine()
			if metaText != "" {
				metaBG, metaFG, metaBorder := badgeColors(p, metaTone)
				pill := ui.Box(c).Padding(2, 6).Radius(999).Background(metaBG).Shrink(0)
				if hc {
					pill.Border(1, metaBorder)
				}
				motion.ApplySurfaceTransition(pill, rm)
				pill.Children(func() {
					ui.Text(c, metaText).FontSize(9.5).FontWeight(650).TextColor(metaFG).SingleLine()
				})
			}
		})
	})

	if btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

func (a *app) settingsDetailPane(c *ui.Context, p palette, cat int, autoBitrateMbps int, fp, autoStatus string, autoErr error, autostartOn bool) {
	meta := settingsCategoryInfo(cat)

	ui.Column(c).Grow(1).HeightPercent(100).MinWidth(0).Background(p.WindowBG).Children(func() {
		rm := reduceMotion12T(c)
		// Pinned Category Header
		ui.Row(c).WidthPercent(100).MaxWidth(860).Padding(16, 24, 14, 24).AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				motion.ApplyTextSwap(tText(c, meta.title).FontSize(18).FontWeight(700).TextColor(p.Text), rm)
				motion.ApplyTextSwap(tText(c, meta.subtitle).FontSize(11.5).TextColor(p.TextMuted), rm)
			})
			if cat != settingsCatMacPermissions && cat != settingsCatPortForward && cat != settingsCatAIAgent {
				ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
					secondaryButton(c, p, "Reset Defaults", refreshSVG, false, func() {
						if cat == settingsCatShortcuts {
							a.resetShortcutsToDefault()
							return
						}
						def := client.DefaultAccountPreferences()
						a.bitrateSliderDirty = false
						a.settingsBitrateMbps = autoBitrateMbps
						a.languageIdx = 0
						setLanguageByIndex(0)
						a.presetOverrideActive = false
						a.saveAccountPreferencesToServer(def)
					}).Height(32)
					primaryButton(c, p, "Save & Sync to Account", checkSVG, false, func() {
						next := a.currentEditedAccountPrefs()
						a.saveAccountPreferencesToServer(next)
					}).Height(32)
				})
			}
		})

		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border).Shrink(0)

		// Scrollable Detail Body
		bodyScroll := ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0)
		motion.ApplyPageTransition(bodyScroll, fmt.Sprintf("12t-settings-cat-%d", cat), rm).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(860).Padding(18, 24, 28, 24).Gap(14).Children(func() {
				switch cat {
				case settingsCatShortcuts:
					a.settingsShortcutsPanel(c, p)
				case settingsCatNetwork:
					a.settingsNetworkPanel(c, p)
				case settingsCatSecurity:
					a.settingsSecurityPanel(c, p, fp, autoStatus, autoErr, autostartOn)
				case settingsCatPortForward:
					a.settingsPortForwardPanel(c, p)
				case settingsCatAIAgent:
					a.settingsAIAgentPanel(c, p)
				case settingsCatMacPermissions:
					a.settingsMacPermissionsPanel(c, p)
				default:
					a.settingsAppearancePanel(c, p)
				}
			})
		})
	})
}

func (a *app) persistSettingsChange(mutate func(*client.AccountPreferences)) {
	next := a.currentEditedAccountPrefs()
	if mutate != nil {
		mutate(&next)
	}
	a.saveAccountPreferencesToServer(next)
}

func (a *app) currentEditedAccountPrefs() client.AccountPreferences {
	next := a.accountPrefs
	next.ThemePreset = ResolveThemePreset(next.ThemePreset).ID
	next.ColorMode = appearanceModeToString(a.appearance)
	next.Language = languageIdxToString(a.languageIdx)
	next.DefaultAllowClipboard = a.preConnectChannels.Clipboard
	next.DefaultAllowFiles = a.preConnectChannels.FileTransfer
	return next
}

func (a *app) toggleOSAutostart(enable bool) {
	go func() {
		var err error
		if enable {
			exe, e := managedAgentExecutable()
			if e != nil {
				exe, e = os.Executable()
			}
			if e != nil {
				err = e
			} else {
				dir, _ := os.UserConfigDir()
				cfgPath := filepath.Join(dir, "DeskPeer", "agent.json")
				if _, statErr := os.Stat(cfgPath); os.IsNotExist(statErr) {
					if mkErr := os.MkdirAll(filepath.Dir(cfgPath), 0o700); mkErr != nil {
						err = mkErr
					} else {
						err = os.WriteFile(cfgPath, []byte("{}\n"), 0o600)
					}
				}
				if err == nil {
					err = autostart.Install(exe, cfgPath)
				}
			}
		} else {
			err = autostart.Uninstall()
		}
		a.refreshAutostartStatusAsync()
		a.update(func() {
			if err != nil {
				a.showToast(readableError(err), badgeDanger)
			} else if enable {
				a.showToast(tr("Autostart installed"), badgeSuccess)
			} else {
				a.showToast(tr("Autostart removed"), badgeNeutral)
			}
		})
	}()
}

func codecIndex(codec string) int {
	switch normalizePreferredCodecName(codec) {
	case "av1":
		return 1
	case "h264":
		return 2
	case "vp9":
		return 3
	case "vp8":
		return 4
	default:
		return 0
	}
}

func codecNameForIdx(idx int) string {
	switch idx {
	case 1:
		return "av1"
	case 2:
		return "h264"
	case 3:
		return "vp9"
	case 4:
		return "vp8"
	default:
		return "hevc"
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
