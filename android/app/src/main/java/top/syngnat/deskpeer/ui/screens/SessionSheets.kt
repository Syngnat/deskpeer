package top.syngnat.deskpeer.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material.icons.outlined.Monitor
import androidx.compose.material.icons.outlined.TouchApp
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import kotlin.math.roundToInt
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.MonitorInfo
import top.syngnat.deskpeer.core.model.TurnNodeInfo
import top.syngnat.deskpeer.core.session.EncoderSpeed
import top.syngnat.deskpeer.core.session.InputMappings
import top.syngnat.deskpeer.core.session.LiveInputAction
import top.syngnat.deskpeer.core.session.PointerControlMode
import top.syngnat.deskpeer.core.session.ResolutionPreset
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.SessionQuality
import top.syngnat.deskpeer.core.session.TurnNodeProbeResult
import top.syngnat.deskpeer.core.session.VideoCodec
import top.syngnat.deskpeer.core.session.resolveSessionBitrateDisplayState
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.design.components.SectionLabel as DesignSectionLabel
import top.syngnat.deskpeer.ui.components.SystemImeHost
import top.syngnat.deskpeer.ui.components.TurnNodeSelectorSection
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton

@Composable
fun InlineKeyboardBar(
    engine: SessionEngine,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val p = LocalDeskPeerPalette.current
    var activeModifiers by remember { mutableStateOf(setOf<String>()) }
    var directInput by remember { mutableStateOf(false) }
    val keyboardController = LocalSoftwareKeyboardController.current

    fun dispatchLiveAction(action: LiveInputAction) {
        action.textToSend?.let { engine.sendText(it) }
        action.shortcutKey?.let { key ->
            engine.sendShortcut(activeModifiers.toList(), key)
        }
        if (action.consumeModifiers) {
            activeModifiers = emptySet()
        }
        if (action.sendEnter) {
            if (activeModifiers.isEmpty()) engine.sendSpecialKey("enter")
            else {
                engine.sendShortcut(activeModifiers.toList(), "enter")
                activeModifiers = emptySet()
            }
        }
    }

    fun sendSpecialOrShortcut(key: String) {
        if (activeModifiers.isEmpty()) {
            engine.sendSpecialKey(key)
        } else {
            engine.sendShortcut(activeModifiers.toList(), key)
            activeModifiers = emptySet()
        }
    }

    val quickKeys = remember {
        listOf(
            "Esc" to "escape",
            "Tab" to "tab",
            "Del" to "delete",
            "←" to "left",
            "↑" to "up",
            "↓" to "down",
            "→" to "right",
            "Home" to "home",
            "End" to "end",
            "PgUp" to "pageup",
            "PgDn" to "pagedown",
        )
    }
    val quickShortcuts = remember(engine) { InputMappings.keyboardQuickShortcuts(engine.targetPlatform) }
    val modifierChips = remember(engine) { InputMappings.modifierChips(engine.targetPlatform) }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(p.stageSurface.copy(alpha = 0.96f))
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom))
            .imePadding(),
    ) {
        HorizontalDivider(color = p.stageBorder, thickness = 1.dp)

        // Invisible native IME host directly connected to the user's configured default Android IME.
        SystemImeHost(
            hasActiveModifiers = { activeModifiers.isNotEmpty() },
            modifiersLatched = activeModifiers.isNotEmpty(),
            directInput = directInput,
            onLiveAction = ::dispatchLiveAction,
            onSpecialKey = ::sendSpecialOrShortcut,
        )

        // Single slim PC accessory strip docked right above the user's native IME.
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Row(
                modifier = Modifier
                    .weight(1f)
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                InlineKeyChip(
                    label = stringResource(R.string.keyboard_inline_direct),
                    selected = directInput,
                ) {
                    directInput = !directInput
                }
                modifierChips.forEach { (label, name) ->
                    val selected = name in activeModifiers
                    InlineKeyChip(label = label, selected = selected) {
                        activeModifiers = if (selected) activeModifiers - name else activeModifiers + name
                    }
                }
                quickKeys.forEach { (label, key) ->
                    InlineKeyChip(label = label, selected = false) {
                        sendSpecialOrShortcut(key)
                    }
                }
                quickShortcuts.forEach { sc ->
                    InlineKeyChip(label = sc.label, selected = false) {
                        engine.sendShortcut(sc.modifiers, sc.key)
                        activeModifiers = emptySet()
                    }
                }
            }

            InlineIconButton(
                icon = Icons.Outlined.KeyboardHide,
                contentDescription = stringResource(R.string.keyboard_inline_hide),
                tint = p.stageMuted,
            ) {
                keyboardController?.hide()
                onDismiss()
            }
        }
    }
}

