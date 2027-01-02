package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.HelpOutline
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem
import top.syngnat.deskpeer.core.model.AgentQuestionChoice
import top.syngnat.deskpeer.core.model.AgentQuestionItem
import top.syngnat.deskpeer.core.model.AgentQuestionRequest
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
internal fun N4AgentQuestionCard(
    question: AgentQuestionRequest,
    onSubmit: (List<AgentQuestionAnswerItem>) -> Unit,
    onCancel: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
    if (question.status.isNotBlank()) {
        val isSkipped = question.status.equals(Wire.AGENT_QUESTION_STATUS_CANCELLED, ignoreCase = true)
        val badgeText = stringResource(
            if (isSkipped) R.string.agent_question_resolved_skipped else R.string.agent_question_resolved_answered,
        )
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(shape)
                .background(n4.stageRaised, shape)
                .border(1.dp, n4.stageBorder, shape)
                .padding(horizontal = N4TokensGen.SpaceS2, vertical = 6.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = question.title.ifBlank { stringResource(R.string.agent_question_title) },
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.weight(1f),
                )
                DesignStatusPill(
                    text = badgeText,
                    foregroundColor = n4.stageMuted,
                    backgroundColor = n4.stageBg,
                    dot = false,
                )
            }
            if (!isSkipped && question.answers.isNotEmpty()) {
                val summary = question.answers.mapNotNull { ans ->
                    val item = question.questions.firstOrNull { it.id == ans.questionId }
                    val parts = ans.selected.map { sid -> item?.options?.firstOrNull { it.id == sid }?.label ?: sid } +
                        listOfNotNull(ans.otherText.trim().takeIf { it.isNotEmpty() })
                    parts.takeIf { it.isNotEmpty() }?.joinToString(", ")
                }.joinToString(" · ")
                if (summary.isNotEmpty()) {
                    Text(text = summary, color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
                }
            }
        }
        return
    }
    val selectedByItem = remember(question.id) { mutableStateMapOf<String, List<String>>() }
    val otherByItem = remember(question.id) { mutableStateMapOf<String, String>() }

    val canSubmit = question.questions.isNotEmpty() && question.questions.all { item ->
        val sel = selectedByItem[item.id].orEmpty()
        val other = otherByItem[item.id].orEmpty().trim()
        sel.isNotEmpty() || other.isNotEmpty()
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageAccent.copy(alpha = 0.08f), shape)
            .border(1.dp, n4.stageAccent.copy(alpha = 0.45f), shape)
            .padding(N4TokensGen.SpaceS3),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                modifier = Modifier.weight(1f),
            ) {
                Icon(Icons.AutoMirrored.Outlined.HelpOutline, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(16.dp))
                Text(
                    text = question.title.ifBlank { stringResource(R.string.agent_question_title) },
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            DesignStatusPill(
                text = stringResource(R.string.agent_tasks_status_input),
                foregroundColor = n4.stageAccent,
                backgroundColor = n4.stageAccent.copy(alpha = 0.16f),
                dot = false,
            )
        }

        val intro = question.message.trim()
        if (intro.isNotEmpty() && (question.questions.isEmpty() || intro != question.questions.first().question.trim())) {
            Text(text = intro, color = n4.stageMuted, fontSize = N4TokensGen.TextXs, lineHeight = 16.sp)
        }

        question.questions.forEach { item ->
            N4AgentQuestionItemSection(
                item = item,
                selectedIds = selectedByItem[item.id].orEmpty(),
                otherText = otherByItem[item.id].orEmpty(),
                onToggleChoice = { choiceId ->
                    val current = selectedByItem[item.id].orEmpty()
                    if (item.multiSelect) {
                        selectedByItem[item.id] = if (choiceId in current) current - choiceId else current + choiceId
                    } else {
                        selectedByItem[item.id] = listOf(choiceId)
                        otherByItem[item.id] = ""
                    }
                },
                onOtherChange = { text ->
                    otherByItem[item.id] = text
                    if (!item.multiSelect && text.isNotBlank()) {
                        selectedByItem[item.id] = emptyList()
                    }
                },
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            val btnShape = RoundedCornerShape(N4TokensGen.RadiusSm)
            Box(
                modifier = Modifier
                    .weight(0.75f)
                    .clip(btnShape)
                    .background(n4.stageRaised, btnShape)
                    .border(1.dp, n4.stageBorder, btnShape)
                    .clickable(role = Role.Button, onClick = onCancel)
                    .padding(horizontal = 10.dp, vertical = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = stringResource(R.string.agent_question_skip),
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            Box(
                modifier = Modifier
                    .weight(1.25f)
                    .clip(btnShape)
                    .background(
                        if (canSubmit) n4.stageAccent.copy(alpha = 0.20f) else n4.stageRaised,
                        btnShape,
                    )
                    .border(
                        1.dp,
                        if (canSubmit) n4.stageAccent.copy(alpha = 0.55f) else n4.stageBorder,
                        btnShape,
                    )
                    .clickable(enabled = canSubmit, role = Role.Button) {
                        val answers = question.questions.map { item ->
                            AgentQuestionAnswerItem(
                                questionId = item.id,
                                selected = selectedByItem[item.id].orEmpty(),
                                otherText = otherByItem[item.id].orEmpty().trim(),
                            )
                        }
                        onSubmit(answers)
                    }
                    .padding(horizontal = 10.dp, vertical = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = stringResource(R.string.agent_question_submit),
                    color = if (canSubmit) n4.stageAccent else n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }
    }
}

@Composable
private fun N4AgentQuestionItemSection(
    item: AgentQuestionItem,
    selectedIds: List<String>,
    otherText: String,
    onToggleChoice: (String) -> Unit,
    onOtherChange: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (item.header.isNotBlank() || item.options.isNotEmpty()) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (item.header.isNotBlank()) {
                    DesignStatusPill(
                        text = item.header,
                        foregroundColor = n4.stageMuted,
                        backgroundColor = n4.stageRaised,
                        dot = false,
                    )
                }
                if (item.options.isNotEmpty()) {
                    Text(
                        text = stringResource(
                            if (item.multiSelect) R.string.agent_question_multi else R.string.agent_question_single,
                        ),
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                    )
                }
            }
        }
        if (item.question.isNotBlank()) {
            Text(
                text = item.question,
                color = n4.stageText,
                fontSize = N4TokensGen.TextSm,
                fontWeight = FontWeight.Medium,
                lineHeight = 19.sp,
            )
        }
        item.options.forEach { choice ->
            N4AgentQuestionChoiceRow(
                choice = choice,
                multiSelect = item.multiSelect,
                selected = choice.id in selectedIds,
                onClick = { onToggleChoice(choice.id) },
            )
        }
        if (item.allowOther || item.options.isEmpty()) {
            val fieldShape = RoundedCornerShape(N4TokensGen.RadiusSm)
            val placeholder = stringResource(
                if (item.options.isEmpty()) R.string.agent_question_input_placeholder else R.string.agent_question_other_placeholder,
            )
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(fieldShape)
                    .background(n4.stageBg, fieldShape)
                    .border(1.dp, if (otherText.isNotBlank()) n4.stageAccent else n4.stageBorder, fieldShape)
                    .padding(horizontal = 10.dp, vertical = 9.dp),
            ) {
                if (otherText.isEmpty()) {
                    Text(text = placeholder, color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
                }
                BasicTextField(
                    value = otherText,
                    onValueChange = onOtherChange,
                    singleLine = true,
                    textStyle = TextStyle(color = n4.stageText, fontSize = N4TokensGen.TextXs),
                    cursorBrush = SolidColor(n4.stageAccent),
                    visualTransformation = if (item.secret) PasswordVisualTransformation() else VisualTransformation.None,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}

@Composable
private fun N4AgentQuestionChoiceRow(
    choice: AgentQuestionChoice,
    multiSelect: Boolean,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val indShape = if (multiSelect) RoundedCornerShape(N4TokensGen.RadiusXs) else CircleShape
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(if (selected) n4.stageAccent.copy(alpha = 0.14f) else n4.stageRaised, shape)
            .border(1.dp, if (selected) n4.stageAccent else n4.stageBorder, shape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            modifier = Modifier
                .size(16.dp)
                .clip(indShape)
                .background(if (selected) n4.stageAccent else n4.stageBg, indShape)
                .border(1.dp, if (selected) n4.stageAccent else n4.stageBorder, indShape),
            contentAlignment = Alignment.Center,
        ) {
            if (selected) {
                if (multiSelect) {
                    Icon(Icons.Outlined.Check, contentDescription = null, tint = n4.stageBg, modifier = Modifier.size(11.dp))
                } else {
                    Box(Modifier.size(6.dp).clip(CircleShape).background(n4.stageBg))
                }
            }
        }
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = choice.label,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                    lineHeight = 17.sp,
                )
                if (choice.recommended) {
                    DesignStatusPill(
                        text = stringResource(R.string.agent_question_recommended),
                        foregroundColor = n4.stageAccent,
                        backgroundColor = n4.stageAccent.copy(alpha = 0.16f),
                        dot = false,
                    )
                }
            }
            if (choice.description.isNotBlank()) {
                Text(
                    text = choice.description,
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    lineHeight = 15.sp,
                )
            }
        }
    }
}
