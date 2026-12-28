package updater

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func formatDrawerVersionTag(raw string) string {
	trimmed := strings.TrimLeft(strings.TrimSpace(raw), "vV")
	if trimmed == "" {
		return ""
	}
	return "v" + trimmed
}

// RenderDrawer draws D10: right-side N4 ceramic software update drawer covering all 4+ states.
func RenderDrawer(c *ui.Context, tok styles.Tokens, st uibridge.UpdateState, act uibridge.Actions, reduceMotion bool) {
	if !st.Open {
		return
	}
	kit.SideDrawerOverlay(c, tok, act.Translate("Software updates"), 440, act.Update.Close, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, act.Translate("Software updates")).FontSize(styles.TextLG).FontWeight(700).TextColor(tok.ColorTextPrimary)
				ui.Text(c, fmt.Sprintf("%s %s", act.Translate("Current version"), formatDrawerVersionTag(st.CurrentVersion))).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			})
			kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 30, true, false, reduceMotion, act.Update.Close)
		})

		kit.Divider(c, tok)

		ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(14).Children(func() {
				renderPhaseBody(c, tok, st, act, reduceMotion)
			})
		})

		renderPhaseFooter(c, tok, st, act, reduceMotion)
	})
}

func renderPhaseBody(c *ui.Context, tok styles.Tokens, st uibridge.UpdateState, act uibridge.Actions, reduceMotion bool) {
	switch st.Phase {
	case uibridge.UpdatePhaseChecking:
		kit.StatusPill(c, tok, act.Translate("Checking…"), styles.ToneAccent, true)
		kit.Groove(c, tok, 14, 14, 6, styles.RadiusMD, func() {
			ui.Text(c, act.Translate("Checking signed GitHub releases")).FontSize(styles.TextBase).FontWeight(700).TextColor(tok.ColorTextPrimary)
			ui.Text(c, act.Translate("Verifying Ed25519 signature and SHA-256 checksum metadata.")).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.4)
		})

	case uibridge.UpdatePhaseAvailable:
		kit.StatusPill(c, tok, fmt.Sprintf("%s %s", formatDrawerVersionTag(st.AvailableVersion), act.Translate("Available")), styles.ToneSuccess, true)
		renderNotesBox(c, tok, st, act, reduceMotion, act.Translate("A signed update package is ready to download."))

	case uibridge.UpdatePhaseDownloading:
		pct := int(st.Progress * 100)
		kit.StatusPill(c, tok, fmt.Sprintf("%s %d%%", act.Translate("Downloading"), pct), styles.ToneAccent, true)
		kit.Groove(c, tok, 14, 14, 10, styles.RadiusMD, func() {
			ui.Text(c, fmt.Sprintf("%s %s", act.Translate("Downloading update"), formatDrawerVersionTag(st.AvailableVersion))).
				FontSize(styles.TextBase).FontWeight(700).TextColor(tok.ColorTextPrimary)
			kit.ProgressBar(c, tok, st.Progress, styles.ToneNeutral)
			if st.ProgressDetail != "" {
				ui.Text(c, st.ProgressDetail).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			}
		})
		if len(st.ReleaseItems) > 0 || strings.TrimSpace(st.ReleaseNotes) != "" {
			renderNotesBox(c, tok, st, act, reduceMotion, "")
		}

	case uibridge.UpdatePhaseReady:
		kit.StatusPill(c, tok, act.Translate("Verified · Ready to install"), styles.ToneSuccess, true)
		renderNotesBox(c, tok, st, act, reduceMotion, act.Translate("Signature verified. Restart DeskPeer to apply the new release."))

	case uibridge.UpdatePhaseError:
		renderErrorPhaseBody(c, tok, st, act, reduceMotion)

	case uibridge.UpdatePhaseDisabled:
		kit.StatusPill(c, tok, act.Translate("Managed externally"), styles.ToneWarning, true)
		kit.Groove(c, tok, 14, 14, 6, styles.RadiusMD, func() {
			ui.Text(c, act.Translate("In-app updates unavailable")).FontSize(styles.TextBase).FontWeight(700).TextColor(tok.ColorTextPrimary)
			ui.Text(c, st.DisabledReason).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.45)
		})

	default:
		kit.StatusPill(c, tok, act.Translate("Up to date"), styles.ToneSuccess, true)
		kit.Groove(c, tok, 14, 14, 6, styles.RadiusMD, func() {
			ui.Text(c, act.Translate("You are on the latest version")).FontSize(styles.TextBase).FontWeight(700).TextColor(tok.ColorTextPrimary)
			ui.Text(c, act.Translate("All releases are verified with DeskPeer's Ed25519 release key before installation.")).
				FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.45)
		})
	}
}

