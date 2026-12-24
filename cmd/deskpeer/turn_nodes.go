package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

const turnProbeCacheTTL = 45 * time.Second

// turnNodeChoice describes a TURN relay option shown in Settings and Session UI.
type turnNodeChoice struct {
	Host      string
	Label     string
	RTTMs     int
	Reachable bool
	Probed    bool
	Transport string
	Custom    bool
}

func (a *app) preferredTURNNode() string {
	return protocol.NormalizeTURNHost(a.localPrefs.PreferredTURNNode)
}

func (a *app) recordICECredentialsForTURN(creds client.ICECredentials) []client.TURNNode {
	nodes := client.ExtractTURNNodes(creds)
	if len(nodes) == 0 {
		return nil
	}
	a.turnNodesMu.Lock()
	a.turnNodes = nodes
	a.turnNodesMu.Unlock()
	return nodes
}

func (a *app) cachedTURNProbes() ([]client.TURNProbeResult, time.Time) {
	a.turnNodesMu.RLock()
	defer a.turnNodesMu.RUnlock()
	if len(a.turnProbes) == 0 {
		return nil, a.turnProbedAt
	}
	out := make([]client.TURNProbeResult, 0, len(a.turnProbes))
	for _, r := range a.turnProbes {
		out = append(out, r)
	}
	return out, a.turnProbedAt
}

func (a *app) storeTURNProbes(nodes []client.TURNNode, results []client.TURNProbeResult) {
	a.turnNodesMu.Lock()
	if len(nodes) > 0 {
		a.turnNodes = nodes
	}
	if a.turnProbes == nil {
		a.turnProbes = make(map[string]client.TURNProbeResult, len(results))
	}
	for _, r := range results {
		if r.Host != "" {
			a.turnProbes[r.Host] = r
		}
	}
	a.turnProbedAt = time.Now()
	a.turnNodesMu.Unlock()
}

// resolveTURNForSession caches discovered TURN nodes and, when TURN relay mode
// is active, filters credentials to either the manually pinned node or the
// lowest-RTT probed node in Auto mode.
func (a *app) resolveTURNForSession(ctx context.Context, creds client.ICECredentials, forceRelay bool) (client.ICECredentials, string) {
	nodes := a.recordICECredentialsForTURN(creds)
	if len(nodes) == 0 {
		return creds, ""
	}
	if !forceRelay {
		if _, probedAt := a.cachedTURNProbes(); len(nodes) > 1 && time.Since(probedAt) > turnProbeCacheTTL {
			go a.probeKnownTURNNodes(nodes)
		}
		return creds, ""
	}

	preferred := a.preferredTURNNode()
	probes, probedAt := a.cachedTURNProbes()
	if preferred == "" && len(nodes) > 1 && (len(probes) < len(nodes) || time.Since(probedAt) > turnProbeCacheTTL) {
		probeCtx, cancel := context.WithTimeout(ctx, 950*time.Millisecond)
		probes = client.ProbeTURNNodes(probeCtx, nodes)
		cancel()
		a.storeTURNProbes(nodes, probes)
	}

	selected, chosenHost := client.SelectTURNCredentials(creds, preferred, probes)
	a.turnNodesMu.Lock()
	a.turnActiveHost = chosenHost
	a.turnNodesMu.Unlock()
	return selected, chosenHost
}

