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

func renderAgentUserAttachments(c *ui.Context, tok styles.Tokens, atts []uibridge.AgentAttachmentState, act uibridge.SessionActions) {
	if len(atts) == 0 {
		return
	}
	cAct := act.Agent.Cockpit
	ui.Row(c).WidthPercent(100).Gap(8).Wrap().Children(func() {
		for _, item := range atts {
			att := item
			if att.IsImage {
				if bmp := uibridge.DecodeCachedImageBitmap(att.ID, att.PreviewData); bmp != nil {
					btn := ui.ButtonBase(c).
						Key("uimg-"+att.ID).
						Label(att.Name).
						Tooltip(act.Translate("Preview")+" · "+att.Name).
						Radius(styles.RadiusSM).
						Background(tok.ColorStageRaised).
						Border(1, tok.ColorStageBorder).
						Clip()
					btn.Children(func() {
						ui.Column(c).Width(176).Gap(0).Children(func() {
							ui.Box(c).Width(176).Height(104).Background(tok.ColorStageSurface).Center().Clip().Children(func() {
								ui.Image(c, bmp).Width(176).Height(104).Fit(ui.Cover)
							})
							ui.Row(c).Width(176).Padding(4, 8).Gap(5).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, icons.SVG(icons.FileImage)).Size(12, 12).TextColor(tok.ColorStageText)
								ui.Text(c, att.Name).FontSize(styles.TextXS).TextColor(tok.ColorStageText).Grow(1).SingleLine().TruncateMiddle()
							})
						})
					})
					if btn.Clicked() {
						cAct.PreviewArtifact(att.ID)
					}
					continue
				}
			}
			iconName := icons.File
			if att.IsImage {
				iconName = icons.FileImage
			}
			label := att.Name
			if sz := uibridge.FormatCompactFileSize(att.Size); sz != "" {
				label = fmt.Sprintf("%s · %s", att.Name, sz)
			}
			btn := ui.ButtonBase(c).Key("uatt-"+att.ID).Label(label).Padding(4, 8).Gap(5).Radius(styles.RadiusPill).
				Background(tok.ColorStageRaised).Border(1, tok.ColorStageBorder).AlignItems(ui.Center)
			btn.Children(func() {
				ui.Icon(c, icons.SVG(iconName)).Size(12, 12).TextColor(tok.ColorStageText)
				ui.Text(c, label).FontSize(styles.TextXS).TextColor(tok.ColorStageText).SingleLine().TruncateMiddle().MaxWidth(220)
			})
			if btn.Clicked() && att.IsImage {
				cAct.PreviewArtifact(att.ID)
			}
		}
	})
}

func renderAgentPendingAttachmentsStrip(
	c *ui.Context,
	tok styles.Tokens,
	atts []uibridge.AgentAttachmentState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if len(atts) == 0 {
		return
	}
	aAct := act.Agent
	stripH := float32(34)
	for _, att := range atts {
		if att.IsImage && len(att.PreviewData) > 0 {
			stripH = 54
			break
		}
	}
	ui.ScrollHorizontal(c).WidthPercent(100).Height(stripH).Scrollbars(false).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Height(stripH).Children(func() {
			for _, item := range atts {
				att := item
				renderAgentPendingAttachmentChip(c, tok, att, act, aAct, reduceMotion)
			}
		})
	})
}