func renderErrorPhaseBody(c *ui.Context, tok styles.Tokens, st uibridge.UpdateState, act uibridge.Actions, reduceMotion bool) {
	title := strings.TrimSpace(st.ErrorTitle)
	if title == "" {
		title = act.Translate("Unable to check or download update")
	}
	summary := strings.TrimSpace(st.ErrorSummary)
	if summary == "" {
		summary = strings.TrimSpace(st.ErrorText)
	}
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		kit.StatusPill(c, tok, act.Translate("Update failed"), styles.ToneDanger, true)
		if st.ErrorCanResume {
			kit.StatusPill(c, tok, act.Translate("Resumable"), styles.ToneAccent, false)
		}
	})
	kit.Banner(c, tok, icons.Alert, title, summary, styles.ToneDanger, nil)

	if len(st.ErrorSteps) > 0 {
		kit.Groove(c, tok, 12, 14, 8, styles.RadiusMD, func() {
			ui.Text(c, act.Translate("How to fix")).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary)
			for idx, step := range st.ErrorSteps {
				num := fmt.Sprintf("%d", idx+1)
				stepText := step
				ui.Row(c).WidthPercent(100).AlignItems(ui.Start).Gap(8).Children(func() {
					kit.StatusPill(c, tok, num, styles.ToneAccent, false)
					ui.Text(c, stepText).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.45).Grow(1)
				})
			}
		})
	}

	if detail := strings.TrimSpace(st.ErrorDetail); detail != "" {
		kit.Groove(c, tok, 10, 12, 6, styles.RadiusMD, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, act.Translate("Technical details (copy for bug reports)")).
					FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted).Grow(1)
				kit.KeycapButton(c, tok, act.Translate("Copy"), kit.ButtonOpts{
					Height:       24,
					ReduceMotion: reduceMotion,
				}, act.Update.CopyErrorDetail)
			})
			ui.Text(c, detail).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.4).Selectable()
		})
	}
}

func renderNotesBox(c *ui.Context, tok styles.Tokens, st uibridge.UpdateState, act uibridge.Actions, reduceMotion bool, fallback string) {
	items := st.ReleaseItems
	body := strings.TrimSpace(st.ReleaseNotes)
	tech := strings.TrimSpace(st.ReleaseTechnicalNotes)
	kit.Groove(c, tok, 14, 14, 10, styles.RadiusMD, func() {
		ui.Text(c, act.Translate("What's new")).FontSize(styles.TextXS).FontWeight(700).TextColor(tok.ColorTextMuted)
		if len(items) > 0 {
			ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
				for _, item := range items {
					it := item
					label, tone := releaseNoteCategoryMeta(it.Category, act)
					ui.Row(c).WidthPercent(100).AlignItems(ui.Start).Gap(8).Children(func() {
						kit.StatusPill(c, tok, label, tone, false)
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							if it.Title != "" {
								ui.Text(c, it.Title).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).LineHeight(1.45).Selectable()
							}
							if it.Body != "" {
								bodyColor := tok.ColorTextPrimary
								if it.Title != "" {
									bodyColor = tok.ColorTextSecondary
								}
								if len(it.BodySpans) > 0 {
									spans := make([]ui.Span, 0, len(it.BodySpans))
									for _, sp := range it.BodySpans {
										s := ui.Span{Text: sp.Text, Color: bodyColor}
										if sp.Bold {
											s.Weight = 650
											s.Color = tok.ColorTextPrimary
										}
										if sp.Code {
											s.Font = styles.FontMono
											s.Color = tok.ColorTextPrimary
											s.Background = tok.ColorCanvasBG
											s.Radius = 4
											s.PaddingX = 4
										}
										spans = append(spans, s)
									}
									ui.RichText(c, spans...).FontSize(styles.TextSM).TextColor(bodyColor).LineHeight(1.45)
								} else {
									ui.Text(c, it.Body).FontSize(styles.TextSM).TextColor(bodyColor).LineHeight(1.45).Selectable()
								}
							}
						})
					})
				}
			})
		} else {
			if body == "" {
				body = fallback
			}
			ui.Text(c, body).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.5).Selectable()
		}

		if tech != "" {
			kit.Divider(c, tok)
			toggleLabel := act.Translate("Show technical details")
			if st.ShowTechnicalNotes {
				toggleLabel = act.Translate("Hide technical details")
			}
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
				kit.KeycapButton(c, tok, toggleLabel, kit.ButtonOpts{
					Height:       26,
					ReduceMotion: reduceMotion,
				}, act.Update.ToggleTechnicalNotes)
			})
			if st.ShowTechnicalNotes {
				ui.Text(c, tech).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.45).Selectable()
			}
		}
	})
}

