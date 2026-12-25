package main

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/audio"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

type sessionToolbarCache struct {
	valid           bool
	locale          string
	shortcutEnabled bool
	shortcutRaw     [10]string
	prefs           ShortcutPrefs
	filesTooltip    string
	diagTooltip     string
	disconnectTip   string
	builds          int

	metaValid     bool
	metaHeight    int
	metaFPS       int
	metaChroma444 bool
	metaTransport uint8 // 0=none, 1=P2P, 2=TURN
	metaRTTMs     int
	metaText      string
}

func (cs *controllerSession) filesChannelReady() bool {
	if cs == nil {
		return false
	}
	if cs.filesReadyBound.Load() {
		return cs.filesReadyAtomic.Load()
	}
	cs.mu.Lock()
	ready := cs.filesReady
	cs.mu.Unlock()
	return ready
}

func (a *app) cachedToolbarShortcuts(cs *controllerSession) (prefs ShortcutPrefs, filesTip, diagTip, disconnectTip string) {
	if a == nil {
		return defaultShortcutPrefs(), tr("File Transfer"), tr("Toggle Diagnostics"), tr("Disconnect Session")
	}
	if cs == nil || len(shortcutSpecs) > len(cs.toolbarCache.shortcutRaw) {
		p := a.shortcutPrefs()
		return p,
			formatSessionToolTipWithShortcut("File Transfer", "", p, shortcutSendFile, runtime.GOOS),
			formatSessionToolTipWithShortcut("Toggle Diagnostics", "", p, shortcutToggleDiagnostics, runtime.GOOS),
			formatSessionToolTipWithShortcut("Disconnect Session", "", p, shortcutDisconnect, runtime.GOOS)
	}
	rawPrefs := a.localPrefs.Shortcuts
	enabled := rawPrefs.Enabled == nil || *rawPrefs.Enabled
	locale := appLocale()
	var sig [10]string
	for i, spec := range shortcutSpecs {
		if rawPrefs.Bindings != nil {
			if v, ok := rawPrefs.Bindings[spec.ID]; ok {
				sig[i] = v
				continue
			}
		}
		sig[i] = spec.DefaultCombo
	}
	if cs.toolbarCache.valid &&
		cs.toolbarCache.locale == locale &&
		cs.toolbarCache.shortcutEnabled == enabled &&
		cs.toolbarCache.shortcutRaw == sig {
		return cs.toolbarCache.prefs, cs.toolbarCache.filesTooltip, cs.toolbarCache.diagTooltip, cs.toolbarCache.disconnectTip
	}
	p := a.shortcutPrefs()
	filesTip = formatSessionToolTipWithShortcut("File Transfer", "", p, shortcutSendFile, runtime.GOOS)
	diagTip = formatSessionToolTipWithShortcut("Toggle Diagnostics", "", p, shortcutToggleDiagnostics, runtime.GOOS)
	disconnectTip = formatSessionToolTipWithShortcut("Disconnect Session", "", p, shortcutDisconnect, runtime.GOOS)
	cs.toolbarCache.valid = true
	cs.toolbarCache.locale = locale
	cs.toolbarCache.shortcutEnabled = enabled
	cs.toolbarCache.shortcutRaw = sig
	cs.toolbarCache.prefs = p
	cs.toolbarCache.filesTooltip = filesTip
	cs.toolbarCache.diagTooltip = diagTip
	cs.toolbarCache.disconnectTip = disconnectTip
	cs.toolbarCache.builds++
	return p, filesTip, diagTip, disconnectTip
}

func (cs *controllerSession) closeAllSessionPopovers() {
	if cs == nil {
		return
	}
	wasOpen := cs.displayPopoverOpen || cs.audioPopoverOpen || cs.actionsPopoverOpen
	cs.displayPopoverOpen = false
	cs.audioPopoverOpen = false
	cs.actionsPopoverOpen = false
	if wasOpen && !cs.closed.Load() && !cs.ended.Load() && !cs.isNonDesktopMode() && !cs.isFileManagerOpen() {
		cs.stageFocusPending.Store(true)
	}
}

