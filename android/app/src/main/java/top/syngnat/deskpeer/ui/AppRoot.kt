package top.syngnat.deskpeer.ui

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.ui.components.BootScreen
import top.syngnat.deskpeer.ui.components.ChangePasswordSheet
import top.syngnat.deskpeer.ui.components.ForgotPasswordSheet
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.components.BottomBar as DesignBottomBar
import top.syngnat.deskpeer.ui.design.components.BottomBarItem
import top.syngnat.deskpeer.ui.n4.motion.N4Motion
import top.syngnat.deskpeer.ui.n4.motion.N4MotionTokensGen
import top.syngnat.deskpeer.ui.n4.motion.rememberN4ReducedMotion
import top.syngnat.deskpeer.ui.n4.screens.N4GuestCodeScreen
import top.syngnat.deskpeer.ui.n4.screens.N4HomeScreen
import top.syngnat.deskpeer.ui.n4.screens.N4SessionScreen
import top.syngnat.deskpeer.ui.n4.screens.N4SettingsScreen
import top.syngnat.deskpeer.ui.n4.screens.N4WelcomeScreen
import top.syngnat.deskpeer.ui.screens.GuestCodeScreen
import top.syngnat.deskpeer.ui.screens.HomeScreen
import top.syngnat.deskpeer.ui.screens.SessionScreen
import top.syngnat.deskpeer.ui.screens.SettingsScreen
import top.syngnat.deskpeer.ui.screens.WelcomeScreen
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.ui.minimal.ROUTE_MINIMAL_ME
import top.syngnat.deskpeer.ui.minimal.MinimalAssistScreen
import top.syngnat.deskpeer.ui.minimal.MinimalHomeScreen
import top.syngnat.deskpeer.ui.minimal.MinimalMeScreen
import top.syngnat.deskpeer.ui.minimal.MinimalTab
import top.syngnat.deskpeer.ui.minimal.MinimalWelcomeScreen
import top.syngnat.deskpeer.ui.minimal.minimalRouteForTab
import top.syngnat.deskpeer.ui.minimal.minimalTabForRoute

@Composable
fun AppRoot(viewModel: AppViewModel) {
    val booting by viewModel.booting.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val p = LocalDeskPeerPalette.current
    var showBottomBar by remember { mutableStateOf(false) }

    SessionNotificationEffect(viewModel)
    AppAlertsEffect(viewModel, snackbar)

    Box(Modifier.fillMaxSize().background(p.bg)) {
        if (booting) {
            BootScreen(stringResource(R.string.boot_message))
        } else {
            AppNavigation(
                viewModel = viewModel,
                onBottomBarVisibleChanged = { showBottomBar = it },
            )
        }
        SnackbarHost(
            hostState = snackbar,
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom))
                .padding(start = 16.dp, top = 16.dp, end = 16.dp, bottom = if (!booting && showBottomBar) 80.dp else 16.dp),
        )
    }
}

@Composable
private fun SessionNotificationEffect(viewModel: AppViewModel) {
    val hasSession by viewModel.hasSession.collectAsStateWithLifecycle()
    val updateState by viewModel.updateState.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val notificationPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }
    LaunchedEffect(hasSession, updateState.downloading) {
        if ((hasSession || updateState.downloading) && Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }
}

@Composable
private fun AppAlertsEffect(
    viewModel: AppViewModel,
    snackbar: SnackbarHostState,
) {
    val error by viewModel.errorMessage.collectAsStateWithLifecycle()
    val notice by viewModel.noticeMessage.collectAsStateWithLifecycle()
    val sessionWarning by viewModel.pendingSessionWarning.collectAsStateWithLifecycle()

    LaunchedEffect(error) {
        error?.let {
            snackbar.showSnackbar(it)
            viewModel.consumeError()
        }
    }
    LaunchedEffect(notice) {
        notice?.let {
            snackbar.showSnackbar(it)
            viewModel.consumeNotice()
        }
    }
    LaunchedEffect(sessionWarning) {
        sessionWarning?.let {
            snackbar.showSnackbar(it)
            viewModel.consumeSessionWarning()
        }
    }
}

