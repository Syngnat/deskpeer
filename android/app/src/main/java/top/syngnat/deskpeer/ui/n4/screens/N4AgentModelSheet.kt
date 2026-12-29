package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.ChevronRight
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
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
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
internal fun N4AgentModelEffortSheet(
    state: AgentSessionState,
    onSelectModel: (String) -> Unit,
    onSelectEffort: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val agent = state.selectedAgent
    var query by remember { mutableStateOf("") }
    // AGY-style: tapping a model with reasoning efforts expands its Thinking effort selector inline.
    var expandedModelKey by remember {
        mutableStateOf(state.selectedModel.trim().ifEmpty { "__default__" })
    }
    val trimmedQuery = query.trim()
    val lowerQuery = trimmedQuery.lowercase()
    val boxShape = RoundedCornerShape(N4TokensGen.RadiusMd)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = n4.stageSurface,
        contentColor = n4.stageText,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom))
                .padding(horizontal = N4TokensGen.SpaceS4)
                .padding(bottom = N4TokensGen.SpaceS5),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            Text(
                text = stringResource(R.string.agent_model_effort_sheet_title),
                color = n4.stageText,
                fontSize = N4TokensGen.TextMd,
                fontWeight = FontWeight.SemiBold,
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .clip(boxShape)
                        .background(n4.stageRaised, boxShape)
                        .border(1.dp, n4.stageBorder, boxShape)
                        .padding(horizontal = 10.dp, vertical = 9.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(Icons.Outlined.Search, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(16.dp))
                    Box(modifier = Modifier.weight(1f)) {
                        if (query.isEmpty()) {
                            Text(
                                text = stringResource(R.string.agent_model_search_placeholder),
                                color = n4.stageMuted,
                                fontSize = N4TokensGen.TextSm,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        BasicTextField(
                            value = query,
                            onValueChange = { query = it },
                            singleLine = true,
                            textStyle = TextStyle(color = n4.stageText, fontSize = N4TokensGen.TextSm),
                            cursorBrush = SolidColor(n4.stageAccent),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
                if (trimmedQuery.isNotEmpty()) {
                    Box(
                        modifier = Modifier
                            .clip(boxShape)
                            .background(n4.stageAccent, boxShape)
                            .clickable(role = Role.Button) {
                                onSelectModel(trimmedQuery)
                                onDismiss()
                            }
                            .padding(horizontal = 12.dp, vertical = 9.dp),
                    ) {
                        Text(
                            text = stringResource(R.string.agent_model_apply_custom),
                            color = n4.stageAccentText,
                            fontSize = N4TokensGen.TextSm,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
            }

            val allModels = agent?.effectiveModels.orEmpty()
            val filteredModels = remember(allModels, lowerQuery) {
                if (lowerQuery.isEmpty()) {
                    allModels
                } else {
                    allModels.filter {
                        it.id.lowercase().contains(lowerQuery) ||
                            it.label.lowercase().contains(lowerQuery) ||
                            it.description.lowercase().contains(lowerQuery)
                    }
                }
            }

            LazyColumn(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = 360.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (lowerQuery.isEmpty()) {
                    item(key = "cli-default") {
                        val (defEfforts, defDefaultEff) = modelEffortsFor(agent, "")
                        val sub = agent?.defaultModel?.takeIf { it.isNotBlank() }?.let {
                            stringResource(R.string.agent_model_default_hint_with_id, it)
                        } ?: stringResource(R.string.agent_model_default_hint)
                        val isSelected = state.selectedModel.isBlank()
                        val expanded = defEfforts.isNotEmpty() && expandedModelKey == "__default__"
                        ExpandableModelOptionRow(
                            title = stringResource(R.string.agent_cli_default),
                            monoId = "",
                            subtitle = sub,
                            selected = isSelected,
                            efforts = defEfforts,
                            defaultEffort = defDefaultEff,
                            selectedEffort = if (isSelected) state.selectedEffort else "",
                            expanded = expanded,
                            onRowClick = {
                                if (defEfforts.isNotEmpty()) {
                                    expandedModelKey = if (expanded) "" else "__default__"
                                } else {
                                    onSelectModel("")
                                    onDismiss()
                                }
                            },
                            onPickEffort = { eff ->
                                onSelectModel("")
                                onSelectEffort(eff)
                                onDismiss()
                            },
                        )
                    }
                }
                items(filteredModels, key = { it.id }) { item ->
                    val title = item.label.ifBlank { item.id }
                    val (modelEfforts, modelDefEff) = modelEffortsFor(agent, item.id)
                    val isSelected = state.selectedModel.equals(item.id, ignoreCase = true)
                    val expanded = modelEfforts.isNotEmpty() && expandedModelKey.equals(item.id, ignoreCase = true)
                    ExpandableModelOptionRow(
                        title = title,
                        monoId = if (title.equals(item.id, ignoreCase = true)) "" else item.id,
                        subtitle = item.description,
                        selected = isSelected,
                        efforts = modelEfforts,
                        defaultEffort = modelDefEff,
                        selectedEffort = if (isSelected) state.selectedEffort else "",
                        expanded = expanded,
                        onRowClick = {
                            if (modelEfforts.isNotEmpty()) {
                                expandedModelKey = if (expanded) "" else item.id
                            } else {
                                onSelectModel(item.id)
                                onDismiss()
                            }
                        },
                        onPickEffort = { eff ->
                            onSelectModel(item.id)
                            onSelectEffort(eff)
                            onDismiss()
                        },
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ExpandableModelOptionRow(
    title: String,
    monoId: String,
    subtitle: String,
    selected: Boolean,
    efforts: List<String>,
    defaultEffort: String,
    selectedEffort: String,
    expanded: Boolean,
    onRowClick: () -> Unit,
    onPickEffort: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val rowShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusPill)
    val trailingEffort = when {
        efforts.isEmpty() -> ""
        selected && selectedEffort.isNotBlank() -> formatAgentEffortLabel(selectedEffort)
        defaultEffort.isNotBlank() -> formatAgentEffortLabel(defaultEffort)
        else -> ""
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(rowShape)
            .background(if (selected) n4.stageAccent.copy(alpha = 0.14f) else n4.stageRaised, rowShape)
            .border(1.dp, if (selected || expanded) n4.stageAccent else n4.stageBorder, rowShape),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clickable(role = Role.Button, onClick = onRowClick)
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    text = title,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (monoId.isNotEmpty()) {
                    Text(
                        text = monoId,
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontFamily = FontFamily.Monospace,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (subtitle.isNotBlank()) {
                    Text(
                        text = subtitle,
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            if (trailingEffort.isNotEmpty()) {
                Box(
                    modifier = Modifier
                        .clip(chipShape)
                        .background(if (selected) n4.stageAccent.copy(alpha = 0.16f) else n4.stageSurface, chipShape)
                        .padding(horizontal = 8.dp, vertical = 3.dp),
                ) {
                    Text(
                        text = trailingEffort,
                        color = if (selected) n4.stageAccent else n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                    )
                }
            }
            if (efforts.isNotEmpty()) {
                Icon(
                    imageVector = if (expanded) Icons.Outlined.KeyboardArrowDown else Icons.Outlined.ChevronRight,
                    contentDescription = null,
                    tint = n4.stageMuted,
                    modifier = Modifier.size(16.dp),
                )
            } else if (selected) {
                Icon(Icons.Outlined.Check, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(16.dp))
            }
        }

        if (expanded && efforts.isNotEmpty()) {
            HorizontalDivider(color = n4.stageBorder.copy(alpha = 0.5f), thickness = 1.dp)
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(n4.stageBg.copy(alpha = 0.55f))
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = stringResource(R.string.agent_effort_section_title),
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                )
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    val defLbl = if (defaultEffort.isNotBlank()) {
                        stringResource(R.string.agent_effort_default_with_val, formatAgentEffortLabel(defaultEffort))
                    } else {
                        stringResource(R.string.agent_cli_default)
                    }
                    N4AgentEffortPill(label = defLbl, active = selected && selectedEffort.isBlank(), shape = chipShape) {
                        onPickEffort("")
                    }
                    efforts.forEach { eff ->
                        N4AgentEffortPill(
                            label = formatAgentEffortLabel(eff),
                            active = selected && selectedEffort.equals(eff, ignoreCase = true),
                            shape = chipShape,
                        ) {
                            onPickEffort(eff)
                        }
                    }
                }
            }
        }
    }
}
