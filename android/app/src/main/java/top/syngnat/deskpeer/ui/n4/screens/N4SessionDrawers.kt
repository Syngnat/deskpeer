package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Monitor
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.MonitorInfo
import top.syngnat.deskpeer.core.session.PointerControlMode
import top.syngnat.deskpeer.core.session.SessionChromeState
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.ui.n4.kit.N4StageAdaptiveDrawer
import top.syngnat.deskpeer.ui.n4.kit.N4StageChip
import top.syngnat.deskpeer.ui.design.components.ToggleSwitch as DesignToggleSwitch
import top.syngnat.deskpeer.ui.design.components.ToggleVariant as DesignToggleVariant
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

enum class N4SessionDrawer { NONE, MONITORS, QUALITY, GESTURES }

@Composable
fun N4SessionDrawerHost(
    activeDrawer: N4SessionDrawer,
    landscape: Boolean,
    state: SessionChromeState,
    engine: SessionEngine?,
    viewModel: AppViewModel,
    pointerMode: PointerControlMode,
    showMouseButtons: Boolean,
    showEdgeMouseButtons: Boolean = true,
    portraitSplitDeck: Boolean,
    autoRotate: Boolean = true,
    onPointerModeChange: (PointerControlMode) -> Unit,
    onShowMouseButtonsChange: (Boolean) -> Unit,
    onShowEdgeMouseButtonsChange: (Boolean) -> Unit = {},
    onPortraitSplitDeckChange: (Boolean) -> Unit,
    onAutoRotateChange: (Boolean) -> Unit = {},
    onMonitorSelected: (Int) -> Unit,
    onDismiss: () -> Unit,
) {
    val drawerTitle = when (activeDrawer) {
        N4SessionDrawer.MONITORS -> stringResource(R.string.monitors_title)
        N4SessionDrawer.QUALITY -> stringResource(R.string.quality_title)
        N4SessionDrawer.GESTURES -> stringResource(R.string.gestures_title)
        N4SessionDrawer.NONE -> ""
    }
    N4StageAdaptiveDrawer(
        visible = activeDrawer != N4SessionDrawer.NONE,
        landscape = landscape,
        title = drawerTitle,
        onDismiss = onDismiss,
    ) {
        when (activeDrawer) {
            N4SessionDrawer.MONITORS -> N4MonitorDrawerContent(
                monitors = state.monitors,
                selectedMonitor = state.selectedMonitor,
                onSelect = onMonitorSelected,
            )
            N4SessionDrawer.QUALITY -> if (engine != null) {
                val live by engine.state.collectAsStateWithLifecycle()
                val appUiState by viewModel.uiState.collectAsStateWithLifecycle()
                LaunchedEffect(Unit) { viewModel.refreshTurnNodes(force = false) }
                N4QualityDrawerContent(
                    quality = live.quality,
                    availableCodecs = live.negotiatedVideoCodecs,
                    activeCodec = live.videoCodec,
                    remoteHardwareEncoders = live.remoteHardwareEncoders,
                    localHardwareDecodeCodecs = appUiState.hardwareDecodeCodecs,
                    fps = live.fps,
                    frameWidth = live.frameWidth,
                    frameHeight = live.frameHeight,
                    decoderImplementation = live.decoderImplementation,
                    framesReceived = live.framesReceived,
                    framesDecoded = live.framesDecoded,
                    framesDropped = live.framesDropped,
                    pathLabel = live.pathLabel,
                    rttMs = live.rttMs,
                    preferredTurnNode = appUiState.preferredTurnNode,
                    turnNodes = appUiState.turnNodes,
                    turnProbes = appUiState.turnProbes,
                    turnProbeBusy = appUiState.turnProbeBusy,
                    activeTurnHost = live.activeTurnHost.ifEmpty { appUiState.activeTurnHost },
                    activeTurnMaxKbps = live.activeTurnMaxKbps,
                    relayBitrateCapMbps = live.relayBitrateCapMbps,
                    isForceTurn = engine.isForceTurn,
                    onFps = { engine.setQuality(fps = it) },
                    onResolution = { engine.setQuality(resolution = it) },
                    onCodec = { codec ->
                        engine.setQuality(codec = codec)
                        viewModel.updateAccountPreferences(
                            viewModel.uiState.value.accountPreferences.copy(defaultCodec = codec.wireValue),
                        )
                    },
                    onBitrateMbps = { mbps -> viewModel.setSessionBitrateCapMbps(mbps) },
                    onSelectTurnNode = { host ->
                        onDismiss()
                        viewModel.selectTurnNode(host, reconnectActiveSession = true)
                    },
                    onRefreshTurnNodes = { viewModel.refreshTurnNodes(force = true) },
                    onRetryWithTurn = { onDismiss(); viewModel.retrySessionWithTurn() },
                )
            }
            N4SessionDrawer.GESTURES -> N4GesturesDrawerContent(
                pointerMode = pointerMode,
                showMouseButtons = showMouseButtons,
                showEdgeMouseButtons = showEdgeMouseButtons,
                portraitSplitDeck = portraitSplitDeck,
                autoRotate = autoRotate,
                onPointerModeChange = onPointerModeChange,
                onShowMouseButtonsChange = onShowMouseButtonsChange,
                onShowEdgeMouseButtonsChange = onShowEdgeMouseButtonsChange,
                onPortraitSplitDeckChange = onPortraitSplitDeckChange,
                onAutoRotateChange = onAutoRotateChange,
            )
            N4SessionDrawer.NONE -> Unit
        }
    }
}

