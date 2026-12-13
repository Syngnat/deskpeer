package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/updatecache"
)

type updateProxyUIState struct {
	initialized      bool
	mode             int // 0=system, 1=direct, 2=manual
	scheme           int // 0=http, 1=https, 2=socks5
	address          string
	username         string
	password         string
	showPassword     bool
	testing          bool
	testSeq          uint64
	status           string
	err              string
	sourceProbing    bool
	sourceProbed     bool
	sourceProbeSeq   uint64
	mirrorConfigured bool
	mirrorReachable  bool
	mirrorRTTMs      int
	githubReachable  bool
	githubRTTMs      int
	probeSourcesFn   func(context.Context) updatecache.SourceProbeSummary
}

func updateProxyModeToIdx(mode string) int {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case updatecache.ProxyModeDirect:
		return 1
	case updatecache.ProxyModeManual:
		return 2
	default:
		return 0
	}
}

func updateProxyIdxToMode(idx int) string {
	switch idx {
	case 1:
		return updatecache.ProxyModeDirect
	case 2:
		return updatecache.ProxyModeManual
	default:
		return updatecache.ProxyModeSystem
	}
}

func updateProxySchemeToIdx(scheme string) int {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case updatecache.ProxySchemeHTTPS:
		return 1
	case updatecache.ProxySchemeSOCKS5:
		return 2
	default:
		return 0
	}
}

func updateProxyIdxToScheme(idx int) string {
	switch idx {
	case 1:
		return updatecache.ProxySchemeHTTPS
	case 2:
		return updatecache.ProxySchemeSOCKS5
	default:
		return updatecache.ProxySchemeHTTP
	}
}

func (a *app) ensureUpdateProxyUIState() *updateProxyUIState {
	if a.updateProxy == nil {
		a.updateProxy = &updateProxyUIState{}
	}
	if !a.updateProxy.initialized {
		cfg := a.localPrefs.UpdateProxy.Normalize()
		a.updateProxy.mode = updateProxyModeToIdx(cfg.Mode)
		a.updateProxy.scheme = updateProxySchemeToIdx(cfg.Scheme)
		a.updateProxy.address = cfg.Address
		a.updateProxy.username = cfg.Username
		a.updateProxy.password = cfg.Password
		a.updateProxy.initialized = true
	}
	return a.updateProxy
}

func (s *updateProxyUIState) draftConfig() updatecache.ProxyConfig {
	return updatecache.ProxyConfig{
		Mode:     updateProxyIdxToMode(s.mode),
		Scheme:   updateProxyIdxToScheme(s.scheme),
		Address:  s.address,
		Username: s.username,
		Password: s.password,
	}.Normalize()
}

// updateSourceModeToIdx / updateSourceIdxToMode map the persisted download-source
// preference to the three-way segmented control (Auto / Mirror / GitHub).
func updateSourceModeToIdx(mode string) int {
	switch updatecache.NormalizeSourceMode(mode) {
	case updatecache.SourceMirror:
		return 1
	case updatecache.SourceGitHub:
		return 2
	default:
		return 0
	}
}

func updateSourceIdxToMode(idx int) string {
	switch idx {
	case 1:
		return updatecache.SourceMirror
	case 2:
		return updatecache.SourceGitHub
	default:
		return updatecache.SourceAuto
	}
}

func (a *app) setUpdateProxyMode(idx int) {
	if idx < 0 || idx > 2 {
		idx = 0
	}
	st := a.ensureUpdateProxyUIState()
	st.mode = idx
	st.err = ""
	st.status = ""
	// System and Direct modes have no extra required fields: save immediately.
	if idx == 0 || idx == 1 {
		a.saveUpdateProxyDraft()
	}
}

func (a *app) saveUpdateProxyDraft() {
	st := a.ensureUpdateProxyUIState()
	cfg := st.draftConfig()
	if err := a.applyUpdateProxyConfig(cfg); err != nil {
		st.err = err.Error()
		st.status = ""
		return
	}
	st.mode = updateProxyModeToIdx(cfg.Mode)
	st.scheme = updateProxySchemeToIdx(cfg.Scheme)
	st.address = cfg.Address
	st.username = cfg.Username
	st.password = cfg.Password
	st.err = ""
	st.status = tr("Update proxy settings saved.")
	a.showToast(tr("Update proxy settings saved."), badgeSuccess)
}

func (a *app) resetUpdateProxy() {
	st := a.ensureUpdateProxyUIState()
	def := updatecache.DefaultProxyConfig()
	st.mode = 0
	st.scheme = 0
	st.address = ""
	st.username = ""
	st.password = ""
	st.showPassword = false
	st.err = ""
	st.status = ""
	if err := a.applyUpdateProxyConfig(def); err != nil {
		st.err = err.Error()
		return
	}
	st.status = tr("Reset to follow system proxy.")
	a.showToast(tr("Reset to follow system proxy."), badgeSuccess)
}

