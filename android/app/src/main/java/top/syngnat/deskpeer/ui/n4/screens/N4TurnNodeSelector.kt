package top.syngnat.deskpeer.ui.n4.screens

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
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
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
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
fun N4TurnNodeSelector(
    preferredTurnNode: String,
    turnNodes: List<TurnNodeInfo>,
    turnProbes: Map<String, TurnNodeProbeResult>,
    turnProbeBusy: Boolean,
    activeTurnHost: String = "",
    onStage: Boolean = false,
    isForceTurn: Boolean = false,
    loggedIn: Boolean = true,
    onSelectTurnNode: (String) -> Unit,
    onRefreshTurnNodes: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    val normalizedPreferred = normalizeTurnHost(preferredTurnNode)
    val normalizedActive = normalizeTurnHost(activeTurnHost)
    val displayNodes = buildDisplayTurnNodes(turnNodes, normalizedPreferred)
    if (onStage && displayNodes.isEmpty() && !isForceTurn) return

    val titleColor = if (onStage) n4.stageMuted else n4.textPrimary
    val textColor = if (onStage) n4.stageText else n4.textPrimary
    val mutedColor = if (onStage) n4.stageMuted else n4.textMuted
    val accentColor = if (onStage) n4.stageAccent else n4.success
    val idleBg = if (onStage) n4.stageRaised else n4.grooveStart
    val selectedBg = if (onStage) n4.stageAccent.copy(alpha = 0.16f) else n4.successSoft
    val idleBorder = if (onStage) n4.stageBorder else n4.divider
    val selectedBorder = if (onStage) n4.stageAccent else n4.success
    val okBg = if (onStage) n4.stageAccent.copy(alpha = 0.16f) else n4.successSoft
    val dangerFg = if (onStage) n4.stageDanger else n4.danger
    val dangerBg = if (onStage) n4.stageDanger.copy(alpha = 0.18f) else n4.dangerSoft
    val neutralBg = if (onStage) n4.stageRaised else n4.grooveStart
    val customTagFg = if (onStage) n4.stageAccent else n4.focusRing
    val customTagBg = customTagFg.copy(alpha = 0.14f)
    val activeLabel = if (isForceTurn && normalizedActive.isNotEmpty()) {
        displayNodes.firstOrNull { normalizeTurnHost(it.host) == normalizedActive }?.displayName() ?: normalizedActive
    } else {
        ""
    }
    val refreshLabel = stringResource(R.string.turn_node_refresh)

    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            Text(
                text = stringResource(R.string.turn_node_title),
                color = titleColor,
                fontSize = if (onStage) N4TokensGen.TextXs else N4TokensGen.TextSm,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (turnProbeBusy) {
                DesignStatusPill(
                    text = stringResource(R.string.turn_node_probing),
                    foregroundColor = mutedColor,
                    backgroundColor = neutralBg,
                    dot = false,
                )
            } else if (activeLabel.isNotEmpty()) {
                DesignStatusPill(
                    text = activeLabel,
                    foregroundColor = accentColor,
                    backgroundColor = okBg,
                    dot = false,
                )
            }
            Box(
                modifier = Modifier
                    .size(36.dp)
                    .clip(CircleShape)
                    .background(idleBg, CircleShape)
                    .border(1.dp, idleBorder, CircleShape)
                    .clickable(enabled = !turnProbeBusy, role = Role.Button, onClick = onRefreshTurnNodes)
                    .semantics { contentDescription = refreshLabel },
                contentAlignment = Alignment.Center,
            ) {
                if (turnProbeBusy) {
                    CircularProgressIndicator(modifier = Modifier.size(16.dp), color = accentColor, strokeWidth = 2.dp)
                } else {
                    Icon(Icons.Outlined.Refresh, contentDescription = null, tint = textColor, modifier = Modifier.size(17.dp))
                }
            }
        }

        N4TurnNodeRow(
            label = stringResource(R.string.turn_node_auto),
            subtitle = null,
            selected = normalizedPreferred.isEmpty(),
            badgeText = null,
            badgeFg = accentColor,
            badgeBg = okBg,
            textColor = textColor,
            mutedColor = mutedColor,
            accentColor = accentColor,
            idleBg = idleBg,
            selectedBg = selectedBg,
            idleBorder = idleBorder,
            selectedBorder = selectedBorder,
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
            val badgeFg = if (probe != null && !probe.reachable) dangerFg else accentColor
            val badgeBg = if (probe != null && !probe.reachable) dangerBg else okBg
            N4TurnNodeRow(
                label = label,
                subtitle = host.takeIf { it != label && !onStage },
                selected = selected,
                isCustom = node.custom,
                customTagFg = customTagFg,
                customTagBg = customTagBg,
                badgeText = badgeText,
                badgeFg = badgeFg,
                badgeBg = badgeBg,
                textColor = textColor,
                mutedColor = mutedColor,
                accentColor = accentColor,
                idleBg = idleBg,
                selectedBg = selectedBg,
                idleBorder = idleBorder,
                selectedBorder = selectedBorder,
                onClick = { onSelectTurnNode(host) },
            )
        }

        val hintText = when {
            onStage -> stringResource(R.string.turn_node_hint_session)
            !loggedIn && displayNodes.isEmpty() -> stringResource(R.string.turn_node_sign_in_hint)
            else -> stringResource(R.string.turn_node_hint_settings)
        }
        Text(text = hintText, color = mutedColor, fontSize = N4TokensGen.TextXs)
    }
}

@Composable
private fun N4TurnNodeRow(
    label: String,
    subtitle: String?,
    selected: Boolean,
    isCustom: Boolean = false,
    customTagFg: Color = Color.Unspecified,
    customTagBg: Color = Color.Unspecified,
    badgeText: String?,
    badgeFg: Color,
    badgeBg: Color,
    textColor: Color,
    mutedColor: Color,
    accentColor: Color,
    idleBg: Color,
    selectedBg: Color,
    idleBorder: Color,
    selectedBorder: Color,
    onClick: () -> Unit,
) {
    val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 44.dp)
            .clip(shape)
            .background(if (selected) selectedBg else idleBg, shape)
            .border(1.dp, if (selected) selectedBorder else idleBorder, shape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = label,
                    color = textColor,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (isCustom) {
                    val tagShape = RoundedCornerShape(N4TokensGen.RadiusXs)
                    Text(
                        text = stringResource(R.string.turn_node_custom_badge),
                        color = customTagFg,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        modifier = Modifier
                            .clip(tagShape)
                            .background(customTagBg, tagShape)
                            .border(1.dp, customTagFg.copy(alpha = 0.28f), tagShape)
                            .padding(horizontal = 6.dp, vertical = 2.dp),
                    )
                }
            }
            if (!subtitle.isNullOrBlank()) {
                Spacer(Modifier.height(2.dp))
                Text(
                    text = subtitle,
                    color = mutedColor,
                    fontSize = N4TokensGen.TextXs,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (!badgeText.isNullOrBlank()) {
            Spacer(Modifier.width(N4TokensGen.SpaceS2))
            DesignStatusPill(
                text = badgeText,
                foregroundColor = badgeFg,
                backgroundColor = badgeBg,
                dot = false,
            )
        }
        if (selected) {
            Spacer(Modifier.width(N4TokensGen.SpaceS2))
            Icon(Icons.Outlined.Check, contentDescription = null, tint = accentColor, modifier = Modifier.size(16.dp))
        }
    }
}
