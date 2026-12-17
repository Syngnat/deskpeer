package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
)

func renderLegacyAgentSidebarFilters(
	c *ui.Context,
	p palette,
	st uibridge.AgentSessionState,
	cs *controllerSession,
) {
	current := uibridge.NormalizeAgentArchiveFilter(st.ArchiveFilter)
	ui.Row(c).Key("legacy-sb-filters").WidthPercent(100).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
		for _, item := range []struct {
			val   string
			label string
		}{
			{val: "active", label: tr("Active")},
			{val: "archived", label: tr("Archived")},
			{val: "all", label: tr("All")},
		} {
			v := item.val
			filterChip(c, p, item.label, current == v, func() {
				cs.setAgentArchiveFilter(v)
			}).Padding(0, 7).Height(24)
		}
	})
}

func renderLegacyAgentHistoryArchiveFilter(
	c *ui.Context,
	p palette,
	st uibridge.AgentSessionState,
	stats uibridge.AgentHistoryFilterResult,
	cs *controllerSession,
) {
	current := uibridge.NormalizeAgentArchiveFilter(st.ArchiveFilter)
	ui.Row(c).Key("legacy-hist-archive-filter").WidthPercent(100).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		for _, item := range []struct {
			val   string
			label string
		}{
			{val: "active", label: fmt.Sprintf("%s (%d)", tr("Active"), stats.ActiveCount)},
			{val: "archived", label: fmt.Sprintf("%s (%d)", tr("Archived"), stats.ArchivedCount)},
			{val: "all", label: fmt.Sprintf("%s (%d)", tr("All"), stats.ActiveCount+stats.ArchivedCount)},
		} {
			v := item.val
			filterChip(c, p, item.label, current == v, func() {
				cs.setAgentArchiveFilter(v)
			}).Height(24)
		}
	})
}
