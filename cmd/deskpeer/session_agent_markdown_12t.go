package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (cs *controllerSession) renderLegacyAgentMarkdownBody(c *ui.Context, p palette, text string) {
	cs.renderLegacyAgentMarkdownBodyCached(c, p, "", text)
}

func (cs *controllerSession) renderLegacyAgentMarkdownBodyCached(c *ui.Context, p palette, cacheID, text string) {
	blocks := uibridge.ParseAgentMarkdownBlocksCached(cacheID, text)
	if len(blocks) == 0 {
		return
	}
	baseStyle := uibridge.MarkdownInlineStyle{
		TextColor:    p.Text,
		MutedColor:   p.TextMuted,
		AccentColor:  p.AccentOnSurface,
		CodeFG:       p.Text,
		CodeBG:       p.SurfaceSubtle,
		MonoFont:     "monospace",
		BaseFontSize: 13,
	}
	ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
		for _, blk := range blocks {
			switch blk.Kind {
			case uibridge.MarkdownCodeBlock:
				body := blk.Text
				lang := strings.TrimSpace(blk.Lang)
				if lang == "" {
					lang = "code"
				}
				ui.Column(c).WidthPercent(100).Padding(10, 12).Gap(6).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
						ui.Text(c, lang).Font("monospace").FontSize(12).FontWeight(600).TextColor(p.TextMuted).Grow(1)
						legacyAgentIconButton(c, p, icons.Copy, tr("Copy"), agentBtnGhost, false, 22, func() { cs.copyAgentText(body) })
					})
					ui.Text(c, body).Font("monospace").FontSize(12).LineHeight(1.45).TextColor(p.Text).Selectable()
				})
			case uibridge.MarkdownHorizontalRule:
				ui.Box(c).WidthPercent(100).Height(1).Margin(4, 0, 4, 0).Background(p.Border)
			case uibridge.MarkdownHeading:
				sz := float32(14)
				switch blk.Level {
				case 1:
					sz = 18
				case 2:
					sz = 16
				case 3:
					sz = 14.5
				}
				st := baseStyle
				st.BaseFontSize = sz
				st.BaseWeight = 700
				spans := uibridge.BuildMarkdownRichSpans(blk.Text, st)
				ui.Box(c).WidthPercent(100).Padding(4, 0, 1, 0).Children(func() {
					ui.RichText(c, spans...).FontSize(sz).FontWeight(700).LineHeight(1.35).TextColor(p.Text).Selectable()
				})
			case uibridge.MarkdownBlockquote:
				ui.Row(c).WidthPercent(100).Padding(6, 10).Gap(10).Radius(8).Background(p.SurfaceSubtle).Children(func() {
					ui.Box(c).Width(3).MinHeight(18).Radius(2).Background(p.Accent).Shrink(0)
					st := baseStyle
					st.TextColor = p.TextMuted
					spans := uibridge.BuildMarkdownRichSpans(blk.Text, st)
					ui.RichText(c, spans...).FontSize(13).LineHeight(1.5).TextColor(p.TextMuted).Grow(1).MinWidth(0).Selectable()
				})
			case uibridge.MarkdownBulletItem, uibridge.MarkdownOrderedItem, uibridge.MarkdownTaskItem:
				padLeft := float32(blk.Level) * 16
				marker := "•"
				fg := p.AccentOnSurface
				switch blk.Kind {
				case uibridge.MarkdownBulletItem:
					if blk.Level%2 == 1 {
						marker = "◦"
						fg = p.TextMuted
					}
				case uibridge.MarkdownOrderedItem:
					marker = blk.Marker
					fg = p.TextMuted
				case uibridge.MarkdownTaskItem:
					if blk.Checked {
						marker = "☑"
					} else {
						marker = "☐"
						fg = p.TextMuted
					}
				}
				ui.Row(c).WidthPercent(100).Padding(0, 0, 0, padLeft).Gap(6).AlignItems(ui.Start).Children(func() {
					ui.Text(c, marker).FontSize(13).FontWeight(600).LineHeight(1.5).TextColor(fg).MinWidth(14).Shrink(0)
					spans := uibridge.BuildMarkdownRichSpans(blk.Text, baseStyle)
					ui.RichText(c, spans...).FontSize(13).LineHeight(1.5).TextColor(p.Text).Grow(1).MinWidth(0).Selectable()
				})
			case uibridge.MarkdownTable:
				if len(blk.Headers) > 0 {
					cellSt := baseStyle
					cellSt.BaseFontSize = 12
					hdrSt := cellSt
					hdrSt.BaseWeight = 600
					ui.ScrollHorizontal(c).WidthPercent(100).Scrollbars(false).Children(func() {
						ui.Column(c).Radius(8).Border(1, p.Border).Clip().Children(func() {
							ui.Row(c).Background(p.SurfaceSubtle).Padding(6, 10).Gap(12).Children(func() {
								for _, h := range blk.Headers {
									spans := uibridge.BuildMarkdownRichSpans(h, hdrSt)
									ui.Box(c).MinWidth(96).Children(func() {
										ui.RichText(c, spans...).FontSize(12).FontWeight(600).LineHeight(1.4).TextColor(p.Text).Selectable()
									})
								}
							})
							for idx, row := range blk.Rows {
								ui.Box(c).WidthPercent(100).Height(1).Background(p.Border)
								bg := p.CardBG
								if idx%2 == 1 {
									bg = p.SurfaceSubtle
								}
								ui.Row(c).Background(bg).Padding(6, 10).Gap(12).Children(func() {
									for _, cell := range row {
										spans := uibridge.BuildMarkdownRichSpans(cell, cellSt)
										ui.Box(c).MinWidth(96).Children(func() {
											ui.RichText(c, spans...).FontSize(12).LineHeight(1.4).TextColor(p.Text).Selectable()
										})
									}
								})
							}
						})
					})
				}
			default:
				spans := uibridge.BuildMarkdownRichSpans(blk.Text, baseStyle)
				ui.RichText(c, spans...).FontSize(13).LineHeight(1.5).TextColor(p.Text).Selectable()
			}
		}
	})
}
