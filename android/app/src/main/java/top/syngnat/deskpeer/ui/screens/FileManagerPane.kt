package top.syngnat.deskpeer.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.InsertDriveFile
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.CheckBox
import androidx.compose.material.icons.outlined.CheckBoxOutlineBlank
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.DriveFileRenameOutline
import androidx.compose.material.icons.outlined.FileDownload
import androidx.compose.material.icons.outlined.FileOpen
import androidx.compose.material.icons.outlined.FileUpload
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.PhotoLibrary
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Smartphone
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FsEntry
import top.syngnat.deskpeer.core.session.FilePaneState
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
internal fun ClassicFileManagerPane(
    isRemote: Boolean,
    title: String,
    pane: FilePaneState,
    transferEnabled: Boolean,
    channelReady: Boolean,
    permissionGranted: Boolean,
    onNavigate: (String) -> Unit,
    onNavigateUp: () -> Unit,
    onRefresh: () -> Unit,
    onFilterChange: (String) -> Unit,
    onToggleSelect: (String) -> Unit,
    onToggleSelectAll: () -> Unit,
    onPrimaryTransfer: () -> Unit,
    onNewFolder: () -> Unit,
    onRename: (FsEntry) -> Unit,
    onDelete: () -> Unit,
    modifier: Modifier = Modifier,
    onPickSystemFiles: (() -> Unit)? = null,
    onPickMedia: (() -> Unit)? = null,
) {
    val p = LocalDeskPeerPalette.current
    val paneInteractive = channelReady && permissionGranted
    val visibleEntries = pane.filteredEntries
    val selectedCount = pane.selectedPaths.size
    val allSelected = visibleEntries.isNotEmpty() && visibleEntries.all { it.path in pane.selectedPaths }
    val selectedSingle = if (selectedCount == 1) {
        pane.entries.firstOrNull { it.path == pane.selectedPaths.first() }
    } else {
        null
    }

    BoxWithConstraints(modifier = modifier.fillMaxSize().background(p.bg)) {
        val showModified = maxWidth >= 420.dp
        Column(modifier = Modifier.fillMaxSize()) {
        // Header + Primary Transfer Button
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(p.surface)
                .padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = if (isRemote) Icons.Outlined.Computer else Icons.Outlined.Smartphone,
                contentDescription = null,
                tint = p.accent,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = title,
                color = p.textPrimary,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            val transferLabel = when {
                isRemote && selectedCount > 0 -> stringResource(R.string.files_action_download_count, selectedCount)
                isRemote -> stringResource(R.string.files_action_download)
                selectedCount > 0 -> stringResource(R.string.files_action_upload_count, selectedCount)
                else -> stringResource(R.string.files_action_upload)
            }
            ClassicPaneActionBtn(
                label = transferLabel,
                icon = if (isRemote) Icons.Outlined.FileDownload else Icons.Outlined.FileUpload,
                enabled = transferEnabled && permissionGranted && selectedCount > 0,
                emphasized = transferEnabled && permissionGranted && selectedCount > 0,
                onClick = onPrimaryTransfer,
            )
        }

        // Action Bar
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(p.surface)
                .horizontalScroll(rememberScrollState())
                .padding(start = 12.dp, end = 12.dp, bottom = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (onPickMedia != null) {
                ClassicPaneActionBtn(
                    label = stringResource(R.string.files_action_pick_media_short),
                    icon = Icons.Outlined.PhotoLibrary,
                    enabled = transferEnabled,
                    onClick = onPickMedia,
                )
            }
            if (onPickSystemFiles != null) {
                ClassicPaneActionBtn(
                    label = stringResource(R.string.files_action_pick_system_short),
                    icon = Icons.Outlined.FileOpen,
                    enabled = transferEnabled,
                    onClick = onPickSystemFiles,
                )
            }
            ClassicPaneActionBtn(
                label = stringResource(R.string.files_action_new_folder),
                icon = Icons.Outlined.CreateNewFolder,
                enabled = paneInteractive && pane.currentPath.isNotEmpty(),
                onClick = onNewFolder,
            )
            ClassicPaneActionBtn(
                label = stringResource(R.string.files_action_rename),
                icon = Icons.Outlined.DriveFileRenameOutline,
                enabled = paneInteractive && selectedSingle != null,
                onClick = { selectedSingle?.let(onRename) },
            )
            ClassicPaneActionBtn(
                label = stringResource(R.string.files_action_delete),
                icon = Icons.Outlined.DeleteOutline,
                enabled = paneInteractive && selectedCount > 0,
                danger = paneInteractive && selectedCount > 0,
                onClick = onDelete,
            )
            ClassicPaneActionBtn(
                label = stringResource(R.string.files_action_refresh),
                icon = Icons.Outlined.Refresh,
                enabled = paneInteractive,
                onClick = onRefresh,
            )
        }

        // Quick-Access Root Pills
        if (pane.roots.isNotEmpty()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(p.surfaceAlt)
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 12.dp, vertical = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                pane.roots.forEach { root ->
                    val active = pane.currentPath == root.path
                    Text(
                        text = classicLocalizedRootLabel(root),
                        color = if (!paneInteractive) p.textMuted else if (active) p.accent else p.textSecondary,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(if (active && paneInteractive) p.accentSoft else p.surface)
                            .border(1.dp, if (active && paneInteractive) p.accentBorder else p.border, CircleShape)
                            .clickable(enabled = paneInteractive, role = Role.Tab) { onNavigate(root.path) }
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                    )
                }
            }
        }

        // Up + Breadcrumbs + Filter Row
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(p.surfaceAlt)
                .padding(start = 12.dp, end = 12.dp, bottom = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            val boxShape = RoundedCornerShape(10.dp)
            val canUp = paneInteractive && pane.currentPath.isNotEmpty()
            Row(
                modifier = Modifier
                    .clip(boxShape)
                    .background(p.surface)
                    .border(1.dp, p.border, boxShape)
                    .clickable(enabled = canUp, role = Role.Button, onClick = onNavigateUp)
                    .padding(horizontal = 8.dp, vertical = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Icon(Icons.Outlined.ArrowUpward, contentDescription = null, tint = if (canUp) p.textPrimary else p.textMuted, modifier = Modifier.size(14.dp))
                Text(stringResource(R.string.files_action_up), color = if (canUp) p.textPrimary else p.textMuted, style = MaterialTheme.typography.labelMedium)
            }
            Row(
                modifier = Modifier
                    .weight(1f)
                    .clip(boxShape)
                    .background(p.surface)
                    .border(1.dp, p.border, boxShape)
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 8.dp, vertical = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                pane.breadcrumbs.forEachIndexed { idx, crumb ->
                    if (idx > 0) {
                        Text(" › ", color = p.textMuted, style = MaterialTheme.typography.labelMedium)
                    }
                    val label = if (idx == 0 && crumb.path.isEmpty()) stringResource(R.string.files_root_all) else crumb.label
                    Text(
                        text = label,
                        color = if (!paneInteractive) p.textMuted else if (idx == pane.breadcrumbs.lastIndex) p.textPrimary else p.textSecondary,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = if (idx == pane.breadcrumbs.lastIndex) FontWeight.SemiBold else FontWeight.Normal,
                        modifier = Modifier.clickable(enabled = paneInteractive, role = Role.Button) { onNavigate(crumb.path) },
                    )
                }
            }
            Row(
                modifier = Modifier
                    .width(108.dp)
                    .clip(boxShape)
                    .background(p.surface)
                    .border(1.dp, p.border, boxShape)
                    .padding(horizontal = 6.dp, vertical = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Icon(Icons.Outlined.Search, contentDescription = null, tint = p.textMuted, modifier = Modifier.size(14.dp))
                Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                    if (pane.filterQuery.isEmpty()) {
                        Text(stringResource(R.string.files_filter_placeholder), color = p.textMuted, fontSize = 12.sp, maxLines = 1)
                    }
                    BasicTextField(
                        value = pane.filterQuery,
                        onValueChange = onFilterChange,
                        singleLine = true,
                        textStyle = TextStyle(color = p.textPrimary, fontSize = 12.sp),
                        cursorBrush = SolidColor(p.accent),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
                if (pane.filterQuery.isNotEmpty()) {
                    Icon(Icons.Outlined.Close, contentDescription = null, tint = p.textMuted, modifier = Modifier.size(14.dp).clickable { onFilterChange("") })
                }
            }
        }

        // Scoped storage hint on Android when shared storage is restricted
        if (!isRemote && !pane.hasSharedStorageAccess && onPickSystemFiles != null) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(p.warningSoft)
                    .padding(horizontal = 12.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = stringResource(R.string.files_scoped_storage_hint),
                    color = p.warning,
                    style = MaterialTheme.typography.labelMedium,
                    modifier = Modifier.weight(1f),
                )
                ClassicPaneActionBtn(
                    label = stringResource(R.string.files_action_pick_system),
                    icon = Icons.Outlined.FileUpload,
                    enabled = transferEnabled,
                    emphasized = transferEnabled,
                    onClick = onPickSystemFiles,
                )
            }
        }

        HorizontalDivider(color = p.border, thickness = 1.dp)

        // Table Header
        val selectAllDesc = stringResource(R.string.files_select_all_desc)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(p.surfaceAlt)
                .padding(horizontal = 12.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = if (allSelected) Icons.Outlined.CheckBox else Icons.Outlined.CheckBoxOutlineBlank,
                contentDescription = selectAllDesc,
                tint = if (allSelected) p.accent else p.textMuted,
                modifier = Modifier
                    .size(18.dp)
                    .clickable(enabled = visibleEntries.isNotEmpty() && paneInteractive, role = Role.Checkbox, onClick = onToggleSelectAll),
            )
            Text(stringResource(R.string.files_col_name), color = p.textMuted, style = MaterialTheme.typography.labelMedium, modifier = Modifier.weight(1f))
            Text(stringResource(R.string.files_col_size), color = p.textMuted, style = MaterialTheme.typography.labelMedium, textAlign = TextAlign.End, modifier = Modifier.width(64.dp))
            if (showModified) {
                Text(stringResource(R.string.files_col_modified), color = p.textMuted, style = MaterialTheme.typography.labelMedium, textAlign = TextAlign.End, modifier = Modifier.width(78.dp))
            }
        }
        HorizontalDivider(color = p.border, thickness = 1.dp)

        // File List Body
        Box(modifier = Modifier.fillMaxWidth().weight(1f)) {
            when {
                isRemote && !permissionGranted -> ClassicPaneStatus(stringResource(R.string.files_permission_disabled), isError = true)
                isRemote && !channelReady -> ClassicPaneStatus(stringResource(R.string.files_connecting_channel), loading = true)
                pane.loading -> ClassicPaneStatus(
                    stringResource(if (isRemote) R.string.files_loading_remote else R.string.files_loading_local),
                    loading = true,
                )
                !pane.error.isNullOrBlank() -> ClassicPaneStatus(pane.error, isError = true)
                visibleEntries.isEmpty() -> ClassicPaneStatus(
                    stringResource(if (pane.filterQuery.isNotBlank()) R.string.files_empty_filter else R.string.files_empty_folder),
                )
                else -> LazyColumn(modifier = Modifier.fillMaxSize()) {
                    items(visibleEntries, key = { it.path }) { entry ->
                        val selected = entry.path in pane.selectedPaths
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .background(if (selected) p.accentSoft else p.bg)
                                .clickable {
                                    if (entry.isDir) onNavigate(entry.path) else onToggleSelect(entry.path)
                                }
                                .padding(horizontal = 12.dp, vertical = 9.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(
                                imageVector = if (selected) Icons.Outlined.CheckBox else Icons.Outlined.CheckBoxOutlineBlank,
                                contentDescription = null,
                                tint = if (selected) p.accent else p.textMuted,
                                modifier = Modifier
                                    .size(18.dp)
                                    .clickable(role = Role.Checkbox) { onToggleSelect(entry.path) },
                            )
                            Icon(
                                imageVector = if (entry.isDir) Icons.Outlined.Folder else Icons.AutoMirrored.Outlined.InsertDriveFile,
                                contentDescription = null,
                                tint = if (entry.isDir) p.warning else p.textSecondary,
                                modifier = Modifier.size(18.dp),
                            )
                            Text(
                                text = entry.name,
                                color = p.textPrimary,
                                style = MaterialTheme.typography.bodyMedium,
                                fontWeight = if (entry.isDir) FontWeight.Medium else FontWeight.Normal,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            Text(
                                text = FileTransferPaths.formatFsSize(entry.size, entry.isDir),
                                color = p.textMuted,
                                fontFamily = FontFamily.Monospace,
                                fontSize = 12.sp,
                                textAlign = TextAlign.End,
                                maxLines = 1,
                                modifier = Modifier.width(64.dp),
                            )
                            if (showModified) {
                                Text(
                                    text = FileTransferPaths.formatFsModTime(entry.modTime),
                                    color = p.textMuted,
                                    fontFamily = FontFamily.Monospace,
                                    fontSize = 12.sp,
                                    textAlign = TextAlign.End,
                                    maxLines = 1,
                                    modifier = Modifier.width(78.dp),
                                )
                            }
                        }
                        HorizontalDivider(color = p.border.copy(alpha = 0.5f), thickness = 1.dp)
                    }
                }
            }
        }
        }
    }
}

