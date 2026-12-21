package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.InsertDriveFile
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.ChevronRight
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentHostEntry
import top.syngnat.deskpeer.core.model.AgentHostRoot
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun N4AgentHostFileSheet(
    state: AgentSessionState,
    onBrowse: (path: String?, allDisks: Boolean) -> Unit,
    onAttach: (AgentHostEntry) -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    var query by remember(state.hostBrowsePath) { mutableStateOf("") }
    val hasAllDisks = remember(state.hostBrowseRoots) {
        state.hostBrowseRoots.any { it.kind == "all" || it.id == "all_disks" }
    }
    val canGoUp = state.hostBrowsePath.isNotBlank() && (state.hostBrowseParent.isNotBlank() || hasAllDisks)
    val attachedPaths = remember(state.pendingAttachments) {
        state.pendingAttachments.filter { it.hostPath.isNotBlank() && it.ready && it.error.isNullOrBlank() }.map { it.hostPath }.toSet()
    }
    val attachingPaths = remember(state.pendingAttachments) {
        state.pendingAttachments.filter { it.hostPath.isNotBlank() && it.uploading }.map { it.hostPath }.toSet()
    }
    val filteredEntries = remember(state.hostBrowseEntries, query) {
        val q = query.trim()
        if (q.isEmpty()) state.hostBrowseEntries else state.hostBrowseEntries.filter { it.name.contains(q, ignoreCase = true) }
    }
    val cardShape = RoundedCornerShape(N4TokensGen.RadiusSm)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = n4.heroStart,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = N4TokensGen.SpaceS4, vertical = N4TokensGen.SpaceS2),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(Icons.Outlined.Computer, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(18.dp))
                Text(
                    text = stringResource(R.string.agent_host_files_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextLg,
                    fontWeight = FontWeight.Bold,
                    modifier = Modifier.weight(1f),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Box(
                    modifier = Modifier
                        .size(34.dp)
                        .clip(cardShape)
                        .background(n4.stageRaised, cardShape)
                        .border(1.dp, n4.stageBorder, cardShape)
                        .clickable(role = Role.Button) {
                            onBrowse(state.hostBrowsePath.ifBlank { null }, state.hostBrowsePath.isBlank())
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(Icons.Outlined.Refresh, contentDescription = stringResource(R.string.agent_host_files_refresh), tint = n4.textPrimary, modifier = Modifier.size(16.dp))
                }
                Box(
                    modifier = Modifier
                        .clip(cardShape)
                        .background(n4.stageAccent, cardShape)
                        .clickable(role = Role.Button, onClick = onDismiss)
                        .padding(horizontal = 12.dp, vertical = 7.dp),
                ) {
                    Text(
                        text = stringResource(R.string.agent_host_files_done),
                        color = n4.stageAccentText,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }

            if (state.hostBrowseRoots.isNotEmpty()) {
                N4HostFileRootsBar(
                    roots = state.hostBrowseRoots,
                    currentPath = state.hostBrowsePath,
                    onBrowse = onBrowse,
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(34.dp)
                        .clip(cardShape)
                        .background(n4.stageRaised, cardShape)
                        .border(1.dp, n4.stageBorder, cardShape)
                        .clickable(enabled = canGoUp, role = Role.Button) {
                            if (state.hostBrowseParent.isNotBlank()) {
                                onBrowse(state.hostBrowseParent, false)
                            } else {
                                onBrowse(null, true)
                            }
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.ArrowUpward,
                        contentDescription = stringResource(R.string.agent_host_files_parent),
                        tint = if (canGoUp) n4.textPrimary else n4.stageMuted,
                        modifier = Modifier.size(16.dp),
                    )
                }
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .clip(cardShape)
                        .background(n4.stageRaised, cardShape)
                        .border(1.dp, n4.stageBorder, cardShape)
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(Icons.Outlined.Folder, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(14.dp))
                    Text(
                        text = state.hostBrowsePath.ifBlank { stringResource(R.string.agent_host_root_all_disks) },
                        color = n4.textPrimary,
                        fontSize = N4TokensGen.TextXs,
                        fontFamily = FontFamily.Monospace,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(cardShape)
                    .background(n4.stageRaised, cardShape)
                    .border(1.dp, n4.stageBorder, cardShape)
                    .padding(horizontal = 10.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(Icons.Outlined.Search, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(16.dp))
                Box(modifier = Modifier.weight(1f)) {
                    if (query.isEmpty()) {
                        Text(
                            text = stringResource(R.string.agent_host_files_filter_placeholder),
                            color = n4.stageMuted,
                            fontSize = N4TokensGen.TextSm,
                        )
                    }
                    BasicTextField(
                        value = query,
                        onValueChange = { query = it },
                        singleLine = true,
                        textStyle = TextStyle(color = n4.textPrimary, fontSize = N4TokensGen.TextSm),
                        cursorBrush = SolidColor(n4.stageAccent),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }

            state.hostBrowseError?.takeIf { it.isNotBlank() }?.let { err ->
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(cardShape)
                        .background(n4.stageDanger.copy(alpha = 0.14f), cardShape)
                        .border(1.dp, n4.stageDanger, cardShape)
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(Icons.Outlined.ErrorOutline, contentDescription = null, tint = n4.stageDanger, modifier = Modifier.size(16.dp))
                    Text(text = err, color = n4.stageDanger, fontSize = N4TokensGen.TextXs)
                }
            }

            when {
                state.hostBrowseLoading && state.hostBrowseEntries.isEmpty() -> {
                    Box(modifier = Modifier.fillMaxWidth().padding(vertical = 32.dp), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(modifier = Modifier.size(24.dp), strokeWidth = 2.dp, color = n4.stageAccent)
                    }
                }
                filteredEntries.isEmpty() -> {
                    Text(
                        text = stringResource(if (query.isBlank()) R.string.agent_host_files_empty else R.string.agent_host_files_no_match),
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextSm,
                        modifier = Modifier.padding(vertical = 20.dp),
                    )
                }
                else -> {
                    LazyColumn(
                        modifier = Modifier.fillMaxWidth().heightIn(max = 380.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        items(filteredEntries, key = { it.path }) { entry ->
                            N4HostFileEntryRow(
                                entry = entry,
                                isAttached = entry.path in attachedPaths,
                                isAttaching = entry.path in attachingPaths,
                                onClick = {
                                    if (entry.isDir) onBrowse(entry.path, false) else onAttach(entry)
                                },
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun N4HostFileRootsBar(
    roots: List<AgentHostRoot>,
    currentPath: String,
    onBrowse: (path: String?, allDisks: Boolean) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusPill)
    Row(
        modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        roots.forEach { root ->
            val isAll = root.kind == "all" || root.id == "all_disks"
            val active = (isAll && currentPath.isBlank()) ||
                (!isAll && root.path.isNotBlank() && root.path.equals(currentPath, ignoreCase = true))
            val label = formatHostRootLabel(root)
            Box(
                modifier = Modifier
                    .clip(chipShape)
                    .background(if (active) n4.stageAccent else n4.stageRaised, chipShape)
                    .border(1.dp, if (active) n4.stageAccent else n4.stageBorder, chipShape)
                    .clickable(role = Role.Button) { onBrowse(root.path.ifBlank { null }, isAll) }
                    .padding(horizontal = 10.dp, vertical = 6.dp),
            ) {
                Text(
                    text = label,
                    color = if (active) n4.stageAccentText else n4.textPrimary,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
private fun N4HostFileEntryRow(
    entry: AgentHostEntry,
    isAttached: Boolean,
    isAttaching: Boolean,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val rowShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val icon = when {
        entry.isDir -> Icons.Outlined.Folder
        entry.isImage -> Icons.Outlined.Image
        else -> Icons.AutoMirrored.Outlined.InsertDriveFile
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(rowShape)
            .background(n4.stageRaised, rowShape)
            .border(1.dp, if (isAttached) n4.stageAccent else n4.stageBorder, rowShape)
            .clickable(enabled = entry.isDir || (!isAttached && !isAttaching), role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(icon, contentDescription = null, tint = if (entry.isDir) n4.stageAccent else n4.stageMuted, modifier = Modifier.size(18.dp))
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = entry.name,
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextSm,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (!entry.isDir && entry.size > 0L) {
                Text(
                    text = formatCompactFileSize(entry.size),
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                )
            }
        }
        when {
            entry.isDir -> Icon(Icons.Outlined.ChevronRight, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(18.dp))
            isAttached -> Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                Icon(Icons.Outlined.CheckCircle, contentDescription = null, tint = n4.success, modifier = Modifier.size(15.dp))
                Text(stringResource(R.string.agent_host_files_attached), color = n4.success, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
            }
            isAttaching -> CircularProgressIndicator(modifier = Modifier.size(15.dp), strokeWidth = 1.8.dp, color = n4.stageAccent)
            else -> DesignStatusPill(
                text = stringResource(R.string.agent_host_files_attach_action),
                foregroundColor = n4.stageAccent,
                backgroundColor = n4.stageAccent.copy(alpha = 0.14f),
                dot = false,
            )
        }
    }
}

@Composable
private fun formatHostRootLabel(root: AgentHostRoot): String = when (root.id.trim().lowercase()) {
    "workspace" -> stringResource(R.string.agent_host_root_workspace)
    "all_disks" -> stringResource(R.string.agent_host_root_all_disks)
    "desktop" -> stringResource(R.string.agent_host_root_desktop)
    "downloads" -> stringResource(R.string.agent_host_root_downloads)
    "documents" -> stringResource(R.string.agent_host_root_documents)
    "pictures" -> stringResource(R.string.agent_host_root_pictures)
    "home" -> stringResource(R.string.agent_host_root_home)
    else -> root.label.ifBlank { root.path }
}
