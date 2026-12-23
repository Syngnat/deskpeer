package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Warning
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.TurnNodeInfo
import top.syngnat.deskpeer.core.session.HostCodecRecommendation
import top.syngnat.deskpeer.core.session.ResolutionPreset
import top.syngnat.deskpeer.core.session.SessionQuality
import top.syngnat.deskpeer.core.session.TurnNodeProbeResult
import top.syngnat.deskpeer.core.session.VideoCodec
import top.syngnat.deskpeer.core.session.resolveHostCodecRecommendation
import top.syngnat.deskpeer.core.session.resolveSessionBitrateDisplayState
import top.syngnat.deskpeer.ui.components.codecRecommendationMessage
import top.syngnat.deskpeer.ui.design.components.Slider as DesignSlider
import top.syngnat.deskpeer.ui.design.components.SliderVariant as DesignSliderVariant
import top.syngnat.deskpeer.ui.n4.kit.N4StageChip
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
fun N4QualityDrawerContent(
    quality: SessionQuality,
    availableCodecs: List<VideoCodec>,
    activeCodec: VideoCodec,
    remoteHardwareEncoders: List<VideoCodec> = emptyList(),
    localHardwareDecodeCodecs: Set<VideoCodec> = emptySet(),
    fps: Int?,
    frameWidth: Int?,
    frameHeight: Int?,
    decoderImplementation: String?,
    framesReceived: Long?,
    framesDecoded: Long?,
    framesDropped: Long?,
    pathLabel: String,
    rttMs: Int?,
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
    onBitrateMbps: (Int) -> Unit,
    onSelectTurnNode: (String) -> Unit = {},
    onRefreshTurnNodes: () -> Unit = {},
    onRetryWithTurn: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    Column(
        modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
    ) {
        val cardShape = RoundedCornerShape(N4TokensGen.RadiusMd)
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(cardShape)
                .background(n4.stageRaised, cardShape)
                .border(1.dp, n4.stageBorder, cardShape)
                .padding(N4TokensGen.SpaceS3),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(stringResource(R.string.quality_stats_title), color = n4.stageAccent, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
            val streamText = if (frameWidth != null && frameHeight != null && fps != null) {
                "${frameWidth}×$frameHeight · ${fps} fps"
            } else {
                stringResource(R.string.quality_stats_pending)
            }
            N4StatLine(stringResource(R.string.quality_stats_stream), streamText)
            N4StatLine(stringResource(R.string.quality_stats_decoder), decoderImplementation ?: activeCodec.name)
            if (framesDecoded != null && framesReceived != null) {
                N4StatLine(
                    stringResource(R.string.quality_stats_frames),
                    stringResource(R.string.quality_stats_frames_value, framesDecoded, framesReceived, framesDropped ?: 0L),
                )
            }
            val routeText = buildString {
                append(pathLabel.ifBlank { "WebRTC" })
                if (rttMs != null) append(" · ${rttMs} ms")
            }
            N4StatLine("ICE", routeText)
        }

        Text(stringResource(R.string.quality_fps), color = n4.stageMuted, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
        Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
            N4StageChip(stringResource(R.string.quality_30), quality.fps == 30, { onFps(30) }, Modifier.weight(1f))
            N4StageChip(stringResource(R.string.quality_60), quality.fps == 60, { onFps(60) }, Modifier.weight(1f))
            N4StageChip(stringResource(R.string.quality_90), quality.fps == 90, { onFps(90) }, Modifier.weight(1f))
            N4StageChip(stringResource(R.string.quality_120), quality.fps == 120, { onFps(120) }, Modifier.weight(1f))
        }

        Text(stringResource(R.string.quality_resolution), color = n4.stageMuted, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
        Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
            N4StageChip(stringResource(R.string.quality_720), quality.resolution == ResolutionPreset.P720, { onResolution(ResolutionPreset.P720) }, Modifier.weight(1f))
            N4StageChip(stringResource(R.string.quality_1080), quality.resolution == ResolutionPreset.P1080, { onResolution(ResolutionPreset.P1080) }, Modifier.weight(1f))
            N4StageChip(stringResource(R.string.quality_1440), quality.resolution == ResolutionPreset.P1440, { onResolution(ResolutionPreset.P1440) }, Modifier.weight(1f))
        }
        Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
            N4StageChip(stringResource(R.string.quality_2160), quality.resolution == ResolutionPreset.P2160, { onResolution(ResolutionPreset.P2160) }, Modifier.weight(1f))
            N4StageChip(stringResource(R.string.quality_native), quality.resolution == ResolutionPreset.NATIVE, { onResolution(ResolutionPreset.NATIVE) }, Modifier.weight(1f))
        }

        Text(stringResource(R.string.quality_codec), color = n4.stageMuted, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
        val codecs = listOf(VideoCodec.HEVC, VideoCodec.AV1, VideoCodec.H264, VideoCodec.VP9, VideoCodec.VP8)
        val selectedCodec = if (quality.codec.isRtp) quality.codec else activeCodec
        Row(horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
            codecs.forEach { codec ->
                val isSupported = availableCodecs.isEmpty() || codec in availableCodecs
                val label = if (codec == VideoCodec.H264) "H.264" else codec.name
                N4StageChip(
                    label = label,
                    selected = selectedCodec == codec && isSupported,
                    onClick = { onCodec(codec) },
                    modifier = Modifier.weight(1f),
                    enabled = isSupported,
                )
            }
        }
        if (availableCodecs.isNotEmpty() && codecs.any { it !in availableCodecs }) {
            Text(
                text = stringResource(R.string.quality_codec_disabled_hint),
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
            )
        }
        val recommendation = resolveHostCodecRecommendation(
            selectedCodec = quality.codec,
            activeCodec = activeCodec,
            negotiatedCodecs = availableCodecs,
            remoteHardwareEncoders = remoteHardwareEncoders,
            localHardwareDecodeCodecs = localHardwareDecodeCodecs,
        )
        if (recommendation != null) {
            N4CodecRecommendationBanner(
                recommendation = recommendation,
                onSwitchToHardwareHevc = { onCodec(VideoCodec.HEVC) },
            )
        }

        val isTurnSession = isForceTurn || pathLabel.equals("TURN", ignoreCase = true)
        N4BitrateControlBlock(
            bitrateCapMbps = quality.maxBitrateMbps,
            relayBitrateCapMbps = relayBitrateCapMbps,
            isTurn = isTurnSession,
            relayNodeMaxKbps = activeTurnMaxKbps,
            onBitrateMbps = onBitrateMbps,
        )

        N4TurnNodeSelector(
            preferredTurnNode = preferredTurnNode,
            turnNodes = turnNodes,
            turnProbes = turnProbes,
            turnProbeBusy = turnProbeBusy,
            activeTurnHost = activeTurnHost,
            onStage = true,
            isForceTurn = isForceTurn,
            onSelectTurnNode = onSelectTurnNode,
            onRefreshTurnNodes = onRefreshTurnNodes,
        )

        HorizontalDivider(color = n4.stageBorder)
        val turnShape = RoundedCornerShape(N4TokensGen.RadiusMd)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clip(turnShape)
                .background(n4.stageAccent.copy(alpha = 0.16f), turnShape)
                .border(1.dp, n4.stageAccent, turnShape)
                .clickable(onClick = onRetryWithTurn)
                .padding(horizontal = N4TokensGen.SpaceS4, vertical = N4TokensGen.SpaceS3),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(Icons.Outlined.Refresh, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(17.dp))
            Spacer(Modifier.width(N4TokensGen.SpaceS2))
            Text(stringResource(R.string.session_switch_turn), color = n4.stageAccent, fontSize = N4TokensGen.TextSm, fontWeight = FontWeight.SemiBold)
        }
    }
}

