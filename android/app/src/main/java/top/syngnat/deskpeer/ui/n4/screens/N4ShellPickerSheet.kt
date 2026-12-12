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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.ShellProfile
import top.syngnat.deskpeer.core.session.SessionUiState
import top.syngnat.deskpeer.core.session.shortPathLabel
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

internal fun resolveActiveShellLabel(state: SessionUiState, fallback: String): String {
    val activeId = state.terminalShellId.trim()
    if (activeId.isNotEmpty()) {
        state.terminalShells.firstOrNull { it.id == activeId }?.let { profile ->
            if (profile.name.isNotBlank()) return profile.name
        }
    }
    val rawShell = state.terminalShell.trim()
    if (rawShell.isNotEmpty()) {
        state.terminalShells.firstOrNull { it.path.equals(rawShell, ignoreCase = true) || it.id == rawShell }?.let { profile ->
            if (profile.name.isNotBlank()) return profile.name
        }
        return shortPathLabel(rawShell).ifBlank { rawShell }
    }
    return fallback
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun N4ShellPickerSheet(
    shells: List<ShellProfile>,
    activeShellId: String,
    defaultShellId: String,
    canManageShells: Boolean,
    onSelectShell: (String) -> Unit,
    onSetDefaultShell: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = n4.heroStart,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = N4TokensGen.SpaceS4, vertical = N4TokensGen.SpaceS2),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            Text(
                text = stringResource(R.string.terminal_shell_picker_title),
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextLg,
                fontWeight = FontWeight.Bold,
            )
            Text(
                text = stringResource(R.string.terminal_shell_picker_subtitle),
                color = n4.textSecondary,
                fontSize = N4TokensGen.TextSm,
            )
            if (shells.isEmpty()) {
                Text(
                    text = stringResource(R.string.terminal_shell_empty),
                    color = n4.textMuted,
                    fontSize = N4TokensGen.TextSm,
                    modifier = Modifier.padding(vertical = N4TokensGen.SpaceS3),
                )
            } else {
                LazyColumn(
                    modifier = Modifier.fillMaxWidth().heightIn(max = 320.dp),
                    verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                ) {
                    items(shells, key = { it.id }) { profile ->
                        val isActive = profile.id.isNotBlank() && profile.id == activeShellId
                        val isDefault = profile.isDefault || (defaultShellId.isNotBlank() && profile.id == defaultShellId)
                        val rowShape = RoundedCornerShape(N4TokensGen.RadiusMd)
                        val btnShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(rowShape)
                                .background(if (isActive) n4.grooveStart else n4.raisedStart, rowShape)
                                .border(1.dp, if (isActive) n4.focusRing else n4.divider, rowShape)
                                .clickable(role = Role.Button) {
                                    onSelectShell(profile.id)
                                    onDismiss()
                                }
                                .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS3),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Terminal,
                                contentDescription = null,
                                tint = if (isActive) n4.focusRing else n4.textSecondary,
                                modifier = Modifier.size(18.dp),
                            )
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Text(
                                        text = profile.name.ifBlank { profile.id },
                                        color = n4.textPrimary,
                                        fontSize = N4TokensGen.TextBase,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f, fill = false),
                                    )
                                    if (isDefault) {
                                        DesignStatusPill(
                                            text = stringResource(R.string.terminal_shell_default_badge),
                                            foregroundColor = n4.success,
                                            backgroundColor = n4.successSoft,
                                            dot = false,
                                        )
                                    }
                                }
                                if (profile.path.isNotBlank()) {
                                    Text(
                                        text = profile.path,
                                        color = n4.textMuted,
                                        fontSize = N4TokensGen.TextXs,
                                        fontFamily = FontFamily.Monospace,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                            if (canManageShells && !isDefault) {
                                Box(
                                    modifier = Modifier
                                        .defaultMinSize(minHeight = 32.dp)
                                        .clip(btnShape)
                                        .background(n4.grooveStart, btnShape)
                                        .border(1.dp, n4.divider, btnShape)
                                        .clickable(role = Role.Button) { onSetDefaultShell(profile.id) }
                                        .padding(horizontal = 8.dp, vertical = 5.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = stringResource(R.string.terminal_shell_set_default),
                                        color = n4.focusRing,
                                        fontSize = N4TokensGen.TextXs,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                    )
                                }
                            }
                            if (isActive) {
                                Icon(
                                    imageVector = Icons.Outlined.Check,
                                    contentDescription = null,
                                    tint = n4.focusRing,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        }
                    }
                }
            }
            Spacer(Modifier.height(N4TokensGen.SpaceS4))
        }
    }
}
