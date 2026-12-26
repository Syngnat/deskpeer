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

func renderAgentFilePreviewModal(
	c *ui.Context,
	tok styles.Tokens,
	fp uibridge.AgentFilePreviewState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	kit.ModalOverlay(c, tok, act.Translate("File Preview"), true, cAct.CloseFilePreview, func() {
		kit.HeroCard(c, tok, 18, 20, 12, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, icons.SVG(icons.FileCode)).Size(16, 16).TextColor(tok.ColorTextPrimary)
				ui.Text(c, nonEmptyString(fp.Path, act.Translate("File Preview"))).
					Font(styles.FontMono).FontSize(styles.TextSM).FontWeight(600).
					TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
				if fp.TotalLines > 0 {
					kit.StatusPill(c, tok, fmt.Sprintf("L%d-%d / %d", fp.StartLine, fp.EndLine, fp.TotalLines), styles.ToneNeutral, false)
				}
				if strings.TrimSpace(fp.Content) != "" {
					kit.KeycapButton(c, tok, act.Translate("Copy"), kit.ButtonOpts{
						Icon: icons.Copy, Height: 26, ReduceMotion: reduceMotion,
					}, func() {
						act.Agent.CopyText(fp.Content)
					})
				}
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 26, true, false, reduceMotion, cAct.CloseFilePreview)
			})
			if fp.ErrorText != "" {
				kit.Banner(c, tok, icons.ShieldAlert, act.Translate("Preview error"), fp.ErrorText, styles.ToneDanger, nil)
				return
			}
			if fp.Loading {
				kit.Banner(c, tok, icons.Info, act.Translate("Loading file…"), "", styles.ToneNeutral, nil)
				return
			}
			if fp.Binary {
				kit.Banner(c, tok, icons.Info, act.Translate("Binary files cannot be previewed as text."), "", styles.ToneNeutral, nil)
				return
			}
			ui.Scroll(c).WidthPercent(100).MaxHeight(480).Children(func() {
				kit.Groove(c, tok, 10, 12, 2, styles.RadiusSM, func() {
					lines := strings.Split(fp.Content, "\n")
					start := fp.StartLine
					if start <= 0 {
						start = 1
					}
					for i, ln := range lines {
						num := fmt.Sprintf("%4d", start+i)
						ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
							ui.Text(c, num).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Shrink(0)
							ui.Text(c, ln).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).Selectable()
						})
					}
				})
			})
		}).Width(740).MaxWidthPercent(92)
	})
}

func renderAgentArtifactPreviewModal(
	c *ui.Context,
	tok styles.Tokens,
	art *uibridge.AgentArtifactState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if art == nil {
		return
	}
	cAct := act.Agent.Cockpit
	kit.ModalOverlay(c, tok, art.Name, true, cAct.CloseArtifactPreview, func() {
		kit.HeroCard(c, tok, 18, 20, 12, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, icons.SVG(icons.FileImage)).Size(16, 16).TextColor(tok.ColorTextPrimary)
				ui.Text(c, art.Name).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
				if art.AttachmentID != "" {
					kit.PrimaryButton(c, tok, act.Translate("Attach to Prompt"), kit.ButtonOpts{
						Icon: icons.Plus, Height: 28, ReduceMotion: reduceMotion,
					}, func() {
						cAct.AttachSnapshotToPrompt(art.ID)
						cAct.CloseArtifactPreview()
					})
				}
				kit.KeycapButton(c, tok, act.Translate("Save"), kit.ButtonOpts{
					Icon: icons.Download, Height: 28, ReduceMotion: reduceMotion,
				}, func() {
					cAct.SaveArtifactLocal(art.ID)
				})
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 28, true, false, reduceMotion, cAct.CloseArtifactPreview)
			})
			if art.ErrorText != "" {
				kit.Banner(c, tok, icons.ShieldAlert, act.Translate("Artifact error"), art.ErrorText, styles.ToneDanger, nil)
				return
			}
			if art.Loading {
				kit.ProgressBar(c, tok, float64(art.Progress), styles.ToneAccent)
				ui.Text(c, act.Translate("Downloading artifact…")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
				return
			}
			if art.IsImage {
				if bmp := uibridge.DecodeCachedImageBitmap(art.ID, art.Data); bmp != nil {
					kit.Groove(c, tok, 10, 12, 0, styles.RadiusSM, func() {
						ui.Box(c).WidthPercent(100).MaxHeight(450).Center().Children(func() {
							ui.Image(c, bmp).MaxWidthPercent(100).MaxHeight(440).Fit(ui.Contain)
						})
					})
					return
				}
			}
			ui.Text(c, act.Translate("Preview unavailable for this artifact type. Use Save to download locally.")).
				FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary)
		}).Width(720).MaxWidthPercent(92)
	})
}

