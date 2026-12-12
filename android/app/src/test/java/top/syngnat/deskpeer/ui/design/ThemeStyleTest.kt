package top.syngnat.deskpeer.ui.design

import androidx.compose.ui.graphics.Color
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

class ThemeStyleTest {

    private val presets = listOf("12t", "minimal", "n4")

    @Test
    fun `all presets resolve every required color role with visible alpha`() {
        presets.forEach { preset ->
            listOf(false, true).forEach { dark ->
                val style = DeskPeerThemeStyle.resolve(preset, dark)
                assertEquals(preset, style.id)
                assertEquals(dark, style.dark)
                colorsOf(style).forEach { (name, color) ->
                    assertTrue("$preset dark=$dark color $name has zero alpha", color.alpha > 0f)
                }
            }
        }
    }

    @Test
    fun `all presets resolve positive text spacing and radius roles`() {
        presets.forEach { preset ->
            listOf(false, true).forEach { dark ->
                val style = DeskPeerThemeStyle.resolve(preset, dark)
                listOf(
                    "title" to style.text.title,
                    "body" to style.text.body,
                    "label" to style.text.label,
                    "caption" to style.text.caption,
                    "mono" to style.text.mono,
                ).forEach { (name, role) ->
                    assertTrue("$preset $name size", role.size.value > 0f)
                    assertTrue("$preset $name weight", role.weight.weight > 0)
                }
                listOf(
                    style.spacing.xs, style.spacing.sm, style.spacing.md,
                    style.spacing.lg, style.spacing.xl,
                ).forEach { assertTrue("$preset spacing", it.value > 0f) }
                listOf(
                    style.radii.xs, style.radii.sm, style.radii.md,
                    style.radii.lg, style.radii.xl, style.radii.pill,
                ).forEach { assertTrue("$preset radius", it.value > 0f) }
            }
        }
    }

    @Test
    fun `all presets resolve complete surfaces and tones`() {
        presets.forEach { preset ->
            listOf(false, true).forEach { dark ->
                val style = DeskPeerThemeStyle.resolve(preset, dark)
                SurfaceRole.values().forEach { role ->
                    val surface = style.surface(role)
                    assertTrue("$preset $role fill alpha", surface.fill.alpha > 0f)
                    assertTrue("$preset $role content alpha", surface.content.alpha > 0f)
                    assertTrue("$preset $role radius", surface.radius.value > 0f)
                    assertTrue("$preset $role border width", surface.borderWidth.value >= 0f)
                }
                ToneRole.values().forEach { role ->
                    val tone = style.tone(role)
                    assertTrue("$preset $role bg", tone.bg.alpha > 0f)
                    assertTrue("$preset $role fg", tone.fg.alpha > 0f)
                    assertTrue("$preset $role dot", tone.dot.alpha > 0f)
                }
            }
        }
    }

    @Test
    fun `light and dark palettes differ for every preset`() {
        presets.forEach { preset ->
            val light = DeskPeerThemeStyle.resolve(preset, dark = false)
            val dark = DeskPeerThemeStyle.resolve(preset, dark = true)
            assertNotEquals("$preset canvas", light.colors.canvas, dark.colors.canvas)
            assertNotEquals("$preset surface", light.colors.surface, dark.colors.surface)
            assertNotEquals("$preset textPrimary", light.colors.textPrimary, dark.colors.textPrimary)
        }
    }

    @Test
    fun `high contrast changes core text and focus roles`() {
        presets.forEach { preset ->
            listOf(false, true).forEach { dark ->
                val normal = DeskPeerThemeStyle.resolve(preset, dark, highContrast = false)
                val contrast = DeskPeerThemeStyle.resolve(preset, dark, highContrast = true)
                assertNotEquals(
                    "$preset dark=$dark textPrimary high contrast",
                    normal.colors.textPrimary,
                    contrast.colors.textPrimary,
                )
                assertNotEquals(
                    "$preset dark=$dark focusRing high contrast",
                    normal.colors.focusRing,
                    contrast.colors.focusRing,
                )
            }
        }
    }

    @Test
    fun `n4 stays ceramic and reuses generated n4 tokens`() {
        val light = DeskPeerThemeStyle.resolve("n4", dark = false)
        val dark = DeskPeerThemeStyle.resolve("n4", dark = true)
        assertEquals(MaterialKind.Ceramic, light.material)
        assertEquals(MaterialKind.Ceramic, dark.material)
        assertEquals(N4TokensGen.LightCanvasBg, light.colors.canvas)
        assertEquals(N4TokensGen.DarkCanvasBg, dark.colors.canvas)
        assertEquals(N4TokensGen.SurfacePrimaryObsidianLightStart, light.colors.primaryFill)
        assertEquals(N4TokensGen.SurfacePrimaryObsidianDarkStart, dark.colors.primaryFill)
        assertEquals(N4TokensGen.SurfacePrimaryObsidianLightStart, light.surfaces.primary.fill)
        assertNotEquals(light.surfaces.primary.fill, light.surfaces.primary.fillEnd)
    }

    @Test
    fun `12t and minimal stay flat`() {
        listOf("12t", "minimal").forEach { preset ->
            listOf(false, true).forEach { dark ->
                assertEquals(MaterialKind.Flat, DeskPeerThemeStyle.resolve(preset, dark).material)
            }
        }
    }

    @Test
    fun `unknown preset falls back to 12t`() {
        assertEquals("12t", DeskPeerThemeStyle.resolve("mystery", dark = false).id)
        assertEquals("12t", DeskPeerThemeStyle.resolve(null, dark = false).id)
    }

    private fun colorsOf(style: ThemeStyle): List<Pair<String, Color>> = with(style.colors) {
        listOf(
            "canvas" to canvas,
            "surface" to surface,
            "surfaceAlt" to surfaceAlt,
            "surfaceHover" to surfaceHover,
            "border" to border,
            "controlBorder" to controlBorder,
            "textPrimary" to textPrimary,
            "textSecondary" to textSecondary,
            "textMuted" to textMuted,
            "textOnPrimary" to textOnPrimary,
            "accent" to accent,
            "accentSoft" to accentSoft,
            "accentBorder" to accentBorder,
            "accentText" to accentText,
            "danger" to danger,
            "dangerSoft" to dangerSoft,
            "success" to success,
            "successSoft" to successSoft,
            "warning" to warning,
            "warningSoft" to warningSoft,
            "focusRing" to focusRing,
            "divider" to divider,
            "stageBg" to stageBg,
            "stageSurface" to stageSurface,
            "stageBorder" to stageBorder,
            "stageText" to stageText,
            "stageMuted" to stageMuted,
            "stageAccent" to stageAccent,
            "stageAccentText" to stageAccentText,
            "videoCanvas" to videoCanvas,
            "keycap" to keycap,
            "primaryFill" to primaryFill,
            "switchKnob" to switchKnob,
        )
    }
}
