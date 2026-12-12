package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentApprovalRequest
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
internal fun N4AgentApprovalCard(
    approval: AgentApprovalRequest,
    onDecision: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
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
            DesignStatusPill(
                text = riskLabel,
                foregroundColor = riskColor,
                backgroundColor = riskColor.copy(alpha = 0.16f),
                dot = false,
            )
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

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            N4ApprovalActionBtn(
                label = stringResource(R.string.agent_approval_allow_once),
                fg = n4.stageAccent,
                bg = n4.stageAccent.copy(alpha = 0.18f),
                modifier = Modifier.weight(1f),
                onClick = { onDecision(Wire.AGENT_APPROVAL_ALLOW_ONCE) },
            )
            N4ApprovalActionBtn(
                label = stringResource(R.string.agent_approval_allow_session),
                fg = n4.stageText,
                bg = n4.stageRaised,
                modifier = Modifier.weight(1f),
                onClick = { onDecision(Wire.AGENT_APPROVAL_ALLOW_SESSION) },
            )
            N4ApprovalActionBtn(
                label = stringResource(R.string.agent_approval_deny),
                fg = n4.stageDanger,
                bg = n4.stageDanger.copy(alpha = 0.16f),
                modifier = Modifier.weight(0.8f),
                onClick = { onDecision(Wire.AGENT_APPROVAL_DENY) },
            )
        }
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
