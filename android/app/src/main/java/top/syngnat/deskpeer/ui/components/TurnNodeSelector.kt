package top.syngnat.deskpeer.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.TurnNodeInfo
import top.syngnat.deskpeer.core.session.TurnNodeProbeResult
import top.syngnat.deskpeer.core.session.buildDisplayTurnNodes
import top.syngnat.deskpeer.core.session.normalizeTurnHost
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
fun TurnNodeSelectorSection(
    preferredTurnNode: String,
    turnNodes: List<TurnNodeInfo>,
    turnProbes: Map<String, TurnNodeProbeResult>,
    turnProbeBusy: Boolean,
    activeTurnHost: String = "",
    inSession: Boolean = false,
    isForceTurn: Boolean = false,
    loggedIn: Boolean = true,
    onSelectTurnNode: (String) -> Unit,
    onRefreshTurnNodes: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val p = LocalDeskPeerPalette.current
    val normalizedPreferred = normalizeTurnHost(preferredTurnNode)
    val normalizedActive = normalizeTurnHost(activeTurnHost)
    val displayNodes = buildDisplayTurnNodes(turnNodes, normalizedPreferred)
    if (inSession && displayNodes.isEmpty() && !isForceTurn) return

    val titleColor = if (inSession) p.stageText else p.textPrimary
    val mutedColor = if (inSession) p.stageMuted else p.textMuted
    val accentColor = if (inSession) p.stageAccent else p.accent
    val rowIdleBg = if (inSession) p.stageRaised else p.surfaceAlt
    val rowSelectedBg = p.accentSoft
    val rowIdleBorder = if (inSession) p.stageBorder else p.border
    val rowSelectedBorder = p.accentBorder
    val successColor = if (inSession) p.stageAccent else p.success
    val dangerColor = if (inSession) p.stageDanger else p.danger
    val customTagColor = if (inSession) p.stageAccent else p.amethyst
    val activeNodeLabel = if (isForceTurn && normalizedActive.isNotEmpty()) {
        displayNodes.firstOrNull { normalizeTurnHost(it.host) == normalizedActive }?.displayName() ?: normalizedActive
    } else {
        ""
    }
    val refreshDescription = stringResource(R.string.turn_node_refresh)

    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (inSession) {
                DesignSectionLabel(stringResource(R.string.turn_node_title), modifier = Modifier.weight(1f))
            } else {
                Text(
                    text = stringResource(R.string.turn_node_title),
                    color = titleColor,
                    style = MaterialTheme.typography.titleMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }
            if (turnProbeBusy) {
                DesignStatusPill(text = stringResource(R.string.turn_node_probing), tint = mutedColor)
            } else if (activeNodeLabel.isNotEmpty()) {
                DesignStatusPill(text = activeNodeLabel, tint = accentColor)
            }
            Box(
                modifier = Modifier
                    .size(36.dp)
                    .clip(CircleShape)
                    .background(rowIdleBg)
                    .border(1.dp, rowIdleBorder, CircleShape)
                    .clickable(enabled = !turnProbeBusy, role = Role.Button, onClick = onRefreshTurnNodes)
                    .semantics { contentDescription = refreshDescription },
                contentAlignment = Alignment.Center,
            ) {
                if (turnProbeBusy) {
                    CircularProgressIndicator(modifier = Modifier.size(16.dp), color = accentColor, strokeWidth = 2.dp)
                } else {
                    Icon(Icons.Outlined.Refresh, contentDescription = null, tint = accentColor, modifier = Modifier.size(18.dp))
                }
            }
        }

        val autoSelected = normalizedPreferred.isEmpty()
        LegacyTurnNodeRow(
            label = stringResource(R.string.turn_node_auto),
            subtitle = null,
            selected = autoSelected,
            badgeText = null,
            badgeColor = successColor,
            titleColor = titleColor,
            mutedColor = mutedColor,
            accentColor = accentColor,
            idleBg = rowIdleBg,
            selectedBg = rowSelectedBg,
            idleBorder = rowIdleBorder,
            selectedBorder = rowSelectedBorder,
            onClick = { onSelectTurnNode("") },
        )

        displayNodes.forEach { node ->
            val host = normalizeTurnHost(node.host)
            val label = node.displayName()
            val probe = turnProbes[host]
            val selected = normalizedPreferred.isNotEmpty() && normalizedPreferred == host
            val badgeText = when {
                probe == null -> if (isForceTurn && normalizedActive == host) stringResource(R.string.turn_node_active_badge) else null
                probe.reachable -> stringResource(R.string.turn_node_rtt_ms, probe.rttMs)
                else -> stringResource(R.string.turn_node_unavailable)
            }
            val badgeColor = when {
                probe == null -> accentColor
                probe.reachable -> successColor
                else -> dangerColor
            }
            LegacyTurnNodeRow(
                label = label,
                subtitle = host.takeIf { it != label && !inSession },
                selected = selected,
                isCustom = node.custom,
                customTagColor = customTagColor,
                badgeText = badgeText,
                badgeColor = badgeColor,
                titleColor = titleColor,
                mutedColor = mutedColor,
                accentColor = accentColor,
                idleBg = rowIdleBg,
                selectedBg = rowSelectedBg,
                idleBorder = rowIdleBorder,
                selectedBorder = rowSelectedBorder,
                onClick = { onSelectTurnNode(host) },
            )
        }

        val hintText = when {
            inSession -> stringResource(R.string.turn_node_hint_session)
            !loggedIn && displayNodes.isEmpty() -> stringResource(R.string.turn_node_sign_in_hint)
            else -> stringResource(R.string.turn_node_hint_settings)
        }
        Text(text = hintText, color = mutedColor, style = MaterialTheme.typography.bodySmall)
    }
}

