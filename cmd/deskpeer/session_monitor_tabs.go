package main

import (
	"fmt"
	"strconv"
	"strings"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

const sessionMonitorTabIDMarker = ":display:"

func sessionMonitorTabID(sessionID string, monitorID int) string {
	return sessionID + sessionMonitorTabIDMarker + strconv.Itoa(monitorID)
}

func sessionHasMonitorTabs(cs *controllerSession) bool {
	return cs != nil &&
		cs.sessionKind() == protocol.SessionKindDesktop &&
		!cs.ended.Load() &&
		len(cs.monitors) > 1
}

func sessionTabHostTitle(cs *controllerSession) string {
	title := strings.TrimSpace(cs.targetName)
	if title == "" {
		title = tr("Remote session")
	}
	return title
}

func sessionTabItems(cs *controllerSession, active, includeHost bool) []uibridge.SessionTabItem {
	base := buildSessionTabItem(cs, active)
	if !sessionHasMonitorTabs(cs) {
		return []uibridge.SessionTabItem{base}
	}
	selectedID, _ := resolveSessionMonitor(cs.monitors, cs.selectedMonitor, 0)
	items := make([]uibridge.SessionTabItem, 0, len(cs.monitors))
	for _, monitor := range cs.monitors {
		item := base
		item.ID = sessionMonitorTabID(cs.id, monitor.ID)
		item.SessionID = cs.id
		item.MonitorID = monitor.ID
		item.IsMonitor = true
		displayTitle := trf("Display %d", monitor.ID+1)
		if includeHost {
			item.Title = fmt.Sprintf("%s · %s", base.Title, displayTitle)
		} else {
			item.Title = displayTitle
		}
		item.Active = active && monitor.ID == selectedID
		items = append(items, item)
	}
	return items
}

func (a *app) resolveSessionTab(tabID string) (*controllerSession, int) {
	if a == nil || tabID == "" {
		return nil, -1
	}
	for _, cs := range a.activeSessionList() {
		if cs == nil {
			continue
		}
		if cs.id == tabID {
			return cs, -1
		}
		if !sessionHasMonitorTabs(cs) {
			continue
		}
		for _, monitor := range cs.monitors {
			if sessionMonitorTabID(cs.id, monitor.ID) == tabID {
				return cs, monitor.ID
			}
		}
	}
	return nil, -1
}

func (a *app) selectSessionTab(tabID string) {
	cs, monitorID := a.resolveSessionTab(tabID)
	if cs == nil {
		return
	}
	if a.session != cs {
		a.activateSessionTab(cs.id)
	}
	if monitorID >= 0 && cs.selectedMonitor != monitorID {
		cs.selectMonitor(monitorID)
	}
}

func (a *app) toggleSessionTabAudio(tabID string) {
	if target, _ := a.resolveSessionTab(tabID); target != nil {
		target.toggleTabAudioMute()
	}
}

func (cs *controllerSession) selectMonitor(id int) {
	if cs == nil {
		return
	}
	cs.selectedMonitor = id
	cs.status = fmt.Sprintf(tr("Switching to display %d"), id+1)
	_ = cs.sendControlMsg(protocol.ControlMessage{Type: protocol.ControlSelectMonitor, MonitorID: id})
	if monitor, ok := cs.selectedMonitorInfo(); ok {
		cs.applyMonitorDefaults(monitor)
		cs.sendVideoSettings()
		if settings, ok := cs.currentVideoSettings(); ok {
			cs.status = fmt.Sprintf(tr("%d fps · %dx%d"), settings.FPS, settings.Width, settings.Height)
		}
	}
	cs.markUIStateDirty()
	if cs.app != nil {
		cs.app.tabsVersion.Add(1)
		cs.app.invalidateSessionWindow()
	}
}
