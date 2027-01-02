package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentSessionLiveBadge(
	c *ui.Context,
	tok styles.Tokens,
	liveStatus string,
	compact bool,
	tr func(string) string,
) {
	switch liveStatus {
	case "awaiting_approval":
		kit.StatusPill(c, tok, tr("Needs Approval"), styles.ToneWarning, true)
	case "awaiting_input":
		kit.StatusPill(c, tok, tr("Needs Input"), styles.ToneWarning, true)
	case "running":
		if compact {
			ui.Box(c).Width(7).Height(7).Radius(4).Background(tok.ColorFocusRingSolid).Shrink(0).
				Tooltip(tr("Running"))
		} else {
			kit.StatusPill(c, tok, tr("Running"), styles.ToneAccent, true)
		}
	case "unread_done":
		ui.Box(c).Width(7).Height(7).Radius(4).Background(tok.ColorSuccess).Shrink(0).
			Tooltip(tr("Completed"))
	}
}

func renderAgentSidebarSessionRow(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	h uibridge.AgentHistoryOption,
	nowSec int64,
	act uibridge.SessionActions,
) {
	effAgentID := nonEmptyString(h.AgentID, ag.SelectedAgentID)
	uAct := act.Agent.Cockpit.Upgrade
	active := ag.ConversationID != "" && ag.ConversationID == h.ConversationID &&
		(h.AgentID == "" || ag.SelectedAgentID == "" || ag.SelectedAgentID == h.AgentID)
	title := uibridge.FormatAgentSessionTitle(h.Title, h.ConversationID, act.Translate)
	tooltip := title
	if h.Archived {
		tooltip = title + " · " + act.Translate("Archived")
	}
	age := uibridge.FormatRelativeAge(h.UpdatedAt, nowSec)
	if age == "" {
		age = h.UpdatedLabel
	}
	bg := tok.ColorCanvasBG
	fg := tok.ColorTextSecondary
	weight := 400
	if active {
		bg = tok.SurfaceRaisedCard.From
		fg = tok.ColorTextPrimary
		weight = 600
	} else if h.LiveStatus == "unread_done" {
		fg = tok.ColorTextPrimary
		weight = 600
	}
	liveStatus := h.LiveStatus
	if liveStatus == "" && ag.ConversationStatuses != nil {
		liveStatus = ag.ConversationStatuses[h.ConversationID]
	}

	ui.Row(c).Key("n4-sb-sess-wrap-"+effAgentID+"-"+h.ConversationID).WidthPercent(100).Gap(2).AlignItems(ui.Center).Children(func() {
		row := ui.ButtonBase(c).
			Key("n4-sb-sess-"+effAgentID+"-"+h.ConversationID).
			Label(title).
			Tooltip(tooltip).
			Grow(1).
			MinWidth(0).
			Height(26).
			Padding(0, 6, 0, 22).
			Gap(5).
			Radius(styles.RadiusXS).
			Background(bg).
			AlignItems(ui.Center)
		if !active && row.Hovered() {
			row.Background(tok.SurfaceRaisedCard.From)
		}
		row.Children(func() {
			if liveStatus == "running" || liveStatus == "unread_done" {
				renderAgentSessionLiveBadge(c, tok, liveStatus, true, act.Translate)
			}
			ui.Text(c, title).FontSize(styles.TextXS).FontWeight(weight).TextColor(fg).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
			if liveStatus == "awaiting_approval" || liveStatus == "awaiting_input" {
				renderAgentSessionLiveBadge(c, tok, liveStatus, true, act.Translate)
			}
			if h.Archived {
				ui.Icon(c, icons.SVG(icons.FileArchive)).Size(11, 11).TextColor(tok.ColorTextMuted).Shrink(0)
			}
			if age != "" && liveStatus != "awaiting_approval" && liveStatus != "awaiting_input" {
				ui.Text(c, age).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Shrink(0)
			}
		})
		if row.Clicked() {
			act.Agent.SelectHistory(effAgentID, h.ConversationID)
		}

		pinIcon := icons.Star
		pinLbl := act.Translate("Pin session")
		if h.Pinned {
			pinIcon = icons.StarFilled
			pinLbl = act.Translate("Unpin session")
		}
		c.Key("n4-sb-pin-" + effAgentID + "-" + h.ConversationID)
		kit.IconKeycap(c, tok, pinIcon, pinLbl, 20, true, h.Pinned, false, func() {
			uAct.TogglePinSession(effAgentID, h.ConversationID, !h.Pinned)
		}).Tooltip(pinLbl)
		delArmed := uibridge.ConfirmKeyDeleteSession(effAgentID, h.ConversationID) == ag.Cockpit.ArmedConfirmKey
		delLbl := act.Translate("Delete")
		if delArmed {
			delLbl = act.Translate("Click again to confirm")
		}
		c.Key("n4-sb-del-" + effAgentID + "-" + h.ConversationID)
		kit.IconKeycap(c, tok, icons.Trash, delLbl, 20, true, delArmed, false, func() {
			uAct.DeleteSession(effAgentID, h.ConversationID)
		}).Tooltip(delLbl)
	})
}