func renderAgentHandoffModal(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	kit.ModalOverlay(c, tok, act.Translate("Handoff to Agent"), true, cAct.CloseHandoffModal, func() {
		kit.HeroCard(c, tok, 18, 20, 12, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, icons.SVG(icons.ArrowLeftRight)).Size(16, 16).TextColor(tok.ColorTextPrimary)
				ui.Text(c, act.Translate("Handoff to Agent")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 28, true, false, reduceMotion, cAct.CloseHandoffModal)
			})
			ui.Text(c, act.Translate("Packages current goal, recent summary, Git diff, and errors into a target AI Agent.")).
				FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.4)

			note := ag.Cockpit.HandoffNote
			kit.TextField(c, tok, note, kit.TextFieldOpts{
				Placeholder: act.Translate("Optional handoff note or instruction…"),
				Height:      36,
				OnChange:    cAct.ChangeHandoffNote,
			})

			ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
				hasTarget := false
				for _, opt := range ag.Agents {
					item := opt
					if !item.Selectable() || item.ID == ag.SelectedAgentID {
						continue
					}
					hasTarget = true
					ui.Box(c).Key("handoff-" + item.ID).WidthPercent(100).Children(func() {
						kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusSM, func() {
							ui.Icon(c, icons.SVG(icons.Cpu)).Size(14, 14).TextColor(tok.ColorTextPrimary)
							ui.Text(c, item.Name).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
							kit.PrimaryButton(c, tok, act.Translate("Handoff"), kit.ButtonOpts{
								Height: 26, ReduceMotion: reduceMotion,
							}, func() {
								cAct.SubmitHandoff(item.ID, note)
							})
						})
					})
				}
				if !hasTarget {
					ui.Text(c, act.Translate("No other enabled AI Agents available for handoff.")).
						FontSize(styles.TextSM).TextColor(tok.ColorTextMuted)
				}
			})
		}).Width(520).MaxWidthPercent(92)
	})
}

func renderAgentCrossReviewModal(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	rev := ag.Cockpit.Review
	cAct := act.Agent.Cockpit
	kit.ModalOverlay(c, tok, act.Translate("Cross-Review"), true, cAct.CloseCrossReview, func() {
		kit.HeroCard(c, tok, 18, 20, 12, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, icons.SVG(icons.ListChecks)).Size(16, 16).TextColor(tok.ColorTextPrimary)
				title := act.Translate("Cross-Review")
				if rev.ReviewerAgentName != "" {
					title += " · " + rev.ReviewerAgentName
				}
				ui.Text(c, title).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 28, true, false, reduceMotion, cAct.CloseCrossReview)
			})
			if rev.ErrorText != "" {
				kit.Banner(c, tok, icons.ShieldAlert, act.Translate("Cross-review error"), rev.ErrorText, styles.ToneDanger, nil)
				return
			}
			if rev.Loading {
				kit.Banner(c, tok, icons.Info, act.Translate("Running adversarial review on current diff…"), "", styles.ToneNeutral, nil)
				return
			}
			if strings.TrimSpace(rev.Summary) != "" {
				ui.Text(c, rev.Summary).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.4)
			}
			ui.Scroll(c).WidthPercent(100).MaxHeight(360).Children(func() {
				ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
					if len(rev.Findings) == 0 {
						ui.Text(c, act.Translate("No review findings reported.")).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted)
						return
					}
					for _, item := range rev.Findings {
						f := item
						sevTone := styles.ToneNeutral
						switch strings.ToLower(f.Severity) {
						case "critical", "high":
							sevTone = styles.ToneDanger
						case "medium":
							sevTone = styles.ToneWarning
						}
						ui.Box(c).Key("rev-" + f.ID).WidthPercent(100).Children(func() {
							kit.ListRow(c, tok, f.Title, f.Selected, func() {
								cAct.ToggleReviewFinding(f.ID)
							}, func() {
								ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
									ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
										checkLbl := "[ ]"
										if f.Selected {
											checkLbl = "[✓]"
										}
										ui.Text(c, checkLbl).Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
										kit.StatusPill(c, tok, strings.ToUpper(f.Severity), sevTone, false)
										ui.Text(c, f.Title).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
									})
									if f.File != "" {
										loc := f.File
										if f.Line > 0 {
											loc = fmt.Sprintf("%s:%d", f.File, f.Line)
										}
										ui.Text(c, loc).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
									}
									if strings.TrimSpace(f.Detail) != "" {
										ui.Text(c, f.Detail).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.35)
									}
								})
							})
						})
					}
				})
			})
			ui.Row(c).WidthPercent(100).Justify(ui.End).Gap(8).Children(func() {
				kit.KeycapButton(c, tok, act.Translate("Close"), kit.ButtonOpts{Height: 30, ReduceMotion: reduceMotion}, cAct.CloseCrossReview)
				kit.PrimaryButton(c, tok, act.Translate("Fix Selected"), kit.ButtonOpts{
					Icon: icons.Check, Height: 30, Disabled: len(rev.Findings) == 0, ReduceMotion: reduceMotion,
				}, cAct.FixSelectedFindings)
			})
		}).Width(640).MaxWidthPercent(92)
	})
}
