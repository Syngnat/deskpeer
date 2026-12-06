package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.InsertDriveFile
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.CheckBox
import androidx.compose.material.icons.outlined.CheckBoxOutlineBlank
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FsBreadcrumb
import top.syngnat.deskpeer.core.model.FsEntry
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4PaneNavBar(
    currentPath: String,
    breadcrumbs: List<FsBreadcrumb>,
    filterQuery: String,
    enabled: Boolean = true,
    onNavigate: (String) -> Unit,
    onNavigateUp: () -> Unit,
    onFilterChange: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val upShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val canUp = enabled && currentPath.isNotEmpty()
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.raisedStart)
            .padding(start = N4TokensGen.SpaceS3, end = N4TokensGen.SpaceS3, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier
                .clip(upShape)
                .background(n4.grooveStart, upShape)
                .border(1.dp, n4.divider, upShape)
                .clickable(enabled = canUp, role = Role.Button, onClick = onNavigateUp)
                .padding(horizontal = 8.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.ArrowUpward,
                contentDescription = null,
                tint = if (canUp) n4.textPrimary else n4.textMuted,
                modifier = Modifier.size(14.dp),
            )
            Text(
                text = stringResource(R.string.files_action_up),
                color = if (canUp) n4.textPrimary else n4.textMuted,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.Medium,
            )
        }
        Row(
            modifier = Modifier
                .weight(1f)
                .clip(upShape)
                .background(n4.grooveStart, upShape)
                .border(1.dp, n4.divider, upShape)
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 8.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            breadcrumbs.forEachIndexed { idx, crumb ->
                if (idx > 0) {
                    Text(text = " › ", color = n4.textMuted, fontSize = N4TokensGen.TextXs)
                }
                val label = if (idx == 0 && crumb.path.isEmpty()) stringResource(R.string.files_root_all) else crumb.label
                Text(
                    text = label,
                    color = if (!enabled) n4.textMuted else if (idx == breadcrumbs.lastIndex) n4.textPrimary else n4.textSecondary,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = if (idx == breadcrumbs.lastIndex) FontWeight.SemiBold else FontWeight.Medium,
                    modifier = Modifier.clickable(enabled = enabled, role = Role.Button) { onNavigate(crumb.path) },
                )
            }
        }
        N4CompactFilterBox(
            value = filterQuery,
            onValueChange = onFilterChange,
            modifier = Modifier.width(108.dp),
        )
    }
}

@Composable
internal fun N4PaneTableHeader(
    allSelected: Boolean,
    hasEntries: Boolean,
    showModified: Boolean,
    onToggleSelectAll: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val selectAllDesc = stringResource(R.string.files_select_all_desc)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.grooveStart)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        Icon(
            imageVector = if (allSelected) Icons.Outlined.CheckBox else Icons.Outlined.CheckBoxOutlineBlank,
            contentDescription = selectAllDesc,
            tint = if (allSelected) n4.focusRing else n4.textMuted,
            modifier = Modifier
                .size(18.dp)
                .clickable(enabled = hasEntries, role = Role.Checkbox, onClick = onToggleSelectAll),
        )
        Text(
            text = stringResource(R.string.files_col_name),
            color = n4.textMuted,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier.weight(1f),
        )
        Text(
            text = stringResource(R.string.files_col_size),
            color = n4.textMuted,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            textAlign = TextAlign.End,
            modifier = Modifier.width(64.dp),
        )
        if (showModified) {
            Text(
                text = stringResource(R.string.files_col_modified),
                color = n4.textMuted,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
                textAlign = TextAlign.End,
                modifier = Modifier.width(78.dp),
            )
        }
    }
}

