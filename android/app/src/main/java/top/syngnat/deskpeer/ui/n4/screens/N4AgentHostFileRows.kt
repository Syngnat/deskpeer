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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.InsertDriveFile
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.ChevronRight
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material3.CircularProgressIndicator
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
import top.syngnat.deskpeer.core.model.AgentHostEntry
import top.syngnat.deskpeer.core.model.AgentHostRoot
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4HostFileRootsBar(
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
internal fun N4HostFileEntryRow(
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
internal fun formatHostRootLabel(root: AgentHostRoot): String = when (root.id.trim().lowercase()) {
    "workspace" -> stringResource(R.string.agent_host_root_workspace)
    "all_disks" -> stringResource(R.string.agent_host_root_all_disks)
    "desktop" -> stringResource(R.string.agent_host_root_desktop)
    "downloads" -> stringResource(R.string.agent_host_root_downloads)
    "documents" -> stringResource(R.string.agent_host_root_documents)
    "pictures" -> stringResource(R.string.agent_host_root_pictures)
    "home" -> stringResource(R.string.agent_host_root_home)
    else -> root.label.ifBlank { root.path }
}
