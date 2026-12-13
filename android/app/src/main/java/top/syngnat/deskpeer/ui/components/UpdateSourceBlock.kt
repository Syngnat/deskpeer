package top.syngnat.deskpeer.ui.components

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
import androidx.compose.material3.MaterialTheme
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
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
fun UpdateSourceBlock(
    selectedMode: UpdateSourceMode,
    probing: Boolean,
    probe: UpdateSourceProbeSummary?,
    mirrorConfigured: Boolean,
    onSelectMode: (UpdateSourceMode) -> Unit,
    onProbe: (Boolean) -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    LaunchedEffect(Unit) { onProbe(false) }

    val mirrorReachable = probe?.mirror?.reachable == true
    val mirrorRtt = probe?.mirror?.rttMs
    val githubReachable = probe?.github?.reachable == true
    val githubRtt = probe?.github?.rttMs

    fun rttTint(ms: Int?): Color = when {
        ms == null || ms <= 0 -> p.danger
        ms < 120 -> p.success
        ms < 300 -> p.warning
        else -> p.danger
    }

    val autoPill: Pair<String, Color> = when {
        probing -> stringResource(R.string.update_source_testing) to p.textMuted
        probe == null -> stringResource(R.string.update_source_shenzhen_first) to p.textMuted
        mirrorConfigured && mirrorReachable && mirrorRtt != null ->
            stringResource(R.string.update_source_preferred_ms, mirrorRtt) to rttTint(mirrorRtt)
        githubReachable && githubRtt != null ->
            stringResource(R.string.update_source_fallback_ms, githubRtt) to p.warning
        else -> stringResource(R.string.update_source_unreachable) to p.danger
    }
    val mirrorPill: Pair<String, Color> = when {
        probing -> stringResource(R.string.update_source_testing) to p.textMuted
        probe == null -> "" to p.textMuted
        !mirrorConfigured -> stringResource(R.string.update_source_not_configured) to p.textMuted
        mirrorReachable && mirrorRtt != null -> stringResource(R.string.update_source_rtt_ms, mirrorRtt) to rttTint(mirrorRtt)
        else -> stringResource(R.string.update_source_unreachable) to p.danger
    }
    val ghPill: Pair<String, Color> = when {
        probing -> stringResource(R.string.update_source_testing) to p.textMuted
        probe == null -> "" to p.textMuted
        githubReachable && githubRtt != null -> stringResource(R.string.update_source_rtt_ms, githubRtt) to rttTint(githubRtt)
        else -> stringResource(R.string.update_source_unreachable) to p.danger
    }

    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = stringResource(R.string.update_source_label),
            color = p.textMuted,
            style = MaterialTheme.typography.labelMedium,
            modifier = Modifier.weight(1f),
        )
        Row(
            modifier = Modifier
                .clip(RoundedCornerShape(8.dp))
                .background(p.surfaceAlt)
                .border(1.dp, p.border, RoundedCornerShape(8.dp))
                .clickable(enabled = !probing) { onProbe(true) }
                .padding(horizontal = 10.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Icon(Icons.Outlined.Refresh, contentDescription = null, tint = p.textMuted, modifier = Modifier.size(13.dp))
            Text(
                text = stringResource(if (probing) R.string.update_source_testing else R.string.update_source_retest),
                color = p.textPrimary,
                style = MaterialTheme.typography.labelSmall,
            )
        }
    }
    Spacer(Modifier.height(8.dp))
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(p.surfaceAlt)
            .border(1.dp, p.border, RoundedCornerShape(12.dp))
            .padding(6.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        ClassicUpdateSourceRow(
            title = stringResource(R.string.update_source_auto_title),
            subtitle = stringResource(R.string.update_source_auto_subtitle),
            pillText = autoPill.first,
            pillTint = autoPill.second,
            selected = selectedMode == UpdateSourceMode.AUTO,
            onClick = { onSelectMode(UpdateSourceMode.AUTO) },
        )
        ClassicUpdateSourceRow(
            title = stringResource(R.string.update_source_mirror_title),
            subtitle = stringResource(R.string.update_source_mirror_subtitle),
            pillText = mirrorPill.first,
            pillTint = mirrorPill.second,
            selected = selectedMode == UpdateSourceMode.MIRROR,
            onClick = { onSelectMode(UpdateSourceMode.MIRROR) },
        )
        ClassicUpdateSourceRow(
            title = stringResource(R.string.update_source_github_title),
            subtitle = stringResource(R.string.update_source_github_subtitle),
            pillText = ghPill.first,
            pillTint = ghPill.second,
            selected = selectedMode == UpdateSourceMode.GITHUB,
            onClick = { onSelectMode(UpdateSourceMode.GITHUB) },
        )
    }
}

@Composable
private fun ClassicUpdateSourceRow(
    title: String,
    subtitle: String,
    pillText: String,
    pillTint: Color,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val shape = RoundedCornerShape(10.dp)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(if (selected) p.accentSoft else p.surface)
            .border(1.dp, if (selected) p.accentBorder else p.border, shape)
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
                        Modifier.background(p.accent)
                    } else {
                        Modifier.border(1.5.dp, p.border, CircleShape)
                    },
                ),
            contentAlignment = Alignment.Center,
        ) {
            if (selected) {
                Icon(Icons.Outlined.Check, contentDescription = null, tint = p.accentText, modifier = Modifier.size(11.dp))
            }
        }
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = title,
                color = p.textPrimary,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = subtitle,
                color = p.textMuted,
                style = MaterialTheme.typography.bodySmall,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (pillText.isNotEmpty()) {
            DesignStatusPill(text = pillText, tint = pillTint)
        }
    }
}
