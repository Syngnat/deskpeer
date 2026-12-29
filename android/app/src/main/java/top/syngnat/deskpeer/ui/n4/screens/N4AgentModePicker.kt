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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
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
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentPermissionMode
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

private data class AgentModeMenuItem(
    val tier: String,
    val titleRes: Int,
    val descRes: Int,
    val dangerous: Boolean = false,
)

private val UNIFIED_MODE_ITEMS = listOf(
    AgentModeMenuItem(
        tier = AgentPermissionMode.ASK,
        titleRes = R.string.agent_mode_ask,
        descRes = R.string.agent_mode_ask_desc,
    ),
    AgentModeMenuItem(
        tier = AgentPermissionMode.APPROVE_FOR_ME,
        titleRes = R.string.agent_mode_approve_for_me,
        descRes = R.string.agent_mode_approve_for_me_desc,
    ),
    AgentModeMenuItem(
        tier = AgentPermissionMode.FULL_ACCESS,
        titleRes = R.string.agent_mode_full_access,
        descRes = R.string.agent_mode_full_access_desc,
        dangerous = true,
    ),
)

@Composable
internal fun N4AgentModePickerChip(
    availableModes: List<String>,
    selectedMode: String,
    disabled: Boolean,
    onSelectMode: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusPill)
    val activeTier = AgentPermissionMode.normalizeTier(selectedMode)
    val isFullAccess = activeTier == AgentPermissionMode.FULL_ACCESS
    var expanded by remember { mutableStateOf(false) }

    Box {
        Row(
            modifier = Modifier
                .clip(chipShape)
                .background(if (isFullAccess) n4.warningSoft else n4.stageRaised, chipShape)
                .border(1.dp, if (isFullAccess) n4.warning else n4.stageBorder, chipShape)
                .clickable(enabled = !disabled, role = Role.Button) { expanded = true }
                .padding(horizontal = 10.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            Text(
                text = formatAgentModeLabel(activeTier),
                color = if (isFullAccess) n4.warning else n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
            )
            Icon(
                imageVector = Icons.Outlined.KeyboardArrowDown,
                contentDescription = null,
                tint = if (isFullAccess) n4.warning else n4.stageMuted,
                modifier = Modifier.size(14.dp),
            )
        }
        DropdownMenu(
            expanded = expanded,
            onDismissRequest = { expanded = false },
            containerColor = n4.stageSurface,
            modifier = Modifier.widthIn(min = 260.dp, max = 330.dp),
        ) {
            UNIFIED_MODE_ITEMS.forEach { item ->
                val selected = activeTier == item.tier
                val titleColor = if (item.dangerous) n4.warning else n4.stageText
                val descColor = if (item.dangerous) n4.warning else n4.stageMuted
                DropdownMenuItem(
                    text = {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 3.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Column(
                                modifier = Modifier.weight(1f),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    text = stringResource(item.titleRes),
                                    color = titleColor,
                                    fontSize = N4TokensGen.TextSm,
                                    fontWeight = FontWeight.Medium,
                                )
                                Text(
                                    text = stringResource(item.descRes),
                                    color = descColor,
                                    fontSize = N4TokensGen.TextXs,
                                )
                            }
                            if (selected) {
                                Icon(
                                    imageVector = Icons.Outlined.Check,
                                    contentDescription = null,
                                    tint = titleColor,
                                    modifier = Modifier.size(16.dp),
                                )
                            }
                        }
                    },
                    onClick = {
                        expanded = false
                        onSelectMode(AgentPermissionMode.resolveWireValue(item.tier, availableModes))
                    },
                )
            }
        }
    }
}
