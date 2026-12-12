package top.syngnat.deskpeer.ui.components

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.ui.design.components.ScreenBackground as DesignScreenBackground
import top.syngnat.deskpeer.ui.n4.motion.N4MotionTokensGen
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
fun DeskPeerMark(size: Dp = 44.dp, modifier: Modifier = Modifier) {
    val p = LocalDeskPeerPalette.current
    val shape = RoundedCornerShape(percent = 24)
    val borderWidth = maxOf(1.dp, size * 0.028f)
    val borderColor = if (p.dark) Color(0xFFE8DFCE) else Color(0xFFD5CCB9)
    Box(
        modifier = modifier
            .size(size)
            .clip(shape)
            .background(Color(0xFFFDF9EE), shape)
            .border(borderWidth, borderColor, shape),
        contentAlignment = Alignment.Center,
    ) {
        Image(
            painter = painterResource(R.drawable.ic_launcher_foreground),
            contentDescription = null,
            modifier = Modifier
                .fillMaxSize()
                .graphicsLayer(scaleX = 1.32f, scaleY = 1.32f),
        )
    }
}

@Composable
fun BrandLockup(
    modifier: Modifier = Modifier,
    compact: Boolean = false,
) {
    val p = LocalDeskPeerPalette.current
    Row(
        modifier = modifier,
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(9.dp),
    ) {
        DeskPeerMark(if (compact) 28.dp else 32.dp)
        Column {
            Text(
                text = "DeskPeer",
                color = p.textPrimary,
                fontWeight = FontWeight.SemiBold,
                fontSize = if (compact) 16.sp else 18.sp,
                letterSpacing = (-0.2).sp,
            )
            if (!compact) {
                Text(
                    text = "12T OPTICAL",
                    color = p.accent,
                    fontWeight = FontWeight.Bold,
                    fontSize = 9.5.sp,
                    letterSpacing = 1.2.sp,
                )
            }
        }
    }
}

@Composable
fun TopBackBar(
    title: String,
    onBack: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
    trailing: (@Composable () -> Unit)? = null,
) {
    val p = LocalDeskPeerPalette.current
    Row(
        modifier = modifier
            .fillMaxWidth()
            .height(52.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (onBack != null) {
            IconButton(onClick = onBack, modifier = Modifier.size(48.dp)) {
                Icon(Icons.AutoMirrored.Outlined.ArrowBack, contentDescription = stringResource(R.string.accessibility_back), tint = p.textPrimary)
            }
        }
        Text(
            title,
            color = p.textPrimary,
            style = MaterialTheme.typography.titleLarge,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        trailing?.invoke()
    }
}

@Composable
fun BootScreen(message: String) {
    val p = LocalDeskPeerPalette.current
    DesignScreenBackground(applyBottomInsets = true) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(32.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            DeskPeerMark(58.dp)
            Spacer(Modifier.height(18.dp))
            Text(
                "DeskPeer",
                color = p.textPrimary,
                fontWeight = FontWeight.SemiBold,
                fontSize = 21.sp,
            )
            Spacer(Modifier.height(20.dp))
            CircularProgressIndicator(
                modifier = Modifier.size(24.dp),
                color = p.accent,
                strokeWidth = 2.dp,
            )
            Spacer(Modifier.height(16.dp))
            Text(
                message,
                color = p.textSecondary,
                style = MaterialTheme.typography.bodyMedium,
                textAlign = TextAlign.Center,
            )
        }
    }
}