func compactSessionMeta(cs *controllerSession) string {
	if cs == nil {
		return ""
	}
	height := 0
	fps := -1
	if cs.videoFPSIndex >= 0 && cs.videoFPSIndex < len(protocol.VideoFPSOptions) &&
		cs.videoResolutionIndex >= 0 && cs.videoResolutionIndex < len(cs.resolutionPresets) {
		height = cs.resolutionPresets[cs.videoResolutionIndex].Height
		if cs.hasMeasuredFPS.Load() {
			fps = max(0, int(cs.renderedFPS.Load()))
			if fps == 0 && !cs.videoDecodeStalled(time.Now()) {
				// Idle desktop (encoder quiet because nothing changed): hide the
				// counter instead of flashing "0fps", which read as a failure.
				fps = -1
			}
		} else if target := protocol.VideoFPSOptions[cs.videoFPSIndex]; target > 0 {
			fps = target
		}
	}
	chroma444 := cs.videoChroma444Active.Load()
	rttMs := compactSessionRTTMillis(cs.measuredRTTMicros.Load())
	var transport uint8
	if cs.forceRelay || cs.videoRelayActive.Load() {
		transport = 2
	} else if cs.pathLabelBound.Load() {
		if cs.pathKnownAtomic.Load() {
			if cs.pathIsRelayAtomic.Load() {
				transport = 2
			} else {
				transport = 1
			}
		}
	} else {
		cs.mu.Lock()
		pathLabel := strings.TrimSpace(cs.pathLabel)
		cs.mu.Unlock()
		if pathLabel != "" {
			isRelay := strings.Contains(strings.ToLower(pathLabel), "relay")
			if isRelay {
				transport = 2
			} else {
				transport = 1
			}
			// Latch once the real WebRTC candidate pair is resolved so subsequent
			// video frames avoid cs.mu.Lock() without requiring session_start edits.
			if cs.channelsBound.Load() {
				cs.pathIsRelayAtomic.Store(isRelay)
				cs.pathKnownAtomic.Store(true)
				cs.pathLabelBound.Store(true)
			}
		}
	}
	if cs.toolbarCache.metaValid &&
		cs.toolbarCache.metaHeight == height &&
		cs.toolbarCache.metaFPS == fps &&
		cs.toolbarCache.metaChroma444 == chroma444 &&
		cs.toolbarCache.metaTransport == transport &&
		cs.toolbarCache.metaRTTMs == rttMs {
		return cs.toolbarCache.metaText
	}
	var parts []string
	if height > 0 {
		parts = append(parts, fmt.Sprintf("%dp", height))
	}
	if fps >= 0 {
		parts = append(parts, fmt.Sprintf("%dfps", fps))
	}
	if chroma444 {
		parts = append(parts, "4:4:4")
	}
	switch transport {
	case 1:
		parts = append(parts, "P2P")
	case 2:
		parts = append(parts, "TURN")
	}
	if rttMs > 0 {
		parts = append(parts, "RTT "+strconv.Itoa(rttMs)+"ms")
	}
	text := strings.Join(parts, " · ")
	cs.toolbarCache.metaValid = true
	cs.toolbarCache.metaHeight = height
	cs.toolbarCache.metaFPS = fps
	cs.toolbarCache.metaChroma444 = chroma444
	cs.toolbarCache.metaTransport = transport
	cs.toolbarCache.metaRTTMs = rttMs
	cs.toolbarCache.metaText = text
	return text
}

// compactSessionRTTMillis rounds the measured ICE round-trip time to whole
// milliseconds and ignores the zero value telemetry reports before the first
// candidate pair succeeds, so the top bar never shows a bogus 0 ms.
func compactSessionRTTMillis(micros int64) int {
	if micros <= 0 {
		return 0
	}
	ms := int((micros + 500) / 1000)
	if ms < 1 {
		return 0
	}
	return ms
}

func sessionCompactPillButton(
	c *ui.Context,
	p palette,
	icon *ui.SVG,
	visibleLabel string,
	accessibleLabel string,
	chevron bool,
	active bool,
	danger bool,
	disabled bool,
	onClick func(),
) ui.Element {
	translated := tr(visibleLabel)
	a11yLabel := translated
	if strings.TrimSpace(accessibleLabel) != "" {
		a11yLabel = tr(accessibleLabel)
	}
	btn := ui.ButtonBase(c).
		Label(a11yLabel).
		Height(26).
		Radius(7).
		Gap(5).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Disabled(disabled)
	if translated == "" && !chevron {
		btn.Width(26)
	} else {
		btn.PaddingX(8)
	}
	bg := p.FlatButtonBG
	border := p.Border
	fg := p.Text
	if active {
		bg = p.Accent
		border = p.AccentBorder
		fg = p.AccentText
	}
	if danger {
		bg = p.DangerSoft
		border = p.DangerBorder
		fg = p.Danger
	}
	if !disabled {
		if btn.Pressed() {
			bg = p.SurfacePressed
		} else if btn.Hovered() && !active && !danger {
			bg = p.FlatButtonHoverBG
		}
	}
	rm := reduceMotion12T(c)
	btn.Background(bg).Border(1, border)
	if translated == "" {
		apply12TCompactButtonMotion(c, btn, disabled)
	} else {
		apply12TButtonMotion(c, btn, disabled)
	}
	btn.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(13, 13).TextColor(fg)
		}
		// The live telemetry label is "1440p · 30fps · P2P · RTT 14ms". Paint the
		// latency segment with a health tone so a slow path is visible at a
		// glance instead of hiding inside one neutral-colored string.
		main, rtt, hasRTT := splitCompactRTT(translated)
		if main != "" {
			mainTxt := ui.Text(c, main).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
			applyCompactMetaRoll(mainTxt, translated, rm)
		}
		if hasRTT {
			if main != "" {
				ui.Text(c, "·").FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
			}
			rttTxt := ui.Text(c, localizedRTTLabel(rtt)).FontSize(11.5).FontWeight(600).TextColor(rttToneColor(p, parseCompactRTTMillis(rtt))).SingleLine()
			applyCompactMetaRoll(rttTxt, translated, rm)
		}
		if chevron {
			ui.Icon(c, chevronDownSVG).Size(10, 10).TextColor(fg)
		}
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
	return btn
}

func shortcutHintLabel(prefs ShortcutPrefs, actionID string) string {
	if !prefs.IsEnabled() {
		return ""
	}
	binding := strings.TrimSpace(prefs.Binding(actionID))
	if binding == "" {
		return ""
	}
	return formatShortcutDisplay(binding, runtime.GOOS)
}

func styleSessionPopoverPanel(c *ui.Context, p palette, panel ui.Element, anchor ui.Element, key string) {
	styleSessionPopoverPanelForEdge(c, p, panel, anchor, uibridge.FullscreenHandleEdgeTop, key)
}

