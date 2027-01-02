package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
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
import top.syngnat.deskpeer.core.model.AgentGitFileDiff
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

internal const val DEFAULT_DIFF_FILE_LINE_CAP = 200

internal sealed interface N4VirtualDiffRow {
    val key: String
    val contentType: String

    data class FileHeader(
        val file: AgentGitFileDiff,
        val expanded: Boolean,
        val isStaged: Boolean,
        val totalLines: Int,
    ) : N4VirtualDiffRow {
        override val key: String = "hdr:${file.path}"
        override val contentType: String = "file_header"
    }

    data class BinaryNotice(val filePath: String) : N4VirtualDiffRow {
        override val key: String = "bin:$filePath"
        override val contentType: String = "notice"
    }

    data class HunkHeader(
        val filePath: String,
        val hunkIndex: Int,
        val header: String,
    ) : N4VirtualDiffRow {
        override val key: String = "hunk:$filePath:$hunkIndex"
        override val contentType: String = "hunk_header"
    }

    data class DiffLine(
        val filePath: String,
        val hunkIndex: Int,
        val lineIndex: Int,
        val text: String,
    ) : N4VirtualDiffRow {
        override val key: String = "line:$filePath:$hunkIndex:$lineIndex"
        override val contentType: String = "diff_line"
    }

    data class ShowAllLinesToggle(
        val filePath: String,
        val totalLines: Int,
    ) : N4VirtualDiffRow {
        override val key: String = "more:$filePath"
        override val contentType: String = "show_all"
    }
}

internal fun buildVirtualDiffRows(
    files: List<AgentGitFileDiff>,
    expandedFiles: Set<String>,
    showAllLinesFiles: Set<String>,
    stagedFiles: Set<String> = emptySet(),
    lineCap: Int = DEFAULT_DIFF_FILE_LINE_CAP,
): List<N4VirtualDiffRow> {
    if (files.isEmpty()) return emptyList()
    val effectiveCap = lineCap.coerceAtLeast(1)
    val rows = ArrayList<N4VirtualDiffRow>(files.size * 8)
    for (file in files) {
        val totalLines = file.hunks.sumOf { it.lines.size }
        val expanded = expandedFiles.contains(file.path)
        val isStaged = stagedFiles.contains(file.path)
        rows += N4VirtualDiffRow.FileHeader(
            file = file,
            expanded = expanded,
            isStaged = isStaged,
            totalLines = totalLines,
        )
        if (!expanded) continue
        if (file.binary) {
            rows += N4VirtualDiffRow.BinaryNotice(file.path)
            continue
        }
        val showAll = showAllLinesFiles.contains(file.path) || totalLines <= effectiveCap
        var emittedLines = 0
        for ((hunkIdx, hunk) in file.hunks.withIndex()) {
            if (!showAll && emittedLines >= effectiveCap) break
            if (hunk.header.isNotBlank()) {
                rows += N4VirtualDiffRow.HunkHeader(file.path, hunkIdx, hunk.header)
            }
            for ((lineIdx, line) in hunk.lines.withIndex()) {
                if (!showAll && emittedLines >= effectiveCap) break
                rows += N4VirtualDiffRow.DiffLine(file.path, hunkIdx, lineIdx, line)
                emittedLines++
            }
        }
        if (!showAll && totalLines > emittedLines) {
            rows += N4VirtualDiffRow.ShowAllLinesToggle(file.path, totalLines)
        }
    }
    return rows
}

@Composable
internal fun N4AgentDiffFileHeaderRow(
    row: N4VirtualDiffRow.FileHeader,
    reverting: Boolean,
    armedRevert: Boolean,
    gitBusy: Boolean,
    onToggleExpand: () -> Unit,
    onOpenFile: () -> Unit,
    onToggleStage: () -> Unit,
    onTapRevert: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val file = row.file
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusXs)
    val statusColor = when (file.status.uppercase()) {
        "A", "?" -> n4.success
        "D" -> n4.stageDanger
        else -> n4.warning
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .clickable(role = Role.Button, onClick = onToggleExpand)
            .padding(horizontal = 8.dp, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(
            imageVector = if (row.expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
            contentDescription = null,
            tint = n4.stageMuted,
            modifier = Modifier.size(15.dp),
        )
        DesignStatusPill(
            text = file.status.ifBlank { "M" },
            foregroundColor = statusColor,
            backgroundColor = statusColor.copy(alpha = 0.16f),
            dot = false,
        )
        Text(
            text = file.path,
            color = n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontFamily = FontFamily.Monospace,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Text(
            text = "+${file.additions} -${file.deletions}",
            color = n4.stageMuted,
            fontSize = N4TokensGen.TextXs,
            fontFamily = FontFamily.Monospace,
        )
        Icon(
            imageVector = Icons.Outlined.Description,
            contentDescription = stringResource(R.string.agent_diff_open_desc),
            tint = n4.stageAccent,
            modifier = Modifier
                .size(17.dp)
                .clickable(role = Role.Button, onClick = onOpenFile),
        )
        Text(
            text = stringResource(if (row.isStaged) R.string.agent_git_unstage_file else R.string.agent_git_stage_file),
            color = n4.stageAccent,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.Medium,
            modifier = Modifier
                .clip(chipShape)
                .background(n4.stageAccent.copy(alpha = 0.14f), chipShape)
                .clickable(enabled = !gitBusy, role = Role.Button, onClick = onToggleStage)
                .padding(horizontal = 6.dp, vertical = 3.dp),
        )
        val revertRes = when {
            reverting -> R.string.agent_diff_reverting
            armedRevert -> R.string.agent_confirm_tap_again
            else -> R.string.agent_diff_revert
        }
        Text(
            text = stringResource(revertRes),
            color = n4.stageDanger,
            fontSize = N4TokensGen.TextXs,
            fontWeight = if (armedRevert) FontWeight.Bold else FontWeight.Medium,
            modifier = Modifier
                .clip(chipShape)
                .background(n4.stageDanger.copy(alpha = if (armedRevert) 0.24f else 0.14f), chipShape)
                .clickable(enabled = !reverting && !gitBusy, role = Role.Button, onClick = onTapRevert)
                .padding(horizontal = 6.dp, vertical = 3.dp),
        )
    }
}

@Composable
internal fun N4AgentDiffCodeLineRow(
    text: String,
    isHunkHeader: Boolean = false,
) {
    val n4 = LocalN4Palette.current
    val bg = when {
        isHunkHeader -> n4.stageSurface
        text.startsWith("+") -> n4.success.copy(alpha = 0.16f)
        text.startsWith("-") -> n4.stageDanger.copy(alpha = 0.16f)
        else -> n4.stageBg
    }
    val fg = when {
        isHunkHeader -> n4.stageAccent
        text.startsWith("+") -> n4.success
        text.startsWith("-") -> n4.stageDanger
        else -> n4.stageText
    }
    Text(
        text = text,
        color = fg,
        fontSize = N4TokensGen.TextXs,
        fontFamily = FontFamily.Monospace,
        lineHeight = 16.sp,
        maxLines = 1,
        softWrap = false,
        modifier = Modifier
            .fillMaxWidth()
            .background(bg)
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = 8.dp, vertical = if (isHunkHeader) 3.dp else 1.dp),
    )
}