@Composable
private fun AppNavigation(
    viewModel: AppViewModel,
    onBottomBarVisibleChanged: (Boolean) -> Unit,
) {
    val navController = rememberNavController()
    val startDestination = remember {
        if (viewModel.isLoggedInSnapshot()) ROUTE_HOME else ROUTE_WELCOME
    }
    val navBackStackEntry by navController.currentBackStackEntryAsState()
    val currentRoute = navBackStackEntry?.destination?.route ?: startDestination
    val rootUiState by viewModel.uiState.collectAsStateWithLifecycle()
    val useN4 = rootUiState.accountPreferences.themePreset.equals("n4", ignoreCase = true)
    val useMinimal = rootUiState.accountPreferences.themePreset.equals("minimal", ignoreCase = true)
    val showBottomBar = shouldShowBottomBar(currentRoute) && !(useMinimal && currentRoute == ROUTE_SETTINGS)
    val reducedMotion = rememberN4ReducedMotion()
    val designTheme = LocalThemeStyle.current

    LaunchedEffect(showBottomBar) {
        onBottomBarVisibleChanged(showBottomBar)
    }

    fun navigateToRoot(route: String) {
        val startId = navController.graph.startDestinationId
        navController.navigate(route) {
            if (startId != 0) {
                popUpTo(startId) { inclusive = true }
            } else {
                popUpTo(ROUTE_WELCOME) { inclusive = true }
            }
            launchSingleTop = true
        }
    }

    fun goHome() = navigateToRoot(ROUTE_HOME)
    fun goWelcome() = navigateToRoot(ROUTE_WELCOME)

    Column(Modifier.fillMaxSize()) {
        NavHost(
            navController = navController,
            startDestination = startDestination,
            enterTransition = {
                if (reducedMotion) {
                    fadeIn(tween(N4MotionTokensGen.REDUCED_FADE_MS))
                } else {
                    fadeIn(tween(N4MotionTokensGen.POP_IN_MS)) + slideInVertically(N4Motion.softSpring()) { it / 28 }
                }
            },
            exitTransition = {
                fadeOut(tween(if (reducedMotion) N4MotionTokensGen.REDUCED_FADE_MS else N4MotionTokensGen.POP_OUT_MS))
            },
            modifier = Modifier.fillMaxWidth().weight(1f),
        ) {
            composable(ROUTE_WELCOME) {
                val uiState by viewModel.uiState.collectAsStateWithLifecycle()
                if (useMinimal) {
                    MinimalWelcomeScreen(
                        uiState = uiState,
                        onLogin = { email, password -> viewModel.login(email, password, onSuccess = ::goHome) },
                        onRegister = { email, password, code -> viewModel.register(email, password, code, onSuccess = ::goHome) },
                        onSendRegisterCode = viewModel::sendRegistrationCode,
                        onOpenAssist = { navigateToRoot(ROUTE_GUEST) },
                        onSaveServer = { url -> viewModel.saveServerUrl(url) { } },
                        onPingServer = { viewModel.pingSignaling(manual = true) },
                        onForgotPassword = viewModel::openPasswordReset,
                    )
                } else if (useN4) {
                    N4WelcomeScreen(
                        uiState = uiState,
                        onLogin = { email, password -> viewModel.login(email, password, onSuccess = ::goHome) },
                        onRegister = { email, password, code -> viewModel.register(email, password, code, onSuccess = ::goHome) },
                        onSendRegisterCode = viewModel::sendRegistrationCode,
                        onGuest = { navigateToRoot(ROUTE_GUEST) },
                        onSaveServer = { url -> viewModel.saveServerUrl(url) { } },
                        onPingServer = { viewModel.pingSignaling(manual = true) },
                        onForgotPassword = viewModel::openPasswordReset,
                        applyBottomInsets = false,
                    )
                } else {
                    WelcomeScreen(
                        uiState = uiState,
                        onLogin = { email, password -> viewModel.login(email, password, onSuccess = ::goHome) },
                        onRegister = { email, password, code -> viewModel.register(email, password, code, onSuccess = ::goHome) },
                        onSendRegisterCode = viewModel::sendRegistrationCode,
                        onGuest = { navigateToRoot(ROUTE_GUEST) },
                        onSaveServer = { url -> viewModel.saveServerUrl(url) { } },
                        onPingServer = { viewModel.pingSignaling(manual = true) },
                        onForgotPassword = viewModel::openPasswordReset,
                        applyBottomInsets = false,
                    )
                }
            }
            composable(ROUTE_HOME) {
                val uiState by viewModel.uiState.collectAsStateWithLifecycle()
                if (useMinimal) {
                    MinimalHomeScreen(
                        uiState = uiState,
                        onRefresh = viewModel::refreshDevices,
                        onOpenAssist = { navigateToRoot(ROUTE_GUEST) },
                        onApproveQrLogin = viewModel::approveQrLogin,
                        onToggleFavorite = viewModel::toggleFavoriteDevice,
                        onSetForceTurn = viewModel::setForceTurn,
                        onShowNotice = viewModel::showNotice,
                        onWakeDevice = { device, relayId -> viewModel.wakeDevice(device, relayId) },
                        onUpdateDevice = viewModel::triggerRemoteDeviceUpdate,
                        onUpdateAllDevices = viewModel::triggerRemoteUpdateAll,
                        onConnect = { device, pin, sessionKind ->
                            viewModel.connectDevice(device, pin, sessionKind) { navController.navigate(ROUTE_SESSION) { launchSingleTop = true } }
                        },
                    )
                } else if (useN4) {
                    N4HomeScreen(
                        uiState = uiState,
                        onRefresh = viewModel::refreshDevices,
                        onOpenGuest = { navigateToRoot(ROUTE_GUEST) },
                        onToggleFavorite = viewModel::toggleFavoriteDevice,
                        onSetForceTurn = viewModel::setForceTurn,
                        onSetDefaultPointerMode = viewModel::setDefaultPointerMode,
                        onApproveQrLogin = viewModel::approveQrLogin,
                        onShowNotice = viewModel::showNotice,
                        onWakeDevice = { device, relayId -> viewModel.wakeDevice(device, relayId) },
                        onUpdateDevice = viewModel::triggerRemoteDeviceUpdate,
                        onUpdateAllDevices = viewModel::triggerRemoteUpdateAll,
                        onConnect = { device, pin, sessionKind ->
                            viewModel.connectDevice(device, pin, sessionKind) { navController.navigate(ROUTE_SESSION) { launchSingleTop = true } }
                        },
                        applyBottomInsets = false,
                    )
                } else {
                    HomeScreen(
                        uiState = uiState,
                        onRefresh = viewModel::refreshDevices,
                        onOpenGuest = { navigateToRoot(ROUTE_GUEST) },
                        onOpenSettings = { navigateToRoot(ROUTE_SETTINGS) },
                        onToggleFavorite = viewModel::toggleFavoriteDevice,
                        onSetForceTurn = viewModel::setForceTurn,
                        onApproveQrLogin = viewModel::approveQrLogin,
                        onShowNotice = viewModel::showNotice,
                        onWakeDevice = { device, relayId -> viewModel.wakeDevice(device, relayId) },
                        onUpdateDevice = viewModel::triggerRemoteDeviceUpdate,
                        onUpdateAllDevices = viewModel::triggerRemoteUpdateAll,
                        onConnect = { device, pin, sessionKind ->
                            viewModel.connectDevice(device, pin, sessionKind) { navController.navigate(ROUTE_SESSION) { launchSingleTop = true } }
                        },
                        showBottomBar = false,
                        applyBottomInsets = false,
                    )
                }
            }
            composable(ROUTE_GUEST) {
                val uiState by viewModel.uiState.collectAsStateWithLifecycle()
                if (useMinimal) {
                    MinimalAssistScreen(
                        uiState = uiState,
                        onSetForceTurn = viewModel::setForceTurn,
                        onClearError = viewModel::consumeError,
                        onConnect = { code, permissionMode, pin, unattendedMode, sessionKind ->
                            viewModel.joinGuest(code, pin, requireUnattended = unattendedMode) {
                                viewModel.connectGuest(permissionMode, sessionKind) {
                                    navController.navigate(ROUTE_SESSION) { launchSingleTop = true }
                                }
                            }
                        },
                    )
                } else if (useN4) {
                    N4GuestCodeScreen(
                        uiState = uiState,
                        onSetForceTurn = viewModel::setForceTurn,
                        onClearError = viewModel::consumeError,
                        onConnect = { code, permissionMode, pin, unattendedMode, sessionKind ->
                            viewModel.joinGuest(code, pin, requireUnattended = unattendedMode) {
                                viewModel.connectGuest(permissionMode, sessionKind) {
                                    navController.navigate(ROUTE_SESSION) { launchSingleTop = true }
                                }
                            }
                        },
                        applyBottomInsets = false,
                    )
                } else {
                    GuestCodeScreen(
                        uiState = uiState,
                        onBack = null,
                        onSetForceTurn = viewModel::setForceTurn,
                        onClearError = viewModel::consumeError,
                        onConnect = { code, permissionMode, pin, unattendedMode, sessionKind ->
                            viewModel.joinGuest(code, pin, requireUnattended = unattendedMode) {
                                viewModel.connectGuest(permissionMode, sessionKind) {
                                    navController.navigate(ROUTE_SESSION) { launchSingleTop = true }
                                }
                            }
                        },
                        applyBottomInsets = false,
                    )
                }
            }
            composable(ROUTE_MINIMAL_ME) {
                val uiState by viewModel.uiState.collectAsStateWithLifecycle()
                MinimalMeScreen(
                    uiState = uiState,
                    onOpenSignIn = { navigateToRoot(ROUTE_WELCOME) },
                    onOpenSettings = {
                        navController.navigate(ROUTE_SETTINGS) { launchSingleTop = true }
                    },
                    onOpenAssist = { navigateToRoot(ROUTE_GUEST) },
                    onRefreshDevices = viewModel::refreshDevices,
                    onSignOut = { viewModel.logout { goWelcome() } },
                    onApproveQrLogin = viewModel::approveQrLogin,
                    onShowNotice = viewModel::showNotice,
                    onChangePassword = viewModel::openChangePassword,
                )
            }
            composable(ROUTE_SETTINGS) {
                val uiState by viewModel.uiState.collectAsStateWithLifecycle()
                val updateState by viewModel.updateState.collectAsStateWithLifecycle()
                LaunchedEffect(uiState.loggedIn) {
                    if (uiState.loggedIn) {
                        viewModel.refreshCustomIce()
                    }
                    viewModel.refreshTurnNodes(force = false)
                }
                if (useN4) {
                    N4SettingsScreen(
                        uiState = uiState,
                        updateState = updateState,
                        onSaveServer = { url -> viewModel.saveServerUrl(url) { } },
                        onSetForceTurn = viewModel::setForceTurn,
                        onSetDecoderMode = viewModel::setDecoderMode,
                        onSetDefaultPointerMode = viewModel::setDefaultPointerMode,
                        onSelectTurnNode = { host -> viewModel.selectTurnNode(host, reconnectActiveSession = false) },
                        onRefreshTurnNodes = { viewModel.refreshTurnNodes(force = true) },
                        onSaveCustomIce = viewModel::saveCustomIce,
                        onResetCustomIce = viewModel::resetCustomIce,
                        onSaveUpdateProxy = viewModel::saveUpdateProxy,
                        onTestUpdateProxy = viewModel::testUpdateProxy,
                        onResetUpdateProxy = viewModel::resetUpdateProxy,
                        onSetUpdateSourceMode = viewModel::setUpdateSourceMode,
                        onProbeUpdateSources = viewModel::probeUpdateSources,
                        onUpdatePreferences = viewModel::updateAccountPreferences,
                        onUpdateTouchSettings = viewModel::updateTouchSettings,
                        onApproveQrLogin = viewModel::approveQrLogin,
                        onPingServer = { viewModel.pingSignaling(manual = true) },
                        onSignIn = { navigateToRoot(routeForTab(MobileTab.PRIMARY, viewModel.isLoggedInSnapshot())) },
                        onSignOut = { viewModel.logout { goWelcome() } },
                        onChangePassword = viewModel::openChangePassword,
                        onCheckUpdate = viewModel::checkForUpdates,
                        onDownloadUpdate = viewModel::downloadUpdate,
                        onDownloadAndInstallUpdate = viewModel::downloadAndInstallUpdate,
                        onCancelUpdateDownload = viewModel::cancelUpdateDownload,
                        onOpenUpdateDialog = viewModel::openUpdateDialog,
                        onDismissUpdateDialog = viewModel::dismissUpdateDialog,
                        onInstallUpdate = viewModel::installUpdate,
                        onOpenUpdateInstallSettings = viewModel::openUpdateInstallSettings,
                        onOpenUpdateReleases = viewModel::openUpdateReleasesPage,
                        applyBottomInsets = false,
                    )
                } else {
                    SettingsScreen(
                        uiState = uiState,
                        onBack = if (useMinimal) ({ navController.popBackStack() }) else null,
                        onSaveServer = { url -> viewModel.saveServerUrl(url) { } },
                        onSetForceTurn = viewModel::setForceTurn,
                        onSetDecoderMode = viewModel::setDecoderMode,
                        onSelectTurnNode = { host -> viewModel.selectTurnNode(host, reconnectActiveSession = false) },
                        onRefreshTurnNodes = { viewModel.refreshTurnNodes(force = true) },
                        onSaveCustomIce = viewModel::saveCustomIce,
                        onResetCustomIce = viewModel::resetCustomIce,
                        onSaveUpdateProxy = viewModel::saveUpdateProxy,
                        onTestUpdateProxy = viewModel::testUpdateProxy,
                        onResetUpdateProxy = viewModel::resetUpdateProxy,
                        onSetUpdateSourceMode = viewModel::setUpdateSourceMode,
                        onProbeUpdateSources = viewModel::probeUpdateSources,
                        onUpdatePreferences = viewModel::updateAccountPreferences,
                        onUpdateTouchSettings = viewModel::updateTouchSettings,
                        onApproveQrLogin = viewModel::approveQrLogin,
                        onPingServer = { viewModel.pingSignaling(manual = true) },
                        onSignIn = { navigateToRoot(routeForTab(MobileTab.PRIMARY, viewModel.isLoggedInSnapshot())) },
                        onSignOut = { viewModel.logout { goWelcome() } },
                        onChangePassword = viewModel::openChangePassword,
                        updateState = updateState,
                        onCheckUpdate = viewModel::checkForUpdates,
                        onDownloadUpdate = viewModel::downloadUpdate,
                        onDownloadAndInstallUpdate = viewModel::downloadAndInstallUpdate,
                        onCancelUpdateDownload = viewModel::cancelUpdateDownload,
                        onOpenUpdateDialog = viewModel::openUpdateDialog,
                        onDismissUpdateDialog = viewModel::dismissUpdateDialog,
                        onInstallUpdate = viewModel::installUpdate,
                        onOpenUpdateInstallSettings = viewModel::openUpdateInstallSettings,
                        onOpenUpdateReleases = viewModel::openUpdateReleasesPage,
                        applyBottomInsets = false,
                    )
                }
            }
            composable(ROUTE_SESSION) {
                val hasSession by viewModel.hasSession.collectAsStateWithLifecycle()
                if (hasSession) {
                    val onExitSession: () -> Unit = {
                        val wasGuest = viewModel.uiState.value.guestMode
                        val destination = postSessionDestination(viewModel.isLoggedInSnapshot(), wasGuest)
                        viewModel.leaveSession { navigateToRoot(destination) }
                    }
                    if (useN4) {
                        N4SessionScreen(viewModel = viewModel, onExit = onExitSession)
                    } else {
                        SessionScreen(viewModel = viewModel, onExit = onExitSession)
                    }
                } else {
                    LaunchedEffect(Unit) {
                        if (!navController.popBackStack()) {
                            if (viewModel.isLoggedInSnapshot()) goHome() else goWelcome()
                        }
                    }
                }
            }
        }
        if (showBottomBar) {
            if (useMinimal) {
                DesignBottomBar(
                    items = listOf(
                        BottomBarItem(
                            id = MinimalTab.DEVICES.name,
                            label = stringResource(R.string.home_greeting),
                            icon = Icons.Outlined.Devices,
                        ),
                        BottomBarItem(
                            id = MinimalTab.ASSIST.name,
                            label = stringResource(R.string.minimal_tab_assist),
                            icon = Icons.Outlined.QrCodeScanner,
                        ),
                        BottomBarItem(
                            id = MinimalTab.ME.name,
                            label = stringResource(R.string.minimal_tab_me),
                            icon = Icons.Outlined.Person,
                        ),
                    ),
                    selectedId = minimalTabForRoute(currentRoute).name,
                    onSelect = { id ->
                        val dest = minimalRouteForTab(MinimalTab.valueOf(id), viewModel.isLoggedInSnapshot())
                        if (currentRoute != dest) {
                            navigateToRoot(dest)
                        }
                    },
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(designTheme.colors.surface)
                        .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom)),
                )
            } else if (useN4) {
                val loggedIn = rootUiState.loggedIn
                DesignBottomBar(
                    items = listOf(
                        BottomBarItem(
                            id = MobileTab.PRIMARY.name,
                            label = stringResource(if (loggedIn) R.string.bottom_devices else R.string.bottom_sign_in),
                            icon = if (loggedIn) Icons.Outlined.Devices else Icons.Outlined.Person,
                        ),
                        BottomBarItem(
                            id = MobileTab.GUEST.name,
                            label = stringResource(R.string.bottom_code),
                            icon = Icons.Outlined.QrCodeScanner,
                        ),
                        BottomBarItem(
                            id = MobileTab.SETTINGS.name,
                            label = stringResource(R.string.bottom_settings),
                            icon = Icons.Outlined.Settings,
                        ),
                    ),
                    selectedId = tabForRoute(currentRoute).name,
                    onSelect = { id ->
                        val dest = routeForTab(MobileTab.valueOf(id), viewModel.isLoggedInSnapshot())
                        if (currentRoute != dest) {
                            navigateToRoot(dest)
                        }
                    },
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(designTheme.colors.canvas)
                        .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom))
                        .padding(
                            horizontal = designTheme.spacing.lg,
                            vertical = designTheme.spacing.sm,
                        ),
                )
            } else {
                val loggedIn = rootUiState.loggedIn
                DesignBottomBar(
                    items = listOf(
                        BottomBarItem(
                            id = MobileTab.PRIMARY.name,
                            label = stringResource(if (loggedIn) R.string.bottom_devices else R.string.bottom_sign_in),
                            icon = if (loggedIn) Icons.Outlined.Devices else Icons.Outlined.Person,
                        ),
                        BottomBarItem(
                            id = MobileTab.GUEST.name,
                            label = stringResource(R.string.bottom_code),
                            icon = Icons.Outlined.QrCodeScanner,
                        ),
                        BottomBarItem(
                            id = MobileTab.SETTINGS.name,
                            label = stringResource(R.string.bottom_settings),
                            icon = Icons.Outlined.Settings,
                        ),
                    ),
                    selectedId = tabForRoute(currentRoute).name,
                    onSelect = { id ->
                        val dest = routeForTab(MobileTab.valueOf(id), viewModel.isLoggedInSnapshot())
                        if (currentRoute != dest) {
                            navigateToRoot(dest)
                        }
                    },
                    modifier = Modifier
                        .fillMaxWidth()
                        .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom)),
                )
            }
        }
    }
    if (rootUiState.passwordResetOpen) {
        ForgotPasswordSheet(
            initialEmail = rootUiState.passwordResetInitialEmail,
            sendingCode = rootUiState.passwordResetSending,
            submitting = rootUiState.passwordResetSubmitting,
            cooldownSec = rootUiState.passwordResetCooldownSec,
            error = rootUiState.passwordResetError,
            notice = rootUiState.passwordResetNotice,
            onSendCode = viewModel::sendPasswordResetCode,
            onConfirmReset = viewModel::confirmPasswordReset,
            onDismiss = viewModel::closePasswordReset,
        )
    }
    if (rootUiState.changePasswordOpen && rootUiState.loggedIn) {
        ChangePasswordSheet(
            busy = rootUiState.changePasswordBusy,
            error = rootUiState.changePasswordError,
            onSubmit = viewModel::submitChangePassword,
            onDismiss = viewModel::closeChangePassword,
        )
    }
}
