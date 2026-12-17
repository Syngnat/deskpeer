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

func renderAgentQuestionCards(
	c *ui.Context,
	tok styles.Tokens,
	msg uibridge.AgentChatMessageState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	for _, q := range msg.Questions {
		renderAgentSingleQuestionCard(c, tok, q, act, reduceMotion)
	}
}

func renderAgentSingleQuestionCard(
	c *ui.Context,
	tok styles.Tokens,
	q uibridge.AgentQuestionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if strings.TrimSpace(q.Status) != "" {
		renderAgentResolvedQuestionCard(c, tok, q, act.Translate)
		return
	}
	cAct := act.Agent.Cockpit
	accent := styles.ResolveTone(tok, styles.ToneAccent)
	title := nonEmptyString(q.Title, act.Translate("Agent Question"))

	ui.Column(c).Key("q-"+q.ID).WidthPercent(100).Padding(12, 14).Gap(10).Radius(styles.RadiusMD).
		Background(tok.SurfaceRaisedCard.From).Border(1, accent.Border).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.Help)).Size(16, 16).TextColor(accent.Dot).Shrink(0)
			ui.Text(c, title).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
			kit.StatusPill(c, tok, act.Translate("Needs Input"), styles.ToneAccent, true)
		})
		if msgText := strings.TrimSpace(q.Message); msgText != "" && (len(q.Questions) == 0 || msgText != strings.TrimSpace(q.Questions[0].Question)) {
			ui.Text(c, msgText).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.4)
		}
		for idx, item := range q.Questions {
			renderAgentQuestionItem(c, tok, q, item, idx, act.Translate, cAct)
		}
		ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).AlignItems(ui.Center).Padding(2, 0, 0, 0).Children(func() {
			kit.KeycapButton(c, tok, act.Translate("Skip"), kit.ButtonOpts{
				Key: "q-skip-" + q.ID, Icon: icons.Close, Height: 28, ReduceMotion: reduceMotion,
			}, func() {
				cAct.CancelQuestion(q.TaskID, q.RunID, q.ID)
			})
			kit.PrimaryButton(c, tok, act.Translate("Submit Answer"), kit.ButtonOpts{
				Key: "q-submit-" + q.ID, Icon: icons.Check, Height: 28,
				Disabled: !uibridge.CanSubmitAgentQuestion(q), ReduceMotion: reduceMotion,
			}, func() {
				cAct.SubmitQuestion(q.TaskID, q.RunID, q.ID)
			})
		})
	})
}

