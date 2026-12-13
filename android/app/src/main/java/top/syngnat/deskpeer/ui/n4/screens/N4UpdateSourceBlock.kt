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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.update.UpdateSourceMode
import top.syngnat.deskpeer.core.update.UpdateSourceProbeSummary
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4UpdateSourceBlock(
    selectedMode: UpdateSourceMode,
    probing: Boolean,
    probe: UpdateSourceProbeSummary?,
    mirrorConfigured: Boolean,
    onSelectMode: (UpdateSourceMode) -> Unit,
    onProbe: (Boolean) -> Unit,
) {
    val n4 = LocalN4Palette.current
    LaunchedEffect(Unit) { onProbe(false) }

    val mirrorReachable = probe?.mirror?.reachable == true
    val mirrorRtt = probe?.mirror?.rttMs
    val githubReachable = probe?.github?.reachable == true
    val githubRtt = probe?.github?.rttMs

    fun rttColors(ms: Int?): Pair<Color, Color> = when {
        ms == null || ms <= 0 -> n4.danger to n4.dangerSoft
        ms < 120 -> n4.success to n4.successSoft
        ms < 300 -> n4.warning to n4.warningSoft
        else -> n4.danger to n4.dangerSoft
    }

    val (autoPill, autoFg, autoBg, autoDot) = when {
        probing -> Quad(stringResource(R.string.update_source_testing), n4.textMuted, n4.grooveStart, false)
        probe == null -> Quad(stringResource(R.string.update_source_shenzhen_first), n4.textMuted, n4.grooveStart, false)
        mirrorConfigured && mirrorReachable && mirrorRtt != null -> {
            val (fg, bg) = rttColors(mirrorRtt)
            Quad(stringResource(R.string.update_source_preferred_ms, mirrorRtt), fg, bg, true)
        }
        githubReachable && githubRtt != null -> {
            Quad(stringResource(R.string.update_source_fallback_ms, githubRtt), n4.warning, n4.warningSoft, true)
        }
        else -> Quad(stringResource(R.string.update_source_unreachable), n4.danger, n4.dangerSoft, true)
    }

    val (mirrorPill, mirrorFg, mirrorBg, mirrorDot) = when {
        probing -> Quad(stringResource(R.string.update_source_testing), n4.textMuted, n4.grooveStart, false)
        probe == null -> Quad("", n4.textMuted, n4.grooveStart, false)
        !mirrorConfigured -> Quad(stringResource(R.string.update_source_not_configured), n4.textMuted, n4.grooveStart, false)
        mirrorReachable && mirrorRtt != null -> {
            val (fg, bg) = rttColors(mirrorRtt)
            Quad(stringResource(R.string.update_source_rtt_ms, mirrorRtt), fg, bg, true)
        }
        else -> Quad(stringResource(R.string.update_source_unreachable), n4.danger, n4.dangerSoft, true)
    }

    val (ghPill, ghFg, ghBg, ghDot) = when {
        probing -> Quad(stringResource(R.string.update_source_testing), n4.textMuted, n4.grooveStart, false)
        probe == null -> Quad("", n4.textMuted, n4.grooveStart, false)
        githubReachable && githubRtt != null -> {
            val (fg, bg) = rttColors(githubRtt)
            Quad(stringResource(R.string.update_source_rtt_ms, githubRtt), fg, bg, true)
        }
        else -> Quad(stringResource(R.string.update_source_unreachable), n4.danger, n4.dangerSoft, true)
    }

    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        Text(
            text = stringResource(R.string.update_source_label),
            color = n4.textSecondary,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier.weight(1f),
        )
        Row(
            modifier = Modifier
                .clip(RoundedCornerShape(N4TokensGen.RadiusSm))
                .background(n4.grooveStart)
                .border(1.dp, n4.divider, RoundedCornerShape(N4TokensGen.RadiusSm))
                .clickable(enabled = !probing) { onProbe(true) }
                .padding(horizontal = 10.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.Refresh,
                contentDescription = null,
                tint = n4.textSecondary,
                modifier = Modifier.size(13.dp),
            )
            Text(
                text = stringResource(if (probing) R.string.update_source_testing else R.string.update_source_retest),
                color = n4.textSecondary,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.Medium,
            )
        }
    }

    Spacer(Modifier.height(N4TokensGen.SpaceS2))
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(N4TokensGen.RadiusMd))
            .background(n4.grooveStart)
            .border(1.dp, n4.divider, RoundedCornerShape(N4TokensGen.RadiusMd))
            .padding(6.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        N4UpdateSourceRow(
            title = stringResource(R.string.update_source_auto_title),
            subtitle = stringResource(R.string.update_source_auto_subtitle),
            pillText = autoPill,
            pillFg = autoFg,
            pillBg = autoBg,
            pillDot = autoDot,
            selected = selectedMode == UpdateSourceMode.AUTO,
            onClick = { onSelectMode(UpdateSourceMode.AUTO) },
        )
        N4UpdateSourceRow(
            title = stringResource(R.string.update_source_mirror_title),
            subtitle = stringResource(R.string.update_source_mirror_subtitle),
            pillText = mirrorPill,
            pillFg = mirrorFg,
            pillBg = mirrorBg,
            pillDot = mirrorDot,
            selected = selectedMode == UpdateSourceMode.MIRROR,
            onClick = { onSelectMode(UpdateSourceMode.MIRROR) },
        )
        N4UpdateSourceRow(
            title = stringResource(R.string.update_source_github_title),
            subtitle = stringResource(R.string.update_source_github_subtitle),
            pillText = ghPill,
            pillFg = ghFg,
            pillBg = ghBg,
            pillDot = ghDot,
            selected = selectedMode == UpdateSourceMode.GITHUB,
            onClick = { onSelectMode(UpdateSourceMode.GITHUB) },
        )
    }
}

@Composable
private fun N4UpdateSourceRow(
    title: String,
    subtitle: String,
    pillText: String,
    pillFg: Color,
    pillBg: Color,
    pillDot: Boolean,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val bg = if (selected) n4.thumbStart else n4.rowIdleStart
    val border = if (selected) n4.focusRing else n4.divider
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(bg)
            .border(1.dp, border, shape)
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(
            modifier = Modifier
                .size(16.dp)
                .clip(CircleShape)
                .then(
                    if (selected) {
                        Modifier.background(n4.focusRing)
                    } else {
                        Modifier.border(1.5.dp, n4.divider, CircleShape)
                    },
                ),
            contentAlignment = Alignment.Center,
        ) {
            if (selected) {
                Icon(
                    imageVector = Icons.Outlined.Check,
                    contentDescription = null,
                    tint = n4.textOnPrimary,
                    modifier = Modifier.size(11.dp),
                )
            }
        }
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = title,
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextSm,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = subtitle,
                color = n4.textMuted,
                fontSize = N4TokensGen.TextXs,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (pillText.isNotEmpty()) {
            DesignStatusPill(
                text = pillText,
                foregroundColor = pillFg,
                backgroundColor = pillBg,
                dot = pillDot,
            )
        }
    }
}

private data class Quad(val text: String, val fg: Color, val bg: Color, val dot: Boolean)
