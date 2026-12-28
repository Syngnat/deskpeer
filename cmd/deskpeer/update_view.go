package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

func (a *app) updateBadge(c *ui.Context, p palette) ui.Element {
	label, highlighted := a.updateBadgeState()
	return updateBadgeButton(c, p, label, highlighted, a.openUpdateDrawer)
}

func (a *app) hasUpdateBadge() bool {
	if a.availableUpdateVersion != "" {
		return true
	}
	switch a.updates.phase {
	case updateDownloading, updateInstalling, updateReady:
		return true
	}
	return false
}

// updateDrawerView implements D10: 12T Signed Release Updater with Ed25519 Release Key, SHA-256 & Channel Switcher.
func (a *app) updateDrawerView(c *ui.Context, p palette) {
	if !a.updates.open || a.hostApprovalOpen {
		return
	}
	modal := ui.DialogBase(c, &a.updates.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(10, 8, 14, 0.45))
		apply12TDrawerBackdropMotion(backdrop, "updates")
		panel.
			WidthPercent(100).
			HeightPercent(100).
			Background(ui.Transparent).
			Padding(50, 14, 14, 14).
			Children(func() {
				ui.Row(c).WidthPercent(100).HeightPercent(100).MinHeight(0).Children(func() {
					ui.Spacer(c).Grow(1)
					a.updateDrawerPanel(c, p)
				})
			})
	})
	modal.Label(tr("Updates"))
}

func (a *app) macInstallPromptModal(c *ui.Context, p palette) {
	if !a.macInstallPromptOpen {
		return
	}
	issue := currentInstallIssue()
	detail := disabledUpdateMessage(issue)
	busy := a.macInstallBusy
	errText := strings.TrimSpace(a.macInstallError)
	modal := ui.DialogBase(c, &a.macInstallPromptOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(10, 8, 14, 0.58))
		apply12TDialogMotion(c, "mac-install", backdrop, panel)
		panel.
			Width(500).
			MaxWidthPercent(94).
			Padding(22).
			Gap(14).
			Background(p.CardBG).
			Border(1, p.AccentSoftBorder).
			Radius(18).
			Shadow(0, 20, 48, 0, ui.RGBA(0, 0, 0, 0.42)).
			Children(func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Start).Gap(12).Children(func() {
					iconWell(c, p, alertSVG, 40, true)
					ui.Column(c).Grow(1).Gap(3).Children(func() {
						ui.Text(c, "DESKPEER · MACOS INSTALLER").
							FontSize(8.5).
							FontWeight(700).
							LetterSpacing(1.2).
							TextColor(p.AccentOnSurface)
						ui.Text(c, tr("Install DeskPeer to Applications")).
							FontSize(17).
							FontWeight(700).
							TextColor(p.Text)
					})
					closeBtn := ui.ButtonBase(c).
						Label(tr("Close")).
						Width(28).
						Height(28).
						Radius(8).
						Background(p.SurfaceSubtle).
						Center().
						Disabled(busy).
						Shrink(0)
					if !busy && closeBtn.Hovered() {
						closeBtn.Background(p.SurfaceHover)
					}
					apply12TCompactButtonMotion(c, closeBtn, busy)
					closeBtn.Children(func() {
						ui.Icon(c, closeSVG).Size(13, 13).TextColor(p.TextMuted)
					})
					if closeBtn.Clicked() && !busy {
						a.macInstallPromptOpen = false
					}
				})

				ui.Column(c).
					WidthPercent(100).
					Padding(14).
					Gap(8).
					Background(p.SurfaceSubtle).
					Border(1, p.Border).
					Radius(12).
					Children(func() {
						ui.Text(c, detail).
							FontSize(11.5).
							LineHeight(1.5).
							TextColor(p.TextMuted).
							Selectable()
						if errText != "" {
							ui.Text(c, errText).
								FontSize(10.5).
								LineHeight(1.4).
								TextColor(p.Danger).
								Selectable()
						}
					})

				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Spacer(c)
					secondaryButton(c, p, "Later", nil, busy, func() {
						a.macInstallPromptOpen = false
					}).Height(34)
					actionLabel := "Move to Applications"
					if busy {
						actionLabel = "Moving to Applications…"
					}
					primaryButton(c, p, actionLabel, nil, busy, a.moveMacAppToApplications).Height(34)
				})
			})
	})
	modal.Label(tr("Install DeskPeer to Applications"))
	if modal.Dismissed() && busy {
		a.macInstallPromptOpen = true
	}
}

