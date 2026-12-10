package top.syngnat.deskpeer.ui.theme

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test
import top.syngnat.deskpeer.ui.n4.styles.N4DarkPalette
import top.syngnat.deskpeer.ui.n4.styles.N4LightPalette

class ThemePaletteTest {
    @Test
    fun `12T light session palette follows light theme while keeping video canvas dark`() {
        assertEquals(DeskPeer12TLightPalette.surface, DeskPeer12TLightPalette.stageSurface)
        assertEquals(DeskPeer12TLightPalette.textPrimary, DeskPeer12TLightPalette.stageText)
        assertEquals(DeskPeer12TLightPalette.accent, DeskPeer12TLightPalette.stageAccent)
        assertEquals(DeskPeer12TLightPalette.accentText, DeskPeer12TLightPalette.stageAccentText)
        assertNotEquals(DeskPeer12TDarkPalette.stageSurface, DeskPeer12TLightPalette.stageSurface)
        assertNotEquals(DeskPeer12TDarkPalette.stageAccent, DeskPeer12TLightPalette.stageAccent)
        assertEquals(DeskPeer12TDarkPalette.videoCanvasBg, DeskPeer12TLightPalette.videoCanvasBg)
    }

    @Test
    fun `Minimal preset resolves to dedicated light and dark palettes`() {
        assertEquals("minimal", ThemePresetRegistry.normalizePresetId("Minimal"))
        assertEquals(DeskPeerMinimalLightPalette, ThemePresetRegistry.resolve("minimal", false))
        assertEquals(DeskPeerMinimalDarkPalette, ThemePresetRegistry.resolve("minimal", true))
        assertNotEquals(DeskPeerMinimalDarkPalette.stageAccentText, DeskPeerMinimalLightPalette.stageAccentText)
        assertEquals(DeskPeerMinimalDarkPalette.videoCanvasBg, DeskPeerMinimalLightPalette.videoCanvasBg)
    }

    @Test
    fun `N4 light session palette follows light theme while keeping video canvas dark`() {
        assertEquals(N4LightPalette.canvasBg, N4LightPalette.stageBg)
        assertEquals(N4LightPalette.textPrimary, N4LightPalette.stageText)
        assertEquals(N4LightPalette.focusRing, N4LightPalette.stageAccent)
        assertEquals(N4LightPalette.textOnPrimary, N4LightPalette.stageAccentText)
        assertNotEquals(N4DarkPalette.stageSurface, N4LightPalette.stageSurface)
        assertNotEquals(N4DarkPalette.stageText, N4LightPalette.stageText)
        assertEquals(N4DarkPalette.videoCanvasBg, N4LightPalette.videoCanvasBg)
    }
}
