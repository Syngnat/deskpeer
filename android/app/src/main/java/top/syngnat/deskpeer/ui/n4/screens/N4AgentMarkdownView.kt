package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.core.session.AgentMarkdownBlock
import top.syngnat.deskpeer.core.session.parseAgentInlineMarkdown
import top.syngnat.deskpeer.core.session.parseAgentRichMarkdownBlocks
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentMarkdownView(
    markdown: String,
    onCopyText: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val blocks = remember(markdown) { parseAgentRichMarkdownBlocks(markdown) }
    if (blocks.isEmpty()) return
    val n4 = LocalN4Palette.current

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        blocks.forEach { block ->
            when (block) {
                is AgentMarkdownBlock.Paragraph -> N4MarkdownRichText(
                    raw = block.text,
                    n4 = n4,
                    baseColor = n4.stageText,
                    fontSize = N4TokensGen.TextBase,
                    lineHeight = 21.sp,
                )
                is AgentMarkdownBlock.Heading -> {
                    val (size, lineH) = when (block.level) {
                        1 -> N4TokensGen.TextLg to 26.sp
                        2 -> N4TokensGen.TextMd to 23.sp
                        3 -> 15.sp to 21.sp
                        else -> N4TokensGen.TextBase to 20.sp
                    }
                    N4MarkdownRichText(
                        raw = block.text,
                        n4 = n4,
                        baseColor = n4.stageText,
                        fontSize = size,
                        lineHeight = lineH,
                        baseWeight = FontWeight.Bold,
                        modifier = Modifier.padding(top = 4.dp, bottom = 1.dp),
                    )
                }
                is AgentMarkdownBlock.HorizontalRule -> Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 4.dp)
                        .height(1.dp)
                        .background(n4.stageBorder),
                )
                is AgentMarkdownBlock.CodeBlock -> N4AgentCodeBlockView(
                    language = block.language,
                    code = block.code,
                    onCopy = { onCopyText(block.code) },
                )
                is AgentMarkdownBlock.Blockquote -> N4MarkdownBlockquote(
                    text = block.text,
                    n4 = n4,
                )
                is AgentMarkdownBlock.BulletItem -> N4MarkdownListItem(
                    indent = block.indent,
                    marker = if (block.indent % 2 == 1) "◦" else "•",
                    markerColor = if (block.indent % 2 == 1) n4.stageMuted else n4.stageAccent,
                    text = block.text,
                    n4 = n4,
                )
                is AgentMarkdownBlock.OrderedItem -> N4MarkdownListItem(
                    indent = block.indent,
                    marker = block.marker,
                    markerColor = n4.stageMuted,
                    text = block.text,
                    n4 = n4,
                )
                is AgentMarkdownBlock.TaskItem -> N4MarkdownListItem(
                    indent = block.indent,
                    marker = if (block.checked) "☑" else "☐",
                    markerColor = if (block.checked) n4.stageAccent else n4.stageMuted,
                    text = block.text,
                    n4 = n4,
                )
                is AgentMarkdownBlock.Table -> N4MarkdownTable(
                    table = block,
                    n4 = n4,
                )
            }
        }
    }
}

