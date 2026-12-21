package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (cs *controllerSession) renderLegacyAgentSingleApprovalCard(c *ui.Context, p palette, ap uibridge.AgentApprovalState) {
	if strings.TrimSpace(ap.Decision) != "" {
		cs.renderLegacyAgentResolvedApprovalCard(c, p, ap)
		return
	}
	tone := badgeAccent
	bg := p.WarningSoft
	border := p.WarningBorder
	if strings.EqualFold(ap.Risk, "high") {
		tone = badgeDanger
		bg = p.DangerSoft
		border = p.DangerBorder
	}
	title := nonEmptyString(ap.Title, tr("Permission Request"))

	ui.Column(c).Key("legacy-ap-"+ap.ID).WidthPercent(100).Padding(11, 13).Gap(9).Radius(10).
		Background(bg).Border(1, border).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			pillBadge(c, p, nonEmptyString(strings.ToUpper(ap.Risk), "SAFETY"), tone)
			ui.Text(c, title).FontSize(13).FontWeight(700).TextColor(p.Text).Grow(1)
			if strings.TrimSpace(ap.ToolName) != "" {
				pillBadge(c, p, ap.ToolName, badgeNeutral)
			}
		})
		if strings.TrimSpace(ap.Detail) != "" {
			ui.Box(c).WidthPercent(100).Padding(7, 10).Radius(6).Background(p.CardBG).Border(1, p.Border).Children(func() {
				ui.Text(c, ap.Detail).Font("monospace").FontSize(12).LineHeight(1.45).TextColor(p.Text).Selectable()
			})
		}
		if strings.TrimSpace(ap.Reason) != "" {
			ui.Text(c, ap.Reason).FontSize(12).LineHeight(1.4).TextColor(p.TextMuted)
		}
		if len(ap.Options) > 0 {
			ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
				for idx, item := range ap.Options {
					opt := item
					lbl := uibridge.FormatApprovalOptionLabel(opt, tr)
					isDeny := strings.EqualFold(opt.Decision, "deny")
					isPrimary := idx == 0 && !isDeny

					btn := ui.ButtonBase(c).
						Key("legacy-ap-opt-"+ap.ID+"-"+opt.ID).
						Label(lbl).
						WidthPercent(100).
						Padding(8, 10).
						Gap(8).
						Radius(8).
						AlignItems(ui.Start)

					rowBG := p.CardBG
					rowBorder := p.Border
					fg := p.Text
					ic := icons.Shield
					icCol := p.TextMuted
					if isPrimary {
						ic = icons.Check
						icCol = p.AccentOnSurface
					} else if isDeny {
						ic = icons.Close
						fg = p.Danger
						icCol = p.Danger
					}
					if btn.Hovered() {
						if isDeny {
							rowBG = p.DangerSoft
							rowBorder = p.DangerBorder
						} else {
							rowBG = p.SurfaceHover
							rowBorder = p.Accent
						}
					}
					btn.Background(rowBG).Border(1, rowBorder).Children(func() {
						ui.Box(c).Width(20).Height(20).Radius(999).Center().Shrink(0).
							Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
							ui.Text(c, fmt.Sprintf("%d", idx+1)).Font("monospace").FontSize(11).FontWeight(600).TextColor(icCol)
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							weight := 500
							if isPrimary {
								weight = 600
							}
							ui.Text(c, lbl).FontSize(12.5).FontWeight(weight).TextColor(fg).LineHeight(1.35)
							if strings.TrimSpace(opt.Description) != "" {
								ui.Text(c, opt.Description).FontSize(11.5).TextColor(p.TextMuted).LineHeight(1.35)
							}
						})
						ui.Icon(c, icons.SVG(ic)).Size(14, 14).TextColor(icCol).Shrink(0)
					})
					if btn.Clicked() {
						cs.submitApprovalDecisionOption(ap.TaskID, ap.RunID, ap.ID, opt.Decision, opt.ID)
					}
				}
			})
			return
		}
		ui.Row(c).Gap(8).Wrap().Children(func() {
			legacyAgentIconButton(c, p, icons.Check, tr("Approve Once"), agentBtnSolidAccent, false, 28, func() {
				cs.submitApprovalDecisionOption(ap.TaskID, ap.RunID, ap.ID, "allow_once", "")
			})
			legacyAgentIconButton(c, p, icons.Shield, tr("Allow This Session"), agentBtnSubtle, false, 28, func() {
				cs.submitApprovalDecisionOption(ap.TaskID, ap.RunID, ap.ID, "allow_session", "")
			})
			legacyAgentIconButton(c, p, icons.Close, tr("Reject"), agentBtnDanger, false, 28, func() {
				cs.submitApprovalDecisionOption(ap.TaskID, ap.RunID, ap.ID, "deny", "")
			})
		})
	})
}