func (a *app) testUpdateProxyAsync() {
	st := a.ensureUpdateProxyUIState()
	if st.testing {
		return
	}
	cfg := st.draftConfig()
	if err := cfg.Validate(); err != nil {
		st.err = err.Error()
		st.status = ""
		return
	}
	st.testing = true
	st.testSeq++
	seq := st.testSeq
	st.err = ""
	st.status = ""

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rtt, err := updatecache.TestProxy(ctx, cfg, "")
		a.update(func() {
			cur := a.ensureUpdateProxyUIState()
			if cur.testSeq != seq {
				return
			}
			cur.testing = false
			if err != nil {
				cur.err = trf("Proxy test failed: %s", err.Error())
				cur.status = ""
				return
			}
			ms := max(1, int(rtt.Milliseconds()))
			cur.err = ""
			cur.status = trf("Update server reachable · %d ms", ms)
		})
	}()
}

func (a *app) probeUpdateSourcesAsync(force bool) {
	st := a.ensureUpdateProxyUIState()
	if !force && (st.sourceProbing || st.sourceProbed) {
		return
	}
	if !force && a.win == nil && st.probeSourcesFn == nil {
		return
	}
	st.sourceProbing = true
	st.sourceProbeSeq++
	seq := st.sourceProbeSeq
	probeFn := st.probeSourcesFn
	if probeFn == nil {
		probeFn = func(ctx context.Context) updatecache.SourceProbeSummary {
			return updatecache.ProbeSources(ctx, "")
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		res := probeFn(ctx)
		a.update(func() {
			cur := a.ensureUpdateProxyUIState()
			if cur.sourceProbeSeq != seq {
				return
			}
			cur.sourceProbing = false
			cur.sourceProbed = true
			cur.mirrorConfigured = res.Mirror.Configured
			cur.mirrorReachable = res.Mirror.Reachable
			cur.mirrorRTTMs = 0
			if res.Mirror.Reachable {
				cur.mirrorRTTMs = max(1, int(res.Mirror.RTT.Milliseconds()))
			}
			cur.githubReachable = res.GitHub.Reachable
			cur.githubRTTMs = 0
			if res.GitHub.Reachable {
				cur.githubRTTMs = max(1, int(res.GitHub.RTT.Milliseconds()))
			}
		})
	}()
}

func (a *app) buildBridgeUpdateProxyState() uibridge.UpdateProxyState {
	st := a.ensureUpdateProxyUIState()
	saved := a.localPrefs.UpdateProxy.Normalize()
	return uibridge.UpdateProxyState{
		SourceMode:       updateSourceModeToIdx(a.localPrefs.UpdateSource),
		SourceProbing:    st.sourceProbing,
		SourceProbed:     st.sourceProbed,
		MirrorConfigured: st.mirrorConfigured || updatecache.DefaultMirrorBase() != "",
		MirrorReachable:  st.mirrorReachable,
		MirrorRTTMs:      st.mirrorRTTMs,
		GitHubReachable:  st.githubReachable,
		GitHubRTTMs:      st.githubRTTMs,
		Mode:             st.mode,
		SavedMode:        updateProxyModeToIdx(saved.Mode),
		Scheme:           st.scheme,
		Address:          st.address,
		Username:         st.username,
		Password:         st.password,
		ShowPassword:     st.showPassword,
		Testing:          st.testing,
		Status:           st.status,
		Error:            st.err,
		Summary:          saved.DisplaySummary(),
	}
}

func (a *app) buildBridgeUpdateProxyActions() uibridge.UpdateProxyActions {
	return uibridge.UpdateProxyActions{
		SetSourceMode: func(idx int) { a.setUpdateSourceMode(updateSourceIdxToMode(idx)) },
		ProbeSources:  func() { a.probeUpdateSourcesAsync(true) },
		SetMode:       a.setUpdateProxyMode,
		SetScheme: func(idx int) {
			st := a.ensureUpdateProxyUIState()
			if idx < 0 || idx > 2 {
				idx = 0
			}
			st.scheme = idx
			st.err = ""
		},
		SetAddress: func(v string) {
			st := a.ensureUpdateProxyUIState()
			st.address = v
			st.err = ""
		},
		SetUsername: func(v string) {
			st := a.ensureUpdateProxyUIState()
			st.username = v
			st.err = ""
		},
		SetPassword: func(v string) {
			st := a.ensureUpdateProxyUIState()
			st.password = v
			st.err = ""
		},
		SetShowPassword: func(v bool) {
			st := a.ensureUpdateProxyUIState()
			st.showPassword = v
		},
		Save:  a.saveUpdateProxyDraft,
		Test:  a.testUpdateProxyAsync,
		Reset: a.resetUpdateProxy,
	}
}

func rttBadgeTone(ms int) badgeTone {
	switch {
	case ms <= 0:
		return badgeDanger
	case ms < 120:
		return badgeSuccess
	case ms < 300:
		return badgeAccent
	default:
		return badgeDanger
	}
}

func renderLegacyUpdateSourceRow(
	c *ui.Context,
	p palette,
	title, subtitle, rttText string,
	rttTone badgeTone,
	selected bool,
	onClick func(),
) {
	rowBG := p.CardBG
	borderCol := p.Border
	if selected {
		rowBG = p.AccentSoft
		borderCol = p.AccentBorder
	}
	btn := ui.ButtonBase(c).
		Label(title).
		WidthPercent(100).
		Padding(9, 12).
		Radius(9).
		Background(rowBG).
		Border(1, borderCol).
		Gap(10).
		AlignItems(ui.Center)
	if !selected && btn.Hovered() {
		btn.Background(p.FlatButtonHoverBG)
	}
	btn.Children(func() {
		radio := ui.Box(c).Width(16).Height(16).Radius(8).Center().Shrink(0)
		if selected {
			radio.Background(p.Accent).Children(func() {
				ui.Icon(c, icons.SVG(icons.Check)).Size(10, 10).TextColor(p.AccentText)
			})
		} else {
			radio.Border(1.5, p.Border)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.Text).SingleLine()
			ui.Text(c, subtitle).FontSize(10.5).LineHeight(1.3).TextColor(p.TextMuted)
		})
		if rttText != "" {
			pillBadge(c, p, rttText, rttTone)
		}
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
}

func (a *app) renderLegacyUpdateSourceSelector(c *ui.Context, p palette, st *updateProxyUIState) {
	srcIdx := updateSourceModeToIdx(a.localPrefs.UpdateSource)
	mirrorCfg := st.mirrorConfigured || updatecache.DefaultMirrorBase() != ""

	autoPill, autoTone := tr("Shenzhen first"), badgeNeutral
	mirrorPill, mirrorTone := "", badgeNeutral
	ghPill, ghTone := "", badgeNeutral
	switch {
	case st.sourceProbing:
		autoPill, mirrorPill, ghPill = tr("Testing…"), tr("Testing…"), tr("Testing…")
	case st.sourceProbed:
		if !mirrorCfg {
			mirrorPill, mirrorTone = tr("Not configured"), badgeNeutral
		} else if st.mirrorReachable {
			mirrorPill, mirrorTone = trf("%d ms", st.mirrorRTTMs), rttBadgeTone(st.mirrorRTTMs)
		} else {
			mirrorPill, mirrorTone = tr("Unreachable"), badgeDanger
		}
		if st.githubReachable {
			ghPill, ghTone = trf("%d ms", st.githubRTTMs), rttBadgeTone(st.githubRTTMs)
		} else {
			ghPill, ghTone = tr("Unreachable"), badgeDanger
		}
		switch {
		case mirrorCfg && st.mirrorReachable:
			autoPill, autoTone = trf("Preferred · %d ms", st.mirrorRTTMs), rttBadgeTone(st.mirrorRTTMs)
		case st.githubReachable:
			autoPill, autoTone = trf("Fallback · %d ms", st.githubRTTMs), badgeAccent
		default:
			autoPill, autoTone = tr("Unreachable"), badgeDanger
		}
	}

	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		tText(c, "Download source").FontSize(11.5).FontWeight(600).TextColor(p.TextMuted)
		ui.Box(c).Grow(1)
		retestLbl := "Re-test"
		if st.sourceProbing {
			retestLbl = "Testing…"
		}
		secondaryButton(c, p, retestLbl, refreshSVG, st.sourceProbing, func() {
			a.probeUpdateSourcesAsync(true)
		}).Height(26)
	})

	ui.Column(c).WidthPercent(100).Padding(6, 6).Gap(6).Radius(11).Background(p.TopBarBG).Border(1, p.Border).Children(func() {
		renderLegacyUpdateSourceRow(
			c, p,
			tr("Auto (Recommended)"),
			tr("Prefer AliCloud Shenzhen mirror; automatically fall back to GitHub when unreachable."),
			autoPill, autoTone,
			srcIdx == 0,
			func() { a.setUpdateSourceMode(updatecache.SourceAuto) },
		)
		renderLegacyUpdateSourceRow(
			c, p,
			tr("AliCloud Shenzhen Mirror"),
			tr("Direct acceleration in mainland China for installers and manifests."),
			mirrorPill, mirrorTone,
			srcIdx == 1,
			func() { a.setUpdateSourceMode(updatecache.SourceMirror) },
		)
		renderLegacyUpdateSourceRow(
			c, p,
			tr("GitHub Official"),
			tr("github.com · Global origin, works with the proxy below."),
			ghPill, ghTone,
			srcIdx == 2,
			func() { a.setUpdateSourceMode(updatecache.SourceGitHub) },
		)
	})
}