@Composable
private fun ClassicPaneActionBtn(
    label: String,
    icon: ImageVector,
    enabled: Boolean,
    emphasized: Boolean = false,
    danger: Boolean = false,
    onClick: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val shape = RoundedCornerShape(10.dp)
    val bg = when {
        !enabled -> p.surfaceAlt
        emphasized -> p.accent
        danger -> p.dangerSoft
        else -> p.surfaceAlt
    }
    val fg = when {
        !enabled -> p.textMuted
        emphasized -> p.accentText
        danger -> p.danger
        else -> p.textPrimary
    }
    val border = when {
        !enabled -> p.border
        emphasized -> p.accent
        danger -> p.danger.copy(alpha = 0.45f)
        else -> p.border
    }
    Row(
        modifier = Modifier
            .defaultMinSize(minHeight = 32.dp)
            .clip(shape)
            .background(bg)
            .border(1.dp, border, shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 9.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Icon(icon, contentDescription = null, tint = fg, modifier = Modifier.size(14.dp))
        Text(label, color = fg, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold, maxLines = 1)
    }
}

@Composable
private fun ClassicPaneStatus(
    message: String,
    loading: Boolean = false,
    isError: Boolean = false,
) {
    val p = LocalDeskPeerPalette.current
    Column(
        modifier = Modifier.fillMaxSize().padding(24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        if (loading) {
            CircularProgressIndicator(color = p.accent, strokeWidth = 2.dp, modifier = Modifier.size(22.dp))
            Spacer(Modifier.height(10.dp))
        }
        Text(
            text = message,
            color = if (isError) p.danger else p.textMuted,
            style = MaterialTheme.typography.bodyMedium,
            textAlign = TextAlign.Center,
        )
    }
}