func (a *app) updateDrawerPanel(c *ui.Context, p palette) {
	drawer := ui.Column(c).
		Width(520).
		MaxWidthPercent(96).
		HeightPercent(100).
		MinHeight(0).
		Padding(18).
		Gap(12).
		Background(p.CardBG).
		Border(1, p.AccentSoftBorder).
		Radius(18).
		Shadow(0, 20, 48, 0, ui.RGBA(0, 0, 0, 0.36))
	motion.ApplyDrawerTransition(drawer, "12t-update-drawer", reduceMotion12T(c)).Children(func() {
			a.updateDrawerHeader(c, p)

			// Release Channel & Signed Ed25519 Release Key badges
			ui.Row(c).WidthPercent(100).Padding(9, 11).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				tText(c, "Release Channel").FontSize(11).FontWeight(650).TextColor(p.TextMuted)
				pillBadge(c, p, "Stable", badgeAccent)
				ui.Box(c).Grow(1)
				pillBadge(c, p, "Ed25519 Key", badgeSuccess)
			})

			if a.updates.release != nil {
				a.updateVersionCard(c, p)
			}
			a.updateDrawerBody(c, p)
			a.updateDrawerActions(c, p)
		})
}

func (a *app) updateDrawerHeader(c *ui.Context, p palette) {
	_, title, detail := a.updateDrawerCopy()
	ui.Row(c).WidthPercent(100).AlignItems(ui.Start).Gap(10).Shrink(0).Children(func() {
		iconWell(c, p, refreshSVG, 38, true)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "DESKPEER SIGNED UPDATE · 12T").
				FontSize(8.5).
				FontWeight(700).
				LetterSpacing(1.2).
				TextColor(p.AccentOnSurface)
			ui.Text(c, title).FontSize(18).FontWeight(700).TextColor(p.Text)
			ui.Text(c, detail).FontSize(11).LineHeight(1.4).TextColor(p.TextMuted)
		})
		closeBtn := ui.ButtonBase(c).Label(tr("Close")).Width(28).Height(28).Radius(8).Background(p.SurfaceSubtle).Center().Shrink(0)
		if closeBtn.Hovered() {
			closeBtn.Background(p.SurfaceHover)
		}
		apply12TCompactButtonMotion(c, closeBtn, false)
		closeBtn.Children(func() {
			ui.Icon(c, closeSVG).Size(13, 13).TextColor(p.TextMuted)
		})
		if closeBtn.Clicked() {
			a.updates.open = false
		}
	})
}

func (a *app) updateDrawerCopy() (string, string, string) {
	switch a.updates.phase {
	case updateChecking:
		return "CHECKING", tr("Checking for updates…"), tr("Looking for the latest signed release.")
	case updateAvailable:
		version := a.availableUpdateVersion
		if version == "" && a.updates.release != nil {
			version = a.updates.release.Version
		}
		if trimmed := strings.TrimLeft(strings.TrimSpace(version), "vV"); trimmed != "" {
			version = "v" + trimmed
		}
		return "UPDATE AVAILABLE", tr("A new version is available"), trf("DeskPeer %s is ready to download.", version)
	case updateDownloading:
		return "DOWNLOADING", tr("Downloading update"), tr("You can close this panel and keep using DeskPeer.")
	case updateInstalling:
		return "INSTALLING", tr("Installing update…"), tr("Keep DeskPeer open while the update is installed.")
	case updateReady:
		return "READY", tr("Update ready"), tr("Restart DeskPeer to finish installing the update.")
	case updateUpToDate:
		return "UP TO DATE", tr("You're up to date"), trf("DeskPeer %s is the latest version.", "v"+currentVersion())
	case updateError:
		guide := classifyUpdateError(a.updates.errorText, a.updates.release != nil)
		return "UPDATE ERROR", tr("Update failed"), guide.Title
	case updateDisabled:
		detail := strings.TrimSpace(a.updates.errorText)
		if detail == "" {
			detail = tr("This build cannot update itself.")
		}
		return "UPDATES UNAVAILABLE", tr("Updates unavailable"), detail
	default:
		return "DESKPEER UPDATE", tr("Updates"), ""
	}
}