@Composable
fun N4MonitorDrawerContent(
    monitors: List<MonitorInfo>,
    selectedMonitor: Int?,
    onSelect: (Int) -> Unit,
) {
    val n4 = LocalN4Palette.current
    Column(
        modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
    ) {
        if (monitors.size > 1) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(N4TokensGen.RadiusMd))
                    .background(n4.stageBg)
                    .border(1.dp, n4.stageBorder, RoundedCornerShape(N4TokensGen.RadiusMd))
                    .padding(N4TokensGen.SpaceS3),
                horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
            ) {
                monitors.forEachIndexed { idx, mon ->
                    val active = mon.id == selectedMonitor
                    val tileShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .height(64.dp)
                            .clip(tileShape)
                            .background(if (active) n4.stageAccent.copy(alpha = 0.2f) else n4.stageRaised, tileShape)
                            .border(1.dp, if (active) n4.stageAccent else n4.stageBorder, tileShape)
                            .clickable { onSelect(mon.id) },
                        contentAlignment = Alignment.Center,
                    ) {
                        Column(horizontalAlignment = Alignment.CenterHorizontally) {
                            Text(
                                text = "${idx + 1}",
                                color = if (active) n4.stageAccent else n4.stageText,
                                fontSize = N4TokensGen.TextMd,
                                fontWeight = FontWeight.Bold,
                            )
                            Text(
                                text = "${mon.width}×${mon.height}",
                                color = n4.stageMuted,
                                fontSize = N4TokensGen.TextXs,
                                fontFamily = FontFamily.Monospace,
                            )
                        }
                    }
                }
            }
        }
        monitors.forEachIndexed { idx, mon ->
            val selected = mon.id == selectedMonitor
            val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(shape)
                    .background(if (selected) n4.stageAccent.copy(alpha = 0.14f) else n4.stageRaised, shape)
                    .border(1.dp, if (selected) n4.stageAccent else n4.stageBorder, shape)
                    .clickable { onSelect(mon.id) }
                    .padding(N4TokensGen.SpaceS3),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(Icons.Outlined.Monitor, contentDescription = null, tint = if (selected) n4.stageAccent else n4.stageMuted, modifier = Modifier.size(20.dp))
                Spacer(Modifier.width(N4TokensGen.SpaceS3))
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = mon.name.ifBlank { stringResource(R.string.monitor_display_name, idx + 1) },
                        color = n4.stageText,
                        fontSize = N4TokensGen.TextBase,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    val hz = if (mon.refreshRate > 0) " · ${mon.refreshRate}Hz" else ""
                    val prim = if (mon.primary) " · ${stringResource(R.string.monitor_primary)}" else ""
                    Text(
                        text = "${mon.width}×${mon.height}$hz$prim",
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontFamily = FontFamily.Monospace,
                    )
                }
                if (selected) {
                    Icon(Icons.Outlined.Check, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(18.dp))
                }
            }
        }
    }
}