func (a *app) probeKnownTURNNodes(nodes []client.TURNNode) {
	if len(nodes) == 0 {
		return
	}
	a.turnNodesMu.Lock()
	if a.turnProbeBusy {
		a.turnNodesMu.Unlock()
		return
	}
	a.turnProbeBusy = true
	a.turnNodesMu.Unlock()
	defer func() {
		a.turnNodesMu.Lock()
		a.turnProbeBusy = false
		a.turnNodesMu.Unlock()
		a.update(func() {})
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	results := client.ProbeTURNNodes(ctx, nodes)
	a.storeTURNProbes(nodes, results)
}

func (a *app) activeICEClient() (c *client.Client, guestMode bool, signedIn bool) {
	if a == nil {
		return nil, false, false
	}
	if a.guestMode && a.guestClient != nil {
		return a.guestClient, true, true
	}
	if a.session != nil && a.session.guestMode && a.session.guestClient != nil {
		return a.session.guestClient, true, true
	}
	if a.user.ID != "" {
		api := a.apiClient()
		return api, false, api != nil
	}
	return nil, false, false
}

// refreshTURNNodesAsync fetches ICE credentials (if signed in or in an active
// guest session) and probes all configured TURN nodes concurrently so Settings
// and Session menus show live latency without blocking the UI thread.
func (a *app) refreshTURNNodesAsync(force bool) {
	a.turnNodesMu.Lock()
	if a.turnProbeBusy {
		a.turnNodesMu.Unlock()
		return
	}
	if !force && len(a.turnNodes) > 0 && time.Since(a.turnProbedAt) < turnProbeCacheTTL {
		a.turnNodesMu.Unlock()
		return
	}
	a.turnProbeBusy = true
	a.turnNodesMu.Unlock()

	sessionClient, guestMode, signedIn := a.activeICEClient()
	a.update(func() {})

	go func() {
		defer func() {
			a.turnNodesMu.Lock()
			a.turnProbeBusy = false
			a.turnNodesMu.Unlock()
			a.update(func() {})
		}()

		var nodes []client.TURNNode
		fetched := false
		if sessionClient != nil && signedIn {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			creds, err := sessionClient.ICE(ctx)
			if err != nil && !guestMode && sessionInvalid(err) {
				if refreshErr := a.refreshAccessToken(ctx); refreshErr == nil {
					creds, err = sessionClient.ICE(ctx)
				}
			}
			cancel()
			if err == nil {
				fetched = true
				creds = client.OverrideTurnIP(creds, os.Getenv("DESKPEER_TURN_IP"))
				creds = client.RepairFakeTurnDNS(creds)
				nodes = client.ExtractTURNNodes(creds)
			}
		}
		if fetched && len(nodes) == 0 {
			a.turnNodesMu.Lock()
			a.turnNodes, a.turnProbes, a.turnProbedAt = nil, nil, time.Now()
			a.turnNodesMu.Unlock()
			return
		}
		if !fetched && len(nodes) == 0 {
			a.turnNodesMu.RLock()
			nodes = append([]client.TURNNode(nil), a.turnNodes...)
			a.turnNodesMu.RUnlock()
		}
		if len(nodes) == 0 {
			return
		}
		probeCtx, probeCancel := context.WithTimeout(context.Background(), 1800*time.Millisecond)
		defer probeCancel()
		results := client.ProbeTURNNodes(probeCtx, nodes)
		a.storeTURNProbes(nodes, results)
	}()
}

// turnNodeChoices returns the current TURN preference, discovered relay nodes
// with probe latencies, the active session's TURN host (if any), and busy flag.
func (a *app) isTURNProbeBusy() bool {
	if a == nil {
		return false
	}
	a.turnNodesMu.RLock()
	busy := a.turnProbeBusy
	a.turnNodesMu.RUnlock()
	return busy
}

func (a *app) turnNodeChoices() (preferred string, choices []turnNodeChoice, activeHost string, probing bool) {
	preferred = a.preferredTURNNode()
	a.turnNodesMu.RLock()
	nodes := append([]client.TURNNode(nil), a.turnNodes...)
	probes := make(map[string]client.TURNProbeResult, len(a.turnProbes))
	for k, v := range a.turnProbes {
		probes[k] = v
	}
	activeHost = a.turnActiveHost
	probing = a.turnProbeBusy
	a.turnNodesMu.RUnlock()

	if a.session != nil && a.session.turnHost != "" {
		activeHost = a.session.turnHost
	}

	seen := make(map[string]bool, len(nodes))
	choices = make([]turnNodeChoice, 0, len(nodes)+1)
	for _, n := range nodes {
		seen[n.Host] = true
		c := turnNodeChoice{
			Host:   n.Host,
			Label:  n.DisplayName(),
			Custom: n.Custom,
		}
		if p, ok := probes[n.Host]; ok {
			c.Probed = true
			c.Reachable = p.Reachable
			c.Transport = p.Transport
			if p.Reachable && p.RTT > 0 {
				c.RTTMs = int(p.RTT.Milliseconds())
				if c.RTTMs < 1 {
					c.RTTMs = 1
				}
			}
		}
		choices = append(choices, c)
	}
	if preferred != "" && !seen[preferred] {
		choices = append(choices, turnNodeChoice{
			Host:  preferred,
			Label: preferred,
		})
	}
	return preferred, choices, activeHost, probing
}

func formatTURNNodeChoiceLabel(c turnNodeChoice) string {
	name := strings.TrimSpace(c.Label)
	if name == "" {
		name = c.Host
	}
	if c.Custom {
		name = "[" + tr("Custom") + "] " + name
	}
	if !c.Probed {
		return name
	}
	if !c.Reachable {
		return fmt.Sprintf("%s (%s)", name, tr("Unavailable"))
	}
	return fmt.Sprintf("%s (%d ms)", name, c.RTTMs)
}

func (a *app) turnNodeDisplayName(host string) string {
	norm := protocol.NormalizeTURNHost(host)
	if norm == "" {
		return tr("Auto (lowest latency)")
	}
	a.turnNodesMu.RLock()
	defer a.turnNodesMu.RUnlock()
	for _, n := range a.turnNodes {
		if n.Host == norm {
			return n.DisplayName()
		}
	}
	return norm
}

func (a *app) turnNodeMaxKbps(host string) int {
	norm := protocol.NormalizeTURNHost(host)
	a.turnNodesMu.RLock()
	nodes := append([]client.TURNNode(nil), a.turnNodes...)
	a.turnNodesMu.RUnlock()
	return client.TURNNodeMaxKbps(client.ICECredentials{TurnNodes: nodes}, norm)
}

func (cs *controllerSession) activeTURNBitrateCapKbps() int {
	if cs == nil || !(cs.forceRelay || cs.videoRelayActive.Load()) {
		return 0
	}
	if cs.app != nil {
		if capKbps := cs.app.turnNodeMaxKbps(cs.turnHost); capKbps > 0 {
			return capKbps
		}
		if capKbps := cs.app.turnNodeMaxKbps(cs.app.preferredTURNNode()); capKbps > 0 {
			return capKbps
		}
	}
	return 3200
}

func (cs *controllerSession) sharpTextDisabledForRelay() bool {
	capKbps := cs.activeTURNBitrateCapKbps()
	return capKbps > 0 && capKbps < 12000
}

// reconnectSessionViaTURN closes the active session and immediately reconnects
// over TURN while preserving targetID, unattended PIN, guest mode, sessionKind,
// and any active Remote Shell choice.
func (a *app) reconnectSessionViaTURN() {
	if a == nil || a.session == nil {
		return
	}
	a.reconnectSessionTab(a.session, true)
}

// setPreferredTURNNode persists the selected TURN relay node ("" = Auto) and,
// when requested during an active session, reconnects immediately over TURN.
func (a *app) setPreferredTURNNode(host string, reconnectSession bool) {
	norm := protocol.NormalizeTURNHost(host)
	changed := a.localPrefs.PreferredTURNNode != norm
	a.localPrefs.PreferredTURNNode = norm
	_ = saveLocalPrefs(a.localPrefs)

	if reconnectSession && a.session != nil {
		cs := a.session
		if cs.forceRelay && !changed && norm != "" && cs.turnHost == norm {
			return
		}
		a.reconnectSessionViaTURN()
		return
	}
	a.showToast(fmt.Sprintf("%s: %s", tr("TURN relay node"), a.turnNodeDisplayName(norm)), badgeNeutral)
}

func (a *app) buildBridgeTURNNodes() (preferred string, items []uibridge.TURNNodeItem, activeLabel string, probing bool) {
	preferred, choices, activeHost, probing := a.turnNodeChoices()
	items = make([]uibridge.TURNNodeItem, 0, len(choices))
	for _, ch := range choices {
		label := strings.TrimSpace(ch.Label)
		if label == "" {
			label = ch.Host
		}
		if activeHost != "" && ch.Host == activeHost {
			activeLabel = label
		}
		items = append(items, uibridge.TURNNodeItem{
			Host:      ch.Host,
			Label:     label,
			RTTMs:     ch.RTTMs,
			Reachable: ch.Reachable,
			Probed:    ch.Probed,
			Selected:  preferred != "" && preferred == ch.Host,
			Active:    activeHost != "" && activeHost == ch.Host,
			Custom:    ch.Custom,
		})
	}
	if activeLabel == "" && activeHost != "" {
		activeLabel = activeHost
	}
	return preferred, items, activeLabel, probing
}

func renderLegacyTURNNodeRow(c *ui.Context, p palette, title string, badgeText string, badgeBG, badgeFG, badgeBorder ui.Color, selected bool, onClick func()) {
	btn := ui.ButtonBase(c).
		Label(title).
		WidthPercent(100).
		Padding(5, 9).
		Radius(7).
		Background(p.CardBG).
		Border(1, p.Border)
	if selected {
		btn.Background(p.AccentSoft).Border(1, p.AccentSoftBorder)
	} else if btn.Hovered() {
		btn.Background(p.FlatButtonHoverBG)
	}
	btn.Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			dotColor := p.BorderStrong
			if selected {
				dotColor = p.Accent
			}
			ui.Box(c).Width(6).Height(6).Radius(3).Background(dotColor).Shrink(0)
			ui.Text(c, title).FontSize(11.5).FontWeight(600).TextColor(p.Text).SingleLine().Grow(1)
			if badgeText != "" {
				ui.Box(c).Padding(2, 6).Radius(999).Background(badgeBG).Border(1, badgeBorder).Shrink(0).Children(func() {
					ui.Text(c, badgeText).FontSize(10).FontWeight(600).TextColor(badgeFG).SingleLine()
				})
			}
			if selected {
				ui.Icon(c, checkSVG).Size(13, 13).TextColor(p.AccentOnSurface).Shrink(0)
			}
		})
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
}