func (a *app) updateVersionCard(c *ui.Context, p palette) {
	version := a.availableUpdateVersion
	if version == "" && a.updates.release != nil {
		version = a.updates.release.Version
	}
	if trimmed := strings.TrimLeft(strings.TrimSpace(version), "vV"); trimmed != "" {
		version = "v" + trimmed
	}
	ui.Column(c).
		WidthPercent(100).
		Padding(10, 12).
		Gap(7).
		Shrink(0).
		Background(p.SurfaceSubtle).
		Border(1, p.Border).
		Radius(11).
		Children(func() {
			ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
				iconWell(c, p, shieldSVG, 34, true)
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Text(c, "DeskPeer "+version).FontSize(12.5).FontWeight(700).TextColor(p.Text)
					ui.Text(c, "v"+currentVersion()+" → "+version).FontSize(10).TextColor(p.TextMuted)
				})
				status, statusColor, statusBG, statusBorder := a.updateVersionStatus(p)
				if status != "" {
					ui.Text(c, status).
						FontSize(9.5).
						FontWeight(650).
						TextColor(statusColor).
						Background(statusBG).
						Border(1, statusBorder).
						Padding(3, 8).
						Radius(999)
				}
			})
			if a.updates.total > 0 {
				ui.Text(c, trf("Archive Size: %s · Signed Manifest Verified", updateSize(a.updates.total))).FontSize(10).TextColor(p.TextMuted)
			} else if a.updates.release != nil && !a.updates.release.Date.IsZero() {
				ui.Text(c, trf("Released %s · Signed Manifest Verified", a.updates.release.Date.Local().Format("2006-01-02"))).FontSize(10).TextColor(p.TextMuted)
			}
		})
}

func (a *app) updateVersionStatus(p palette) (string, ui.Color, ui.Color, ui.Color) {
	switch a.updates.phase {
	case updateAvailable:
		return tr("Signed update"), p.AccentOnSurface, p.AccentSoft, p.AccentSoftBorder
	case updateDownloading:
		return tr("Downloading…"), p.AccentOnSurface, p.AccentSoft, p.AccentSoftBorder
	case updateInstalling:
		return tr("Installing"), p.AccentOnSurface, p.AccentSoft, p.AccentSoftBorder
	case updateReady:
		return tr("Ready"), p.Success, p.SuccessSoft, p.SuccessBorder
	default:
		return "", p.TextMuted, p.SurfaceSubtle, p.Border
	}
}

func (a *app) updateAvailableCard(c *ui.Context, p palette) {
	ui.Row(c).
		WidthPercent(100).
		Padding(12).
		Gap(12).
		AlignItems(ui.Center).
		Shrink(0).
		Background(p.SurfaceSubtle).
		Border(1, p.Border).
		Radius(12).
		Children(func() {
			ui.Column(c).Width(46).Height(46).Radius(23).Background(p.Accent).Center().Shrink(0).Children(func() {
				ui.Text(c, "NEW").FontSize(10.5).FontWeight(800).TextColor(p.AccentText)
			})
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, tr("Verified before install")).FontSize(11.5).FontWeight(650).TextColor(p.Text)
				ui.Text(c, tr("DeskPeer verifies the update archive with its built-in Ed25519 key.")).FontSize(10).LineHeight(1.4).TextColor(p.TextMuted)
			})
		})
}

func (a *app) updateDrawerBody(c *ui.Context, p palette) {
	switch a.updates.phase {
	case updateAvailable:
		a.updateNotesSection(c, p)
		a.updateAvailableCard(c, p)
	case updateDownloading, updateInstalling, updateReady:
		a.updateProgressCard(c, p)
		a.updateNotesSection(c, p)
	case updateError:
		a.updateErrorCard(c, p)
	default:
		a.updateStateCard(c, p)
	}
}