func (cs *controllerSession) renderLegacyAgentResolvedApprovalGroup(
	c *ui.Context,
	p palette,
	m uibridge.AgentChatMessageState,
	groupKey string,
	items []uibridge.AgentApprovalState,
) {
	if len(items) == 0 {
		return
	}
	if len(items) == 1 {
		cs.renderLegacyAgentResolvedApprovalCard(c, p, items[0])
		return
	}
	expanded := m.ApprovalsExpanded[groupKey]
	summary := uibridge.FormatResolvedApprovalsGroupLabel(items, tr)
	ic := icons.Check
	icCol := p.Success
	if uibridge.HasAnyDeniedApproval(items) {
		ic = icons.ShieldAlert
		icCol = p.Warning
	}
	chev := icons.ChevronRight
	if expanded {
		chev = icons.ChevronDown
	}
	ui.Column(c).Key("legacy-apgrp-wrap-"+groupKey).WidthPercent(100).Gap(4).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			btn := ui.ButtonBase(c).
				Key("legacy-apgrp-btn-"+groupKey).
				Label(summary).
				MaxWidthPercent(100).
				Padding(4, 8, 4, 6).
				Gap(6).
				Radius(6).
				AlignItems(ui.Center)
			if btn.Hovered() {
				btn.Background(p.SurfaceHover)
			}
			btn.Children(func() {
				ui.Icon(c, icons.SVG(ic)).Size(13, 13).TextColor(icCol).Shrink(0)
				ui.Text(c, summary).FontSize(12).FontWeight(500).TextColor(p.TextMuted).SingleLine().TruncateMiddle().MinWidth(0)
				ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(p.TextMuted).Shrink(0)
			})
			if btn.Clicked() {
				cs.toggleAgentApprovalsGroup(m.ID, groupKey)
			}
		})
		if expanded {
			ui.Column(c).WidthPercent(100).Padding(2, 0, 4, 14).Gap(4).Children(func() {
				for _, ap := range items {
					cs.renderLegacyAgentResolvedApprovalCard(c, p, ap)
				}
			})
		}
	})
}

func (cs *controllerSession) renderLegacyAgentResolvedApprovalCard(c *ui.Context, p palette, ap uibridge.AgentApprovalState) {
	tone := badgeSuccess
	ic := icons.Check
	icCol := p.Success
	if strings.EqualFold(ap.Decision, "deny") {
		tone = badgeDanger
		ic = icons.Close
		icCol = p.Danger
	}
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
	ui.Row(c).Key("legacy-ap-"+ap.ID).Tooltip(tip).WidthPercent(100).Padding(5, 10).Gap(8).Radius(8).
		Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons.SVG(ic)).Size(13, 13).TextColor(icCol).Shrink(0)
		ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.TextMuted).SingleLine().Shrink(0)
		if detail != "" {
			ui.Text(c, detail).Font("monospace").FontSize(11.5).TextColor(p.TextMuted).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		} else if chosen != "" {
			ui.Text(c, chosen).FontSize(11.5).TextColor(p.TextMuted).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		} else {
			ui.Box(c).Grow(1)
		}
		pillBadge(c, p, uibridge.FormatApprovalDecisionLabel(ap.Decision, tr), tone)
	})
}

func (cs *controllerSession) renderLegacyAgentSingleQuestionCard(c *ui.Context, p palette, q uibridge.AgentQuestionState) {
	if strings.TrimSpace(q.Status) != "" {
		cs.renderLegacyAgentResolvedQuestionCard(c, p, q)
		return
	}
	title := nonEmptyString(q.Title, tr("Agent Question"))
	ui.Column(c).Key("legacy-q-"+q.ID).WidthPercent(100).Padding(12, 14).Gap(10).Radius(10).
		Background(p.CardBG).Border(1, p.AccentSoftBorder).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.Help)).Size(16, 16).TextColor(p.AccentOnSurface).Shrink(0)
			ui.Text(c, title).FontSize(13).FontWeight(700).TextColor(p.Text).Grow(1)
			pillBadge(c, p, tr("Needs Input"), badgeAccent)
		})
		if msgText := strings.TrimSpace(q.Message); msgText != "" && (len(q.Questions) == 0 || msgText != strings.TrimSpace(q.Questions[0].Question)) {
			ui.Text(c, msgText).FontSize(12).LineHeight(1.4).TextColor(p.TextMuted)
		}
		for idx, item := range q.Questions {
			cs.renderLegacyAgentQuestionItem(c, p, q, item, idx)
		}
		ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			legacyAgentIconButton(c, p, icons.Close, tr("Skip"), agentBtnSubtle, false, 28, func() {
				cs.cancelAgentQuestion(q.TaskID, q.RunID, q.ID)
			})
			legacyAgentIconButton(c, p, icons.Check, tr("Submit Answer"), agentBtnSolidAccent, !uibridge.CanSubmitAgentQuestion(q), 28, func() {
				cs.submitAgentQuestionAnswer(q.TaskID, q.RunID, q.ID)
			})
		})
	})
}

