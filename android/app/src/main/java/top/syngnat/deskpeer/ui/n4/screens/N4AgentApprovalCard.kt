package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentApprovalOption
import top.syngnat.deskpeer.core.model.AgentApprovalRequest
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
internal fun N4AgentApprovalCard(
    approval: AgentApprovalRequest,
    onDecision: (decision: String, optionId: String?) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
    if (approval.decision.isNotBlank()) {
        val isDeny = approval.decision.equals(Wire.AGENT_APPROVAL_DENY, ignoreCase = true)
        val badgeColor = if (isDeny) n4.stageDanger else n4.success
        val decisionText = when (approval.decision.trim().lowercase()) {
            Wire.AGENT_APPROVAL_ALLOW_ONCE -> stringResource(R.string.agent_approval_resolved_allow_once)
            Wire.AGENT_APPROVAL_ALLOW_SESSION -> stringResource(R.string.agent_approval_resolved_allow_session)
            Wire.AGENT_APPROVAL_ALLOW_ALWAYS -> stringResource(R.string.agent_approval_resolved_allow_always)
            Wire.AGENT_APPROVAL_DENY -> stringResource(R.string.agent_approval_resolved_deny)
            else -> approval.decision
        }
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clip(shape)
                .background(n4.stageRaised, shape)
                .border(1.dp, n4.stageBorder, shape)
                .padding(horizontal = N4TokensGen.SpaceS2, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Icon(
                imageVector = if (isDeny) Icons.Outlined.Close else Icons.Outlined.Check,
                contentDescription = null,
                tint = badgeColor,
                modifier = Modifier.size(14.dp),
            )
            Text(
                text = approval.title.ifBlank { approval.action },
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            DesignStatusPill(
                text = decisionText,
                foregroundColor = badgeColor,
                backgroundColor = badgeColor.copy(alpha = 0.14f),
                dot = false,
            )
        }
        return
    }
    val riskColor = when (approval.risk.trim().lowercase()) {
        Wire.AGENT_RISK_HIGH -> n4.stageDanger
        Wire.AGENT_RISK_LOW -> n4.success
        else -> n4.warning
    }
    val riskLabel = stringResource(
        when (approval.risk.trim().lowercase()) {
            Wire.AGENT_RISK_HIGH -> R.string.agent_approval_risk_high
            Wire.AGENT_RISK_LOW -> R.string.agent_approval_risk_low
            else -> R.string.agent_approval_risk_medium
        },
    )

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(riskColor.copy(alpha = 0.10f), shape)
            .border(1.dp, riskColor.copy(alpha = 0.45f), shape)
            .padding(N4TokensGen.SpaceS3),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Icon(Icons.Outlined.Shield, contentDescription = null, tint = riskColor, modifier = Modifier.size(16.dp))
                Text(
                    text = stringResource(R.string.agent_approval_title),
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (approval.toolName.isNotBlank()) {
                    DesignStatusPill(
                        text = approval.toolName,
                        foregroundColor = n4.stageMuted,
                        backgroundColor = n4.stageRaised,
                        dot = false,
                    )
                }
                DesignStatusPill(
                    text = riskLabel,
                    foregroundColor = riskColor,
                    backgroundColor = riskColor.copy(alpha = 0.16f),
                    dot = false,
                )
            }
        }

        Text(
            text = approval.title.ifBlank { approval.action },
            color = n4.stageText,
            fontSize = N4TokensGen.TextSm,
            fontWeight = FontWeight.Medium,
        )

        if (approval.detail.isNotBlank()) {
            Text(
                text = approval.detail,
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
                lineHeight = 16.sp,
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                    .background(n4.stageBg)
                    .padding(8.dp),
            )
        }

        if (approval.reason.isNotBlank()) {
            Text(
                text = approval.reason,
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
            )
        }

        if (approval.options.isNotEmpty()) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                approval.options.forEachIndexed { idx, opt ->
                    N4ApprovalOptionRow(
                        index = idx + 1,
                        option = opt,
                        isPrimary = idx == 0 && !opt.decision.equals(Wire.AGENT_APPROVAL_DENY, ignoreCase = true),
                        onClick = {
                            val dec = opt.decision.ifBlank { Wire.AGENT_APPROVAL_ALLOW_ONCE }
                            onDecision(dec, opt.id.ifBlank { null })
                        },
                    )
                }
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                N4ApprovalActionBtn(
                    label = stringResource(R.string.agent_approval_allow_once),
                    fg = n4.stageAccent,
                    bg = n4.stageAccent.copy(alpha = 0.18f),
                    modifier = Modifier.weight(1f),
                    onClick = { onDecision(Wire.AGENT_APPROVAL_ALLOW_ONCE, null) },
                )
                N4ApprovalActionBtn(
                    label = stringResource(R.string.agent_approval_allow_session),
                    fg = n4.stageText,
                    bg = n4.stageRaised,
                    modifier = Modifier.weight(1f),
                    onClick = { onDecision(Wire.AGENT_APPROVAL_ALLOW_SESSION, null) },
                )
                N4ApprovalActionBtn(
                    label = stringResource(R.string.agent_approval_deny),
                    fg = n4.stageDanger,
                    bg = n4.stageDanger.copy(alpha = 0.16f),
                    modifier = Modifier.weight(0.8f),
                    onClick = { onDecision(Wire.AGENT_APPROVAL_DENY, null) },
                )
            }
        }
    }
}