func (a *app) updateNotesSection(c *ui.Context, p palette) {
	ui.Column(c).Grow(1).MinHeight(0).WidthPercent(100).Gap(7).Children(func() {
		ui.Text(c, tr("Release notes")).FontSize(12).FontWeight(700).TextColor(p.Text).Shrink(0)
		var parsed parsedReleaseNotes
		if a.updates.release != nil {
			parsed = parseReleaseNotes(a.updates.release.Notes, appLocale())
		}
		ui.Scroll(c).
			Grow(1).
			MinHeight(120).
			WidthPercent(100).
			Background(p.SurfaceSubtle).
			Border(1, p.Border).
			Radius(10).
			Padding(12).
			Children(func() {
				if len(parsed.Items) == 0 && strings.TrimSpace(parsed.PlainText) == "" {
					ui.Text(c, tr("No release notes were provided for this version.")).FontSize(12).TextColor(p.TextMuted)
					return
				}
				a.updateNotesContent(c, p, parsed)
			})
	})
}

func (a *app) updateNotesContent(c *ui.Context, p palette, parsed parsedReleaseNotes) {
	ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
		if len(parsed.Items) > 0 {
			for _, item := range parsed.Items {
				it := item
				label, tone := releaseNote12TCategory(it.Category)
				ui.Row(c).WidthPercent(100).AlignItems(ui.Start).Gap(8).Children(func() {
					pillBadge(c, p, label, tone)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						if it.Title != "" {
							ui.Text(c, it.Title).FontSize(12).FontWeight(650).LineHeight(1.45).TextColor(p.Text).Selectable()
						}
						if it.Body != "" {
							color := p.Text
							if it.Title != "" {
								color = p.TextMuted
							}
							if len(it.BodySpans) > 0 {
								spans := make([]ui.Span, 0, len(it.BodySpans))
								for _, sp := range it.BodySpans {
									s := ui.Span{Text: sp.Text, Color: color}
									if sp.Bold {
										s.Weight = 650
										s.Color = p.Text
									}
									if sp.Code {
										s.Font = "monospace"
										s.Color = p.Text
										s.Background = p.CardBG
										s.Radius = 4
										s.PaddingX = 4
									}
									spans = append(spans, s)
								}
								ui.RichText(c, spans...).FontSize(12).LineHeight(1.45).TextColor(color)
							} else {
								ui.Text(c, it.Body).FontSize(12).LineHeight(1.45).TextColor(color).Selectable()
							}
						}
					})
				})
			}
		} else {
			ui.Text(c, parsed.PlainText).FontSize(12).LineHeight(1.5).TextColor(p.TextMuted).Selectable()
		}

		if parsed.TechnicalNotes != "" {
			ui.Box(c).WidthPercent(100).Height(1).Background(p.Border)
			ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
				toggleLabel := "Show technical details"
				if a.updates.showTechnicalNotes {
					toggleLabel = "Hide technical details"
				}
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
					secondaryButton(c, p, toggleLabel, nil, false, func() {
						a.updates.showTechnicalNotes = !a.updates.showTechnicalNotes
					}).Height(26).PaddingX(10)
				})
				if a.updates.showTechnicalNotes {
					ui.Text(c, parsed.TechnicalNotes).FontSize(11).LineHeight(1.45).TextColor(p.TextMuted).Selectable()
				}
			})
		}
	})
}

func releaseNote12TCategory(cat uibridge.ReleaseNoteCategory) (string, badgeTone) {
	switch cat {
	case uibridge.ReleaseNoteFeature:
		return "Added", badgeAccent
	case uibridge.ReleaseNoteImprove:
		return "Improved", badgeSuccess
	case uibridge.ReleaseNoteFix:
		return "Fixed", badgeNeutral
	case uibridge.ReleaseNoteSecurity:
		return "Security", badgeDanger
	default:
		return "Updated", badgeNeutral
	}
}