func styleSessionPopoverPanelForEdge(c *ui.Context, p palette, panel ui.Element, anchor ui.Element, edge uint8, key string) {
	shadowCol := ui.RGBA(40, 24, 58, 0.16)
	if p.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.52)
	}
	switch edge {
	case uibridge.FullscreenHandleEdgeLeft:
		panel.AttachTo(anchor, ui.AnchorTopRight, ui.AnchorTopLeft).
			Margin(0, 0, 0, 8)
	case uibridge.FullscreenHandleEdgeRight:
		panel.AttachTo(anchor, ui.AnchorTopLeft, ui.AnchorTopRight).
			Margin(0, 8, 0, 0)
	default:
		panel.AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).
			Margin(6, 0, 0, 0)
	}
	panel.Radius(12).
		Background(p.CardBG).
		Border(1, p.Border).
		Shadow(0, 12, 32, 0, shadowCol)
	motion.ApplyPopoverTransition(panel, "12t-session-pop:"+key, reduceMotion12T(c))
}

func sessionPopoverActionRow(c *ui.Context, p palette, icon *ui.SVG, title, subtitle, shortcutHint string, disabled bool, onClick func()) {
	btn := ui.ButtonBase(c).
		Label(tr(title)).
		WidthPercent(100).
		Padding(8, 10).
		Radius(8).
		Background(p.SurfaceSubtle).
		Border(1, p.Border).
		Disabled(disabled)
	if !disabled {
		if btn.Pressed() {
			btn.Background(p.SurfacePressed)
		} else if btn.Hovered() {
			btn.Background(p.FlatButtonHoverBG)
		}
	}
	apply12TButtonMotion(c, btn, disabled)
	titleColor := p.Text
	iconColor := p.TextMuted
	if disabled {
		titleColor = p.TextMuted
	}
	btn.Children(func() {
		ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
			if icon != nil {
				ui.Box(c).Width(16).Height(16).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
					ui.Icon(c, icon).Size(15, 15).TextColor(iconColor)
				})
			}
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				tText(c, title).FontSize(12).FontWeight(600).TextColor(titleColor)
				if strings.TrimSpace(subtitle) != "" {
					tText(c, subtitle).FontSize(10.5).LineHeight(1.3).TextColor(p.TextMuted)
				}
			})
			if shortcutHint != "" {
				ui.Box(c).Padding(2, 6).Radius(5).Background(p.TopBarBG).Border(1, p.Border).Shrink(0).Children(func() {
					ui.Text(c, shortcutHint).FontSize(10).TextColor(p.TextMuted)
				})
			}
		})
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
}

func sessionPopoverToggleRow(c *ui.Context, p palette, title, subtitle, shortcutHint string, on bool, disabled bool, onToggle func()) {
	btn := ui.ButtonBase(c).
		Label(tr(title)).
		WidthPercent(100).
		Padding(8, 10).
		Radius(8).
		Background(p.SurfaceSubtle).
		Border(1, p.Border).
		Disabled(disabled)
	if on && !disabled {
		btn.Background(p.AccentSoft).Border(1, p.AccentSoftBorder)
	}
	if !disabled {
		if btn.Pressed() {
			btn.Background(p.SurfacePressed)
		} else if btn.Hovered() && !on {
			btn.Background(p.FlatButtonHoverBG)
		}
	}
	apply12TButtonMotion(c, btn, disabled)
	titleColor := p.Text
	if disabled {
		titleColor = p.TextMuted
	}
	btn.Children(func() {
		ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					tText(c, title).FontSize(12).FontWeight(600).TextColor(titleColor)
					if shortcutHint != "" {
						ui.Box(c).Padding(1, 5).Radius(4).Background(p.TopBarBG).Border(1, p.Border).Shrink(0).Children(func() {
							ui.Text(c, shortcutHint).FontSize(9.5).TextColor(p.TextMuted)
						})
					}
				})
				if strings.TrimSpace(subtitle) != "" {
					tText(c, subtitle).FontSize(10.5).LineHeight(1.3).TextColor(p.TextMuted)
				}
			})
			togglePill(c, p, on, disabled)
		})
	})
	if btn.Clicked() && !disabled && onToggle != nil {
		onToggle()
	}
}

func sessionChoiceBar(c *ui.Context, p palette, labels []string, selectedIdx int, tooltip string, onSelect func(int)) ui.Element {
	opts := make([]sessionChoiceOption, len(labels))
	for i, lbl := range labels {
		opts[i] = sessionChoiceOption{Label: lbl}
	}
	return sessionChoiceBarOptions(c, p, opts, selectedIdx, tooltip, onSelect)
}

