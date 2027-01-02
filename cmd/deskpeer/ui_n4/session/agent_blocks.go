package session

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderThinkingBlock(c *ui.Context, tok styles.Tokens, msg uibridge.AgentChatMessageState, act uibridge.SessionActions, reduceMotion bool) {
	ic := icons.ChevronRight
	if msg.ThinkingExpanded {
		ic = icons.ChevronDown
	}
	showLivePreview := msg.Streaming && !msg.ThinkingExpanded && !msg.ThinkingUserToggled
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
		btn := ui.ButtonBase(c).
			Key("think-btn-"+msg.ID).
			Label(act.Translate("Thinking")).
			Padding(3, 6, 3, 2).
			Gap(5).
			Radius(styles.RadiusXS).
			AlignItems(ui.Center)
		if btn.Hovered() {
			btn.Background(tok.ColorCanvasBG)
		}
		btn.Children(func() {
			if msg.Streaming && msg.ActivePhase == "thinking" {
				ui.Box(c).Width(6).Height(6).Radius(3).Background(tok.ColorFocusRingSolid).Shrink(0)
			}
			ui.Text(c, act.Translate("Thinking")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted)
			ui.Icon(c, icons.SVG(ic)).Size(12, 12).TextColor(tok.ColorTextMuted)
		})
		if btn.Clicked() {
			act.Agent.ToggleThinking(msg.ID)
		}
	})
	if msg.ThinkingExpanded {
		wrap := ui.Column(c).WidthPercent(100).Padding(4, 4, 8, 16).Gap(8)
		motion.ApplyCollapseTransition(wrap, "think-body-"+msg.ID, reduceMotion).Children(func() {
			for _, para := range uibridge.SplitThinkingParagraphs(msg.Thinking) {
				ui.Text(c, para).FontSize(styles.TextSM).LineHeight(1.55).TextColor(tok.ColorTextSecondary).Selectable()
			}
		})
	} else if showLivePreview {
		if preview := uibridge.LiveThinkingPreview(msg.Thinking, 5, 420); preview != "" {
			ui.Column(c).Key("think-live-"+msg.ID).WidthPercent(100).Padding(6, 10).Radius(styles.RadiusSM).
				Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).Children(func() {
				ui.Text(c, preview).FontSize(styles.TextXS).LineHeight(1.5).TextColor(tok.ColorTextSecondary).Selectable()
			})
		}
	}
}