func (a *app) renderLegacyTURNNodeSelector(c *ui.Context, p palette, inSession bool) {
	preferred, choices, _, probing := a.turnNodeChoices()
	if inSession && len(choices) == 0 && (a.session == nil || !a.session.forceRelay) {
		return
	}
	body := func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
			tText(c, "TURN relay node").FontSize(11).FontWeight(700).TextColor(p.TextMuted).SingleLine()
			ui.Box(c).Grow(1)
			if probing {
				pillBadge(c, p, tr("Probing…"), badgeNeutral)
			}
			secondaryButton(c, p, "Probe TURN nodes", refreshSVG, probing, func() {
				a.refreshTURNNodesAsync(true)
			}).Height(24)
		})
		ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
			renderLegacyTURNNodeRow(c, p, tr("Auto (lowest latency)"), "", ui.Color{}, ui.Color{}, ui.Color{}, preferred == "", func() {
				a.setPreferredTURNNode("", inSession)
			})
			for _, ch := range choices {
				node := ch
				selected := preferred != "" && preferred == node.Host
				label := strings.TrimSpace(node.Label)
				if label == "" {
					label = node.Host
				}
				badgeText := ""
				badgeBG, badgeFG, badgeBorder := p.NeutralBadgeBG, p.TextMuted, p.NeutralBadgeBorder
				if node.Probed {
					if node.Reachable {
						badgeText = fmt.Sprintf("%d ms", node.RTTMs)
						if node.RTTMs >= 150 {
							badgeBG, badgeFG, badgeBorder = p.WarningSoft, p.Warning, p.WarningBorder
						} else {
							badgeBG, badgeFG, badgeBorder = p.SuccessSoft, p.Success, p.SuccessBorder
						}
					} else {
						badgeText = tr("Unavailable")
						badgeBG, badgeFG, badgeBorder = p.DangerSoft, p.Danger, p.DangerBorder
					}
				}
				renderLegacyTURNNodeRow(c, p, label, badgeText, badgeBG, badgeFG, badgeBorder, selected, func() {
					a.setPreferredTURNNode(node.Host, inSession)
				})
			}
		})
		if inSession {
			tText(c, "Selecting a node reconnects this session via TURN.").FontSize(10).TextColor(p.TextMuted)
		} else if len(choices) == 0 {
			tText(c, "Sign in to discover available TURN relay nodes.").FontSize(10).TextColor(p.TextMuted)
		} else {
			tText(c, "Auto picks the lowest-latency reachable TURN server. Choose a node manually to pin relay traffic.").FontSize(10).TextColor(p.TextMuted)
		}
	}
	if inSession {
		sessionSettingCard(c, p, body)
		return
	}
	ui.Column(c).WidthPercent(100).Gap(6).Children(body)
}