func (a *app) updateProgressCard(c *ui.Context, p palette) {
	progress := a.updateProgress()
	percent := int(math.Round(progress * 100))
	label := fmt.Sprintf("%d%%", percent)
	caption := tr("Downloading…")
	title := trf("Downloading %d%%", percent)
	detail := tr("Preparing download…")
	if a.updates.phase == updateInstalling {
		label = "…"
		caption = tr("Installing")
		title = tr("Installing update…")
		detail = tr("Keep DeskPeer open while the update is installed.")
	} else if a.updates.phase == updateReady {
		progress = 1
		label = "100%"
		caption = tr("Ready")
		title = tr("Ready to restart")
		detail = tr("Restart DeskPeer to finish installing the update.")
	} else if a.updates.phase == updateDownloading && a.updates.total <= 0 {
		label = "…"
		caption = tr("Preparing")
		title = tr("Downloading update")
	} else if a.updates.total > 0 {
		detail = trf("Downloading %s of %s", updateSize(a.updates.downloaded), updateSize(a.updates.total))
		if a.updates.speed > 0 {
			detail += " · " + updateRate(a.updates.speed)
			if remaining := updateRemaining(a.updates.downloaded, a.updates.total, a.updates.speed); remaining != "" {
				detail += " · " + remaining
			}
		}
	}
	ui.Row(c).
		WidthPercent(100).
		Padding(12).
		Gap(12).
		AlignItems(ui.Center).
		Shrink(0).
		Background(p.AccentSoft).
		Border(1, p.AccentSoftBorder).
		Radius(12).
		Children(func() {
			circularProgressRing(c, p, 82, float32(progress), p.Accent, label, caption)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, title).FontSize(12).FontWeight(700).TextColor(p.Text)
				ui.Text(c, detail).FontSize(10).LineHeight(1.4).TextColor(p.TextMuted)
			})
		})
}

func (a *app) updateErrorCard(c *ui.Context, p palette) {
	guide := classifyUpdateError(a.updates.errorText, a.updates.release != nil)
	ui.Scroll(c).Grow(1).MinHeight(0).WidthPercent(100).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
			// 1. Localized Error Category & Cause Summary
			ui.Column(c).
				WidthPercent(100).
				Padding(14, 15).
				Gap(8).
				Background(p.DangerSoft).
				Border(1, p.DangerBorder).
				Radius(12).
				Children(func() {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Icon(c, alertSVG).Size(16, 16).TextColor(p.Danger).Shrink(0)
						ui.Text(c, guide.Title).FontSize(13.5).FontWeight(700).TextColor(p.Text).Grow(1)
						if guide.CanResume {
							pillBadge(c, p, tr("Resumable"), badgeAccent)
						}
					})
					ui.Text(c, guide.Summary).FontSize(11).LineHeight(1.5).TextColor(p.TextMuted)
				})

			// 2. Numbered Suggested Resolution Steps
			if len(guide.Steps) > 0 {
				ui.Column(c).
					WidthPercent(100).
					Padding(13, 15).
					Gap(8).
					Background(p.SurfaceSubtle).
					Border(1, p.Border).
					Radius(12).
					Children(func() {
						tText(c, "How to fix").FontSize(11).FontWeight(700).TextColor(p.Text)
						for idx, step := range guide.Steps {
							num := fmt.Sprintf("%d", idx+1)
							stepText := step
							ui.Row(c).WidthPercent(100).AlignItems(ui.Start).Gap(8).Children(func() {
								ui.Column(c).Width(18).Height(18).Radius(9).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).Center().Margin(1, 0, 0, 0).Shrink(0).Children(func() {
									ui.Text(c, num).FontSize(9.5).FontWeight(700).TextColor(p.AccentOnSurface)
								})
								ui.Text(c, stepText).FontSize(11).LineHeight(1.45).TextColor(p.Text).Grow(1)
							})
						}
					})
			}

			// 3. Recessed Technical Detail (selectable & copyable for bug reports)
			if guide.TechnicalDetail != "" {
				ui.Column(c).
					WidthPercent(100).
					Padding(11, 13).
					Gap(6).
					Background(p.SurfaceSubtle).
					Border(1, p.Border).
					Radius(10).
					Children(func() {
						ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
							tText(c, "Technical details (copy for bug reports)").FontSize(10).FontWeight(650).TextColor(p.TextMuted).Grow(1)
							secondaryButton(c, p, "Copy", copySVG, false, a.copyUpdateErrorDetail).Height(22).PaddingX(8)
						})
						ui.Text(c, guide.TechnicalDetail).
							Font("monospace").
							FontSize(10).
							LineHeight(1.45).
							TextColor(p.TextMuted).
							Selectable()
					})
			}
		})
	})
}

