package top.syngnat.deskpeer.ui

import android.graphics.Bitmap
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performScrollTo
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import top.syngnat.deskpeer.ui.design.DeskPeerThemeStyle
import top.syngnat.deskpeer.ui.design.components.ThemeGallery
import java.io.File
import java.io.FileOutputStream

/** Manual visual-acceptance helper for the three themes x light/dark matrix. */
@RunWith(AndroidJUnit4::class)
class ThemeGalleryVisualTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun captureThemeGallery() {
        var preset by mutableStateOf(DeskPeerThemeStyle.PRESET_12T)
        var dark by mutableStateOf(false)
        compose.setContent {
            key(preset, dark) {
                ThemeGallery(DeskPeerThemeStyle.resolve(preset, dark))
            }
        }
        for (theme in listOf("12t", "n4", "minimal")) {
            for (isDark in listOf(false, true)) {
                compose.runOnUiThread {
                    preset = theme
                    dark = isDark
                }
                compose.waitForIdle()
                compose.onNodeWithText("Button").performScrollTo()
                compose.waitForIdle()
                val suffix = if (isDark) "dark" else "light"
                save("$theme-$suffix-top")
                compose.onNodeWithText("StatusPill").performScrollTo()
                compose.waitForIdle()
                save("$theme-$suffix-middle")
                compose.onNodeWithText("Modal / Toast").performScrollTo()
                compose.waitForIdle()
                save("$theme-$suffix-bottom")
            }
        }
    }

    private fun save(name: String) {
        val bitmap = compose.onRoot().captureToImage().asAndroidBitmap()
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val dir = File(context.getExternalFilesDir(null), "gallery").apply { mkdirs() }
        FileOutputStream(File(dir, "gallery-$name.png")).use { output ->
            bitmap.compress(Bitmap.CompressFormat.PNG, 100, output)
        }
        bitmap.recycle()
    }
}
