package session

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentMarkdownContent(
	c *ui.Context,
	tok styles.Tokens,
	text string,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	renderAgentMarkdownContentCached(c, tok, "", text, act, reduceMotion)
}

func renderAgentMarkdownContentCached(
	c *ui.Context,
	tok styles.Tokens,
	cacheID string,
	text string,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	blocks := uibridge.ParseAgentMarkdownBlocksCached(cacheID, text)
	if len(blocks) == 0 {
		return
	}
	baseStyle := uibridge.MarkdownInlineStyle{
		TextColor:    tok.ColorTextPrimary,
		MutedColor:   tok.ColorTextMuted,
		AccentColor:  tok.ColorFocusRingSolid,
		CodeFG:       tok.ColorTextPrimary,
		CodeBG:       tok.SurfaceGrooveRecessed.From,
		MonoFont:     styles.FontMono,
		BaseFontSize: styles.TextBase,
	}
	ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
		for _, blk := range blocks {
			renderAgentMarkdownBlock(c, tok, blk, baseStyle, act, reduceMotion)
		}
	})
}

func renderAgentMarkdownBlock(
	c *ui.Context,
	tok styles.Tokens,
	blk uibridge.MarkdownBlock,
	baseStyle uibridge.MarkdownInlineStyle,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	switch blk.Kind {
	case uibridge.MarkdownCodeBlock:
		renderAgentCodeBlock(c, tok, blk.Lang, blk.Text, act, reduceMotion)
	case uibridge.MarkdownHorizontalRule:
		ui.Box(c).WidthPercent(100).Height(1).Margin(4, 0, 4, 0).Background(tok.ColorDivider)
	case uibridge.MarkdownHeading:
		size := headingFontSize(blk.Level)
		st := baseStyle
		st.BaseFontSize = size
		st.BaseWeight = 700
		spans := uibridge.BuildMarkdownRichSpans(blk.Text, st)
		ui.Box(c).WidthPercent(100).Padding(4, 0, 1, 0).Children(func() {
			ui.RichText(c, spans...).FontSize(size).FontWeight(700).LineHeight(1.35).TextColor(tok.ColorTextPrimary).Selectable()
		})
	case uibridge.MarkdownBlockquote:
		ui.Row(c).WidthPercent(100).Padding(6, 10).Gap(10).Radius(styles.RadiusSM).Background(tok.ColorCanvasBG).Children(func() {
			ui.Box(c).Width(3).MinHeight(18).Radius(2).Background(tok.ColorFocusRingSolid).Shrink(0)
			st := baseStyle
			st.TextColor = tok.ColorTextSecondary
			spans := uibridge.BuildMarkdownRichSpans(blk.Text, st)
			ui.RichText(c, spans...).FontSize(styles.TextBase).LineHeight(1.5).TextColor(tok.ColorTextSecondary).Grow(1).MinWidth(0).Selectable()
		})
	case uibridge.MarkdownBulletItem, uibridge.MarkdownOrderedItem, uibridge.MarkdownTaskItem:
		renderAgentListItem(c, tok, blk, baseStyle)
	case uibridge.MarkdownTable:
		renderAgentMarkdownTable(c, tok, blk, baseStyle)
	default:
		spans := uibridge.BuildMarkdownRichSpans(blk.Text, baseStyle)
		ui.RichText(c, spans...).FontSize(styles.TextBase).LineHeight(1.5).TextColor(tok.ColorTextPrimary).Selectable()
	}
}