func (cs *controllerSession) renderLegacyAgentQuestionItem(c *ui.Context, p palette, q uibridge.AgentQuestionState, item uibridge.AgentQuestionItemState, idx int) {
	ui.Column(c).Key(fmt.Sprintf("legacy-qi-%s-%s-%d", q.ID, item.ID, idx)).WidthPercent(100).Gap(6).Children(func() {
		if strings.TrimSpace(item.Header) != "" || len(item.Options) > 0 {
			ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
				if strings.TrimSpace(item.Header) != "" {
					pillBadge(c, p, item.Header, badgeNeutral)
				}
				if len(item.Options) > 0 {
					modeLbl := tr("Single-select")
					if item.MultiSelect {
						modeLbl = tr("Multi-select")
					}
					ui.Text(c, modeLbl).FontSize(11.5).TextColor(p.TextMuted)
				}
			})
		}
		if strings.TrimSpace(item.Question) != "" {
			ui.Text(c, item.Question).FontSize(13).FontWeight(600).LineHeight(1.45).TextColor(p.Text)
		}
		for _, ch := range item.Options {
			choice := ch
			selected := uibridge.IsQuestionChoiceSelected(item, choice.ID)
			btn := ui.ButtonBase(c).
				Key("legacy-q-opt-"+q.ID+"-"+item.ID+"-"+choice.ID).
				Label(choice.Label).
				WidthPercent(100).
				Padding(8, 10).
				Gap(8).
				Radius(8).
				AlignItems(ui.Start)

			bg := p.SurfaceSubtle
			border := p.Border
			if selected {
				bg = p.AccentSoft
				border = p.AccentSoftBorder
			} else if btn.Hovered() {
				bg = p.SurfaceHover
				border = p.BorderStrong
			}
			btn.Background(bg).Border(1, border).Children(func() {
				rad := float32(999)
				if item.MultiSelect {
					rad = 4
				}
				indBG := p.CardBG
				indBorder := p.BorderStrong
				if selected {
					indBG = p.Accent
					indBorder = p.Accent
				}
				ui.Box(c).Width(16).Height(16).Radius(rad).Center().Shrink(0).
					Background(indBG).Border(1, indBorder).Children(func() {
					if !selected {
						return
					}
					if item.MultiSelect {
						ui.Icon(c, icons.SVG(icons.Check)).Size(11, 11).TextColor(p.AccentText)
					} else {
						ui.Box(c).Width(6).Height(6).Radius(999).Background(p.AccentText)
					}
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
						weight := 500
						if selected {
							weight = 600
						}
						ui.Text(c, choice.Label).FontSize(12.5).FontWeight(weight).LineHeight(1.35).TextColor(p.Text)
						if choice.Recommended {
							pillBadge(c, p, tr("Recommended"), badgeAccent)
						}
					})
					if strings.TrimSpace(choice.Description) != "" {
						ui.Text(c, choice.Description).FontSize(11.5).LineHeight(1.35).TextColor(p.TextMuted)
					}
				})
			})
			if btn.Clicked() {
				cs.toggleAgentQuestionChoice(q.ID, item.ID, choice.ID)
			}
		}
		if item.AllowOther || len(item.Options) == 0 {
			ph := "Other (type custom answer…)"
			if len(item.Options) == 0 {
				ph = "Type your answer…"
			}
			otherVal := item.OtherText
			ui.Box(c).Key("legacy-q-other-"+q.ID+"-"+item.ID).WidthPercent(100).Children(func() {
				onChange := func() { cs.setAgentQuestionOtherText(q.ID, item.ID, otherVal) }
				onSubmit := func() {
					if uibridge.CanSubmitAgentQuestion(q) {
						cs.submitAgentQuestionAnswer(q.TaskID, q.RunID, q.ID)
					}
				}
				if item.Secret {
					passwordInputField(c, p, &otherVal, passwordInputOptions{
						Placeholder: ph,
						Height:      32,
						OnChange:    onChange,
						OnSubmit:    onSubmit,
					}).WidthPercent(100)
				} else {
					textInputField(c, p, &otherVal, textInputOptions{
						Placeholder: ph,
						Height:      32,
						OnChange:    onChange,
						OnSubmit:    onSubmit,
					}).WidthPercent(100)
				}
			})
		}
	})
}

func (cs *controllerSession) renderLegacyAgentResolvedQuestionCard(c *ui.Context, p palette, q uibridge.AgentQuestionState) {
	tone := badgeSuccess
	statusLbl := tr("Answered")
	icCol := p.Success
	if strings.EqualFold(q.Status, "cancelled") {
		tone = badgeNeutral
		statusLbl = tr("Skipped")
		icCol = p.TextMuted
	}
	title := nonEmptyString(q.Title, tr("Agent Question"))
	ui.Column(c).Key("legacy-q-"+q.ID).WidthPercent(100).Padding(8, 11).Gap(4).Radius(9).
		Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.ListChecks)).Size(14, 14).TextColor(icCol).Shrink(0)
			ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.TextMuted).Grow(1).SingleLine().TruncateMiddle()
			pillBadge(c, p, statusLbl, tone)
		})
		for _, line := range uibridge.FormatQuestionAnswerSummary(q, tr) {
			ui.Text(c, line).FontSize(11.5).LineHeight(1.35).TextColor(p.TextMuted)
		}
	})
}