@Composable
private fun InlineKeyChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    Row(
        modifier = Modifier
            .defaultMinSize(minHeight = 36.dp)
            .clip(RoundedCornerShape(10.dp))
            .background(if (selected) p.accentSoft else p.stageRaised)
            .border(1.dp, if (selected) p.accentBorder else p.stageBorder, RoundedCornerShape(10.dp))
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.Center,
    ) {
        Text(
            text = label,
            color = if (selected) p.stageAccent else p.stageText,
            style = MaterialTheme.typography.labelMedium,
            maxLines = 1,
            softWrap = false,
        )
    }
}

@Composable
private fun InlineIconButton(
    icon: ImageVector,
    contentDescription: String,
    tint: androidx.compose.ui.graphics.Color,
    highlighted: Boolean = false,
    onClick: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    Box(
        modifier = Modifier
            .size(44.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(if (highlighted) p.accentSoft else p.stageRaised)
            .border(1.dp, if (highlighted) p.accentBorder else p.stageBorder, RoundedCornerShape(12.dp))
            .clickable(role = Role.Button, onClick = onClick)
            .semantics { this.contentDescription = contentDescription },
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(19.dp))
    }
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun KeyboardSheet(
    engine: SessionEngine,
    onDismiss: () -> Unit,
) {
    var text by remember { mutableStateOf("") }
    var activeModifiers by remember { mutableStateOf(setOf<String>()) }
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    val p = LocalDeskPeerPalette.current
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.stageSurface,
        contentColor = p.stageText,
        dragHandle = { SheetHandle() },
    ) {
        CompositionLocalProvider(LocalDeskPeerPalette provides p) {
            val p = LocalDeskPeerPalette.current
            Column(
                Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .imePadding()
                    .padding(horizontal = 22.dp),
            ) {
                SheetTitle(Icons.Outlined.Keyboard, stringResource(R.string.keyboard_title))
                Spacer(Modifier.height(16.dp))
                DesignField(
                    value = text,
                    onChange = { text = it },
                    label = stringResource(R.string.keyboard_label),
                    minLines = 3,
                    maxLines = 5,
                )
                Spacer(Modifier.height(10.dp))
                DesignButton(
                    label = stringResource(R.string.keyboard_send),
                    onClick = {
                        engine.sendText(text)
                        text = ""
                    },
                    disabled = !(text.isNotEmpty()),
                )
                Spacer(Modifier.height(10.dp))
                Text(stringResource(R.string.keyboard_hint), color = p.stageMuted, style = MaterialTheme.typography.bodyMedium)
                Spacer(Modifier.height(20.dp))

                DesignSectionLabel(stringResource(R.string.keyboard_modifiers))
                Spacer(Modifier.height(8.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    InputMappings.modifierChips(engine.targetPlatform).forEach { (label, name) ->
                        val selected = name in activeModifiers
                        SheetChip(label, selected) {
                            activeModifiers = if (selected) activeModifiers - name else activeModifiers + name
                        }
                    }
                }

                Spacer(Modifier.height(20.dp))
                DesignSectionLabel(stringResource(R.string.keyboard_shortcuts))
                Spacer(Modifier.height(8.dp))
                Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    InputMappings.shortcuts(engine.targetPlatform).forEach { shortcut ->
                        SheetChip(shortcut.label, false) {
                            engine.sendShortcut(shortcut.modifiers, shortcut.key)
                        }
                    }
                }

                Spacer(Modifier.height(20.dp))
                DesignSectionLabel(stringResource(R.string.keyboard_special))
                Spacer(Modifier.height(8.dp))
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    InputMappings.specialKeys.forEach { (label, key) ->
                        SheetChip(label, false) {
                            if (activeModifiers.isEmpty()) engine.sendSpecialKey(key)
                            else engine.sendShortcut(activeModifiers.toList(), key)
                        }
                    }
                }
                Spacer(Modifier.height(32.dp))
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MonitorSheet(
    monitors: List<MonitorInfo>,
    selectedMonitor: Int?,
    onSelected: (Int) -> Unit,
    onDismiss: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val p = LocalDeskPeerPalette.current
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.stageSurface,
        contentColor = p.stageText,
        dragHandle = { SheetHandle() },
    ) {
        CompositionLocalProvider(LocalDeskPeerPalette provides p) {
            val p = LocalDeskPeerPalette.current
            Column(
                Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .imePadding()
                    .padding(horizontal = 22.dp),
            ) {
                SheetTitle(Icons.Outlined.Monitor, stringResource(R.string.monitors_title))
                Spacer(Modifier.height(16.dp))
                monitors.forEach { monitor ->
                    val selected = monitor.id == selectedMonitor
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = 10.dp)
                            .clip(RoundedCornerShape(16.dp))
                            .background(if (selected) p.accentSoft else p.stageRaised)
                            .border(1.dp, if (selected) p.accentBorder else p.stageBorder, RoundedCornerShape(16.dp))
                            .clickable { onSelected(monitor.id) }
                            .padding(15.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Box(
                            Modifier.size(38.dp).clip(RoundedCornerShape(12.dp)).background(p.stageSurface),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text("${monitor.id + 1}", color = p.stageAccent, fontWeight = FontWeight.SemiBold)
                        }
                        Spacer(Modifier.size(12.dp))
                        Column(Modifier.weight(1f)) {
                            Text(
                                monitor.name.ifBlank { stringResource(R.string.monitor_display_name, monitor.id + 1) },
                                color = p.stageText,
                                style = MaterialTheme.typography.titleMedium,
                            )
                            Spacer(Modifier.height(3.dp))
                            Text(
                                "${monitor.width}×${monitor.height}" + if (monitor.refreshRate > 0) " · ${monitor.refreshRate} Hz" else "",
                                color = p.stageMuted,
                                style = MaterialTheme.typography.labelMedium,
                            )
                            if (monitor.primary) {
                                Spacer(Modifier.height(4.dp))
                                Text(stringResource(R.string.monitor_primary), color = p.stageAccent, style = MaterialTheme.typography.labelMedium)
                            }
                        }
                        if (selected) {
                            Icon(Icons.Outlined.Check, contentDescription = stringResource(R.string.monitor_selected), tint = p.stageAccent)
                        }
                    }
                }
                Spacer(Modifier.height(26.dp))
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun QualitySheet(
    quality: SessionQuality,
    availableCodecs: List<VideoCodec>,
    activeCodec: VideoCodec = quality.codec,
    activeEncoderSpeed: EncoderSpeed? = null,
    fps: Int? = null,
    frameWidth: Int? = null,
    frameHeight: Int? = null,
    decoderImplementation: String? = null,
    framesReceived: Long? = null,
    framesDecoded: Long? = null,
    framesDropped: Long? = null,
    pathLabel: String = "",
    rttMs: Int? = null,
    preferredTurnNode: String = "",
    turnNodes: List<TurnNodeInfo> = emptyList(),
    turnProbes: Map<String, TurnNodeProbeResult> = emptyMap(),
    turnProbeBusy: Boolean = false,
    activeTurnHost: String = "",
    activeTurnMaxKbps: Int = 0,
    relayBitrateCapMbps: Int = 0,
    isForceTurn: Boolean = false,
    onFps: (Int) -> Unit,
    onResolution: (ResolutionPreset) -> Unit,
    onCodec: (VideoCodec) -> Unit,
    onEncoderSpeed: (EncoderSpeed) -> Unit = {},
    onBitrateMbps: (Int) -> Unit = {},
    onSelectTurnNode: (String) -> Unit = {},
    onRefreshTurnNodes: () -> Unit = {},
    onDismiss: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val p = LocalDeskPeerPalette.current
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.stageSurface,
        contentColor = p.stageText,
        dragHandle = { SheetHandle() },
    ) {
        CompositionLocalProvider(LocalDeskPeerPalette provides p) {
            val sp = LocalDeskPeerPalette.current
            Column(
                Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 22.dp),
            ) {
                SheetTitle(Icons.Outlined.Tune, stringResource(R.string.quality_title))
                Spacer(Modifier.height(16.dp))
                DesignSectionLabel(stringResource(R.string.quality_stats_title))
                Spacer(Modifier.height(8.dp))
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(14.dp))
                        .background(sp.stageRaised)
                        .border(1.dp, sp.stageBorder, RoundedCornerShape(14.dp))
                        .padding(horizontal = 14.dp, vertical = 12.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    val streamText = when {
                        fps != null && frameWidth != null && frameHeight != null ->
                            stringResource(R.string.session_stat_format, fps, frameWidth, frameHeight)
                        fps != null -> stringResource(R.string.session_fps_value, fps)
                        else -> stringResource(R.string.quality_stats_pending)
                    }
                    val pathText = pathLabel.ifBlank { "P2P" }
                    val rttSuffix = if (rttMs != null) " (${rttMs}ms)" else ""
                    QualityDiagnosticRow(
                        label = stringResource(R.string.quality_stats_stream),
                        value = "$streamText · $pathText$rttSuffix",
                    )
                    QualityDiagnosticRow(
                        label = stringResource(R.string.quality_stats_decoder),
                        value = decoderImplementation ?: stringResource(R.string.quality_stats_pending),
                    )
                    if (framesDecoded != null || framesReceived != null || framesDropped != null) {
                        QualityDiagnosticRow(
                            label = stringResource(R.string.quality_stats_frames),
                            value = stringResource(
                                R.string.quality_stats_frames_value,
                                framesDecoded ?: 0L,
                                framesReceived ?: (framesDecoded ?: 0L),
                                framesDropped ?: 0L,
                            ),
                        )
                    }
                }
                Spacer(Modifier.height(18.dp))
                DesignSectionLabel(stringResource(R.string.quality_fps))
                Spacer(Modifier.height(8.dp))
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SheetChip(stringResource(R.string.quality_30), quality.fps == 30) { onFps(30) }
                    SheetChip(stringResource(R.string.quality_60), quality.fps == 60) { onFps(60) }
                    SheetChip(stringResource(R.string.quality_90), quality.fps == 90) { onFps(90) }
                    SheetChip(stringResource(R.string.quality_120), quality.fps == 120) { onFps(120) }
                }
                Spacer(Modifier.height(18.dp))
                DesignSectionLabel(stringResource(R.string.quality_resolution))
                Spacer(Modifier.height(8.dp))
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SheetChip(stringResource(R.string.quality_720), quality.resolution == ResolutionPreset.P720) {
                        onResolution(ResolutionPreset.P720)
                    }
                    SheetChip(stringResource(R.string.quality_1080), quality.resolution == ResolutionPreset.P1080) {
                        onResolution(ResolutionPreset.P1080)
                    }
                    SheetChip(stringResource(R.string.quality_1440), quality.resolution == ResolutionPreset.P1440) {
                        onResolution(ResolutionPreset.P1440)
                    }
                    SheetChip(stringResource(R.string.quality_2160), quality.resolution == ResolutionPreset.P2160) {
                        onResolution(ResolutionPreset.P2160)
                    }
                    SheetChip(stringResource(R.string.quality_native), quality.resolution == ResolutionPreset.NATIVE) {
                        onResolution(ResolutionPreset.NATIVE)
                    }
                }
                Spacer(Modifier.height(18.dp))
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    DesignSectionLabel(stringResource(R.string.quality_codec))
                    if (activeCodec.isRtp) {
                        Spacer(Modifier.size(8.dp))
                        Box(
                            modifier = Modifier
                                .clip(CircleShape)
                                .background(sp.accentSoft)
                                .border(1.dp, sp.accentBorder, CircleShape)
                                .padding(horizontal = 10.dp, vertical = 4.dp),
                        ) {
                            Text(
                                text = stringResource(R.string.quality_codec_active, activeCodec.hudLabel),
                                color = sp.stageAccent,
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }
                Spacer(Modifier.height(8.dp))
                val displayCodecs = remember {
                    listOf(VideoCodec.AV1, VideoCodec.HEVC, VideoCodec.H264, VideoCodec.VP9, VideoCodec.VP8)
                }
                val selectedCodec = if (quality.codec.isRtp) quality.codec else activeCodec
                val hasUnavailableCodec = availableCodecs.isNotEmpty() && displayCodecs.any { it !in availableCodecs }
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    displayCodecs.forEach { codec ->
                        val label = when (codec) {
                            VideoCodec.HEVC -> "HEVC"
                            VideoCodec.AV1 -> stringResource(R.string.quality_codec_av1)
                            VideoCodec.H264 -> "H.264"
                            VideoCodec.VP9 -> stringResource(R.string.quality_codec_vp9)
                            VideoCodec.VP8 -> stringResource(R.string.quality_codec_vp8)
                            VideoCodec.AUTO -> "AV1"
                        }
                        val isSupported = availableCodecs.isEmpty() || codec in availableCodecs
                        SheetChip(
                            label,
                            selectedCodec == codec && isSupported,
                            enabled = isSupported,
                        ) { onCodec(codec) }
                    }
                }
                if (hasUnavailableCodec) {
                    Spacer(Modifier.height(6.dp))
                    Text(
                        text = stringResource(R.string.quality_codec_disabled_hint),
                        color = sp.stageMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                Spacer(Modifier.height(18.dp))
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    DesignSectionLabel(stringResource(R.string.quality_encoder_speed))
                    if (quality.encoderSpeed == EncoderSpeed.AUTO && activeEncoderSpeed != null) {
                        val activeLabel = when (activeEncoderSpeed) {
                            EncoderSpeed.QUALITY -> stringResource(R.string.quality_encoder_speed_quality)
                            EncoderSpeed.BALANCED -> stringResource(R.string.quality_encoder_speed_balanced)
                            EncoderSpeed.FAST -> stringResource(R.string.quality_encoder_speed_fast)
                            EncoderSpeed.AUTO -> stringResource(R.string.quality_encoder_speed_auto)
                        }
                        Spacer(Modifier.size(8.dp))
                        Box(
                            modifier = Modifier
                                .clip(CircleShape)
                                .background(sp.accentSoft)
                                .border(1.dp, sp.accentBorder, CircleShape)
                                .padding(horizontal = 10.dp, vertical = 4.dp),
                        ) {
                            Text(
                                text = stringResource(R.string.quality_encoder_speed_auto_active, activeLabel),
                                color = sp.stageAccent,
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }
                Spacer(Modifier.height(8.dp))
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SheetChip(stringResource(R.string.quality_encoder_speed_auto), quality.encoderSpeed == EncoderSpeed.AUTO) {
                        onEncoderSpeed(EncoderSpeed.AUTO)
                    }
                    SheetChip(stringResource(R.string.quality_encoder_speed_quality), quality.encoderSpeed == EncoderSpeed.QUALITY) {
                        onEncoderSpeed(EncoderSpeed.QUALITY)
                    }
                    SheetChip(stringResource(R.string.quality_encoder_speed_balanced), quality.encoderSpeed == EncoderSpeed.BALANCED) {
                        onEncoderSpeed(EncoderSpeed.BALANCED)
                    }
                    SheetChip(stringResource(R.string.quality_encoder_speed_fast), quality.encoderSpeed == EncoderSpeed.FAST) {
                        onEncoderSpeed(EncoderSpeed.FAST)
                    }
                }
                Spacer(Modifier.height(6.dp))
                Text(
                    text = stringResource(R.string.quality_encoder_speed_hint),
                    color = sp.stageMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
                Spacer(Modifier.height(18.dp))
                val isTurnSession = isForceTurn || pathLabel.equals("TURN", ignoreCase = true)
                val bitrateDisplay = resolveSessionBitrateDisplayState(
                    isTurn = isTurnSession,
                    relayNodeMaxKbps = activeTurnMaxKbps,
                    p2pBitrateCapMbps = quality.maxBitrateMbps,
                    relayBitrateCapMbps = relayBitrateCapMbps,
                )
                val bitrateRange = bitrateDisplay.range
                val sliderMin = bitrateRange.minMbps.toFloat()
                val sliderMax = bitrateRange.maxMbps.toFloat()
                val initialBitrate = bitrateDisplay.selectedMbps.toFloat().coerceIn(sliderMin, sliderMax)
                var bitrateSlider by remember(bitrateRange.minMbps, bitrateRange.maxMbps) { mutableFloatStateOf(initialBitrate) }
                LaunchedEffect(bitrateDisplay.selectedMbps, bitrateRange.minMbps, bitrateRange.maxMbps) {
                    bitrateSlider = initialBitrate
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        DesignSectionLabel(stringResource(R.string.quality_bitrate))
                        bitrateRange.capLabel?.let { capLabel ->
                            Box(
                                modifier = Modifier
                                    .clip(CircleShape)
                                    .background(sp.accentSoft)
                                    .border(1.dp, sp.accentBorder, CircleShape)
                                    .padding(horizontal = 8.dp, vertical = 3.dp),
                            ) {
                                Text(
                                    text = capLabel,
                                    color = sp.stageAccent,
                                    style = MaterialTheme.typography.labelSmall,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }
                    Text(
                        text = if (bitrateDisplay.isAuto && bitrateSlider.roundToInt() == bitrateDisplay.selectedMbps) {
                            stringResource(R.string.quality_bitrate_auto_value, bitrateRange.autoMbps)
                        } else {
                            stringResource(R.string.quality_bitrate_mbps, bitrateSlider.roundToInt())
                        },
                        color = sp.stageAccent,
                        style = MaterialTheme.typography.labelMedium,
                    )
                }
                if (bitrateRange.maxMbps > bitrateRange.minMbps) {
                    Slider(
                        value = bitrateSlider.coerceIn(sliderMin, sliderMax),
                        onValueChange = { bitrateSlider = it },
                        onValueChangeFinished = {
                            onBitrateMbps(bitrateSlider.roundToInt().coerceIn(bitrateRange.minMbps, bitrateRange.maxMbps))
                        },
                        valueRange = sliderMin..sliderMax,
                        colors = SliderDefaults.colors(
                            thumbColor = sp.stageAccent,
                            activeTrackColor = sp.stageAccent,
                            inactiveTrackColor = sp.stageBorder,
                        ),
                    )
                } else {
                    Spacer(Modifier.height(10.dp))
                }
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SheetChip(stringResource(R.string.quality_bitrate_auto), bitrateDisplay.isAuto) { onBitrateMbps(0) }
                    bitrateRange.presets.forEach { mbps ->
                        SheetChip(
                            "${mbps}M",
                            !bitrateDisplay.isAuto && bitrateDisplay.effectiveCapMbps == mbps,
                        ) {
                            onBitrateMbps(mbps)
                        }
                    }
                }
                Spacer(Modifier.height(18.dp))
                TurnNodeSelectorSection(
                    preferredTurnNode = preferredTurnNode,
                    turnNodes = turnNodes,
                    turnProbes = turnProbes,
                    turnProbeBusy = turnProbeBusy,
                    activeTurnHost = activeTurnHost,
                    inSession = true,
                    isForceTurn = isForceTurn,
                    onSelectTurnNode = onSelectTurnNode,
                    onRefreshTurnNodes = onRefreshTurnNodes,
                )
                Spacer(Modifier.height(18.dp))
                Text(stringResource(R.string.quality_hint), color = sp.stageMuted, style = MaterialTheme.typography.bodyMedium)
                Spacer(Modifier.height(32.dp))
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GestureGuideSheet(
    pointerMode: PointerControlMode,
    showMouseButtons: Boolean,
    showEdgeMouseButtons: Boolean = true,
    autoRotate: Boolean = true,
    onPointerModeChange: (PointerControlMode) -> Unit,
    onShowMouseButtonsChange: (Boolean) -> Unit,
    onShowEdgeMouseButtonsChange: (Boolean) -> Unit = {},
    onAutoRotateChange: (Boolean) -> Unit = {},
    onDismiss: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val p = LocalDeskPeerPalette.current
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.stageSurface,
        contentColor = p.stageText,
        dragHandle = { SheetHandle() },
    ) {
        CompositionLocalProvider(LocalDeskPeerPalette provides p) {
            val sp = LocalDeskPeerPalette.current
            Column(
                Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 22.dp),
            ) {
                SheetTitle(Icons.Outlined.TouchApp, stringResource(R.string.gestures_title))
                Spacer(Modifier.height(16.dp))
                DesignSectionLabel(stringResource(R.string.control_mode_title))
                Spacer(Modifier.height(8.dp))
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(16.dp))
                        .background(sp.stageRaised)
                        .border(1.dp, sp.stageBorder, RoundedCornerShape(16.dp))
                        .padding(10.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(sp.stageSurface)
                            .border(1.dp, sp.stageBorder, RoundedCornerShape(12.dp))
                            .padding(4.dp),
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        PointerModeSegment(
                            label = stringResource(R.string.control_mode_direct),
                            isSelected = pointerMode == PointerControlMode.DIRECT_TOUCH,
                            onClick = { onPointerModeChange(PointerControlMode.DIRECT_TOUCH) },
                            modifier = Modifier.weight(1f),
                        )
                        PointerModeSegment(
                            label = stringResource(R.string.control_mode_virtual_mouse),
                            isSelected = pointerMode == PointerControlMode.VIRTUAL_MOUSE,
                            onClick = { onPointerModeChange(PointerControlMode.VIRTUAL_MOUSE) },
                            modifier = Modifier.weight(1f),
                        )
                    }
                    HorizontalDivider(color = sp.stageBorder, thickness = 1.dp)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 4.dp, vertical = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = stringResource(R.string.show_mouse_buttons_title),
                                color = sp.stageText,
                                style = MaterialTheme.typography.titleSmall,
                            )
                            Spacer(Modifier.height(2.dp))
                            Text(
                                text = stringResource(R.string.show_mouse_buttons_hint),
                                color = sp.stageMuted,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                        Switch(
                            checked = showMouseButtons,
                            onCheckedChange = onShowMouseButtonsChange,
                            colors = SwitchDefaults.colors(
                                checkedThumbColor = sp.accentText,
                                checkedTrackColor = sp.stageAccent,
                                uncheckedThumbColor = sp.stageText,
                                uncheckedTrackColor = sp.stageSurface,
                                uncheckedBorderColor = sp.stageBorder,
                            ),
                        )
                    }
                    HorizontalDivider(color = sp.stageBorder, thickness = 1.dp)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 4.dp, vertical = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = stringResource(R.string.show_edge_mouse_buttons_title),
                                color = sp.stageText,
                                style = MaterialTheme.typography.titleSmall,
                            )
                            Spacer(Modifier.height(2.dp))
                            Text(
                                text = stringResource(R.string.show_edge_mouse_buttons_hint),
                                color = sp.stageMuted,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                        Switch(
                            checked = showEdgeMouseButtons,
                            onCheckedChange = onShowEdgeMouseButtonsChange,
                            colors = SwitchDefaults.colors(
                                checkedThumbColor = sp.accentText,
                                checkedTrackColor = sp.stageAccent,
                                uncheckedThumbColor = sp.stageText,
                                uncheckedTrackColor = sp.stageSurface,
                                uncheckedBorderColor = sp.stageBorder,
                            ),
                        )
                    }
                    HorizontalDivider(color = sp.stageBorder, thickness = 1.dp)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 4.dp, vertical = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = stringResource(R.string.session_auto_rotate_title),
                                color = sp.stageText,
                                style = MaterialTheme.typography.titleSmall,
                            )
                            Spacer(Modifier.height(2.dp))
                            Text(
                                text = stringResource(R.string.session_auto_rotate_hint),
                                color = sp.stageMuted,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                        Switch(
                            checked = autoRotate,
                            onCheckedChange = onAutoRotateChange,
                            colors = SwitchDefaults.colors(
                                checkedThumbColor = sp.accentText,
                                checkedTrackColor = sp.stageAccent,
                                uncheckedThumbColor = sp.stageText,
                                uncheckedTrackColor = sp.stageSurface,
                                uncheckedBorderColor = sp.stageBorder,
                            ),
                        )
                    }
                }
                Spacer(Modifier.height(16.dp))
                GestureGuideRow(
                    stringResource(R.string.gestures_trackpad_title),
                    stringResource(R.string.gestures_trackpad_body),
                )
                GestureGuideRow(
                    stringResource(R.string.gestures_scroll_title),
                    stringResource(R.string.gestures_scroll_body),
                )
                GestureGuideRow(
                    stringResource(R.string.gestures_zoom_title),
                    stringResource(R.string.gestures_zoom_body),
                )
                GestureGuideRow(
                    stringResource(R.string.gestures_pan_title),
                    stringResource(R.string.gestures_pan_body),
                )
                GestureGuideRow(
                    stringResource(R.string.gestures_click_title),
                    stringResource(R.string.gestures_click_body),
                )
                GestureGuideRow(
                    stringResource(R.string.gestures_three_finger_title),
                    stringResource(R.string.gestures_three_finger_body),
                )
                Spacer(Modifier.height(26.dp))
            }
        }
    }
}

@Composable
private fun PointerModeSegment(
    label: String,
    isSelected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val p = LocalDeskPeerPalette.current
    Box(
        modifier = modifier
            .defaultMinSize(minHeight = 48.dp)
            .clip(RoundedCornerShape(9.dp))
            .background(if (isSelected) p.stageAccent else Color.Transparent)
            .clickable(role = Role.RadioButton, onClick = onClick)
            .semantics { selected = isSelected }
            .padding(horizontal = 12.dp, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = if (isSelected) p.accentText else p.stageText,
            style = MaterialTheme.typography.titleSmall.copy(
                fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
            ),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun GestureGuideRow(title: String, body: String) {
    val p = LocalDeskPeerPalette.current
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(bottom = 10.dp)
            .clip(RoundedCornerShape(14.dp))
            .background(p.stageRaised)
            .border(1.dp, p.stageBorder, RoundedCornerShape(14.dp))
            .padding(horizontal = 14.dp, vertical = 11.dp),
    ) {
        Text(title, color = p.stageText, style = MaterialTheme.typography.titleSmall)
        Spacer(Modifier.height(4.dp))
        Text(body, color = p.stageMuted, style = MaterialTheme.typography.bodyMedium)
    }
}

@Composable
fun SheetHandle() {
    val p = LocalDeskPeerPalette.current
    Box(
        Modifier.padding(top = 10.dp, bottom = 8.dp).size(width = 40.dp, height = 4.dp).clip(CircleShape).background(p.stageBorder),
    )
}

@Composable
private fun SheetTitle(icon: ImageVector, title: String) {
    val p = LocalDeskPeerPalette.current
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(40.dp).clip(RoundedCornerShape(13.dp)).background(p.accentSoft), contentAlignment = Alignment.Center) {
            Icon(icon, contentDescription = null, tint = p.stageAccent, modifier = Modifier.size(21.dp))
        }
        Spacer(Modifier.size(12.dp))
        Text(title, color = p.stageText, style = MaterialTheme.typography.headlineMedium)
    }
}

@Composable
private fun QualityDiagnosticRow(label: String, value: String) {
    val p = LocalDeskPeerPalette.current
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = label,
            color = p.stageMuted,
            style = MaterialTheme.typography.bodySmall,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Spacer(Modifier.width(12.dp))
        Text(
            text = value,
            color = p.stageText,
            style = MaterialTheme.typography.labelMedium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun SheetChip(text: String, selected: Boolean, enabled: Boolean = true, onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    Box(
        Modifier
            .defaultMinSize(minWidth = 48.dp, minHeight = 48.dp)
            .alpha(if (enabled) 1f else 0.45f)
            .clip(CircleShape)
            .background(if (selected) p.accentSoft else p.stageRaised)
            .border(1.dp, if (selected) p.accentBorder else p.stageBorder, CircleShape)
            .clickable(enabled = enabled, role = Role.RadioButton, onClick = onClick)
            .semantics { this.selected = selected }
            .padding(horizontal = 15.dp, vertical = 9.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            color = if (selected) p.stageAccent else p.stageMuted,
            style = MaterialTheme.typography.labelLarge,
            textAlign = TextAlign.Center,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
