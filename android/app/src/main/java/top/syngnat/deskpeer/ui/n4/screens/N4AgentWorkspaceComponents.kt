package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AddCircleOutline
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.FolderSpecial
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentDiscoveredWorkspace
import top.syngnat.deskpeer.core.session.shortPathLabel
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
internal fun N4ManualAddRootCard(
    addingRootPath: String?,
    error: String?,
    onAddRoot: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    var manualPath by rememberSaveable { mutableStateOf("") }
    var lastSubmitted by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(addingRootPath, error) {
        if (addingRootPath == null && lastSubmitted != null && error == null) {
            manualPath = ""
            lastSubmitted = null
        }
    }

    val trimmed = manualPath.trim()
    val busy = addingRootPath != null
    val canSubmit = trimmed.isNotEmpty() && !busy
    val cardShape = RoundedCornerShape(N4TokensGen.RadiusMd)
    val inputShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val btnShape = RoundedCornerShape(N4TokensGen.RadiusSm)

    fun submit() {
        if (!canSubmit) return
        lastSubmitted = trimmed
        onAddRoot(trimmed)
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(cardShape)
            .background(n4.raisedStart, cardShape)
            .border(1.dp, n4.divider, cardShape)
            .padding(N4TokensGen.SpaceS3),
        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        Text(
            text = stringResource(R.string.agent_workspace_add_root_title),
            color = n4.textMuted,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
        )
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = 38.dp)
                    .clip(inputShape)
                    .background(n4.grooveStart, inputShape)
                    .border(1.dp, n4.divider, inputShape)
                    .padding(horizontal = 10.dp, vertical = 9.dp),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (manualPath.isEmpty()) {
                    Text(
                        text = stringResource(R.string.agent_workspace_add_root_placeholder),
                        color = n4.textMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontFamily = FontFamily.Monospace,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                BasicTextField(
                    value = manualPath,
                    onValueChange = { manualPath = it },
                    enabled = !busy,
                    singleLine = true,
                    textStyle = TextStyle(
                        color = n4.textPrimary,
                        fontSize = N4TokensGen.TextXs,
                        fontFamily = FontFamily.Monospace,
                    ),
                    cursorBrush = SolidColor(n4.focusRing),
                    keyboardOptions = KeyboardOptions(
                        autoCorrectEnabled = false,
                        imeAction = ImeAction.Done,
                    ),
                    keyboardActions = KeyboardActions(onDone = { submit() }),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            Row(
                modifier = Modifier
                    .defaultMinSize(minHeight = 38.dp)
                    .clip(btnShape)
                    .background(if (canSubmit) n4.primaryStart else n4.grooveStart, btnShape)
                    .border(1.dp, if (canSubmit) n4.primaryStart else n4.divider, btnShape)
                    .clickable(enabled = canSubmit, role = Role.Button, onClick = ::submit)
                    .padding(horizontal = 10.dp, vertical = 7.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                val authorizingThis = busy && lastSubmitted != null && addingRootPath == lastSubmitted
                if (authorizingThis) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(12.dp),
                        strokeWidth = 1.8.dp,
                        color = n4.textPrimary,
                    )
                } else {
                    Icon(
                        imageVector = Icons.Outlined.AddCircleOutline,
                        contentDescription = null,
                        tint = if (canSubmit) n4.textOnPrimary else n4.textMuted,
                        modifier = Modifier.size(14.dp),
                    )
                }
                Text(
                    text = stringResource(
                        if (authorizingThis) R.string.agent_workspace_authorizing else R.string.agent_workspace_authorize_use,
                    ),
                    color = if (canSubmit) n4.textOnPrimary else n4.textMuted,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
internal fun N4DiscoveredWorkspaceRow(
    workspace: AgentDiscoveredWorkspace,
    selected: Boolean,
    canManageRoots: Boolean,
    authorizing: Boolean,
    anyAuthorizing: Boolean,
    onSelect: () -> Unit,
    onAuthorize: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val rowShape = RoundedCornerShape(N4TokensGen.RadiusMd)
    val btnShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(rowShape)
            .background(if (selected) n4.grooveStart else n4.raisedStart, rowShape)
            .border(1.dp, if (selected) n4.focusRing else n4.divider, rowShape)
            .clickable(enabled = workspace.allowed, role = Role.Button, onClick = onSelect)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(
            imageVector = Icons.Outlined.FolderSpecial,
            contentDescription = null,
            tint = if (workspace.allowed) n4.focusRing else n4.warning,
            modifier = Modifier.size(18.dp),
        )
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = shortPathLabel(workspace.path),
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextSm,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = workspace.path,
                color = n4.textMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (workspace.agentIds.isNotEmpty() || workspace.sessionCount > 0) {
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (workspace.agentIds.isNotEmpty()) {
                        DesignStatusPill(
                            text = workspace.agentIds.joinToString(", "),
                            foregroundColor = n4.textSecondary,
                            backgroundColor = n4.grooveStart,
                            dot = false,
                        )
                    }
                    if (workspace.sessionCount > 0) {
                        DesignStatusPill(
                            text = stringResource(R.string.agent_workspace_sessions_count, workspace.sessionCount),
                            foregroundColor = n4.textSecondary,
                            backgroundColor = n4.grooveStart,
                            dot = false,
                        )
                    }
                }
            }
        }
        when {
            workspace.allowed && selected -> {
                Icon(Icons.Outlined.Check, contentDescription = null, tint = n4.focusRing, modifier = Modifier.size(18.dp))
            }
            workspace.allowed -> {
                Text(
                    text = stringResource(R.string.agent_workspace_select),
                    color = n4.focusRing,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            canManageRoots -> {
                Row(
                    modifier = Modifier
                        .defaultMinSize(minHeight = 36.dp)
                        .clip(btnShape)
                        .background(n4.primaryStart, btnShape)
                        .clickable(enabled = !anyAuthorizing, role = Role.Button, onClick = onAuthorize)
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    if (authorizing) {
                        CircularProgressIndicator(modifier = Modifier.size(12.dp), strokeWidth = 1.8.dp, color = n4.textOnPrimary)
                    } else {
                        Icon(Icons.Outlined.AddCircleOutline, contentDescription = null, tint = n4.textOnPrimary, modifier = Modifier.size(14.dp))
                    }
                    Text(
                        text = stringResource(
                            if (authorizing) R.string.agent_workspace_authorizing else R.string.agent_workspace_authorize_use,
                        ),
                        color = n4.textOnPrimary,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
    }
}
