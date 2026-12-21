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

func renderAgentSingleApprovalCard(
	c *ui.Context,
	tok styles.Tokens,
	ap uibridge.AgentApprovalState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	if strings.TrimSpace(ap.Decision) != "" {
		renderAgentResolvedApprovalCard(c, tok, ap, act.Translate)
		return
	}
	tone := styles.ToneWarning
	if strings.EqualFold(ap.Risk, "high") {
		tone = styles.ToneDanger
	}
	tp := styles.ResolveTone(tok, tone)
	title := nonEmptyString(ap.Title, act.Translate("Permission Request"))

	ui.Column(c).Key("ap-"+ap.ID).WidthPercent(100).Padding(12, 14).Gap(10).Radius(styles.RadiusMD).
		Background(tp.BG).Border(1, tp.Border).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.ShieldAlert)).Size(16, 16).TextColor(tp.FG).Shrink(0)
			ui.Text(c, title).FontSize(styles.TextSM).FontWeight(600).TextColor(tp.FG).Grow(1).SingleLine().TruncateMiddle()
			if strings.TrimSpace(ap.ToolName) != "" {
				kit.StatusPill(c, tok, ap.ToolName, styles.ToneNeutral, false)
			}
			if strings.TrimSpace(ap.Risk) != "" {
				kit.StatusPill(c, tok, strings.ToUpper(ap.Risk), tone, true)
			}
		})
		if strings.TrimSpace(ap.Detail) != "" {
			ui.Box(c).WidthPercent(100).Padding(8, 10).Radius(styles.RadiusSM).
				Background(tok.SurfaceRaisedCard.From).Border(1, tok.ColorDivider).Children(func() {
				ui.Text(c, ap.Detail).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).LineHeight(1.45).Selectable()
			})
		}
		if strings.TrimSpace(ap.Reason) != "" {
			ui.Text(c, ap.Reason).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.4)
		}
		if len(ap.Options) > 0 {
			renderAgentApprovalOptionList(c, tok, ap, act.Translate, cAct)
			return
		}
		ui.Row(c).WidthPercent(100).Gap(6).Wrap().Children(func() {
			kit.PrimaryButton(c, tok, act.Translate("Approve Once"), kit.ButtonOpts{
				Key: "ap-once-" + ap.ID, Icon: icons.Check, Height: 28, ReduceMotion: reduceMotion,
			}, func() {
				cAct.DecideApprovalOption(ap.TaskID, ap.RunID, ap.ID, "allow_once", "")
			})
			kit.KeycapButton(c, tok, act.Translate("Allow This Session"), kit.ButtonOpts{
				Key: "ap-sess-" + ap.ID, Icon: icons.Shield, Height: 28, ReduceMotion: reduceMotion,
			}, func() {
				cAct.DecideApprovalOption(ap.TaskID, ap.RunID, ap.ID, "allow_session", "")
			})
			kit.DangerButton(c, tok, act.Translate("Reject"), false, kit.ButtonOpts{
				Key: "ap-deny-" + ap.ID, Icon: icons.Close, Height: 28, ReduceMotion: reduceMotion,
			}, func() {
				cAct.DecideApprovalOption(ap.TaskID, ap.RunID, ap.ID, "deny", "")
			})
		})
	})
}

func renderAgentApprovalOptionList(
	c *ui.Context,
	tok styles.Tokens,
	ap uibridge.AgentApprovalState,
	tr func(string) string,
	cAct uibridge.AgentCockpitActions,
) {
	dangerTone := styles.ResolveTone(tok, styles.ToneDanger)
	accentTone := styles.ResolveTone(tok, styles.ToneAccent)
	ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
		for idx, item := range ap.Options {
			opt := item
			lbl := uibridge.FormatApprovalOptionLabel(opt, tr)
			isDeny := strings.EqualFold(opt.Decision, "deny")
			isPrimary := idx == 0 && !isDeny

			btn := ui.ButtonBase(c).
				Key("ap-opt-"+ap.ID+"-"+opt.ID).
				Label(lbl).
				WidthPercent(100).
				Padding(8, 10).
				Gap(8).
				Radius(styles.RadiusSM).
				AlignItems(ui.Start)

			bg := tok.SurfaceRaisedCard.From
			border := tok.ColorDivider
			fg := tok.ColorTextPrimary
			ic := icons.Shield
			icColor := tok.ColorTextSecondary
			if isPrimary {
				ic = icons.Check
				icColor = accentTone.Dot
			} else if isDeny {
				ic = icons.Close
				fg = dangerTone.FG
				icColor = dangerTone.FG
			}
			if btn.Hovered() {
				if isDeny {
					bg = dangerTone.BG
					border = dangerTone.Border
				} else {
					bg = tok.ColorCanvasBG
					border = accentTone.Border
				}
			}
			btn.Background(bg).Border(1, border).Children(func() {
				ui.Box(c).Width(20).Height(20).Radius(styles.RadiusPill).Center().Shrink(0).
					Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).Children(func() {
					ui.Text(c, fmt.Sprintf("%d", idx+1)).Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(icColor)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					weight := 500
					if isPrimary {
						weight = 600
					}
					ui.Text(c, lbl).FontSize(styles.TextSM).FontWeight(weight).TextColor(fg).LineHeight(1.35)
					if strings.TrimSpace(opt.Description) != "" {
						ui.Text(c, opt.Description).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.35)
					}
				})
				ui.Icon(c, icons.SVG(ic)).Size(14, 14).TextColor(icColor).Shrink(0)
			})
			if btn.Clicked() {
				cAct.DecideApprovalOption(ap.TaskID, ap.RunID, ap.ID, opt.Decision, opt.ID)
			}
		}
	})
}