@Composable
internal fun N4FileEntryRow(
    entry: FsEntry,
    selected: Boolean,
    showModified: Boolean,
    onToggleSelect: () -> Unit,
    onActivate: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(if (selected) n4.thumbStart else n4.rowIdleStart)
            .clickable(onClick = onActivate)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        Icon(
            imageVector = if (selected) Icons.Outlined.CheckBox else Icons.Outlined.CheckBoxOutlineBlank,
            contentDescription = null,
            tint = if (selected) n4.focusRing else n4.textMuted,
            modifier = Modifier
                .size(18.dp)
                .clickable(role = Role.Checkbox, onClick = onToggleSelect),
        )
        Icon(
            imageVector = if (entry.isDir) Icons.Outlined.Folder else Icons.AutoMirrored.Outlined.InsertDriveFile,
            contentDescription = null,
            tint = if (entry.isDir) n4.warning else n4.textSecondary,
            modifier = Modifier.size(18.dp),
        )
        Text(
            text = entry.name,
            color = n4.textPrimary,
            fontSize = N4TokensGen.TextSm,
            fontWeight = if (entry.isDir) FontWeight.Medium else FontWeight.Normal,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Text(
            text = FileTransferPaths.formatFsSize(entry.size, entry.isDir),
            color = n4.textMuted,
            fontSize = N4TokensGen.TextXs,
            fontFamily = FontFamily.Monospace,
            textAlign = TextAlign.End,
            maxLines = 1,
            modifier = Modifier.width(64.dp),
        )
        if (showModified) {
            Text(
                text = FileTransferPaths.formatFsModTime(entry.modTime),
                color = n4.textMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
                textAlign = TextAlign.End,
                maxLines = 1,
                modifier = Modifier.width(78.dp),
            )
        }
    }
}

@Composable
internal fun N4PaneActionButton(
    label: String,
    icon: ImageVector,
    enabled: Boolean,
    emphasized: Boolean = false,
    danger: Boolean = false,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val bg = when {
        !enabled -> n4.grooveStart
        emphasized -> n4.primaryStart
        danger -> n4.dangerSoft
        else -> n4.keycapStart
    }
    val fg = when {
        !enabled -> n4.textMuted
        emphasized -> n4.textOnPrimary
        danger -> n4.danger
        else -> n4.textPrimary
    }
    val border = when {
        !enabled -> n4.divider
        emphasized -> n4.primaryStart
        danger -> n4.danger.copy(alpha = 0.4f)
        else -> n4.divider
    }
    Row(
        modifier = Modifier
            .defaultMinSize(minHeight = 32.dp)
            .clip(shape)
            .background(bg, shape)
            .border(1.dp, border, shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 9.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Icon(icon, contentDescription = null, tint = fg, modifier = Modifier.size(14.dp))
        Text(text = label, color = fg, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold, maxLines = 1)
    }
}

@Composable
internal fun N4CompactFilterBox(
    value: String,
    onValueChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Row(
        modifier = modifier
            .clip(shape)
            .background(n4.grooveStart, shape)
            .border(1.dp, n4.divider, shape)
            .padding(horizontal = 6.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Icon(Icons.Outlined.Search, contentDescription = null, tint = n4.textMuted, modifier = Modifier.size(14.dp))
        Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            if (value.isEmpty()) {
                Text(stringResource(R.string.files_filter_placeholder), color = n4.textMuted, fontSize = N4TokensGen.TextXs, maxLines = 1)
            }
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                singleLine = true,
                textStyle = TextStyle(color = n4.textPrimary, fontSize = N4TokensGen.TextXs),
                cursorBrush = SolidColor(n4.focusRing),
                modifier = Modifier.fillMaxWidth(),
            )
        }
        if (value.isNotEmpty()) {
            Icon(
                imageVector = Icons.Outlined.Close,
                contentDescription = null,
                tint = n4.textMuted,
                modifier = Modifier.size(14.dp).clickable { onValueChange("") },
            )
        }
    }
}

@Composable
internal fun N4PaneStatusMessage(
    message: String,
    loading: Boolean = false,
    isError: Boolean = false,
) {
    val n4 = LocalN4Palette.current
    Column(
        modifier = Modifier.fillMaxSize().padding(N4TokensGen.SpaceS5),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        if (loading) {
            CircularProgressIndicator(color = n4.focusRing, strokeWidth = 2.dp, modifier = Modifier.size(22.dp))
            Spacer(Modifier.height(N4TokensGen.SpaceS2))
        }
        Text(
            text = message,
            color = if (isError) n4.danger else n4.textMuted,
            fontSize = N4TokensGen.TextSm,
            textAlign = TextAlign.Center,
            modifier = Modifier.semantics { contentDescription = message },
        )
    }
}

@Composable
internal fun N4FileBannerRow(
    message: String,
    fg: Color,
    bg: Color,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val dismissDesc = stringResource(R.string.files_dismiss_banner_desc)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(bg)
            .clickable(role = Role.Button, onClick = onDismiss)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        Icon(Icons.Outlined.ErrorOutline, contentDescription = null, tint = fg, modifier = Modifier.size(16.dp))
        Text(text = message, color = fg, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.Medium, modifier = Modifier.weight(1f))
        Icon(Icons.Outlined.Close, contentDescription = dismissDesc, tint = n4.textMuted, modifier = Modifier.size(15.dp))
    }
}
