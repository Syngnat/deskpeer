package top.syngnat.deskpeer.ui.minimal

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.outlined.Logout
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.Password
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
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
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.BuildConfig
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.ui.components.QrScannerDialog
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

@Composable
fun MinimalMeScreen(
    uiState: AppUiState,
    onOpenSignIn: () -> Unit,
    onOpenSettings: () -> Unit,
    onOpenAssist: () -> Unit,
    onRefreshDevices: () -> Unit,
    onSignOut: () -> Unit,
    onApproveQrLogin: (String, (Boolean) -> Unit) -> Unit,
    onShowNotice: (String) -> Unit,
    onChangePassword: () -> Unit = {},
) {
    val p = LocalDeskPeerPalette.current
    var showAccountSheet by rememberSaveable { mutableStateOf(false) }
    var showQrScanner by rememberSaveable { mutableStateOf(false) }
    val loggedIn = uiState.loggedIn
    val deviceCount = uiState.devices.size
    val onlineCount = uiState.devices.count { it.online }
    val favoriteCount = uiState.devices.count { it.favorite }
    val initial = uiState.user?.email?.firstOrNull()?.uppercase() ?: "G"

    if (showQrScanner) {
        QrScannerDialog(
            onScanned = { scanned ->
                showQrScanner = false
                onApproveQrLogin(scanned) { }
            },
            onDismiss = { showQrScanner = false },
        )
    }

    Column(
        Modifier
            .fillMaxSize()
            .background(p.bg)
            .windowInsetsPadding(WindowInsets.statusBars.only(WindowInsetsSides.Top))
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 20.dp),
    ) {
        Spacer(Modifier.height(10.dp))
        Text(
            text = stringResource(R.string.minimal_tab_me),
            color = p.textPrimary,
            fontSize = 26.sp,
            fontWeight = FontWeight.Bold,
        )
        Spacer(Modifier.height(16.dp))

        DesignCard(
            modifier = Modifier.fillMaxWidth(),
            padding = 16.dp,
            onClick = {
                if (loggedIn) {
                    showAccountSheet = true
                } else {
                    onOpenSignIn()
                }
            },
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                MinimalAvatar(initial, size = 54.dp)
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                    Text(
                        text = uiState.user?.email ?: stringResource(R.string.settings_sign_in_cta),
                        color = p.textPrimary,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = if (loggedIn) {
                            stringResource(R.string.minimal_signed_in_summary, deviceCount, onlineCount)
                        } else {
                            stringResource(R.string.minimal_sign_in_hint)
                        },
                        color = p.textMuted,
                        fontSize = 12.sp,
                        maxLines = 1,
                    )
                }
                Icon(
                    Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                    contentDescription = null,
                    tint = p.textMuted,
                )
            }
        }

        Spacer(Modifier.height(12.dp))
        DesignCard(modifier = Modifier.fillMaxWidth(), padding = 16.dp) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                MinimalStat(
                    value = deviceCount.toString(),
                    label = stringResource(R.string.bottom_devices),
                )
                MinimalStat(
                    value = onlineCount.toString(),
                    label = stringResource(R.string.filter_online),
                )
                MinimalStat(
                    value = favoriteCount.toString(),
                    label = stringResource(R.string.filter_favorites),
                )
            }
        }

        Spacer(Modifier.height(12.dp))
        Column(
            Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(16.dp))
                .background(p.surface)
                .border(1.dp, p.border, RoundedCornerShape(16.dp)),
        ) {
            var first = true
            if (loggedIn) {
                MinimalMenuRow(
                    icon = Icons.Outlined.QrCodeScanner,
                    label = stringResource(R.string.minimal_scan_qr_login),
                ) { showQrScanner = true }
                MinimalMenuRow(
                    icon = Icons.Outlined.Password,
                    label = stringResource(R.string.change_password_title),
                    showDivider = true,
                ) { onChangePassword() }
                first = false
            }
            MinimalMenuRow(
                icon = Icons.Outlined.Link,
                label = stringResource(R.string.minimal_assist_title),
                showDivider = !first,
            ) { onOpenAssist() }
            first = false
            MinimalMenuRow(
                icon = Icons.Outlined.Settings,
                label = stringResource(R.string.bottom_settings),
                showDivider = true,
            ) { onOpenSettings() }
            MinimalMenuRow(
                icon = Icons.Outlined.Info,
                label = stringResource(R.string.minimal_about),
                showDivider = true,
            ) {
                onShowNotice("DeskPeer v${BuildConfig.VERSION_NAME}")
            }
        }

        Spacer(Modifier.height(24.dp))
        Text(
            text = "DeskPeer v${BuildConfig.VERSION_NAME} · Minimal",
            color = p.textMuted,
            fontSize = 12.sp,
            modifier = Modifier.fillMaxWidth(),
            textAlign = androidx.compose.ui.text.style.TextAlign.Center,
        )
        Spacer(Modifier.height(24.dp))
    }

    if (showAccountSheet) {
        MinimalAccountSheet(
            email = uiState.user?.email ?: "",
            onDismiss = { showAccountSheet = false },
            onRefresh = {
                showAccountSheet = false
                onRefreshDevices()
            },
            onChangePassword = {
                showAccountSheet = false
                onChangePassword()
            },
            onSignOut = {
                showAccountSheet = false
                onSignOut()
            },
        )
    }
}

