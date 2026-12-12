package top.syngnat.deskpeer.ui.design.components

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Star
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.ThemeStyle
import top.syngnat.deskpeer.ui.design.ToneRole

/** Preview-only gallery; never wired into app navigation. */
@Composable
fun ThemeGallery(theme: ThemeStyle, modifier: Modifier = Modifier) {
    Column(
        modifier = modifier
            .fillMaxSize()
            .background(theme.colors.canvas)
            .verticalScroll(rememberScrollState())
            .padding(theme.spacing.lg),
        verticalArrangement = Arrangement.spacedBy(theme.spacing.lg),
    ) {
        Text(
            text = "${theme.id} · ${if (theme.dark) "dark" else "light"} · ${theme.material}",
            color = theme.colors.textPrimary,
            fontSize = theme.text.title.size,
            fontWeight = FontWeight.SemiBold,
        )
        GalleryButtons(theme)
        GalleryCards(theme)
        GalleryInputs(theme)
        GalleryPills(theme)
        GalleryRows(theme)
        GalleryList(theme)
        GalleryNavigation(theme)
        GalleryOverlays(theme)
    }
}

@Composable
private fun GallerySection(
    title: String,
    theme: ThemeStyle,
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(theme.spacing.sm)) {
        Text(
            text = title,
            color = theme.colors.textMuted,
            fontSize = theme.text.caption.size,
            fontWeight = FontWeight.SemiBold,
        )
        content()
    }
}

@Composable
private fun GalleryButtons(theme: ThemeStyle) {
    GallerySection("Button", theme) {
        Button(label = "Primary", theme = theme, onClick = {}, fullWidth = true)
        Row(horizontalArrangement = Arrangement.spacedBy(theme.spacing.sm)) {
            Button(
                label = "Secondary",
                theme = theme,
                variant = ButtonVariant.Secondary,
                icon = Icons.Outlined.Star,
                onClick = {},
                modifier = Modifier.weight(1f),
            )
            Button(
                label = "Danger",
                theme = theme,
                variant = ButtonVariant.Danger,
                onClick = {},
                modifier = Modifier.weight(1f),
            )
        }
        Row(horizontalArrangement = Arrangement.spacedBy(theme.spacing.sm)) {
            Button(
                label = "Solid",
                theme = theme,
                variant = ButtonVariant.DangerSolid,
                onClick = {},
                modifier = Modifier.weight(1f),
            )
            Button(
                label = "Disabled",
                theme = theme,
                disabled = true,
                onClick = {},
                modifier = Modifier.weight(1f),
            )
            Button(
                label = "Loading",
                theme = theme,
                loading = true,
                onClick = {},
                modifier = Modifier.weight(1f),
            )
        }
    }
}

@Composable
private fun GalleryCards(theme: ThemeStyle) {
    GallerySection("Card", theme) {
        Card(theme = theme) {
            Text("Base card", color = theme.surface(SurfaceRole.Card).content, fontSize = theme.text.body.size)
            Text("Semantic surface", color = theme.colors.textMuted, fontSize = theme.text.caption.size)
        }
        Card(theme = theme, variant = CardVariant.Hero) {
            Text("Hero card", color = theme.colors.textPrimary, fontSize = theme.text.title.size, fontWeight = FontWeight.SemiBold)
            Text("Ceramic gradient or flat elevation", color = theme.colors.textSecondary, fontSize = theme.text.caption.size)
        }
        Card(theme = theme, variant = CardVariant.Inset) {
            Text("Inset card", color = theme.colors.textSecondary, fontSize = theme.text.label.size)
        }
    }
}

@Composable
private fun GalleryInputs(theme: ThemeStyle) {
    var name by remember { mutableStateOf("desk-peer") }
    var secret by remember { mutableStateOf("") }
    var segment by remember { mutableStateOf(0) }
    GallerySection("Field / Segmented", theme) {
        Field(
            value = name,
            onChange = { name = it },
            theme = theme,
            label = "Device name",
            placeholder = "Enter a name",
            icon = Icons.Outlined.Devices,
        )
        Field(
            value = secret,
            onChange = { secret = it },
            theme = theme,
            label = "Password",
            password = true,
            error = if (secret.length in 1..3) "Too short" else null,
        )
        Segmented(
            items = listOf(
                SegmentItem("Nearby"),
                SegmentItem("Code", badge = "2"),
                SegmentItem("Cloud", disabled = true),
            ),
            selectedIndex = segment,
            onSelect = { segment = it },
            theme = theme,
        )
    }
}