@Composable
private fun N4ApprovalOptionRow(
    index: Int,
    option: AgentApprovalOption,
    isPrimary: Boolean,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val isDeny = option.decision.equals(Wire.AGENT_APPROVAL_DENY, ignoreCase = true)
    val accent = when {
        isDeny -> n4.stageDanger
        isPrimary -> n4.stageAccent
        else -> n4.stageMuted
    }
    val bg = if (isDeny) n4.stageDanger.copy(alpha = 0.08f) else n4.stageRaised
    val border = if (isDeny) n4.stageDanger.copy(alpha = 0.35f) else n4.stageBorder
    val icon = when {
        isDeny -> Icons.Outlined.Close
        isPrimary -> Icons.Outlined.Check
        else -> Icons.Outlined.Shield
    }
    val fallbackLabel = when (option.decision.trim().lowercase()) {
        Wire.AGENT_APPROVAL_ALLOW_ONCE -> stringResource(R.string.agent_approval_allow_once)
        Wire.AGENT_APPROVAL_ALLOW_SESSION -> stringResource(R.string.agent_approval_allow_session)
        Wire.AGENT_APPROVAL_ALLOW_ALWAYS -> stringResource(R.string.agent_approval_allow_always)
        Wire.AGENT_APPROVAL_DENY -> stringResource(R.string.agent_approval_deny)
        else -> option.id
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(bg, shape)
            .border(1.dp, border, shape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            modifier = Modifier
                .size(20.dp)
                .clip(CircleShape)
                .background(n4.stageBg, CircleShape)
                .border(1.dp, n4.stageBorder, CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = index.toString(),
                color = accent,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
                fontWeight = FontWeight.SemiBold,
            )
        }
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = option.label.ifBlank { fallbackLabel },
                color = if (isDeny) n4.stageDanger else n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = if (isPrimary) FontWeight.SemiBold else FontWeight.Medium,
                lineHeight = 17.sp,
            )
            if (option.description.isNotBlank()) {
                Text(
                    text = option.description,
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    lineHeight = 15.sp,
                )
            }
        }
        Icon(icon, contentDescription = null, tint = accent, modifier = Modifier.size(15.dp))
    }
}

@Composable
private fun N4ApprovalActionBtn(
    label: String,
    fg: Color,
    bg: Color,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Text(
        text = label,
        color = fg,
        fontSize = N4TokensGen.TextXs,
        fontWeight = FontWeight.SemiBold,
        maxLines = 1,
        modifier = modifier
            .clip(shape)
            .background(bg, shape)
            .border(1.dp, fg.copy(alpha = 0.45f), shape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 8.dp, vertical = 7.dp),
    )
}