func renderAgentListItem(
	c *ui.Context,
	tok styles.Tokens,
	blk uibridge.MarkdownBlock,
	baseStyle uibridge.MarkdownInlineStyle,
) {
	padLeft := float32(blk.Level) * 16
	marker := "•"
	markerColor := tok.ColorFocusRingSolid
	switch blk.Kind {
	case uibridge.MarkdownBulletItem:
		if blk.Level%2 == 1 {
			marker = "◦"
			markerColor = tok.ColorTextMuted
		}
	case uibridge.MarkdownOrderedItem:
		marker = blk.Marker
		markerColor = tok.ColorTextSecondary
	case uibridge.MarkdownTaskItem:
		if blk.Checked {
			marker = "☑"
			markerColor = tok.ColorFocusRingSolid
		} else {
			marker = "☐"
			markerColor = tok.ColorTextMuted
		}
	}
	ui.Row(c).WidthPercent(100).Padding(0, 0, 0, padLeft).Gap(6).AlignItems(ui.Start).Children(func() {
		ui.Text(c, marker).FontSize(styles.TextBase).FontWeight(600).LineHeight(1.5).TextColor(markerColor).MinWidth(14).Shrink(0)
		spans := uibridge.BuildMarkdownRichSpans(blk.Text, baseStyle)
		ui.RichText(c, spans...).FontSize(styles.TextBase).LineHeight(1.5).TextColor(tok.ColorTextPrimary).Grow(1).MinWidth(0).Selectable()
	})
}

func renderAgentMarkdownTable(
	c *ui.Context,
	tok styles.Tokens,
	blk uibridge.MarkdownBlock,
	baseStyle uibridge.MarkdownInlineStyle,
) {
	if len(blk.Headers) == 0 {
		return
	}
	cellStyle := baseStyle
	cellStyle.BaseFontSize = styles.TextSM
	headerStyle := cellStyle
	headerStyle.BaseWeight = 600
	ui.ScrollHorizontal(c).WidthPercent(100).Scrollbars(false).Children(func() {
		ui.Column(c).Radius(styles.RadiusSM).Border(1, tok.ColorDivider).Clip().Children(func() {
			ui.Row(c).Background(tok.ColorCanvasBG).Padding(6, 10).Gap(12).Children(func() {
				for _, h := range blk.Headers {
					spans := uibridge.BuildMarkdownRichSpans(h, headerStyle)
					ui.Box(c).MinWidth(96).Children(func() {
						ui.RichText(c, spans...).FontSize(styles.TextSM).FontWeight(600).LineHeight(1.4).TextColor(tok.ColorTextPrimary).Selectable()
					})
				}
			})
			for idx, row := range blk.Rows {
				ui.Box(c).WidthPercent(100).Height(1).Background(tok.ColorDivider)
				bg := tok.SurfaceRaisedCard.From
				if idx%2 == 1 {
					bg = tok.ColorCanvasBG
				}
				ui.Row(c).Background(bg).Padding(6, 10).Gap(12).Children(func() {
					for _, cell := range row {
						spans := uibridge.BuildMarkdownRichSpans(cell, cellStyle)
						ui.Box(c).MinWidth(96).Children(func() {
							ui.RichText(c, spans...).FontSize(styles.TextSM).LineHeight(1.4).TextColor(tok.ColorTextPrimary).Selectable()
						})
					}
				})
			}
		})
	})
}

func renderAgentCodeBlock(
	c *ui.Context,
	tok styles.Tokens,
	lang, body string,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	kit.Groove(c, tok, 10, 12, 6, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			label := strings.TrimSpace(lang)
			if label == "" {
				label = "code"
			}
			ui.Text(c, label).Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted).Grow(1)
			kit.KeycapButton(c, tok, act.Translate("Copy"), kit.ButtonOpts{Height: 22, ReduceMotion: reduceMotion}, func() {
				act.Agent.CopyText(body)
			})
		})
		ui.Text(c, body).Font(styles.FontMono).FontSize(styles.TextSM).LineHeight(1.45).TextColor(tok.ColorTextPrimary).Selectable()
	})
}

func headingFontSize(level int) float32 {
	switch level {
	case 1:
		return styles.TextXL
	case 2:
		return styles.TextLG
	case 3:
		return styles.TextMD
	default:
		return styles.TextBase
	}
}
