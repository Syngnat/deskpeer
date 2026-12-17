package session

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

var agentArchiveFilterModes = []string{"active", "archived", "all"}

func renderAgentSidebarFilters(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	stats uibridge.AgentHistoryFilterResult,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	ui.Box(c).Key("n4-sb-filters").WidthPercent(100).Shrink(0).Children(func() {
		renderAgentArchiveSegmented(c, tok, ag, stats, act, reduceMotion, false, true).WidthPercent(100)
	})
}

func renderAgentSidebarEmptyToggle(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) ui.Element {
	showEmpty := !ag.SidebarHideEmpty
	emptyIcon := icons.Eye
	emptyTip := act.Translate("Hide empty workspaces")
	if ag.SidebarHideEmpty {
		emptyIcon = icons.EyeOff
		emptyTip = act.Translate("Show empty workspaces")
	}
	return kit.IconKeycap(c, tok, emptyIcon, emptyTip, 24, true, ag.SidebarHideEmpty, reduceMotion, func() {
		act.Agent.SetSidebarShowEmpty(!showEmpty)
	}).Tooltip(emptyTip)
}

func renderAgentHistoryArchiveFilter(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	stats uibridge.AgentHistoryFilterResult,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	ui.Row(c).Key("n4-hist-archive-filter").WidthPercent(100).Shrink(0).Children(func() {
		renderAgentArchiveSegmented(c, tok, ag, stats, act, reduceMotion, true, false).WidthPercent(100)
	})
}

func renderAgentArchiveSegmented(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	stats uibridge.AgentHistoryFilterResult,
	act uibridge.SessionActions,
	reduceMotion bool,
	withBadges bool,
	compact bool,
) ui.Element {
	activeIdx := 0
	switch uibridge.NormalizeAgentArchiveFilter(ag.ArchiveFilter) {
	case "archived":
		activeIdx = 1
	case "all":
		activeIdx = 2
	}
	activeLabel := act.Translate("Active")
	archivedLabel := act.Translate("Archived")
	allLabel := act.Translate("All")
	activeTip := fmt.Sprintf("%s (%d)", activeLabel, stats.ActiveCount)
	archivedTip := fmt.Sprintf("%s (%d)", archivedLabel, stats.ArchivedCount)
	allTip := fmt.Sprintf("%s (%d)", allLabel, stats.ActiveCount+stats.ArchivedCount)
	items := []kit.SegmentItem{
		{Label: activeLabel, Tooltip: activeTip},
		{Label: archivedLabel, Tooltip: archivedTip},
		{Label: allLabel, Tooltip: allTip},
	}
	if withBadges {
		items[0].Badge = fmt.Sprintf("%d", stats.ActiveCount)
		items[1].Badge = fmt.Sprintf("%d", stats.ArchivedCount)
		items[2].Badge = fmt.Sprintf("%d", stats.ActiveCount+stats.ArchivedCount)
	}
	aAct := act.Agent
	onSelect := func(idx int) {
		if idx < 0 || idx >= len(agentArchiveFilterModes) {
			return
		}
		aAct.SetArchiveFilter(agentArchiveFilterModes[idx])
	}
	if compact {
		return kit.SegmentedGrooveCompact(c, tok, items, activeIdx, true, true, reduceMotion, onSelect)
	}
	return kit.SegmentedGroove(c, tok, items, activeIdx, true, true, reduceMotion, onSelect)
}

func renderAgentSidebarOriginPills(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	stats uibridge.AgentHistoryFilterResult,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	type pill struct {
		key   string
		val   string
		label string
	}
	pills := []pill{
		{key: "all", val: "", label: act.Translate("All")},
		{key: "cli", val: "cli", label: fmt.Sprintf("CLI (%d)", stats.CLICount)},
		{key: "client", val: "client", label: fmt.Sprintf("%s (%d)", act.Translate("Client"), stats.ClientCount)},
	}
	ui.Row(c).WidthPercent(100).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
		for _, p := range pills {
			val := p.val
			active := strings.EqualFold(ag.HistoryOrigin, val)
			opts := kit.ButtonOpts{
				Key:          "n4-sb-orig-" + p.key,
				Height:       22,
				Radius:       styles.RadiusPill,
				ReduceMotion: reduceMotion,
			}
			if active {
				kit.PrimaryButton(c, tok, p.label, opts, func() { aAct.SetHistoryOrigin(val) })
			} else {
				kit.KeycapButton(c, tok, p.label, opts, func() { aAct.SetHistoryOrigin(val) })
			}
		}
	})
}