func renderAgentResolvedApprovalGroup(
	c *ui.Context,
	tok styles.Tokens,
	msg uibridge.AgentChatMessageState,
	groupKey string,
	items []uibridge.AgentApprovalState,
	act uibridge.SessionActions,
) {
	if len(items) == 0 {
		return
	}
	if len(items) == 1 {
		renderAgentResolvedApprovalCard(c, tok, items[0], act.Translate)
		return
	}
	expanded := msg.ApprovalsExpanded[groupKey]
	summary := uibridge.FormatResolvedApprovalsGroupLabel(items, act.Translate)
	tone := styles.ToneSuccess
	ic := icons.Check
	if uibridge.HasAnyDeniedApproval(items) {
		tone = styles.ToneWarning
		ic = icons.ShieldAlert
	}
	tp := styles.ResolveTone(tok, tone)
	chev := icons.ChevronRight
	if expanded {
		chev = icons.ChevronDown
	}
	ui.Column(c).Key("apgrp-wrap-"+groupKey).WidthPercent(100).Gap(4).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			btn := ui.ButtonBase(c).
				Key("apgrp-btn-"+groupKey).
				Label(summary).
				MaxWidthPercent(100).
				Padding(4, 8, 4, 6).
				Gap(6).
				Radius(styles.RadiusSM).
				AlignItems(ui.Center)
			if btn.Hovered() {
				btn.Background(tok.ColorCanvasBG)
			}
			btn.Children(func() {
				ui.Icon(c, icons.SVG(ic)).Size(13, 13).TextColor(tp.FG).Shrink(0)
				ui.Text(c, summary).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle().MinWidth(0)
				ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(tok.ColorTextMuted).Shrink(0)
			})
			if btn.Clicked() {
				act.Agent.ToggleApprovalsGroup(msg.ID, groupKey)
			}
		})
		if expanded {
			ui.Column(c).WidthPercent(100).Padding(2, 0, 4, 14).Gap(4).Children(func() {
				for _, ap := range items {
					renderAgentResolvedApprovalCard(c, tok, ap, act.Translate)
				}
			})
		}
	})
}

func renderAgentResolvedApprovalCard(
	c *ui.Context,
	tok styles.Tokens,
	ap uibridge.AgentApprovalState,
	tr func(string) string,
) {
	tone := styles.ToneSuccess
	ic := icons.Check
	if strings.EqualFold(ap.Decision, "deny") {
		tone = styles.ToneDanger
		ic = icons.Close
	}
	tp := styles.ResolveTone(tok, tone)
	title := nonEmptyString(ap.Title, tr("Permission Request"))
	detail := strings.TrimSpace(strings.ReplaceAll(ap.Detail, "\n", " "))
	chosen := uibridge.SelectedApprovalOptionLabel(ap)
	tip := title
	if detail != "" {
		tip += "\n" + detail
	}
	if chosen != "" {
		tip += "\n" + chosen
	}

	ui.Row(c).Key("ap-"+ap.ID).Tooltip(tip).WidthPercent(100).Padding(5, 10).Gap(8).Radius(styles.RadiusSM).
		Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons.SVG(ic)).Size(13, 13).TextColor(tp.FG).Shrink(0)
		ui.Text(c, title).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary).SingleLine().Shrink(0)
		if detail != "" {
			ui.Text(c, detail).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		} else if chosen != "" {
			ui.Text(c, chosen).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		} else {
			ui.Box(c).Grow(1)
		}
		kit.StatusPill(c, tok, uibridge.FormatApprovalDecisionLabel(ap.Decision, tr), tone, false)
	})
}