func sessionChoiceBarOptions(c *ui.Context, p palette, options []sessionChoiceOption, selectedIdx int, tooltip string, onSelect func(int)) ui.Element {
	trackBG := p.TopBarBG
	if p.Dark {
		trackBG = p.WindowBG
	}
	row := ui.Row(c).
		Grow(1).
		MinWidth(0).
		Padding(2, 2).
		Gap(2).
		Radius(8).
		Background(trackBG).
		Border(1, p.Border).
		AlignItems(ui.Center)
	if tooltip != "" {
		row.Tooltip(tooltip)
	}
	var keyParts []string
	for _, opt := range options {
		keyParts = append(keyParts, opt.Label)
	}
	groupKey := "12t-choice:" + strings.Join(keyParts, "|")
	row.Children(func() {
		for idx, rawOpt := range options {
			i := idx
			opt := rawOpt
			lbl := opt.Label
			active := i == selectedIdx && !opt.Disabled
			flexWeight := float32(1)
			if len([]rune(lbl)) > 10 {
				flexWeight = 1.8
			}
			btn := ui.ButtonBase(c).
				Label(lbl).
				Grow(flexWeight).
				Basis(0).
				MinWidth(0).
				Height(24).
				Padding(0, 6).
				Radius(6).
				Center()
			if opt.Disabled {
				// MyGo halves a disabled element's alpha by itself; matching the N4
				// kit keeps our 0.72 instead of an unreadable 0.36.
				btn.Disabled(true).DimDisabled(false).Opacity(0.72)
			}
			if opt.Tooltip != "" {
				btn.Tooltip(opt.Tooltip)
			}
			fg := p.TextMuted
			if opt.Disabled {
				fg = p.TextMuted
			} else if active {
				fg = p.AccentText
			} else if btn.Pressed() {
				btn.Background(p.SurfacePressed)
				fg = p.Text
			} else if btn.Hovered() {
				btn.Background(p.FlatButtonHoverBG)
				fg = p.Text
			}
			apply12TMatchedItemZ(btn, active)
			apply12TButtonMotion(c, btn, opt.Disabled)
			btn.Children(func() {
				if active {
					render12TMatchedThumb(c, groupKey, 6, p.Accent, p.AccentBorder, false)
				}
				ui.Row(c).AlignItems(ui.Center).ZIndex(1).Children(func() {
					ui.Text(c, lbl).FontSize(11).FontWeight(600).TextColor(fg).SingleLine()
				})
			})
			if btn.Clicked() && !opt.Disabled && onSelect != nil {
				onSelect(i)
			}
		}
	})
	return row
}

func sessionSettingCard(c *ui.Context, p palette, body func()) {
	ui.Column(c).
		WidthPercent(100).
		Padding(7, 10).
		Gap(5).
		Radius(10).
		Background(p.SurfaceSubtle).
		Border(1, p.Border).
		Children(body)
}

func sessionCardToggleRow(c *ui.Context, p palette, title, subtitle string, on, disabled bool, onToggle func()) {
	btn := ui.ButtonBase(c).
		Label(tr(title)).
		WidthPercent(100).
		Padding(4, 4).
		Radius(6).
		Disabled(disabled)
	if !disabled {
		if btn.Pressed() {
			btn.Background(p.SurfacePressed)
		} else if btn.Hovered() {
			btn.Background(p.FlatButtonHoverBG)
		}
	}
	apply12TButtonMotion(c, btn, disabled)
	titleColor := p.Text
	if disabled {
		titleColor = p.TextMuted
	}
	btn.Children(func() {
		ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
				tText(c, title).FontSize(11.5).FontWeight(600).TextColor(titleColor).SingleLine()
				if strings.TrimSpace(subtitle) != "" {
					tText(c, subtitle).FontSize(10).LineHeight(1.25).TextColor(p.TextMuted)
				}
			})
			togglePill(c, p, on, disabled)
		})
	})
	if btn.Clicked() && !disabled && onToggle != nil {
		onToggle()
	}
}

func sessionSettingInlineRow(c *ui.Context, p palette, label string, buildControl func()) {
	labelW := float32(76)
	if strings.HasPrefix(strings.ToLower(appLocale()), "zh") {
		labelW = 54
	}
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Width(labelW).Shrink(0).AlignItems(ui.Center).Children(func() {
			tText(c, label).FontSize(11).FontWeight(600).TextColor(p.TextMuted).SingleLine()
		})
		if buildControl != nil {
			buildControl()
		}
	})
}

func (cs *controllerSession) displayPopoverMaxHeight() float32 {
	// Headless tests have no window to measure: assume the smallest session
	// window (600 high) and apply the same reserve as the real-window path,
	// instead of a fallback as tall as the test window, which the window
	// clamps and leaves the popover's last rows unreachable.
	maxH := float32(600 - 104)
	if cs != nil && cs.app != nil {
		if win := cs.app.sessionWin.Load(); win != nil && !win.IsDestroyed() {
			if _, wh := win.ContentSize(); wh > 220 {
				maxH = float32(max(wh-104, 320))
			}
		}
	}
	return maxH
}