func (a *app) renderLegacyUpdateProxySection(c *ui.Context, p palette) {
	st := a.ensureUpdateProxyUIState()
	saved := a.localPrefs.UpdateProxy.Normalize()
	srcIdx := updateSourceModeToIdx(a.localPrefs.UpdateSource)
	mirrorCfg := st.mirrorConfigured || updatecache.DefaultMirrorBase() != ""

	elevatedCard(c, p, 16, 18, 12, func() {
		activeSrcLbl := tr("Active: Shenzhen Mirror")
		activeSrcTone := badgeSuccess
		if srcIdx == 2 || (srcIdx == 0 && st.sourceProbed && (!mirrorCfg || !st.mirrorReachable)) {
			activeSrcLbl = tr("Active: GitHub")
			activeSrcTone = badgeNeutral
			if st.sourceProbed && st.githubReachable {
				activeSrcTone = rttBadgeTone(st.githubRTTMs)
			}
		}
		badgeLbl := tr("Follow system")
		badgeTone := badgeNeutral
		switch saved.Mode {
		case updatecache.ProxyModeDirect:
			badgeLbl = tr("Direct (no proxy)")
		case updatecache.ProxyModeManual:
			badgeLbl = saved.DisplaySummary()
			badgeTone = badgeAccent
		}
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			tText(c, "Update Download Proxy").FontSize(13).FontWeight(700).TextColor(p.Text)
			ui.Box(c).Grow(1)
			pillBadge(c, p, activeSrcLbl, activeSrcTone)
			pillBadge(c, p, badgeLbl, badgeTone)
		})
		tText(c, "Used only for update checks and installer downloads; signaling and remote sessions stay direct.").
			FontSize(10.5).LineHeight(1.35).TextColor(p.TextMuted)

		// Download source (Proposal B selectable rows with live latency) sits
		// above proxy controls: source chooses the origin, proxy chooses egress.
		a.renderLegacyUpdateSourceSelector(c, p, st)

		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

		modeIdx := st.mode
		if craftedSegmentedFull(c, p, &modeIdx, tr("Update proxy mode"), "Follow system", "Direct (no proxy)", "Manual proxy") {
			a.setUpdateProxyMode(modeIdx)
		}

		if st.mode == 2 {
			manualWrap := ui.Column(c).WidthPercent(100).Gap(8)
			motion.ApplyCollapseTransition(manualWrap, "12t-update-proxy-manual", reduceMotion12T(c)).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
					schemeIdx := st.scheme
					if craftedSegmented(c, p, &schemeIdx, tr("Proxy protocol"), "HTTP", "HTTPS", "SOCKS5") {
						st.scheme = schemeIdx
						st.err = ""
					}
					textInputField(c, p, &st.address, textInputOptions{
						Label:       "Proxy address",
						Placeholder: "127.0.0.1:7890",
						Icon:        serverSVG,
						Height:      33,
						HasError:    st.err != "",
						OnChange:    func() { st.err = "" },
						OnSubmit:    a.saveUpdateProxyDraft,
					}).Grow(1)
				})
				ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
					textInputField(c, p, &st.username, textInputOptions{
						Label:       "Username (optional)",
						Placeholder: "Username (optional)",
						Height:      33,
						OnChange:    func() { st.err = "" },
					}).Grow(1)
					passwordInputField(c, p, &st.password, passwordInputOptions{
						Label:       "Password (optional)",
						Placeholder: "Password (optional)",
						Show:        &st.showPassword,
						Height:      33,
						OnChange:    func() { st.err = "" },
						OnSubmit:    a.saveUpdateProxyDraft,
					}).Grow(1)
				})
			})
		}

		if st.err != "" {
			ui.Text(c, st.err).FontSize(11).TextColor(p.Danger).LineHeight(1.35)
		} else if st.status != "" {
			ui.Text(c, st.status).FontSize(11).TextColor(p.Success).LineHeight(1.35)
		}

		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			testLbl := "Test proxy"
			if st.testing {
				testLbl = "Testing…"
			}
			secondaryButton(c, p, testLbl, refreshSVG, st.testing, a.testUpdateProxyAsync).Height(31)
			if st.mode == 2 {
				primaryButton(c, p, "Save proxy", checkSVG, st.testing, a.saveUpdateProxyDraft).Height(31)
			}
			if st.mode != 0 || saved.Mode != updatecache.ProxyModeSystem || strings.TrimSpace(st.address) != "" {
				secondaryButton(c, p, "Reset", nil, st.testing, a.resetUpdateProxy).Height(31)
			}
		})
	})
}