@Composable
fun N4GesturesDrawerContent(
    pointerMode: PointerControlMode,
    showMouseButtons: Boolean,
    showEdgeMouseButtons: Boolean = true,
    portraitSplitDeck: Boolean,
    autoRotate: Boolean = true,
    onPointerModeChange: (PointerControlMode) -> Unit,
    onShowMouseButtonsChange: (Boolean) -> Unit,
    onShowEdgeMouseButtonsChange: (Boolean) -> Unit = {},
    onPortraitSplitDeckChange: (Boolean) -> Unit,
    onAutoRotateChange: (Boolean) -> Unit = {},
) {
    val n4 = LocalN4Palette.current
    Column(
        modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
    ) {
        Text(stringResource(R.string.control_mode_title), color = n4.stageMuted, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
        Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
            N4StageChip(stringResource(R.string.control_mode_virtual_mouse), pointerMode.isVirtualMouse, { onPointerModeChange(PointerControlMode.VIRTUAL_MOUSE) }, Modifier.weight(1f))
            N4StageChip(stringResource(R.string.control_mode_direct), !pointerMode.isVirtualMouse, { onPointerModeChange(PointerControlMode.DIRECT_TOUCH) }, Modifier.weight(1f))
        }

        Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween) {
            Column(modifier = Modifier.weight(1f).padding(end = N4TokensGen.SpaceS2)) {
                Text(stringResource(R.string.show_mouse_buttons_title), color = n4.stageText, fontSize = N4TokensGen.TextSm, fontWeight = FontWeight.Medium)
                Text(stringResource(R.string.show_mouse_buttons_hint), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
            }
            DesignToggleSwitch(
                checked = showMouseButtons,
                onCheckedChange = onShowMouseButtonsChange,
                variant = DesignToggleVariant.Stage,
            )
        }

        Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween) {
            Column(modifier = Modifier.weight(1f).padding(end = N4TokensGen.SpaceS2)) {
                Text(stringResource(R.string.show_edge_mouse_buttons_title), color = n4.stageText, fontSize = N4TokensGen.TextSm, fontWeight = FontWeight.Medium)
                Text(stringResource(R.string.show_edge_mouse_buttons_hint), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
            }
            DesignToggleSwitch(
                checked = showEdgeMouseButtons,
                onCheckedChange = onShowEdgeMouseButtonsChange,
                variant = DesignToggleVariant.Stage,
            )
        }

        Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween) {
            Column(modifier = Modifier.weight(1f).padding(end = N4TokensGen.SpaceS2)) {
                Text(stringResource(R.string.portrait_deck_title), color = n4.stageText, fontSize = N4TokensGen.TextSm, fontWeight = FontWeight.Medium)
                Text(stringResource(R.string.portrait_deck_hint), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
            }
            DesignToggleSwitch(
                checked = portraitSplitDeck,
                onCheckedChange = onPortraitSplitDeckChange,
                variant = DesignToggleVariant.Stage,
            )
        }

        Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween) {
            Column(modifier = Modifier.weight(1f).padding(end = N4TokensGen.SpaceS2)) {
                Text(stringResource(R.string.session_auto_rotate_title), color = n4.stageText, fontSize = N4TokensGen.TextSm, fontWeight = FontWeight.Medium)
                Text(stringResource(R.string.session_auto_rotate_hint), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
            }
            DesignToggleSwitch(
                checked = autoRotate,
                onCheckedChange = onAutoRotateChange,
                variant = DesignToggleVariant.Stage,
            )
        }

        HorizontalDivider(color = n4.stageBorder)
        listOf(
            R.string.gestures_click_title to R.string.gestures_click_body,
            R.string.gestures_scroll_title to R.string.gestures_scroll_body,
            R.string.gestures_zoom_title to R.string.gestures_zoom_body,
            R.string.gestures_three_finger_title to R.string.gestures_three_finger_body,
        ).forEach { (titleRes, bodyRes) ->
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(N4TokensGen.RadiusMd))
                    .background(n4.stageRaised)
                    .border(1.dp, n4.stageBorder, RoundedCornerShape(N4TokensGen.RadiusMd))
                    .padding(N4TokensGen.SpaceS3),
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Text(stringResource(titleRes), color = n4.stageText, fontSize = N4TokensGen.TextSm, fontWeight = FontWeight.SemiBold)
                Text(stringResource(bodyRes), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
            }
        }
    }
}