func (cs *controllerSession) renderDisplayPopoverContent(c *ui.Context, p palette) {
	ui.Column(c).Width(388).Padding(9, 10).Gap(6).Children(func() {
		ui.Row(c).WidthPercent(100).Padding(0, 2).Gap(8).AlignItems(ui.Center).Children(func() {
			tText(c, "Display settings").FontSize(12.5).FontWeight(700).TextColor(p.Text).SingleLine()
			ui.Box(c).Grow(1)
			sessionToolButton(c, p, "Fit window", false, false, false, cs.snapWindowToRemoteAspect).
				Height(22).
				Tooltip(tr("Trim empty black bars by resizing the window to match the remote display aspect ratio."))
		})

		ui.Scroll(c).WidthPercent(100).MaxHeight(cs.displayPopoverMaxHeight()).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
				sessionSettingCard(c, p, func() {
					sessionSettingInlineRow(c, p, "Scaling", func() {
						fitIdx := cs.fitMode
						if fitIdx != sessionFitFill && fitIdx != sessionFitActual {
							fitIdx = sessionFitContain
						}
						sessionChoiceBar(c, p, []string{tr("Fit"), tr("Fill"), tr("1:1")}, fitIdx, "", cs.setFitMode)
					})

					if len(cs.resolutionPresets) > 0 {
						sessionSettingInlineRow(c, p, "Resolution", func() {
							if len(cs.resolutionPresets) <= 4 {
								labels := make([]string, len(cs.resolutionPresets))
								for idx, preset := range cs.resolutionPresets {
									labels[idx] = preset.Name
								}
								sessionChoiceBar(c, p, labels, clampSegmentedIndex(cs.videoResolutionIndex, len(labels)), "", func(presetIdx int) {
									cs.applyVideoResolutionChoice(presetIdx)
								})
							} else {
								ui.Row(c).Grow(1).MinWidth(0).Wrap().Gap(4).Children(func() {
									for idx, preset := range cs.resolutionPresets {
										presetIdx := idx
										active := presetIdx == cs.videoResolutionIndex
										sessionToolButton(c, p, preset.Name, active, false, false, func() {
											cs.applyVideoResolutionChoice(presetIdx)
										}).Height(24)
									}
								})
							}
						})

						sessionSettingInlineRow(c, p, "Frame rate", func() {
							if cs.videoFPSIndex < 0 || cs.videoFPSIndex >= len(protocol.VideoFPSOptions) {
								cs.videoFPSIndex = protocol.FPSIndex(60)
							}
							sessionChoiceBar(
								c, p,
								[]string{"30", "60", "90", "120"},
								cs.videoFPSIndex,
								cs.fpsControlTooltip(),
								func(idx int) {
									cs.applyVideoFPSChoice(idx)
								},
							)
						})
					}
				})

				if len(cs.resolutionPresets) > 0 {
					sessionSettingCard(c, p, func() {
						codecOpts, _, selectedCodecIdx, codecHint := cs.codecUIState()
						if len(codecOpts) > 0 {
							sessionSettingInlineRow(c, p, "Codec", func() {
								sessionChoiceBarOptions(
									c, p, codecOpts, selectedCodecIdx,
									codecHint,
									cs.applyVideoCodecChoice,
								)
							})
							if codecHint != "" {
								ui.Text(c, codecHint).FontSize(10).LineHeight(1.3).TextColor(p.TextMuted)
							}
							cs.render12TCodecRecommendRow(c, p)
						}
						cs.renderSessionDecoderSection(c, p)
					})

					sessionSettingCard(c, p, func() {
						cs.renderSessionBitrateSection(c, p)
						ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
						sharpOn, sharpDisabled, sharpSub := cs.sharpText444UIState()
						sessionCardToggleRow(
							c, p, "Sharp Text (4:4:4)", sharpSub,
							sharpOn, sharpDisabled,
							cs.toggleSharpText444,
						)
					})

					if cs.app != nil {
						cs.app.renderLegacyTURNNodeSelector(c, p, true)
					}
				}

				if len(cs.monitors) == 0 && len(cs.resolutionPresets) == 0 {
					tText(c, "Waiting for remote display info…").FontSize(11.5).TextColor(p.TextMuted)
				}
			})
		})
	})
}

func (cs *controllerSession) renderAudioPopoverContent(c *ui.Context, p palette, access protocol.Permissions, scPrefs ShortcutPrefs, sysOn, micOn bool) {
	ui.Column(c).Width(284).Padding(14, 14).Gap(8).Children(func() {
		tText(c, "Audio settings").FontSize(12.5).FontWeight(700).TextColor(p.Text)
		sysSub := "Play audio from the remote computer."
		if !access.AudioSystem {
			sysSub = "Permission off"
		}
		sessionPopoverToggleRow(
			c, p, "System sound", sysSub,
			shortcutHintLabel(scPrefs, shortcutToggleSystemAudio),
			sysOn, !access.AudioSystem,
			func() { cs.toggleAudio(audio.SourceSystem) },
		)
		micSub := "Stream remote microphone audio."
		if !access.AudioMic {
			micSub = "Permission off"
		}
		sessionPopoverToggleRow(
			c, p, "Microphone", micSub,
			shortcutHintLabel(scPrefs, shortcutToggleMic),
			micOn, !access.AudioMic,
			func() { cs.toggleAudio(audio.SourceMicrophone) },
		)
	})
}