@Composable
private fun GalleryPills(theme: ThemeStyle) {
    GallerySection("StatusPill", theme) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(theme.spacing.xs),
        ) {
            StatusPill("Neutral", theme, tone = ToneRole.Neutral)
            StatusPill("Online", theme, tone = ToneRole.Success)
            StatusPill("Warn", theme, tone = ToneRole.Warning)
            StatusPill("Error", theme, tone = ToneRole.Danger)
            StatusPill("Info", theme, tone = ToneRole.Accent, dot = false)
        }
    }
}

@Composable
private fun GalleryRows(theme: ThemeStyle) {
    var toggleA by remember { mutableStateOf(true) }
    var toggleB by remember { mutableStateOf(false) }
    GallerySection("MenuRow / ToggleRow", theme) {
        MenuRow(
            label = "Settings",
            theme = theme,
            icon = Icons.Outlined.Settings,
            shortcut = "⌘,",
            onClick = {},
        )
        MenuRow(
            label = "Active row",
            theme = theme,
            icon = Icons.Outlined.Devices,
            badge = "3",
            badgeTone = ToneRole.Accent,
            active = true,
            onClick = {},
        )
        MenuRow(label = "Danger action", theme = theme, danger = true, onClick = {})
        MenuRow(label = "Disabled row", theme = theme, disabled = true, onClick = {})
        ToggleRow("Auto connect", toggleA, { toggleA = it }, theme, subtitle = "Reconnect known devices")
        ToggleRow("Relay fallback", toggleB, { toggleB = it }, theme, subtitle = "Use ICE relay when direct fails")
    }
}

@Composable
private fun GalleryList(theme: ThemeStyle) {
    GallerySection("ListRow", theme) {
        ListRow(
            title = "Pixel 9",
            theme = theme,
            subtitle = "online · A1B2C3",
            leading = { GalleryLeadingIcon(Icons.Outlined.Devices, theme) },
            trailing = { StatusPill("Online", theme, tone = ToneRole.Success) },
            selected = true,
            onClick = {},
        )
        ListRow(
            title = "MacBook Pro",
            theme = theme,
            subtitle = "offline",
            leading = { GalleryLeadingIcon(Icons.Outlined.Person, theme) },
            onClick = {},
        )
    }
}

@Composable
private fun GalleryLeadingIcon(icon: ImageVector, theme: ThemeStyle) {
    Box(
        modifier = Modifier
            .size(38.dp)
            .background(theme.colors.accentSoft, androidx.compose.foundation.shape.RoundedCornerShape(theme.radii.sm)),
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, contentDescription = null, tint = theme.colors.accent, modifier = Modifier.size(20.dp))
    }
}

@Composable
private fun GalleryNavigation(theme: ThemeStyle) {
    var selected by remember { mutableStateOf("devices") }
    GallerySection("BottomBar", theme) {
        BottomBar(
            items = listOf(
                BottomBarItem("devices", "Devices", Icons.Outlined.Devices),
                BottomBarItem("code", "Code", Icons.Outlined.QrCodeScanner, badge = "2"),
                BottomBarItem("settings", "Settings", Icons.Outlined.Settings),
            ),
            selectedId = selected,
            onSelect = { selected = it },
            theme = theme,
        )
    }
}

@Composable
private fun GalleryOverlays(theme: ThemeStyle) {
    var showModal by remember { mutableStateOf(false) }
    var showToast by remember { mutableStateOf(true) }
    GallerySection("Modal / Toast", theme) {
        Row(horizontalArrangement = Arrangement.spacedBy(theme.spacing.sm)) {
            Button("Open modal", theme, onClick = { showModal = true }, modifier = Modifier.weight(1f))
            Button(
                label = "Toggle toast",
                theme = theme,
                variant = ButtonVariant.Secondary,
                onClick = { showToast = !showToast },
                modifier = Modifier.weight(1f),
            )
        }
        Box(modifier = Modifier.fillMaxWidth(), contentAlignment = Alignment.TopStart) {
            if (showToast) {
                Toast("Paired with MacBook Pro", theme, tone = ToneRole.Success)
            }
        }
    }
    if (showModal) {
        Modal(theme = theme, title = "Reconnect device", onDismiss = { showModal = false }) {
            Text(
                text = "The previous session will be resumed.",
                color = theme.colors.textSecondary,
                fontSize = theme.text.body.size,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(theme.spacing.sm)) {
                Button("Cancel", theme, variant = ButtonVariant.Secondary, onClick = { showModal = false })
                Button("Reconnect", theme, onClick = { showModal = false })
            }
        }
    }
}