@Composable
private fun LegacyTurnNodeRow(
    label: String,
    subtitle: String?,
    selected: Boolean,
    isCustom: Boolean = false,
    customTagColor: androidx.compose.ui.graphics.Color = accentColorDefault(),
    badgeText: String?,
    badgeColor: androidx.compose.ui.graphics.Color,
    titleColor: androidx.compose.ui.graphics.Color,
    mutedColor: androidx.compose.ui.graphics.Color,
    accentColor: androidx.compose.ui.graphics.Color,
    idleBg: androidx.compose.ui.graphics.Color,
    selectedBg: androidx.compose.ui.graphics.Color,
    idleBorder: androidx.compose.ui.graphics.Color,
    selectedBorder: androidx.compose.ui.graphics.Color,
    onClick: () -> Unit,
) {
    val shape = RoundedCornerShape(12.dp)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 44.dp)
            .clip(shape)
            .background(if (selected) selectedBg else idleBg, shape)
            .border(1.dp, if (selected) selectedBorder else idleBorder, shape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = label,
                    color = titleColor,
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (isCustom) {
                    val tagShape = RoundedCornerShape(6.dp)
                    Text(
                        text = stringResource(R.string.turn_node_custom_badge),
                        color = customTagColor,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        modifier = Modifier
                            .clip(tagShape)
                            .background(customTagColor.copy(alpha = 0.14f), tagShape)
                            .border(1.dp, customTagColor.copy(alpha = 0.35f), tagShape)
                            .padding(horizontal = 6.dp, vertical = 2.dp),
                    )
                }
            }
            if (!subtitle.isNullOrBlank()) {
                Spacer(Modifier.height(2.dp))
                Text(
                    text = subtitle,
                    color = mutedColor,
                    style = MaterialTheme.typography.labelSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (!badgeText.isNullOrBlank()) {
            Spacer(Modifier.width(8.dp))
            DesignStatusPill(text = badgeText, tint = badgeColor)
        }
        if (selected) {
            Spacer(Modifier.width(8.dp))
            Icon(Icons.Outlined.Check, contentDescription = null, tint = accentColor, modifier = Modifier.size(18.dp))
        }
    }
}

@Composable
private fun accentColorDefault() = LocalDeskPeerPalette.current.accent