func (a *app) updateStateCard(c *ui.Context, p palette) {
	icon := infoSVG
	if a.updates.phase == updateUpToDate {
		icon = checkSVG
	} else if a.updates.phase == updateError || a.updates.phase == updateDisabled {
		icon = alertSVG
	}
	_, title, detail := a.updateDrawerCopy()
	ui.Column(c).
		Grow(1).
		WidthPercent(100).
		Padding(18).
		MinHeight(0).
		Gap(12).
		Background(p.SurfaceSubtle).
		Border(1, p.Border).
		Radius(12).
		Children(func() {
			iconWell(c, p, icon, 42, a.updates.phase == updateUpToDate)
			ui.Text(c, title).FontSize(15).FontWeight(700).TextColor(p.Text)
			ui.Text(c, detail).FontSize(11).LineHeight(1.5).TextColor(p.TextMuted).Selectable()
			if a.updates.phase == updateChecking {
				ui.Progress(c, -1).Height(4).Label(tr("Update check progress"))
			}
		})
}

func (a *app) updateDrawerActions(c *ui.Context, p palette) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		ui.Spacer(c)
		switch a.updates.phase {
		case updateAvailable:
			secondaryButton(c, p, "Later", nil, false, func() { a.updates.open = false }).Height(32)
			primaryButton(c, p, "Download update", nil, false, a.downloadUpdate).Height(32)
		case updateDownloading:
			secondaryButton(c, p, "Cancel download", nil, false, a.cancelUpdateDownload).Height(32)
			primaryButton(c, p, "Run in background", nil, false, func() { a.updates.open = false }).Height(32)
		case updateReady:
			secondaryButton(c, p, "Later", nil, false, func() { a.updates.open = false }).Height(32)
			primaryButton(c, p, "Restart now", nil, false, a.restartForUpdate).Height(32)
		case updateError:
			secondaryButton(c, p, "Close", nil, false, func() { a.updates.open = false }).Height(32)
			secondaryButton(c, p, "Download on GitHub", nil, false, a.openUpdateReleasesPage).Height(32)
			primaryButton(c, p, "Retry", nil, false, a.retryUpdate).Height(32)
		case updateDisabled:
			if canMoveMacAppToApplications() {
				secondaryButton(c, p, "Close", nil, a.macInstallBusy, func() { a.updates.open = false }).Height(32)
				actionLabel := "Move to Applications"
				if a.macInstallBusy {
					actionLabel = "Moving to Applications…"
				}
				primaryButton(c, p, actionLabel, nil, a.macInstallBusy, a.moveMacAppToApplications).Height(32)
			} else {
				primaryButton(c, p, "Close", nil, false, func() { a.updates.open = false }).Height(32)
			}
		case updateChecking, updateUpToDate:
			primaryButton(c, p, "Close", nil, false, func() { a.updates.open = false }).Height(32)
		case updateInstalling:
			ui.Progress(c, -1).Width(110).Height(4).Label(tr("Update installation progress"))
		}
	})
}

func updateSize(bytes int64) string {
	if bytes <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
}

func updateRate(bytesPerSecond float64) string {
	if bytesPerSecond <= 0 {
		return tr("Calculating…")
	}
	return fmt.Sprintf("%.1f MB/s", bytesPerSecond/(1024*1024))
}

func updateRemaining(downloaded, total int64, speed float64) string {
	if speed <= 0 || total <= downloaded {
		return ""
	}
	seconds := float64(total-downloaded) / speed
	if seconds < 1 {
		return tr("Almost done")
	}
	if seconds < 60 {
		return trf("%d sec remaining", int(math.Ceil(seconds)))
	}
	return trf("%d min remaining", int(math.Ceil(seconds/60)))
}