func (cs *controllerSession) renderActionsPopoverContent(c *ui.Context, p palette, access protocol.Permissions, scPrefs ShortcutPrefs) {
	_, winH := c.Size()
	maxH := float32(640)
	if winH > 220 {
		maxH = min(float32(640), max(float32(320), winH-96))
	}
	ui.Column(c).Width(340).Padding(14, 14).Gap(10).Children(func() {
		ui.Scroll(c).WidthPercent(100).MaxHeight(maxH).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
				tText(c, "Quick actions").FontSize(11).FontWeight(700).TextColor(p.TextMuted)
				ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
					allWindowsSub := "View and switch all open remote windows."
					showDesktopSub := "Minimize open windows to reveal the remote desktop."
					cadSub := "Send system security attention sequence to remote PC."
					revealSub := "Wake the lock screen and press Enter to reveal the password field."
					canKey := cs.inputAllowed("key")
					if !access.Keyboard {
						allWindowsSub = "Permission off"
						showDesktopSub = "Permission off"
						cadSub = "Permission off"
						revealSub = "Permission off"
					} else if cs.localViewOnly.Load() {
						allWindowsSub = "View only"
						showDesktopSub = "View only"
						cadSub = "View only"
						revealSub = "View only"
					}
					if cs.shouldShowRemoteScreenLockBanner() {
						sessionPopoverActionRow(
							c, p, keySVG, "Show password box", revealSub,
							remoteSystemActionHint(cs.targetPlatform, protocol.SystemActionRevealPasswordPrompt),
							!canKey,
							func() {
								cs.actionsPopoverOpen = false
								cs.sendRevealPasswordPrompt()
							},
						)
					}
					sessionPopoverActionRow(
						c, p, allWindowsSVG, "Show All Windows", allWindowsSub,
						remoteSystemActionHint(cs.targetPlatform, protocol.SystemActionShowAllWindows),
						!canKey,
						func() {
							cs.actionsPopoverOpen = false
							cs.sendShowAllWindows()
						},
					)
					sessionPopoverActionRow(
						c, p, showDesktopSVG, "Show Desktop", showDesktopSub,
						remoteSystemActionHint(cs.targetPlatform, protocol.SystemActionShowDesktop),
						!canKey,
						func() {
							cs.actionsPopoverOpen = false
							cs.sendShowDesktop()
						},
					)
					sessionPopoverActionRow(
						c, p, shieldSVG, "Send Ctrl+Alt+Del", cadSub,
						shortcutHintLabel(scPrefs, shortcutSendCtrlAltDel),
						!canKey,
						func() {
							cs.actionsPopoverOpen = false
							cs.sendCtrlAltDel()
						},
					)
					sessionPopoverActionRow(
						c, p, monitorSVG, "Toggle Full Screen", "",
						shortcutHintLabel(scPrefs, shortcutToggleFullscreen),
						false,
						func() {
							cs.actionsPopoverOpen = false
							cs.executeSessionShortcut(shortcutToggleFullscreen)
						},
					)
				})
				ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
				tText(c, "Input options").FontSize(11).FontWeight(700).TextColor(p.TextMuted)
				ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
					sessionPopoverToggleRow(
						c, p, "Local cursor", "Show the local pointer over the remote screen when the remote cursor is hidden.",
						shortcutHintLabel(scPrefs, shortcutToggleLocalCursor),
						cs.localCursorEnabled(), false,
						cs.toggleLocalCursor,
					)
					if runtime.GOOS == "darwin" || strings.EqualFold(cs.targetPlatform, "darwin") || cs.swapCmdCtrl {
						sessionPopoverToggleRow(
							c, p, "Cmd↔Ctrl", "Swap Command and Control keys across macOS and Windows/Linux.",
							"",
							cs.swapCmdCtrl, false,
							cs.toggleSwapCmdCtrl,
						)
					}
					sessionPopoverToggleRow(
						c, p, "Remote IME", "Forward keys directly to the remote input method for native inline composition.",
						"",
						cs.useRemoteIME(), false,
						func() {
							cs.setRemoteIME(!cs.useRemoteIME())
						},
					)
					if cs.app != nil && cs.app.canRequestAddGuestSession(cs) {
						addLbl := "Add to My devices"
						if cs.app.grantRequestBusy {
							addLbl = "Waiting for host…"
						}
						primaryButton(c, p, addLbl, icons.SVG(icons.Plus), cs.app.grantRequestBusy, func() {
							tok := ""
							if cs.guestClient != nil {
								tok = cs.guestClient.AccessToken()
							}
							cs.closeAllSessionPopovers()
							cs.app.requestAddExternalGrant(cs.targetID, cs.targetName, tok, cs.showSessionToast)
						}).WidthPercent(100).Height(32)
						ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
					}
					isSessionScope := cs.app != nil && cs.app.autoLockScope() == autoLockScopeSession
					lockSub := "Global mode: syncs to Settings and all sessions."
					if !access.Keyboard {
						lockSub = "Permission off"
					} else if isSessionScope {
						lockSub = "This session only: locks remote screen on disconnect."
					}
					sessionPopoverToggleRow(
						c, p, "Auto-lock on disconnect", lockSub,
						"",
						access.Keyboard && cs.lockOnDisconnect.Load(), !access.Keyboard,
						cs.toggleLockOnDisconnect,
					)
					if cs.app != nil {
						ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
							globalBtn := filterChip(c, p, "Global", !isSessionScope, func() {
								if access.Keyboard {
									cs.app.setAutoLockScope(autoLockScopeGlobal, cs)
								}
							}).Grow(1)
							sessionBtn := filterChip(c, p, "This session", isSessionScope, func() {
								if access.Keyboard {
									cs.app.setAutoLockScope(autoLockScopeSession, cs)
								}
							}).Grow(1)
							if !access.Keyboard {
								globalBtn.Disabled(true).Opacity(0.55)
								sessionBtn.Disabled(true).Opacity(0.55)
							}
						})
					}
				})
			})
		})
	})
}

func (cs *controllerSession) clearLocalViewOnly() bool {
	if cs == nil || !cs.localViewOnly.Swap(false) {
		return false
	}
	cs.status = tr("Input enabled")
	cs.showSessionToast(tr("Input enabled"), badgeSuccess)
	cs.markUIStateDirty()
	return true
}