@Composable
private fun N4BitrateControlBlock(
    bitrateCapMbps: Int,
    relayBitrateCapMbps: Int,
    isTurn: Boolean,
    relayNodeMaxKbps: Int,
    onBitrateMbps: (Int) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val display = resolveSessionBitrateDisplayState(
        isTurn = isTurn,
        relayNodeMaxKbps = relayNodeMaxKbps,
        p2pBitrateCapMbps = bitrateCapMbps,
        relayBitrateCapMbps = relayBitrateCapMbps,
    )
    val range = display.range
    val sliderMin = range.minMbps.toFloat()
    val sliderMax = range.maxMbps.toFloat()
    val initialSlider = display.selectedMbps.toFloat().coerceIn(sliderMin, sliderMax)
    var sliderValue by remember(range.minMbps, range.maxMbps) { mutableFloatStateOf(initialSlider) }
    LaunchedEffect(display.selectedMbps, range.minMbps, range.maxMbps) { sliderValue = initialSlider }
    val displayValue = if (display.isAuto && sliderValue.roundToInt() == display.selectedMbps) {
        stringResource(R.string.quality_bitrate_auto_value, range.autoMbps)
    } else {
        stringResource(R.string.quality_bitrate_mbps, sliderValue.roundToInt())
    }

    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            Text(stringResource(R.string.quality_bitrate), color = n4.stageMuted, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.SemiBold)
            range.capLabel?.let { capLabel ->
                DesignStatusPill(
                    text = capLabel,
                    foregroundColor = n4.stageAccent,
                    backgroundColor = n4.stageAccent.copy(alpha = 0.16f),
                    dot = false,
                )
            }
        }
        Text(displayValue, color = n4.stageAccent, fontSize = N4TokensGen.TextXs, fontFamily = FontFamily.Monospace, fontWeight = FontWeight.SemiBold)
    }
    if (range.maxMbps > range.minMbps) {
        DesignSlider(
            value = sliderValue.coerceIn(sliderMin, sliderMax),
            onValueChange = { sliderValue = it },
            onValueChangeFinished = { onBitrateMbps(sliderValue.roundToInt().coerceIn(range.minMbps, range.maxMbps)) },
            variant = DesignSliderVariant.Stage,
            valueRange = sliderMin..sliderMax,
            midValue = range.autoMbps.toFloat().coerceIn(sliderMin, sliderMax),
            step = 1f,
        )
    }
    val chipGap = if (range.presets.size >= 4) N4TokensGen.SpaceS1 else N4TokensGen.SpaceS2
    Row(horizontalArrangement = Arrangement.spacedBy(chipGap)) {
        N4StageChip(stringResource(R.string.quality_bitrate_auto), display.isAuto, { onBitrateMbps(0) }, Modifier.weight(1f))
        range.presets.forEach { mbps ->
            N4StageChip("${mbps}M", !display.isAuto && display.effectiveCapMbps == mbps, { onBitrateMbps(mbps) }, Modifier.weight(1f))
        }
    }
}

@Composable
private fun N4CodecRecommendationBanner(
    recommendation: HostCodecRecommendation,
    onSwitchToHardwareHevc: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
    val btnShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val message = codecRecommendationMessage(recommendation)
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.warningSoft, shape)
            .border(1.dp, n4.warning.copy(alpha = 0.45f), shape)
            .padding(N4TokensGen.SpaceS3),
        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        Row(
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
            verticalAlignment = Alignment.Top,
        ) {
            Icon(
                Icons.Outlined.Warning,
                contentDescription = null,
                tint = n4.warning,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = message,
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                modifier = Modifier.weight(1f),
            )
        }
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp)
                .clip(btnShape)
                .background(n4.stageAccent, btnShape)
                .clickable(role = Role.Button, onClick = onSwitchToHardwareHevc)
                .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = stringResource(R.string.quality_codec_switch_hw_hevc),
                color = n4.stageAccentText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
            )
        }
    }
}

@Composable
private fun N4StatLine(label: String, value: String) {
    val n4 = LocalN4Palette.current
    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
        Text(label, color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
        Text(value, color = n4.stageText, fontSize = N4TokensGen.TextXs, fontFamily = FontFamily.Monospace, fontWeight = FontWeight.SemiBold)
    }
}