@Composable
private fun N4MarkdownRichText(
    raw: String,
    n4: N4Palette,
    baseColor: Color,
    fontSize: TextUnit,
    lineHeight: TextUnit,
    baseWeight: FontWeight = FontWeight.Normal,
    textAlign: TextAlign = TextAlign.Start,
    modifier: Modifier = Modifier,
) {
    val styled = remember(raw, n4, baseColor, fontSize, baseWeight) {
        buildMarkdownAnnotatedString(raw, n4, baseColor, fontSize, baseWeight)
    }
    SelectionContainer(modifier = modifier.fillMaxWidth()) {
        Text(
            text = styled,
            color = baseColor,
            fontSize = fontSize,
            lineHeight = lineHeight,
            fontWeight = baseWeight,
            textAlign = textAlign,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

@Composable
private fun N4MarkdownListItem(
    indent: Int,
    marker: String,
    markerColor: Color,
    text: String,
    n4: N4Palette,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(start = (indent * 14).dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Text(
            text = marker,
            color = markerColor,
            fontSize = N4TokensGen.TextBase,
            fontWeight = FontWeight.SemiBold,
            lineHeight = 21.sp,
            modifier = Modifier.widthIn(min = 14.dp),
        )
        N4MarkdownRichText(
            raw = text,
            n4 = n4,
            baseColor = n4.stageText,
            fontSize = N4TokensGen.TextBase,
            lineHeight = 21.sp,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun N4MarkdownBlockquote(
    text: String,
    n4: N4Palette,
) {
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(IntrinsicSize.Min)
            .clip(shape)
            .background(n4.stageRaised, shape)
            .padding(horizontal = N4TokensGen.SpaceS2, vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            modifier = Modifier
                .width(3.dp)
                .fillMaxHeight()
                .clip(RoundedCornerShape(2.dp))
                .background(n4.stageAccent),
        )
        N4MarkdownRichText(
            raw = text,
            n4 = n4,
            baseColor = n4.stageMuted,
            fontSize = N4TokensGen.TextBase,
            lineHeight = 20.sp,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun N4MarkdownTable(
    table: AgentMarkdownBlock.Table,
    n4: N4Palette,
) {
    if (table.headers.isEmpty()) return
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState()),
    ) {
        Column(
            modifier = Modifier
                .clip(shape)
                .border(1.dp, n4.stageBorder, shape),
        ) {
            Row(
                modifier = Modifier
                    .background(n4.stageRaised)
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                table.headers.forEachIndexed { col, header ->
                    N4MarkdownRichText(
                        raw = header,
                        n4 = n4,
                        baseColor = n4.stageText,
                        fontSize = N4TokensGen.TextSm,
                        lineHeight = 18.sp,
                        baseWeight = FontWeight.SemiBold,
                        textAlign = tableAlignToCompose(table.aligns.getOrElse(col) { "left" }),
                        modifier = Modifier.widthIn(min = 84.dp, max = 200.dp),
                    )
                }
            }
            table.rows.forEachIndexed { rowIdx, row ->
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(1.dp)
                        .background(n4.stageBorder),
                )
                val bg = if (rowIdx % 2 == 1) n4.stageRaised else n4.stageSurface
                Row(
                    modifier = Modifier
                        .background(bg)
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    row.forEachIndexed { col, cell ->
                        N4MarkdownRichText(
                            raw = cell,
                            n4 = n4,
                            baseColor = n4.stageText,
                            fontSize = N4TokensGen.TextSm,
                            lineHeight = 18.sp,
                            textAlign = tableAlignToCompose(table.aligns.getOrElse(col) { "left" }),
                            modifier = Modifier.widthIn(min = 84.dp, max = 200.dp),
                        )
                    }
                }
            }
        }
    }
}

private fun tableAlignToCompose(align: String): TextAlign = when (align) {
    "center" -> TextAlign.Center
    "right" -> TextAlign.End
    else -> TextAlign.Start
}

private fun buildMarkdownAnnotatedString(
    raw: String,
    n4: N4Palette,
    baseColor: Color,
    fontSize: TextUnit,
    baseWeight: FontWeight,
): AnnotatedString = buildAnnotatedString {
    val spans = parseAgentInlineMarkdown(raw)
    val codeSize = (fontSize.value - 1f).coerceAtLeast(11f).sp
    spans.forEach { sp ->
        val weight = if (sp.bold) FontWeight.Bold else baseWeight
        val fontStyle = if (sp.italic) FontStyle.Italic else FontStyle.Normal
        val style = when {
            sp.code -> SpanStyle(
                fontFamily = FontFamily.Monospace,
                fontSize = codeSize,
                fontWeight = weight,
                fontStyle = fontStyle,
                color = n4.stageText,
                background = n4.stageRaised,
                textDecoration = if (sp.strike) TextDecoration.LineThrough else null,
            )
            sp.linkUrl != null -> SpanStyle(
                color = n4.stageAccent,
                fontWeight = weight,
                fontStyle = fontStyle,
                textDecoration = TextDecoration.Underline,
            )
            sp.strike -> SpanStyle(
                color = n4.stageMuted,
                fontWeight = weight,
                fontStyle = fontStyle,
                textDecoration = TextDecoration.LineThrough,
            )
            else -> SpanStyle(
                color = baseColor,
                fontWeight = weight,
                fontStyle = fontStyle,
            )
        }
        withStyle(style) {
            append(sp.text)
        }
    }
}