func (a *app) render12TSessionControls(c *ui.Context, p palette, cs *controllerSession, stageStatus sessionStageStatus, inFloatingCapsule bool) {
	scPrefs, filesTip, diagTip, disconnectTip := a.cachedToolbarShortcuts(cs)
	if cs != nil {
		access := cs.permissionSnapshot()
		switch {
		case cs.isShellMode():
			pillBadge(c, p, tr("Remote Shell"), badgeAccent)
			if tel, _, _ := cs.telemetrySnapshot(); tel.RTTMs > 0 {
				pillBadge(c, p, fmt.Sprintf("%.0f ms", tel.RTTMs), badgeSuccess)
			}
		case cs.isFilesMode():
			pillBadge(c, p, tr("File Transfer"), badgeAccent)
			if tel, _, _ := cs.telemetrySnapshot(); tel.RTTMs > 0 {
				pathLbl := tr("P2P Direct")
				if cs.forceRelay || tel.RelayActive {
					pathLbl = tr("TURN Relay")
				}
				rawPillBadge(c, p, fmt.Sprintf("● %.0f ms · %s", tel.RTTMs, pathLbl), badgeSuccess)
			}
			isFS := sessionWindowFullscreen(a, cs)
			fsLabel := "Fullscreen"
			if isFS {
				fsLabel = "Exit fullscreen"
			}
			a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
				c, p, icons.SVG(icons.Maximize), "", fsLabel, false, isFS, false, false,
				func() {
					cs.executeSessionShortcut(shortcutToggleFullscreen)
				},
			), fullscreenToggleTooltip(scPrefs, isFS))
		case !cs.isNonDesktopMode():
			filesReady := cs.filesChannelReady()
			sysOn := cs.audioSystemOn.Load()
			micOn := cs.audioMicOn.Load()

			if cs.localViewOnly.Load() {
				a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
					c, p, nil, "View only", "View only", false, true, false, false,
					func() { cs.clearLocalViewOnly() },
				), tr("View-only mode is active. Click to enable mouse & keyboard control."))
			} else if !access.Mouse && !access.Keyboard {
				pillBadge(c, p, "View only", badgeNeutral)
			}

			// Merged Telemetry + Diagnostics trigger: shows live resolution/FPS/path
			// when streaming and opens the live diagnostics drawer on click.
			diagLabel := "Diagnostics"
			if !stageStatus.Visible {
				if meta := compactSessionMeta(cs); meta != "" {
					diagLabel = meta
				}
			} else if inFloatingCapsule {
				diagLabel = ""
			}
			a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
				c, p, activitySVG, diagLabel, "Diagnostics / PIN", false, cs.diagnosticsOpen.Load(), false, false,
				func() {
					cs.closeAllSessionPopovers()
					cs.diagnosticsOpen.Store(!cs.diagnosticsOpen.Load())
				},
			), diagTip)

			ui.Box(c).Width(1).Height(15).Background(p.Border).Shrink(0)

			displayBtn := a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
				c, p, monitorSVG, "Display", "Display settings", true, cs.displayPopoverOpen, false, false,
				func() {
					next := !cs.displayPopoverOpen
					cs.closeAllSessionPopovers()
					cs.displayPopoverOpen = next
				},
			), tr("Display settings"))
			ui.PopoverBase(c, displayBtn, &cs.displayPopoverOpen, func(panel ui.Element) {
				styleSessionPopoverPanel(c, p, panel, displayBtn, "display")
				cs.renderDisplayPopoverContent(c, p)
			})

			actionsBtn := a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
				c, p, slidersSVG, "Controls", "Control actions", true, cs.actionsPopoverOpen, false, false,
				func() {
					next := !cs.actionsPopoverOpen
					cs.closeAllSessionPopovers()
					cs.actionsPopoverOpen = next
				},
			), tr("Control actions"))
			ui.PopoverBase(c, actionsBtn, &cs.actionsPopoverOpen, func(panel ui.Element) {
				styleSessionPopoverPanel(c, p, panel, actionsBtn, "actions")
				cs.renderActionsPopoverContent(c, p, access, scPrefs)
			})

			audioIcon := volumeSVG
			if !sysOn && !micOn {
				audioIcon = icons.SVG(icons.VolumeOff)
			}
			soundBtn := a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
				c, p, audioIcon, "", "Audio settings", false, cs.audioPopoverOpen, false, false,
				func() {
					next := !cs.audioPopoverOpen
					cs.closeAllSessionPopovers()
					cs.audioPopoverOpen = next
				},
			), tr("Audio settings"))
			ui.PopoverBase(c, soundBtn, &cs.audioPopoverOpen, func(panel ui.Element) {
				styleSessionPopoverPanel(c, p, panel, soundBtn, "audio")
				cs.renderAudioPopoverContent(c, p, access, scPrefs, sysOn, micOn)
			})

			filesLabel := ""
			if cs.fileMgr != nil {
				if active := cs.fileMgr.activeTaskCount(); active > 0 {
					filesLabel = fmt.Sprintf("%d", active)
				}
			}
			a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
				c, p, fileUploadSVG, filesLabel, "File Transfer", false, cs.isFileManagerOpen(), false, !filesReady || !access.Files,
				func() {
					cs.closeAllSessionPopovers()
					cs.toggleFileManager()
				},
			), filesTip)

			pfLabel := ""
			if mgr := a.portForwardManagerIfCreated(); mgr != nil {
				if active := mgr.activeRuleCountForDevice(cs.targetID); active > 0 {
					pfLabel = fmt.Sprintf("%d", active)
				}
			}
			pfOwner := a.sessionPortForwardOwner(cs)
			pfModalActive := a.pfUI.open && a.portForwardModalOwner() == pfOwner && a.pfUI.deviceID == cs.targetID
			a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
				c, p, icons.SVG(icons.PortForward), pfLabel, "Port forwarding", false, pfModalActive, false, !access.PortForward,
				func() {
					cs.closeAllSessionPopovers()
					if dev, ok := a.selectedDeviceByID(cs.targetID); ok {
						a.openPortForwardModalWithOwner(dev, pfOwner)
					} else {
						a.openPortForwardModalWithOwner(client.Device{
							ID:       cs.targetID,
							Name:     cs.targetName,
							Platform: cs.targetPlatform,
							Online:   true,
							Role:     "target",
						}, pfOwner)
					}
				},
			), tr("Port forwarding"))

			ui.Box(c).Width(1).Height(15).Background(p.Border).Shrink(0)

			isFS := sessionWindowFullscreen(a, cs)
			if isFS {
				if a.fullscreenChromeHidden {
					a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
						c, p, icons.SVG(icons.ChevronDown), "", "Pin top bar", false, false, false, false,
						func() {
							a.setFullscreenChromeHidden(cs, false)
						},
					), tr("Pin top bar"))
				} else {
					a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
						c, p, icons.SVG(icons.ChevronUp), "", "Hide top bar", false, false, false, false,
						func() {
							a.setFullscreenChromeHidden(cs, true)
						},
					), tr("Hide top bar"))
				}
			}
			fsLabel := "Fullscreen"
			if isFS {
				fsLabel = "Exit fullscreen"
			}
			a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
				c, p, icons.SVG(icons.Maximize), "", fsLabel, false, isFS, false, false,
				func() {
					cs.executeSessionShortcut(shortcutToggleFullscreen)
				},
			), fullscreenToggleTooltip(scPrefs, isFS))
		}
	}
	a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
		c, p, nil, "Disconnect", "Disconnect", false, false, true, false,
		func() {
			if cs != nil {
				cs.closeAllSessionPopovers()
			}
			a.closeSession()
		},
	), disconnectTip)
	if inFloatingCapsule && cs != nil && a.fullscreenChromeHidden {
		a.sessionChromeTooltip(c, p, cs, sessionCompactPillButton(
			c, p, icons.SVG(icons.ChevronUp), "", "Collapse", false, false, false, false,
			func() {
				cs.closeAllSessionPopovers()
				a.setFullscreenChromePeek(cs, false)
			},
		), tr("Collapse"))
	}
}

