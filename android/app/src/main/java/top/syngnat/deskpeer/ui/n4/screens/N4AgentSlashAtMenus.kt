package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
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
import top.syngnat.deskpeer.core.model.AgentFileMatch
import top.syngnat.deskpeer.core.session.AgentSlashCommand
import top.syngnat.deskpeer.core.session.AgentSlashSuggestion
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentSlashCommandMenu(
    commands: List<AgentSlashSuggestion>,
    onSelect: (AgentSlashSuggestion) -> Unit,
) {
    if (commands.isEmpty()) return
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val badgeShape = RoundedCornerShape(N4TokensGen.RadiusPill)
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .padding(vertical = 4.dp),
    ) {
        LazyColumn(modifier = Modifier.fillMaxWidth().heightIn(max = 200.dp)) {
            items(commands, key = { "${if (it.isCli) "cli" else "dp"}:${it.command}" }) { item ->
                val desc = item.builtIn?.let { stringResource(slashCommandDescRes(it)) }
                    ?: item.description
                val badgeBg = if (item.isCli) n4.stageAccent.copy(alpha = 0.16f) else n4.stageSurface
                val badgeFg = if (item.isCli) n4.stageAccent else n4.stageMuted
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable(role = Role.Button) { onSelect(item) }
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = item.command,
                        color = n4.stageAccent,
                        fontSize = N4TokensGen.TextXs,
                        fontFamily = FontFamily.Monospace,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = desc,
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = if (item.isCli) "CLI" else "DeskPeer",
                        color = badgeFg,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.Medium,
                        modifier = Modifier
                            .clip(badgeShape)
                            .background(badgeBg, badgeShape)
                            .padding(horizontal = 6.dp, vertical = 2.dp),
                    )
                }
            }
        }
    }
}

private fun slashCommandDescRes(cmd: AgentSlashCommand): Int = when (cmd) {
    AgentSlashCommand.DIFF -> R.string.agent_slash_diff_desc
    AgentSlashCommand.TEST -> R.string.agent_slash_test_desc
    AgentSlashCommand.UNDO -> R.string.agent_slash_undo_desc
    AgentSlashCommand.STATUS -> R.string.agent_slash_status_desc
    AgentSlashCommand.SCREENSHOT -> R.string.agent_slash_screenshot_desc
    AgentSlashCommand.REVIEW -> R.string.agent_slash_review_desc
    AgentSlashCommand.HANDOFF -> R.string.agent_slash_handoff_desc
}

@Composable
internal fun N4AgentAtFileMenu(
    files: List<AgentFileMatch>,
    loading: Boolean,
    onSelectFile: (AgentFileMatch) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .padding(vertical = 4.dp),
    ) {
        when {
            loading && files.isEmpty() -> {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 1.6.dp, color = n4.stageAccent)
                    Text(stringResource(R.string.agent_at_search_loading), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
                }
            }
            files.isEmpty() -> {
                Text(
                    text = stringResource(R.string.agent_at_search_empty),
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
                )
            }
            else -> {
                LazyColumn(modifier = Modifier.fillMaxWidth().heightIn(max = 180.dp)) {
                    items(files, key = { it.path }) { match ->
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clickable(role = Role.Button) { onSelectFile(match) }
                                .padding(horizontal = 10.dp, vertical = 7.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(Icons.Outlined.Description, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(14.dp))
                            Text(
                                text = match.path,
                                color = n4.stageText,
                                fontSize = N4TokensGen.TextXs,
                                fontFamily = FontFamily.Monospace,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }
    }
}

internal fun extractActiveAtQuery(prompt: String): String? {
    if (prompt.isEmpty()) return null
    val idx = prompt.lastIndexOf('@')
    if (idx < 0) return null
    if (idx > 0 && !prompt[idx - 1].isWhitespace()) return null
    val tail = prompt.substring(idx + 1)
    if (tail.any { it.isWhitespace() }) return null
    return tail
}

internal fun applyAtFileSelection(prompt: String, filePath: String): String {
    val idx = prompt.lastIndexOf('@')
    if (idx < 0) return "@$filePath "
    return prompt.substring(0, idx) + "@$filePath "
}