@Composable
private fun MinimalStat(value: String, label: String) {
    val p = LocalDeskPeerPalette.current
    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text(text = value, color = p.textPrimary, fontSize = 20.sp, fontWeight = FontWeight.Bold)
        Text(text = label, color = p.textMuted, fontSize = 12.sp)
    }
}

@Composable
private fun MinimalMenuRow(
    icon: ImageVector,
    label: String,
    showDivider: Boolean = true,
    onClick: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    if (showDivider) {
        HorizontalDivider(
            color = p.border,
            thickness = 1.dp,
            modifier = Modifier.padding(start = 52.dp, end = 16.dp),
        )
    }
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 15.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Icon(icon, contentDescription = null, tint = p.textPrimary, modifier = Modifier.size(21.dp))
        Text(
            text = label,
            color = p.textPrimary,
            fontSize = 14.sp,
            fontWeight = FontWeight.Medium,
            modifier = Modifier.weight(1f),
        )
        Icon(
            Icons.AutoMirrored.Outlined.KeyboardArrowRight,
            contentDescription = null,
            tint = p.textMuted,
            modifier = Modifier.size(20.dp),
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MinimalAccountSheet(
    email: String,
    onDismiss: () -> Unit,
    onRefresh: () -> Unit,
    onChangePassword: () -> Unit,
    onSignOut: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = p.surface,
        contentColor = p.textPrimary,
        dragHandle = {
            Box(
                Modifier
                    .padding(top = 10.dp, bottom = 8.dp)
                    .size(width = 40.dp, height = 4.dp)
                    .clip(CircleShape)
                    .background(p.border),
            )
        },
    ) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp).padding(bottom = 28.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                MinimalAvatar(email.firstOrNull()?.uppercase() ?: "G", size = 48.dp)
                Column(Modifier.weight(1f)) {
                    Text(
                        text = email,
                        color = p.textPrimary,
                        fontSize = 15.sp,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = stringResource(R.string.minimal_my_account),
                        color = p.textMuted,
                        fontSize = 12.sp,
                    )
                }
            }
            Spacer(Modifier.height(18.dp))
            Row(
                Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(14.dp))
                    .background(p.surfaceAlt)
                    .clickable(onClick = onRefresh)
                    .padding(horizontal = 14.dp, vertical = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Icon(Icons.Outlined.Refresh, contentDescription = null, tint = p.accent, modifier = Modifier.size(19.dp))
                Text(
                    text = stringResource(R.string.action_refresh),
                    color = p.textPrimary,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier.weight(1f),
                )
            }
            Spacer(Modifier.height(10.dp))
            Row(
                Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(14.dp))
                    .background(p.surfaceAlt)
                    .clickable(onClick = onChangePassword)
                    .padding(horizontal = 14.dp, vertical = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Icon(Icons.Outlined.Password, contentDescription = null, tint = p.accent, modifier = Modifier.size(19.dp))
                Text(
                    text = stringResource(R.string.change_password_title),
                    color = p.textPrimary,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier.weight(1f),
                )
            }
            Spacer(Modifier.height(10.dp))
            Row(
                Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(14.dp))
                    .background(p.dangerSoft)
                    .clickable(onClick = onSignOut)
                    .padding(horizontal = 14.dp, vertical = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Icon(Icons.AutoMirrored.Outlined.Logout, contentDescription = null, tint = p.danger, modifier = Modifier.size(19.dp))
                Text(
                    text = stringResource(R.string.action_sign_out),
                    color = p.danger,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.weight(1f),
                )
            }
            Spacer(Modifier.height(12.dp))
            DesignButton(
                label = stringResource(R.string.action_cancel),
                variant = DesignButtonVariant.Secondary,
                modifier = Modifier.fillMaxWidth(),
                onClick = onDismiss,
            )
        }
    }
}