func renderAgentQuestionItem(
	c *ui.Context,
	tok styles.Tokens,
	q uibridge.AgentQuestionState,
	item uibridge.AgentQuestionItemState,
	idx int,
	tr func(string) string,
	cAct uibridge.AgentCockpitActions,
) {
	accent := styles.ResolveTone(tok, styles.ToneAccent)
	ui.Column(c).Key(fmt.Sprintf("qi-%s-%s-%d", q.ID, item.ID, idx)).WidthPercent(100).Gap(6).Children(func() {
		if strings.TrimSpace(item.Header) != "" || len(item.Options) > 0 {
			ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
				if strings.TrimSpace(item.Header) != "" {
					kit.StatusPill(c, tok, item.Header, styles.ToneNeutral, false)
				}
				if len(item.Options) > 0 {
					modeLbl := tr("Single-select")
					if item.MultiSelect {
						modeLbl = tr("Multi-select")
					}
					ui.Text(c, modeLbl).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
				}
			})
		}
		if strings.TrimSpace(item.Question) != "" {
			ui.Text(c, item.Question).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).LineHeight(1.45)
		}
		for _, ch := range item.Options {
			choice := ch
			selected := uibridge.IsQuestionChoiceSelected(item, choice.ID)
			btn := ui.ButtonBase(c).
				Key("q-opt-"+q.ID+"-"+item.ID+"-"+choice.ID).
				Label(choice.Label).
				WidthPercent(100).
				Padding(8, 10).
				Gap(8).
				Radius(styles.RadiusSM).
				AlignItems(ui.Start)

			bg := tok.ColorCanvasBG
			border := tok.ColorDivider
			if selected {
				bg = accent.BG
				border = accent.Border
			} else if btn.Hovered() {
				border = accent.Border
			}
			btn.Background(bg).Border(1, border).Children(func() {
				renderAgentChoiceIndicator(c, tok, item.MultiSelect, selected, accent)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
						weight := 500
						if selected {
							weight = 600
						}
						ui.Text(c, choice.Label).FontSize(styles.TextSM).FontWeight(weight).TextColor(tok.ColorTextPrimary).LineHeight(1.35)
						if choice.Recommended {
							kit.StatusPill(c, tok, tr("Recommended"), styles.ToneAccent, false)
						}
					})
					if strings.TrimSpace(choice.Description) != "" {
						ui.Text(c, choice.Description).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.35)
					}
				})
			})
			if btn.Clicked() {
				cAct.ToggleQuestionChoice(q.ID, item.ID, choice.ID)
			}
		}
		if item.AllowOther || len(item.Options) == 0 {
			ph := tr("Other (type custom answer…)")
			if len(item.Options) == 0 {
				ph = tr("Type your answer…")
			}
			ui.Box(c).Key("q-other-"+q.ID+"-"+item.ID).WidthPercent(100).Children(func() {
				kit.TextField(c, tok, item.OtherText, kit.TextFieldOpts{
					Label:       ph,
					Placeholder: ph,
					Height:      34,
					Password:    item.Secret,
					OnChange: func(v string) {
						cAct.ChangeQuestionOther(q.ID, item.ID, v)
					},
					OnSubmit: func() {
						if uibridge.CanSubmitAgentQuestion(q) {
							cAct.SubmitQuestion(q.TaskID, q.RunID, q.ID)
						}
					},
				})
			})
		}
	})
}

func renderAgentChoiceIndicator(
	c *ui.Context,
	tok styles.Tokens,
	multiSelect, selected bool,
	accent styles.TonePalette,
) {
	rad := styles.RadiusPill
	if multiSelect {
		rad = styles.RadiusXS
	}
	indBG := tok.SurfaceRaisedCard.From
	indBorder := tok.ColorDivider
	if selected {
		indBG = accent.Dot
		indBorder = accent.Dot
	}
	ui.Box(c).Width(16).Height(16).Radius(rad).Center().Shrink(0).
		Background(indBG).Border(1, indBorder).Children(func() {
		if !selected {
			return
		}
		if multiSelect {
			ui.Icon(c, icons.SVG(icons.Check)).Size(11, 11).TextColor(tok.ColorTextOnPrimary)
		} else {
			ui.Box(c).Width(6).Height(6).Radius(styles.RadiusPill).Background(tok.ColorTextOnPrimary)
		}
	})
}

func renderAgentResolvedQuestionCard(
	c *ui.Context,
	tok styles.Tokens,
	q uibridge.AgentQuestionState,
	tr func(string) string,
) {
	tone := styles.ToneSuccess
	statusLbl := tr("Answered")
	if strings.EqualFold(q.Status, "cancelled") {
		tone = styles.ToneNeutral
		statusLbl = tr("Skipped")
	}
	tp := styles.ResolveTone(tok, tone)
	title := nonEmptyString(q.Title, tr("Agent Question"))

	ui.Column(c).Key("q-"+q.ID).WidthPercent(100).Padding(8, 12).Gap(5).Radius(styles.RadiusMD).
		Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.ListChecks)).Size(14, 14).TextColor(tp.FG).Shrink(0)
			ui.Text(c, title).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary).Grow(1).SingleLine().TruncateMiddle()
			kit.StatusPill(c, tok, statusLbl, tone, false)
		})
		for _, line := range uibridge.FormatQuestionAnswerSummary(q, tr) {
			ui.Text(c, line).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.35)
		}
	})
}
