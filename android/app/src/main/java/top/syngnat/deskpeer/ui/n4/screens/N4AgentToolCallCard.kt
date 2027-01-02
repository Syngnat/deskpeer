package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentToolCard
import top.syngnat.deskpeer.core.session.AgentToolStatus
import top.syngnat.deskpeer.core.session.formatAgentToolDisplay
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

internal const val MAX_EXPANDED_TOOL_OUTPUT_CHARS = 4000

@Composable
internal fun N4AgentToolCallCard(
    tool: AgentToolCard,
    onCopyText: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    var expanded by remember(tool.id) { mutableStateOf(false) }
    var userToggled by remember(tool.id) { mutableStateOf(false) }
    var showFullOutput by remember(tool.id) { mutableStateOf(false) }
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val (displayToolName, displaySummary) = formatAgentToolDisplay(tool, stringResource(R.string.agent_tool_fallback))
    val badgeFg = when (tool.status) {
        AgentToolStatus.RUNNING -> n4.warning
        AgentToolStatus.DONE -> n4.stageAccent
        AgentToolStatus.ERROR -> n4.stageDanger
    }
    val badgeLabel = stringResource(
        when (tool.status) {
            AgentToolStatus.RUNNING -> R.string.agent_tool_running
            AgentToolStatus.DONE -> R.string.agent_tool_done
            AgentToolStatus.ERROR -> R.string.agent_tool_error
        },
    )

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .clickable {
                userToggled = true
                expanded = !expanded
            }
            .padding(horizontal = N4TokensGen.SpaceS2, vertical = 7.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (tool.status == AgentToolStatus.RUNNING) {
                CircularProgressIndicator(modifier = Modifier.size(13.dp), strokeWidth = 1.6.dp, color = badgeFg)
            } else {
                Icon(Icons.Outlined.Build, contentDescription = null, tint = badgeFg, modifier = Modifier.size(14.dp))
            }
            Row(
                modifier = Modifier.weight(1f),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = displayToolName,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextXs,
                    fontFamily = FontFamily.Monospace,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = if (displaySummary.isNotBlank()) Modifier.widthIn(max = 120.dp) else Modifier,
                )
                if (displaySummary.isNotBlank()) {
                    Text(
                        text = displaySummary,
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontFamily = FontFamily.Monospace,
                        maxLines = if (tool.status == AgentToolStatus.RUNNING) 2 else 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }
            }
            DesignStatusPill(
                text = badgeLabel,
                foregroundColor = badgeFg,
                backgroundColor = badgeFg.copy(alpha = 0.16f),
                dot = false,
            )
            Icon(
                imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = n4.stageMuted,
                modifier = Modifier.size(16.dp),
            )
        }
        if (tool.status == AgentToolStatus.RUNNING && tool.output.isNotBlank() && !expanded && !userToggled) {
            N4AgentLiveToolOutputPreview(output = tool.output)
        }
        AnimatedVisibility(visible = expanded) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp), modifier = Modifier.padding(top = 4.dp)) {
                if (displaySummary.isNotBlank()) {
                    Text(displaySummary, color = n4.stageMuted, fontSize = N4TokensGen.TextXs, fontFamily = FontFamily.Monospace)
                }
                val outputText = tool.output.trim()
                if (outputText.isEmpty()) {
                    Text(stringResource(R.string.agent_tool_output_empty), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
                } else {
                    val isTruncated = outputText.length > MAX_EXPANDED_TOOL_OUTPUT_CHARS &&
                        (tool.status == AgentToolStatus.RUNNING || !showFullOutput)
                    val displayOutput = if (isTruncated) {
                        "…\n" + outputText.takeLast(MAX_EXPANDED_TOOL_OUTPUT_CHARS)
                    } else {
                        outputText
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        if (isTruncated && tool.status != AgentToolStatus.RUNNING) {
                            Text(
                                text = stringResource(R.string.agent_tool_output_show_more),
                                color = n4.stageAccent,
                                fontSize = N4TokensGen.TextXs,
                                fontWeight = FontWeight.Medium,
                                modifier = Modifier
                                    .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                                    .clickable { showFullOutput = true }
                                    .padding(horizontal = 4.dp, vertical = 2.dp),
                            )
                        } else {
                            Row {}
                        }
                        N4AgentCopyButton(onClick = { onCopyText(outputText) })
                    }
                    SelectionContainer {
                        Text(
                            text = displayOutput,
                            color = n4.stageText,
                            fontSize = N4TokensGen.TextXs,
                            fontFamily = FontFamily.Monospace,
                            lineHeight = 16.sp,
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                                .background(n4.stageBg)
                                .horizontalScroll(rememberScrollState())
                                .padding(8.dp),
                        )
                    }
                }
            }
        }
    }
}
