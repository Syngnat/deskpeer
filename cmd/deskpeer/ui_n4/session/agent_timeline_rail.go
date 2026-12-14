package session

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

const timelineMaxVisibleDots = 28

func renderAgentTimelineRail(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
) {
	turns := uibridge.ExtractAgentTimelineTurns(ag.Messages)
	if len(turns) == 0 {
		return
	}
	visible := turns
	if len(visible) > timelineMaxVisibleDots {
		visible = visible[len(visible)-timelineMaxVisibleDots:]
	}
	activeID := ag.ActiveTimelineMsgID
	if activeID == "" {
		activeID = visible[len(visible)-1].MsgID
	}

	var hoveredTurn *uibridge.AgentTimelineTurn
	hoveredIdx := -1

	ui.Box(c).Key("n4-agent-timeline-rail").
		Width(24).
		HeightPercent(100).
		Shrink(0).
		Children(func() {
			ui.Column(c).
				Fill().
				Justify(ui.Center).
				AlignItems(ui.Center).
				Gap(2).
				Children(func() {
					for i := range visible {
						turn := visible[i]
						isActive := turn.MsgID == activeID
						dotBtn := ui.ButtonBase(c).
							Key("n4-tl-dot-" + turn.MsgID).
							Label(fmt.Sprintf(act.Translate("%d of %d"), turn.Index, turn.Total)).
							Tooltip(turn.Snippet).
							Width(18).
							Height(12).
							Center()
						hovered := dotBtn.Hovered()
						if hovered {
							tCopy := turn
							hoveredTurn = &tCopy
							hoveredIdx = i
						}
						dotSize := float32(4)
						dotColor := tok.ColorDivider
						if isActive || hovered {
							dotSize = 6
							dotColor = tok.ColorTextPrimary
						}
						if hovered {
							dotColor = tok.ColorFocusRingSolid
						}
						dotBtn.Children(func() {
							ui.Box(c).Width(dotSize).Height(dotSize).Radius(dotSize / 2).Background(dotColor)
						})
						if dotBtn.Clicked() {
							act.Agent.ScrollToMessage(turn.MsgID)
						}
					}
				})

			if hoveredTurn != nil {
				// AGY floating turn preview card right beside the hovered dot
				_ = hoveredIdx
				ui.Column(c).Key("n4-tl-preview").
					Absolute().
					Left(24).
					Bottom(28).
					Width(240).
					Padding(10, 12).
					Gap(6).
					Radius(styles.RadiusMD).
					Background(tok.SurfaceRaisedCard.From).
					Border(1, tok.ColorDivider).
					Children(func() {
						ui.Text(c, hoveredTurn.Snippet).
							FontSize(styles.TextXS).
							FontWeight(600).
							LineHeight(1.4).
							TextColor(tok.ColorTextPrimary)
						ui.Text(c, fmt.Sprintf(act.Translate("%d of %d"), hoveredTurn.Index, hoveredTurn.Total)).
							FontSize(styles.TextXS).
							TextColor(tok.ColorTextMuted)
					})
			}
		})
}
