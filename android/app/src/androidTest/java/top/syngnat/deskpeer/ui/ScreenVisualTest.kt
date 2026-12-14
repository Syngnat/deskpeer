package top.syngnat.deskpeer.ui

import android.graphics.Bitmap
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import top.syngnat.deskpeer.AppUiState
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.User
import top.syngnat.deskpeer.ui.screens.GuestCodeScreen
import top.syngnat.deskpeer.ui.screens.HomeScreen
import top.syngnat.deskpeer.ui.screens.SettingsScreen
import top.syngnat.deskpeer.ui.screens.WelcomeScreen
import top.syngnat.deskpeer.ui.theme.DeskPeerTheme
import java.io.File
import java.io.FileOutputStream
import java.time.Instant

@RunWith(AndroidJUnit4::class)
class ScreenVisualTest {
    @get:Rule
    val compose = createComposeRule()

    @Test fun captureWelcome() {
        compose.setContent {
            DeskPeerTheme {
                WelcomeScreen(
                    uiState = AppUiState(booting = false, serverUrl = "https://signal.syngnat.top:8443"),
                    onLogin = { _, _ -> },
                    onRegister = { _, _, _ -> },
                    onGuest = {},
                )
            }
        }
        compose.waitForIdle()
        save("welcome")
    }

    @Test fun captureServerSheet() {
        compose.setContent {
            DeskPeerTheme {
                WelcomeScreen(
                    uiState = AppUiState(booting = false, serverUrl = "https://signal.syngnat.top:8443"),
                    onLogin = { _, _ -> },
                    onRegister = { _, _, _ -> },
                    onGuest = {},
                    onSaveServer = {},
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("Change server address", substring = true).performClick()
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(500)
        save("server-settings")
    }
    @Test fun captureHome() {
        val user = User(id = "u1", email = "hello@example.com")
        val devices = listOf(
            Device(id = "d1", name = "DESKTOP-P68O8P6", platform = "windows", role = "target", online = true, lastSeenAt = Instant.now().toString()),
            Device(id = "d2", name = "Studio Mac Mini", platform = "macos", role = "target", online = true, lastSeenAt = Instant.now().minusSeconds(30).toString()),
        )
        compose.setContent {
            DeskPeerTheme {
                HomeScreen(
                    uiState = AppUiState(booting = false, loggedIn = true, user = user, devices = devices, serverUrl = "https://signal.syngnat.top:8443"),
                    onRefresh = {},
                    onOpenGuest = {},
                    onOpenSettings = {},
                    onConnect = { _, _, _ -> },
                )
            }
        }
        compose.waitForIdle()
        save("home")
    }

    @Test fun captureSettings() {
        compose.setContent {
            DeskPeerTheme {
                SettingsScreen(
                    uiState = AppUiState(booting = false, loggedIn = true, user = User(id = "u1", email = "hello@example.com"), serverUrl = "https://signal.syngnat.top:8443"),
                    onBack = {},
                    onSaveServer = {},
                    onSetForceTurn = {},
                    onSetDecoderMode = {},
                    onSignOut = {},
                )
            }
        }
        compose.waitForIdle()
        save("settings")
    }


    @Test fun captureConnectionSheet() {
        val user = User(id = "u1", email = "hello@example.com")
        compose.setContent {
            DeskPeerTheme {
                HomeScreen(
                    uiState = AppUiState(
                        booting = false,
                        loggedIn = true,
                        user = user,
                        devices = listOf(
                            Device(id = "d1", name = "DESKTOP-P68O8P6", platform = "windows", role = "target", online = true, lastSeenAt = Instant.now().toString()),
                        ),
                        serverUrl = "https://signal.syngnat.top:8443",
                    ),
                    onRefresh = {},
                    onOpenGuest = {},
                    onOpenSettings = {},
                    onConnect = { _, _, _ -> },
                )
            }
        }
        compose.onNodeWithText("DESKTOP-P68O8P6").performClick()
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(500)
        save("connection-sheet")
    }

    @Test fun directConnectionDoesNotRequestPin() {
        var connected: Device? = null
        var connectedPin: String? = "sentinel"
        val device = Device(id = "d1", name = "DESKTOP-P68O8P6", platform = "windows", role = "target", online = true)
        compose.setContent {
            DeskPeerTheme {
                HomeScreen(
                    uiState = AppUiState(
                        booting = false,
                        loggedIn = true,
                        user = User(id = "u1", email = "hello@example.com"),
                        devices = listOf(device),
                        serverUrl = "https://signal.syngnat.top:8443",
                    ),
                    onRefresh = {},
                    onOpenGuest = {},
                    onOpenSettings = {},
                    onConnect = { target, pin, _ -> connected = target; connectedPin = pin },
                )
            }
        }
        compose.onNodeWithText(device.name).performClick()
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(500)
        val directTitle = InstrumentationRegistry.getInstrumentation().targetContext.getString(R.string.direct_option_title)
        compose.onNodeWithText(directTitle).performClick()
        compose.waitForIdle()
        assertEquals(device.id, connected?.id)
        assertNull(connectedPin)
    }
    @Test fun captureGuestCode() {
        compose.setContent {
            DeskPeerTheme {
                GuestCodeScreen(
                    uiState = AppUiState(booting = false, serverUrl = "https://signal.syngnat.top:8443"),
                    onBack = {},
                    onConnect = { _, _, _, _, _ -> },
                )
            }
        }
        compose.waitForIdle()
        InstrumentationRegistry.getInstrumentation().uiAutomation.executeShellCommand("input keyevent 111").close()
        Thread.sleep(300)
        compose.waitForIdle()
        save("guest-code")
    }
    private fun save(name: String) {
        Thread.sleep(800)
        val bitmap = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
        val targetContext = InstrumentationRegistry.getInstrumentation().targetContext
        val dir = File(targetContext.getExternalFilesDir(null), "screens")
        dir.mkdirs()
        FileOutputStream(File(dir, "$name.png")).use { output ->
            bitmap.compress(Bitmap.CompressFormat.PNG, 100, output)
        }
    }
}