func releaseNoteCategoryMeta(cat uibridge.ReleaseNoteCategory, act uibridge.Actions) (string, styles.Tone) {
	switch cat {
	case uibridge.ReleaseNoteFeature:
		return act.Translate("Added"), styles.ToneAccent
	case uibridge.ReleaseNoteImprove:
		return act.Translate("Improved"), styles.ToneSuccess
	case uibridge.ReleaseNoteFix:
		return act.Translate("Fixed"), styles.ToneWarning
	case uibridge.ReleaseNoteSecurity:
		return act.Translate("Security"), styles.ToneDanger
	default:
		return act.Translate("Updated"), styles.ToneNeutral
	}
}

func renderPhaseFooter(c *ui.Context, tok styles.Tokens, st uibridge.UpdateState, act uibridge.Actions, reduceMotion bool) {
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		kit.KeycapButton(c, tok, act.Translate("Close"), kit.ButtonOpts{Height: 36, ReduceMotion: reduceMotion}, act.Update.Close)
		ui.Box(c).Grow(1)
		switch st.Phase {
		case uibridge.UpdatePhaseAvailable:
			kit.PrimaryButton(c, tok, act.Translate("Download update"), kit.ButtonOpts{
				Icon:         icons.Download,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, act.Update.Download)
		case uibridge.UpdatePhaseReady:
			kit.PrimaryButton(c, tok, act.Translate("Restart & install"), kit.ButtonOpts{
				Icon:         icons.Refresh,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, act.Update.Install)
		case uibridge.UpdatePhaseDownloading:
			kit.KeycapButton(c, tok, act.Translate("Cancel download"), kit.ButtonOpts{
				Height:       36,
				ReduceMotion: reduceMotion,
			}, act.Update.Cancel)
		case uibridge.UpdatePhaseChecking:
			kit.KeycapButton(c, tok, act.Translate("Working…"), kit.ButtonOpts{
				Height:       36,
				Disabled:     true,
				ReduceMotion: reduceMotion,
			}, nil)
		case uibridge.UpdatePhaseError:
			kit.KeycapButton(c, tok, act.Translate("Download on GitHub"), kit.ButtonOpts{
				Icon:         icons.Download,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, act.Update.OpenURL)
			kit.PrimaryButton(c, tok, act.Translate("Retry"), kit.ButtonOpts{
				Icon:         icons.Refresh,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, act.Update.Retry)
		default:
			kit.KeycapButton(c, tok, act.Translate("Check now"), kit.ButtonOpts{
				Icon:         icons.Refresh,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, act.Update.CheckNow)
		}
	})
}

// RenderMacInstallModal draws D10: macOS Move-to-Applications prompt in N4 ceramic styling.
func RenderMacInstallModal(c *ui.Context, tok styles.Tokens, st uibridge.MacInstallState, act uibridge.Actions, reduceMotion bool) {
	if !st.Open {
		return
	}
	kit.ModalOverlay(c, tok, act.Translate("Install DeskPeer to Applications"), !st.Busy, act.MacInstall.Close, func() {
		ui.Box(c).Width(490).MaxWidthPercent(92).Children(func() {
			kit.HeroCard(c, tok, 22, 24, 14, func() {
				ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
					kit.StatusPill(c, tok, "macOS", styles.ToneWarning, true)
					ui.Text(c, act.Translate("Install DeskPeer to Applications")).FontSize(styles.TextLG).FontWeight(700).TextColor(tok.ColorTextPrimary).Grow(1)
					kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 28, true, false, reduceMotion, act.MacInstall.Close)
				})
				kit.Groove(c, tok, 12, 14, 6, styles.RadiusMD, func() {
					ui.Text(c, st.Detail).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.45)
					if st.Error != "" {
						ui.Text(c, st.Error).FontSize(styles.TextXS).TextColor(tok.ColorDanger)
					}
				})
				ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
					kit.KeycapButton(c, tok, act.Translate("Later"), kit.ButtonOpts{Height: 36, Disabled: st.Busy, ReduceMotion: reduceMotion}, act.MacInstall.Close)
					kit.PrimaryButton(c, tok, act.Translate("Move to Applications"), kit.ButtonOpts{
						Icon:         icons.Folder,
						Height:       36,
						Disabled:     st.Busy,
						ReduceMotion: reduceMotion,
					}, act.MacInstall.Install)
				})
			})
		})
	})
}
