package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.TerminalKeys
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4TerminalSoftKeyStrip(
    inputEnabled: Boolean,
    ctrlLatched: Boolean,
    onToggleCtrl: () -> Unit,
    onSendBytes: (ByteArray) -> Unit,
    onPaste: () -> Unit,
    onClear: () -> Unit,
    appCursorKeys: Boolean = false,
    showRestart: Boolean = false,
    restartAccent: Boolean = false,
    restartEnabled: Boolean = true,
    onRestart: () -> Unit = {},
) {
    val n4 = LocalN4Palette.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageSurface)
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        N4TerminalKeyChip(
            label = stringResource(R.string.terminal_key_ctrl),
            accent = ctrlLatched,
            enabled = inputEnabled,
            onClick = onToggleCtrl,
        )
        TerminalKeys.quickKeys(appCursorKeys).forEach { (label, bytes) ->
            N4TerminalKeyChip(label = label, enabled = inputEnabled) {
                onSendBytes(bytes)
            }
        }
        N4TerminalKeyChip(
            label = stringResource(R.string.terminal_key_paste),
            enabled = inputEnabled,
            onClick = onPaste,
        )
        N4TerminalKeyChip(
            label = stringResource(R.string.terminal_key_clear),
            onClick = onClear,
        )
        if (showRestart) {
            N4TerminalKeyChip(
                label = stringResource(R.string.agent_pty_restart),
                accent = restartAccent,
                enabled = restartEnabled,
                onClick = onRestart,
            )
        }
    }
}

@Composable
internal fun N4TerminalCommandInputBar(
    command: String,
    enabled: Boolean,
    placeholder: String,
    ctrlLatched: Boolean,
    onCommandChange: (String) -> Unit,
    onSendCtrlBytes: (ByteArray) -> Boolean,
    onClearCtrl: () -> Unit,
    onSubmit: () -> Unit,
    applyImeInsets: Boolean = false,
) {
    val n4 = LocalN4Palette.current
    val inputShape = RoundedCornerShape(N4TokensGen.RadiusMd)
    val sendDesc = stringResource(R.string.terminal_send)
    val bottomModifier = if (applyImeInsets) {
        Modifier
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal))
            .windowInsetsPadding(WindowInsets.ime.union(WindowInsets.navigationBars).only(WindowInsetsSides.Bottom))
    } else {
        Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom))
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageSurface)
            .then(bottomModifier)
            .padding(start = N4TokensGen.SpaceS3, end = N4TokensGen.SpaceS3, top = N4TokensGen.SpaceS1, bottom = N4TokensGen.SpaceS2),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        Box(
            modifier = Modifier
                .weight(1f)
                .defaultMinSize(minHeight = 42.dp)
                .clip(inputShape)
                .background(if (enabled) n4.stageRaised else n4.stageBg, inputShape)
                .border(1.dp, if (ctrlLatched && enabled) n4.stageAccent else n4.stageBorder, inputShape)
                .padding(horizontal = N4TokensGen.SpaceS3, vertical = 10.dp),
            contentAlignment = Alignment.CenterStart,
        ) {
            if (command.isEmpty()) {
                Text(
                    text = placeholder,
                    color = n4.stageMuted.copy(alpha = if (enabled) 1f else 0.5f),
                    fontFamily = FontFamily.Monospace,
                    fontSize = N4TokensGen.TextSm,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            BasicTextField(
                value = command,
                onValueChange = { next ->
                    if (ctrlLatched && enabled && next.length == command.length + 1 && next.startsWith(command)) {
                        val ctrlBytes = TerminalKeys.ctrlByteForChar(next.last())
                        if (ctrlBytes != null) {
                            if (onSendCtrlBytes(ctrlBytes)) {
                                onClearCtrl()
                                return@BasicTextField
                            }
                            return@BasicTextField
                        }
                    }
                    onCommandChange(next)
                },
                enabled = enabled,
                singleLine = true,
                textStyle = TextStyle(
                    color = if (enabled) n4.stageText else n4.stageMuted,
                    fontFamily = FontFamily.Monospace,
                    fontSize = N4TokensGen.TextSm,
                ),
                cursorBrush = SolidColor(n4.stageAccent),
                keyboardOptions = KeyboardOptions(
                    autoCorrectEnabled = false,
                    imeAction = ImeAction.Send,
                ),
                keyboardActions = KeyboardActions(onSend = {
                    if (ctrlLatched && enabled && command.length == 1) {
                        val ctrlBytes = TerminalKeys.ctrlByteForChar(command[0])
                        if (ctrlBytes != null) {
                            if (onSendCtrlBytes(ctrlBytes)) {
                                onClearCtrl()
                                onCommandChange("")
                            }
                            return@KeyboardActions
                        }
                    }
                    onSubmit()
                }),
                modifier = Modifier.fillMaxWidth(),
            )
        }
        Box(
            modifier = Modifier
                .size(42.dp)
                .clip(inputShape)
                .background(n4.stageAccent.copy(alpha = if (enabled) 0.16f else 0.06f), inputShape)
                .border(1.dp, if (enabled) n4.stageAccent else n4.stageBorder, inputShape)
                .clickable(enabled = enabled, role = Role.Button, onClick = onSubmit)
                .semantics { contentDescription = sendDesc },
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = Icons.AutoMirrored.Outlined.Send,
                contentDescription = null,
                tint = if (enabled) n4.stageAccent else n4.stageMuted.copy(alpha = 0.45f),
                modifier = Modifier.size(18.dp),
            )
        }
    }
}

@Composable
internal fun N4TerminalKeyChip(
    label: String,
    accent: Boolean = false,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val bg = when {
        !enabled -> n4.stageBg
        accent -> n4.stageAccent.copy(alpha = 0.18f)
        else -> n4.stageRaised
    }
    val borderColor = when {
        !enabled -> n4.stageBorder.copy(alpha = 0.6f)
        accent -> n4.stageAccent
        else -> n4.stageBorder
    }
    val textColor = when {
        !enabled -> n4.stageMuted.copy(alpha = 0.45f)
        accent -> n4.stageAccent
        else -> n4.stageText
    }
    Box(
        modifier = Modifier
            .defaultMinSize(minHeight = 36.dp)
            .clip(shape)
            .background(bg, shape)
            .border(1.dp, borderColor, shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = textColor,
            fontFamily = FontFamily.Monospace,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            softWrap = false,
        )
    }
}