func renderAgentPendingAttachmentChip(
	c *ui.Context,
	tok styles.Tokens,
	att uibridge.AgentAttachmentState,
	act uibridge.SessionActions,
	aAct uibridge.AgentSessionActions,
	reduceMotion bool,
) {
	iconName := icons.File
	if att.IsImage {
		iconName = icons.FileImage
	}
	statusSuffix := ""
	labelColor := tok.ColorTextPrimary
	if att.ErrorText != "" {
		statusSuffix = " · " + act.Translate("Failed")
		labelColor = tok.ColorDanger
	} else if att.Uploading {
		pct := int(att.Progress * 100)
		if pct > 99 {
			pct = 99
		}
		statusSuffix = fmt.Sprintf(" · %d%%", pct)
		labelColor = tok.ColorTextSecondary
	} else if sz := uibridge.FormatCompactFileSize(att.Size); sz != "" {
		statusSuffix = " · " + sz
	}

	var thumb *ui.Bitmap
	if att.IsImage {
		thumb = uibridge.DecodeCachedImageBitmap(att.ID, att.PreviewData)
	}
	if thumb != nil {
		chip := ui.Row(c).Key("patt-"+att.ID).Height(48).Padding(4, 6, 4, 4).Gap(8).
			Radius(styles.RadiusSM).AlignItems(ui.Center).Shrink(0)
		styles.ApplySurface(chip, tok, styles.SurfaceGroove, false, false).Children(func() {
			prevBtn := ui.ButtonBase(c).Label(act.Translate("Preview")+" "+att.Name).Tooltip(act.Translate("Preview")+" · "+att.Name).Width(40).Height(40).Radius(styles.RadiusXS).Clip()
			prevBtn.Children(func() {
				ui.Image(c, thumb).Width(40).Height(40).Fit(ui.Cover)
			})
			if prevBtn.Clicked() {
				aAct.Cockpit.PreviewArtifact(att.ID)
			}
			ui.Text(c, att.Name+statusSuffix).FontSize(styles.TextXS).TextColor(labelColor).SingleLine().TruncateMiddle().MaxWidth(170)
			if att.ErrorText != "" && att.CanRetry {
				kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Retry attachment"), 20, true, false, reduceMotion, func() {
					aAct.RetryAttachment(att.ID)
				})
			}
			kit.IconKeycap(c, tok, icons.Close, act.Translate("Remove attachment"), 20, true, false, reduceMotion, func() {
				aAct.RemoveAttachment(att.ID)
			})
		})
		return
	}

	chip := ui.Row(c).Key("patt-"+att.ID).Height(28).Padding(0, 6, 0, 10).Gap(6).
		Radius(styles.RadiusPill).AlignItems(ui.Center).Shrink(0)
	styles.ApplySurface(chip, tok, styles.SurfaceGroove, false, false).Children(func() {
		ui.Icon(c, icons.SVG(iconName)).Size(13, 13).TextColor(labelColor)
		ui.Text(c, att.Name+statusSuffix).FontSize(styles.TextXS).TextColor(labelColor).SingleLine().TruncateMiddle().MaxWidth(200)
		if att.ErrorText != "" && att.CanRetry {
			kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Retry attachment"), 20, true, false, reduceMotion, func() {
				aAct.RetryAttachment(att.ID)
			})
		}
		kit.IconKeycap(c, tok, icons.Close, act.Translate("Remove attachment"), 20, true, false, reduceMotion, func() {
			aAct.RemoveAttachment(att.ID)
		})
	})
}

func pendingAttachmentSendFlags(atts []uibridge.AgentAttachmentState) (hasReady, hasBlocking bool) {
	for _, att := range atts {
		if att.Uploading || strings.TrimSpace(att.ErrorText) != "" || !att.Ready {
			hasBlocking = true
			continue
		}
		hasReady = true
	}
	return hasReady, hasBlocking
}

func renderAgentAssistantErrorBanner(
	c *ui.Context,
	tok styles.Tokens,
	msg uibridge.AgentChatMessageState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if strings.TrimSpace(msg.ErrorText) == "" {
		return
	}
	aAct := act.Agent
	kit.Banner(c, tok, icons.Alert, act.Translate("AI Agent error"), msg.ErrorText, styles.ToneDanger, func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			kit.KeycapButton(c, tok, act.Translate("Copy"), kit.ButtonOpts{
				Icon:         icons.Copy,
				Height:       26,
				ReduceMotion: reduceMotion,
			}, func() { aAct.CopyText(msg.ErrorText) })
			if !msg.Streaming {
				kit.PrimaryButton(c, tok, act.Translate("Retry"), kit.ButtonOpts{
					Icon:         icons.Refresh,
					Height:       26,
					ReduceMotion: reduceMotion,
				}, func() { aAct.RetryMessage(msg.ID) })
			}
		})
	})
}
