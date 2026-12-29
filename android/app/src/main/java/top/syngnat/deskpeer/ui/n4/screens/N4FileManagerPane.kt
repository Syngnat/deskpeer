package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.DriveFileRenameOutline
import androidx.compose.material.icons.outlined.FileDownload
import androidx.compose.material.icons.outlined.FileOpen
import androidx.compose.material.icons.outlined.FileUpload
import androidx.compose.material.icons.outlined.PhotoLibrary
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Smartphone
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.FsEntry
import top.syngnat.deskpeer.core.session.FilePaneState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4FileManagerPane(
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
    val n4 = LocalN4Palette.current
    val paneInteractive = channelReady && permissionGranted
    val visibleEntries = pane.filteredEntries
    val selectedCount = pane.selectedPaths.size
    val allSelected = visibleEntries.isNotEmpty() && visibleEntries.all { it.path in pane.selectedPaths }
    val selectedSingle = if (selectedCount == 1) {
        pane.entries.firstOrNull { it.path == pane.selectedPaths.first() }
    } else {
        null
    }

    BoxWithConstraints(
        modifier = modifier
            .fillMaxSize()
            .background(n4.canvasBg),
    ) {
        val showModified = maxWidth >= 420.dp
        Column(modifier = Modifier.fillMaxSize()) {
        // Header + Primary Transfer Button
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(n4.heroStart)
                .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            Icon(
                imageVector = if (isRemote) Icons.Outlined.Computer else Icons.Outlined.Smartphone,
                contentDescription = null,
                tint = n4.textSecondary,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = title,
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextBase,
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
            N4PaneActionButton(
                label = transferLabel,
                icon = if (isRemote) Icons.Outlined.FileDownload else Icons.Outlined.FileUpload,
                enabled = transferEnabled && permissionGranted && selectedCount > 0,
                emphasized = transferEnabled && permissionGranted && selectedCount > 0,
                onClick = onPrimaryTransfer,
            )
        }

        // Action Bar (Pick system files, New, Rename, Delete, Refresh)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(n4.heroStart)
                .horizontalScroll(rememberScrollState())
                .padding(start = N4TokensGen.SpaceS3, end = N4TokensGen.SpaceS3, bottom = N4TokensGen.SpaceS2),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (onPickMedia != null) {
                N4PaneActionButton(
                    label = stringResource(R.string.files_action_pick_media_short),
                    icon = Icons.Outlined.PhotoLibrary,
                    enabled = transferEnabled,
                    onClick = onPickMedia,
                )
            }
            if (onPickSystemFiles != null) {
                N4PaneActionButton(
                    label = stringResource(R.string.files_action_pick_system_short),
                    icon = Icons.Outlined.FileOpen,
                    enabled = transferEnabled,
                    onClick = onPickSystemFiles,
                )
            }
            N4PaneActionButton(
                label = stringResource(R.string.files_action_new_folder),
                icon = Icons.Outlined.CreateNewFolder,
                enabled = paneInteractive && pane.currentPath.isNotEmpty(),
                onClick = onNewFolder,
            )
            N4PaneActionButton(
                label = stringResource(R.string.files_action_rename),
                icon = Icons.Outlined.DriveFileRenameOutline,
                enabled = paneInteractive && selectedSingle != null,
                onClick = { selectedSingle?.let(onRename) },
            )
            N4PaneActionButton(
                label = stringResource(R.string.files_action_delete),
                icon = Icons.Outlined.DeleteOutline,
                enabled = paneInteractive && selectedCount > 0,
                danger = paneInteractive && selectedCount > 0,
                onClick = onDelete,
            )
            N4PaneActionButton(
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
                    .background(n4.raisedStart)
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = N4TokensGen.SpaceS3, vertical = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                pane.roots.forEach { root ->
                    val active = pane.currentPath == root.path
                    val shape = RoundedCornerShape(N4TokensGen.RadiusPill)
                    Text(
                        text = n4LocalizedRootLabel(root),
                        color = if (!paneInteractive) n4.textMuted else if (active) n4.textPrimary else n4.textSecondary,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        modifier = Modifier
                            .clip(shape)
                            .background(if (active && paneInteractive) n4.thumbStart else n4.grooveStart, shape)
                            .border(1.dp, if (active && paneInteractive) n4.focusRing else n4.divider, shape)
                            .clickable(enabled = paneInteractive, role = Role.Tab) { onNavigate(root.path) }
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                    )
                }
            }
        }

        // Up + Breadcrumbs + Filter
        N4PaneNavBar(
            currentPath = pane.currentPath,
            breadcrumbs = pane.breadcrumbs,
            filterQuery = pane.filterQuery,
            enabled = paneInteractive,
            onNavigate = onNavigate,
            onNavigateUp = onNavigateUp,
            onFilterChange = onFilterChange,
        )

        // Scoped Storage friendly CTA (Local pane when shared storage is restricted)
        if (!isRemote && !pane.hasSharedStorageAccess && onPickSystemFiles != null) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(n4.warningSoft)
                    .padding(horizontal = N4TokensGen.SpaceS3, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
            ) {
                Text(
                    text = stringResource(R.string.files_scoped_storage_hint),
                    color = n4.warning,
                    fontSize = N4TokensGen.TextXs,
                    modifier = Modifier.weight(1f),
                )
                N4PaneActionButton(
                    label = stringResource(R.string.files_action_pick_system),
                    icon = Icons.Outlined.FileUpload,
                    enabled = transferEnabled,
                    emphasized = transferEnabled,
                    onClick = onPickSystemFiles,
                )
            }
        }

        HorizontalDivider(color = n4.divider, thickness = 1.dp)
        N4PaneTableHeader(
            allSelected = allSelected,
            hasEntries = visibleEntries.isNotEmpty() && paneInteractive,
            showModified = showModified,
            onToggleSelectAll = onToggleSelectAll,
        )
        HorizontalDivider(color = n4.divider, thickness = 1.dp)

        // Entries Body
        Box(modifier = Modifier.fillMaxWidth().weight(1f)) {
            when {
                isRemote && !permissionGranted -> N4PaneStatusMessage(stringResource(R.string.files_permission_disabled), isError = true)
                isRemote && !channelReady -> N4PaneStatusMessage(stringResource(R.string.files_connecting_channel), loading = true)
                pane.loading -> N4PaneStatusMessage(
                    stringResource(if (isRemote) R.string.files_loading_remote else R.string.files_loading_local),
                    loading = true,
                )
                !pane.error.isNullOrBlank() -> N4PaneStatusMessage(pane.error, isError = true)
                visibleEntries.isEmpty() -> N4PaneStatusMessage(
                    stringResource(if (pane.filterQuery.isNotBlank()) R.string.files_empty_filter else R.string.files_empty_folder),
                )
                else -> LazyColumn(modifier = Modifier.fillMaxSize()) {
                    items(visibleEntries, key = { it.path }) { entry ->
                        N4FileEntryRow(
                            entry = entry,
                            selected = entry.path in pane.selectedPaths,
                            showModified = showModified,
                            onToggleSelect = { onToggleSelect(entry.path) },
                            onActivate = {
                                if (entry.isDir) onNavigate(entry.path) else onToggleSelect(entry.path)
                            },
                        )
                        HorizontalDivider(color = n4.divider.copy(alpha = 0.55f), thickness = 1.dp)
                    }
                }
            }
        }
        }
    }
}
