package top.syngnat.deskpeer

import android.app.Activity
import android.app.KeyguardManager
import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.viewModels
import androidx.compose.foundation.background
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.view.WindowCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import top.syngnat.deskpeer.core.i18n.AppLanguage
import top.syngnat.deskpeer.core.security.SecureStore
import top.syngnat.deskpeer.service.UpdateDownloadService
import top.syngnat.deskpeer.ui.AppRoot
import top.syngnat.deskpeer.ui.components.DeskPeerMark
import top.syngnat.deskpeer.ui.design.components.Card as DesignCard
import top.syngnat.deskpeer.ui.design.components.CardVariant as DesignCardVariant
import top.syngnat.deskpeer.ui.n4.kit.N4BrandMark
import top.syngnat.deskpeer.ui.n4.styles.ProvideN4Theme
import top.syngnat.deskpeer.ui.theme.DeskPeerTheme
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant

class MainActivity : ComponentActivity() {
    private val viewModel: AppViewModel by viewModels()
    private var locked by mutableStateOf(false)
    private var backgrounded = false
    private var awaitingUnlock = false
    private var activeLanguage = AppLanguage.SYSTEM

    private val unlockLauncher = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
        awaitingUnlock = false
        if (result.resultCode == Activity.RESULT_OK) {
            locked = false
            backgrounded = false
        }
    }

    override fun attachBaseContext(newBase: Context) {
        activeLanguage = SecureStore.savedLanguageTag(newBase)
        super.attachBaseContext(AppLanguage.wrapSaved(newBase, activeLanguage))
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        handleUpdateInstallIntent(intent)
        WindowCompat.setDecorFitsSystemWindows(window, false)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
        )
        setContent {
            val prefs = viewModel.accountPreferences.collectAsStateWithLifecycle().value
            val languageTag = AppLanguage.normalize(prefs.language)
            LaunchedEffect(languageTag) {
                if (languageTag != activeLanguage) {
                    AppLanguage.applyToProcess(application, languageTag)
                    recreate()
                }
            }
            val systemDark = isSystemInDarkTheme()
            val useDark = when (prefs.colorMode.trim().lowercase()) {
                "light" -> false
                "dark" -> true
                else -> systemDark
            }
            LaunchedEffect(useDark) {
                enableEdgeToEdge(
                    statusBarStyle = if (useDark) SystemBarStyle.dark(Color.TRANSPARENT) else SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT),
                    navigationBarStyle = if (useDark) SystemBarStyle.dark(Color.TRANSPARENT) else SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT),
                )
            }
            DeskPeerTheme(
                themePreset = prefs.themePreset,
                colorMode = prefs.colorMode,
            ) {
                ProvideN4Theme(colorMode = prefs.colorMode) {
                    val useN4 = prefs.themePreset.equals("n4", ignoreCase = true)
                    Box(Modifier.fillMaxSize()) {
                        AppRoot(viewModel)
                        if (locked) {
                            val p = LocalDeskPeerPalette.current
                            Box(
                                modifier = Modifier.fillMaxSize().background(p.bg),
                                contentAlignment = Alignment.Center,
                            ) {
                                if (useN4) {
                                    DesignCard(
                                        variant = DesignCardVariant.Hero,
                                        modifier = Modifier.widthIn(max = 336.dp).padding(24.dp),
                                        padding = 24.dp,
                                        gap = 0.dp,
                                    ) {
                                        Column(
                                            horizontalAlignment = Alignment.CenterHorizontally,
                                            verticalArrangement = Arrangement.spacedBy(10.dp),
                                        ) {
                                            N4BrandMark(56.dp)
                                            Spacer(Modifier.height(4.dp))
                                            Text(
                                                stringResource(R.string.lock_screen_title),
                                                color = p.textPrimary,
                                                style = MaterialTheme.typography.headlineMedium,
                                                textAlign = TextAlign.Center,
                                            )
                                            Text(
                                                stringResource(R.string.lock_screen_body),
                                                color = p.textSecondary,
                                                style = MaterialTheme.typography.bodyMedium,
                                                textAlign = TextAlign.Center,
                                            )
                                            Spacer(Modifier.height(6.dp))
                                            DesignButton(
                                                label = stringResource(R.string.lock_screen_unlock),
                                                onClick = ::promptDeviceUnlock,
                                                variant = DesignButtonVariant.Primary,
                                                fullWidth = false,
                                            )
                                        }
                                    }
                                } else {
                                    Column(
                                        modifier = Modifier.widthIn(max = 320.dp).padding(24.dp),
                                        horizontalAlignment = Alignment.CenterHorizontally,
                                        verticalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        DeskPeerMark(54.dp)
                                        Spacer(Modifier.height(6.dp))
                                        Text(
                                            stringResource(R.string.lock_screen_title),
                                            color = p.textPrimary,
                                            style = MaterialTheme.typography.headlineMedium,
                                            textAlign = TextAlign.Center,
                                        )
                                        Text(
                                            stringResource(R.string.lock_screen_body),
                                            color = p.textSecondary,
                                            style = MaterialTheme.typography.bodyMedium,
                                            textAlign = TextAlign.Center,
                                        )
                                        Spacer(Modifier.height(8.dp))
                                        DesignButton(
                                            label = stringResource(R.string.lock_screen_unlock),
                                            onClick = ::promptDeviceUnlock,
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleUpdateInstallIntent(intent)
    }

    override fun onStart() {
        super.onStart()
        (application as? DeskPeerApp)?.container?.update?.setAppInForeground(true)
        viewModel.setAppInForeground(true)
        val state = viewModel.uiState.value
        if (!state.biometricLock || !viewModel.isLoggedInSnapshot()) {
            locked = false
            backgrounded = false
            return
        }
        if (backgrounded && !awaitingUnlock) {
            backgrounded = false
            locked = true
            promptDeviceUnlock()
        }
    }

    override fun onStop() {
        super.onStop()
        (application as? DeskPeerApp)?.container?.update?.setAppInForeground(false)
        if (!isChangingConfigurations) {
            viewModel.setAppInForeground(false)
        }
        val state = viewModel.uiState.value
        if (!isChangingConfigurations && !awaitingUnlock && state.biometricLock && viewModel.isLoggedInSnapshot()) {
            backgrounded = true
        }
    }

    private fun handleUpdateInstallIntent(intent: Intent?) {
        if (intent?.getBooleanExtra(UpdateDownloadService.EXTRA_INSTALL_UPDATE, false) != true) {
            return
        }
        intent.removeExtra(UpdateDownloadService.EXTRA_INSTALL_UPDATE)
        val updateManager = (application as? DeskPeerApp)?.container?.update ?: return
        UpdateDownloadService.clearReadyNotification(this)
        if (!updateManager.install()) {
            updateManager.openDialog()
        }
    }

    @Suppress("DEPRECATION")
    private fun promptDeviceUnlock() {
        val km = getSystemService(Context.KEYGUARD_SERVICE) as? KeyguardManager
        if (km == null || !km.isDeviceSecure) {
            locked = false
            awaitingUnlock = false
            return
        }
        val intent = km.createConfirmDeviceCredentialIntent(
            getString(R.string.lock_screen_title),
            getString(R.string.lock_screen_body),
        )
        if (intent == null) {
            locked = false
            awaitingUnlock = false
            return
        }
        awaitingUnlock = true
        unlockLauncher.launch(intent)
    }
}