func renderAgentToolCard(c *ui.Context, tok styles.Tokens, cwd, msgID string, tc uibridge.AgentToolCardState, act uibridge.SessionActions, reduceMotion bool) {
	statusLbl := act.Translate("Running")
	switch tc.Status {
	case "success":
		statusLbl = act.Translate("Done")
	case "error":
		statusLbl = act.Translate("Error")
	}
	chev := icons.ChevronRight
	if tc.Expanded {
		chev = icons.ChevronDown
	}
	verb, detail := uibridge.FormatAgentToolActivityHeader(tc, act.Translate)
	tooltip := uibridge.AgentToolTooltip(tc)
	expandable := strings.TrimSpace(tc.Output) != ""
	fileTarget := ""
	if !expandable {
		fileTarget = uibridge.ExtractToolFilePath(tc, cwd)
	}

	ui.Column(c).Key("tool-" + msgID + "-" + tc.ID).WidthPercent(100).Gap(4).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			if !expandable && fileTarget == "" {
				ui.Row(c).MaxWidthPercent(100).Padding(3, 6, 3, 2).Gap(6).AlignItems(ui.Center).Tooltip(tooltip).Children(func() {
					if tc.Status == "running" {
						ui.Box(c).Width(6).Height(6).Radius(3).Background(tok.ColorFocusRingSolid).Shrink(0)
					} else if tc.Status == "error" {
						ui.Box(c).Width(6).Height(6).Radius(3).Background(tok.ColorDanger).Shrink(0)
					}
					ui.Text(c, verb).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).SingleLine().Shrink(0)
					if detail != "" {
						ui.Text(c, detail).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle().MinWidth(0)
					}
					if tc.Status == "running" {
						ui.Text(c, "· "+act.Translate("Running…")).FontSize(styles.TextXS).TextColor(tok.ColorFocusRingSolid).SingleLine().Shrink(0)
					} else if tc.Status == "error" {
						ui.Text(c, "· "+statusLbl).FontSize(styles.TextXS).TextColor(tok.ColorDanger).SingleLine().Shrink(0)
					}
				})
				return
			}
			hdr := ui.ButtonBase(c).
				Label(tc.Name).
				Tooltip(tooltip).
				MaxWidthPercent(100).
				Padding(3, 6, 3, 2).
				Gap(6).
				Radius(styles.RadiusXS).
				AlignItems(ui.Center)
			if hdr.Hovered() {
				hdr.Background(tok.ColorCanvasBG)
			}
			hdr.Children(func() {
				if tc.Status == "running" {
					ui.Box(c).Width(6).Height(6).Radius(3).Background(tok.ColorFocusRingSolid).Shrink(0)
				} else if tc.Status == "error" {
					ui.Box(c).Width(6).Height(6).Radius(3).Background(tok.ColorDanger).Shrink(0)
				}
				ui.Text(c, verb).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).SingleLine().Shrink(0)
				if detail != "" {
					ui.Text(c, detail).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle().MinWidth(0)
				}
				if tc.Status == "running" {
					ui.Text(c, "· "+act.Translate("Running…")).FontSize(styles.TextXS).TextColor(tok.ColorFocusRingSolid).SingleLine().Shrink(0)
				} else if tc.Status == "error" {
					ui.Text(c, "· "+statusLbl).FontSize(styles.TextXS).TextColor(tok.ColorDanger).SingleLine().Shrink(0)
				}
				if expandable {
					ui.Icon(c, icons.SVG(chev)).Size(11, 11).TextColor(tok.ColorTextMuted).Shrink(0)
				}
			})
			if hdr.Clicked() {
				if expandable {
					act.Agent.ToggleToolCard(msgID, tc.ID)
				} else if fileTarget != "" {
					act.Agent.Cockpit.OpenFilePreview(fileTarget, 1)
				}
			}
		})
		if expandable && tc.Expanded {
			outWrap := ui.Box(c).WidthPercent(100).Padding(2, 0, 4, 16)
			motion.ApplyCollapseTransition(outWrap, "tool-out-"+msgID+"-"+tc.ID, reduceMotion).Children(func() {
				bodyText := strings.TrimSpace(tc.Output)
				displayText, _, canToggleFull := uibridge.CapToolOutputForDisplay(bodyText, tc.FullOutput)
				ui.Column(c).WidthPercent(100).Padding(8, 12).Gap(6).Radius(styles.RadiusSM).Background(tok.ColorCanvasBG).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, act.Translate("Tool output")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).Grow(1)
						if canToggleFull {
							toggleLbl := act.Translate("Show full output")
							if tc.FullOutput {
								toggleLbl = act.Translate("Show tail only")
							}
							kit.KeycapButton(c, tok, toggleLbl, kit.ButtonOpts{
								Key:          "tool-full-" + msgID + "-" + tc.ID,
								Height:       22,
								ReduceMotion: reduceMotion,
							}, func() {
								act.Agent.ToggleToolFullOutput(msgID, tc.ID)
							})
						}
						kit.IconKeycap(c, tok, icons.Copy, act.Translate("Copy"), 22, true, false, reduceMotion, func() {
							act.Agent.CopyText(bodyText)
						})
					})
					ui.Text(c, displayText).Font(styles.FontMono).FontSize(styles.TextXS).LineHeight(1.45).TextColor(tok.ColorTextSecondary).Selectable()
				})
			})
		} else if tc.Status == "running" && expandable && !tc.UserToggled {
			if liveTail := uibridge.LiveToolOutputPreview(tc.Output, 8, 1200); liveTail != "" {
				ui.Box(c).Key("tool-live-"+msgID+"-"+tc.ID).WidthPercent(100).Padding(2, 0, 4, 16).Children(func() {
					ui.Column(c).WidthPercent(100).Padding(7, 10).Gap(4).Radius(styles.RadiusSM).Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).Children(func() {
						ui.Text(c, liveTail).Font(styles.FontMono).FontSize(styles.TextXS).LineHeight(1.45).TextColor(tok.ColorTextSecondary).Selectable()
					})
				})
			}
		}
	})
}

func renderAgentTextSegments(c *ui.Context, tok styles.Tokens, text string, act uibridge.SessionActions, reduceMotion bool) {
	renderAgentMarkdownContent(c, tok, text, act, reduceMotion)
}

func renderAgentTextSegmentsCached(c *ui.Context, tok styles.Tokens, cacheID, text string, act uibridge.SessionActions, reduceMotion bool) {
	renderAgentMarkdownContentCached(c, tok, cacheID, text, act, reduceMotion)
}

func formatAgentTurnFooter(msg uibridge.AgentChatMessageState, act uibridge.SessionActions) string {
	if msg.Streaming {
		return ""
	}
	var parts []string
	if msg.Model != "" {
		parts = append(parts, msg.Model)
	}
	if msg.DurationMs > 0 {
		parts = append(parts, fmt.Sprintf("%.1fs", float64(msg.DurationMs)/1000.0))
	}
	if msg.InputTokens > 0 || msg.OutputTokens > 0 {
		parts = append(parts, fmt.Sprintf("%d %s / %d %s", msg.InputTokens, act.Translate("in"), msg.OutputTokens, act.Translate("out")))
	}
	return strings.Join(parts, " · ")
}