func (a *app) renderSessionTopBar(c *ui.Context, p palette, cs *controllerSession, stageStatus sessionStageStatus) {
	ui.Row(c).
		Height(34).
		WidthPercent(100).
		Shrink(0).
		Padding(0, 10, 0, 12).
		Gap(6).
		AlignItems(ui.Center).
		Background(p.TopBarBG).
		Children(func() {
			ui.Row(c).Gap(7).AlignItems(ui.Center).Shrink(0).DragWindow().Children(func() {
				deskpeerMark(c, p, 18)
				title := tr("DeskPeer Session")
				if cs != nil && strings.TrimSpace(cs.targetName) != "" {
					title = strings.TrimSpace(cs.targetName)
				}
				ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(p.Text).SingleLine().TruncateMiddle().MaxWidth(180)
			})
			if cs != nil && cs.isAgentMode() {
				pillBadge(c, p, tr("Agent CLI"), badgeAccent)
				if tel, _, _ := cs.telemetrySnapshot(); tel.RTTMs > 0 {
					pillBadge(c, p, fmt.Sprintf("%.0f ms", tel.RTTMs), badgeSuccess)
				}
			}
			ui.Box(c).Grow(1).HeightPercent(100).DragWindow()
			a.render12TSessionControls(c, p, cs, stageStatus, false)
		})
}

func clampSegmentedIndex(index, count int) int {
	if count <= 0 || index < 0 || index >= count {
		return 0
	}
	return index
}

func (cs *controllerSession) clampedVideoCodecIndex(count int) int {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	clamped := clampSegmentedIndex(cs.videoCodecIndex, count)
	if cs.videoCodecIndex != clamped {
		cs.videoCodecIndex = clamped
	}
	return clamped
}

func (cs *controllerSession) setVideoCodecIndex(index int) {
	cs.mu.Lock()
	cs.videoCodecIndex = clampSegmentedIndex(index, len(cs.videoCodecChoices))
	cs.mu.Unlock()
}

func (cs *controllerSession) reconcileVideoCodecIndex(activeCodec protocol.VideoCodec) {
	if cs == nil {
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	choices := cs.videoCodecChoices
	if len(choices) == 0 {
		cs.videoCodecIndex = 0
		return
	}
	negotiated := cs.effectiveNegotiatedCodecsLocked()
	isUsable := func(c protocol.VideoCodec) bool {
		if c == "" || c == protocol.VideoCodecAuto || !slices.Contains(choices, c) {
			return false
		}
		if len(negotiated) > 0 && (!protocol.VideoCodecSupported(c, negotiated) || cs.isNativeDecodeBlocked(c)) {
			return false
		}
		return true
	}
	target := normalizePreferredVideoCodec(cs.preferredVideoCodec)
	if !isUsable(target) {
		switch {
		case isUsable(activeCodec):
			target = activeCodec
		case len(negotiated) > 0:
			target = cs.selectBestUsableNegotiatedCodec(target, negotiated)
		}
	}
	for index, choice := range choices {
		if choice == target {
			cs.preferredVideoCodec = target
			cs.videoCodecIndex = clampSegmentedIndex(index, len(choices))
			return
		}
	}
	if activeCodec != "" && activeCodec != protocol.VideoCodecAuto {
		for index, choice := range choices {
			if choice == activeCodec {
				cs.preferredVideoCodec = activeCodec
				cs.videoCodecIndex = clampSegmentedIndex(index, len(choices))
				return
			}
		}
	}
	for index, choice := range choices {
		if choice != "" && choice != protocol.VideoCodecAuto {
			cs.preferredVideoCodec = choice
			cs.videoCodecIndex = clampSegmentedIndex(index, len(choices))
			return
		}
	}
	cs.videoCodecIndex = 0
}
