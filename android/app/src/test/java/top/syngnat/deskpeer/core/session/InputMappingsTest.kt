package top.syngnat.deskpeer.core.session

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class InputMappingsTest {
    @Test fun systemActionFallbackShortcutsMatchTargetPlatform() {
        val winAll = InputMappings.systemActionFallbackShortcut("windows", InputMappings.SYSTEM_ACTION_SHOW_ALL_WINDOWS)
        assertEquals(listOf("win"), winAll?.modifiers)
        assertEquals("tab", winAll?.key)

        val winDesktop = InputMappings.systemActionFallbackShortcut("windows", InputMappings.SYSTEM_ACTION_SHOW_DESKTOP)
        assertEquals(listOf("win"), winDesktop?.modifiers)
        assertEquals("d", winDesktop?.key)

        val macAll = InputMappings.systemActionFallbackShortcut("darwin", InputMappings.SYSTEM_ACTION_SHOW_ALL_WINDOWS)
        assertEquals(listOf("ctrl"), macAll?.modifiers)
        assertEquals("up", macAll?.key)

        val macDesktop = InputMappings.systemActionFallbackShortcut("macos", InputMappings.SYSTEM_ACTION_SHOW_DESKTOP)
        assertEquals(emptyList<String>(), macDesktop?.modifiers)
        assertEquals("f11", macDesktop?.key)

        val linuxAll = InputMappings.systemActionFallbackShortcut("linux", InputMappings.SYSTEM_ACTION_SHOW_ALL_WINDOWS)
        assertEquals(emptyList<String>(), linuxAll?.modifiers)
        assertEquals("win", linuxAll?.key)

        val linuxDesktop = InputMappings.systemActionFallbackShortcut("linux", InputMappings.SYSTEM_ACTION_SHOW_DESKTOP)
        assertEquals(listOf("win"), linuxDesktop?.modifiers)
        assertEquals("d", linuxDesktop?.key)

        for (platform in listOf("darwin", "macos", "windows", "linux")) {
            val reveal = InputMappings.systemActionFallbackShortcut(platform, InputMappings.SYSTEM_ACTION_REVEAL_PASSWORD_PROMPT)
            assertEquals(emptyList<String>(), reveal?.modifiers)
            assertEquals("enter", reveal?.key)
        }

        assertNull(InputMappings.systemActionFallbackShortcut("windows", "unknown"))
    }

    @Test fun resolveSystemActionDispatchPrefersControlChannelWhenAdvertised() {
        val advertised = setOf(
            InputMappings.SYSTEM_ACTION_SHOW_ALL_WINDOWS,
            InputMappings.SYSTEM_ACTION_SHOW_DESKTOP,
        )
        assertEquals(
            InputMappings.SystemActionDispatch.CONTROL_CHANNEL,
            InputMappings.resolveSystemActionDispatch(advertised, controlReady = true, action = InputMappings.SYSTEM_ACTION_SHOW_DESKTOP),
        )
        assertEquals(
            InputMappings.SystemActionDispatch.KEYBOARD_FALLBACK,
            InputMappings.resolveSystemActionDispatch(advertised, controlReady = false, action = InputMappings.SYSTEM_ACTION_SHOW_DESKTOP),
        )
        assertEquals(
            InputMappings.SystemActionDispatch.KEYBOARD_FALLBACK,
            InputMappings.resolveSystemActionDispatch(emptySet(), controlReady = true, action = InputMappings.SYSTEM_ACTION_SHOW_ALL_WINDOWS),
        )
    }

    private fun List<InputMappings.Shortcut>.has(modifiers: List<String>, key: String) =
        any { it.modifiers == modifiers && it.key == key }

    @Test fun macQuickStripUsesCommandShortcutsInsteadOfWindowsCombos() {
        for (platform in listOf("darwin", "macos", " Darwin ")) {
            val strip = InputMappings.quickStrip(platform)
            assertTrue("$platform Enter", strip.has(emptyList(), "enter"))
            assertTrue("$platform Cmd+C", strip.has(listOf("win"), "c"))
            assertTrue("$platform Cmd+V", strip.has(listOf("win"), "v"))
            assertTrue("$platform Cmd+Tab", strip.has(listOf("win"), "tab"))
            assertTrue("$platform Cmd+Space", strip.has(listOf("win"), "space"))
            assertTrue("$platform Force Quit", strip.has(listOf("win", "alt"), "escape"))
            assertFalse("$platform must not send Ctrl+C", strip.has(listOf("ctrl"), "c"))
            assertFalse("$platform must not send Alt+Tab", strip.has(listOf("alt"), "tab"))
            assertFalse("$platform must not send Ctrl+Alt+Del", strip.any { it.key == "delete" })
        }
    }

    @Test fun windowsQuickStripKeepsCtrlShortcutsAndCtrlAltDelete() {
        val strip = InputMappings.quickStrip("windows")
        assertTrue(strip.has(emptyList(), "escape"))
        assertTrue(strip.has(emptyList(), "tab"))
        assertTrue(strip.has(listOf("ctrl"), "c"))
        assertTrue(strip.has(listOf("ctrl"), "v"))
        assertTrue(strip.has(listOf("alt"), "tab"))
        assertTrue(strip.has(emptyList(), "win"))
        assertTrue(strip.has(listOf("ctrl", "alt"), "delete"))
    }

    @Test fun linuxQuickStripUsesCtrlAndSuperWithoutCtrlAltDelete() {
        val strip = InputMappings.quickStrip("linux")
        assertTrue(strip.has(listOf("ctrl"), "c"))
        assertTrue(strip.has(listOf("alt"), "tab"))
        assertTrue(strip.any { it.label == "Super" && it.key == "win" && it.modifiers.isEmpty() })
        assertFalse(strip.any { it.key == "delete" })
    }

    @Test fun unknownPlatformFallsBackToWindowsLayout() {
        val windows = InputMappings.quickStrip("windows")
        assertEquals(windows, InputMappings.quickStrip("unknown"))
        assertEquals(windows, InputMappings.quickStrip(""))
        assertEquals(windows, InputMappings.quickStrip(" Windows "))
        assertEquals(InputMappings.keyboardQuickShortcuts("windows"), InputMappings.keyboardQuickShortcuts("unknown"))
    }

    @Test fun modifierChipsAndKeyboardShortcutsFollowTargetPlatform() {
        val mac = InputMappings.modifierChips("darwin")
        assertEquals("Cmd" to "win", mac.first())
        assertTrue(mac.contains("Opt" to "alt"))
        assertEquals("Ctrl" to "ctrl", InputMappings.modifierChips("windows").first())
        assertTrue(InputMappings.modifierChips("linux").contains("Super" to "win"))

        val macKeys = InputMappings.keyboardQuickShortcuts("macos")
        assertTrue(macKeys.has(listOf("win"), "c"))
        assertTrue(macKeys.has(listOf("win"), "z"))
        assertFalse(macKeys.any { "ctrl" in it.modifiers })
        assertTrue(InputMappings.shortcuts("darwin").has(listOf("win"), "a"))
        assertTrue(InputMappings.keyboardQuickShortcuts("windows").has(listOf("ctrl", "alt"), "delete"))
        assertFalse(InputMappings.keyboardQuickShortcuts("linux").any { it.key == "delete" })
    }

    @Test fun systemActionCooldownBlocksAccidentalDoubleTap() {
        assertTrue(InputMappings.shouldAllowSystemAction(null, 1_000L))
        assertFalse(InputMappings.shouldAllowSystemAction(1_000L, 1_200L))
        assertTrue(InputMappings.shouldAllowSystemAction(1_000L, 1_350L))
    }

    @Test fun scrollHoldPolicyProducesWheelDeltaSafeRampAndSigns() {
        assertEquals(120, ScrollHoldPolicy.TAP_DELTA)
        assertEquals(0, ScrollHoldPolicy.repeatDelta(0, 0))
        assertEquals(120, ScrollHoldPolicy.repeatDelta(1, 0))
        assertEquals(-120, ScrollHoldPolicy.repeatDelta(-1, 5))
        assertEquals(180, ScrollHoldPolicy.repeatDelta(1, 6))
        assertEquals(-180, ScrollHoldPolicy.repeatDelta(-1, 15))
        assertEquals(240, ScrollHoldPolicy.repeatDelta(1, 16))
        assertEquals(-240, ScrollHoldPolicy.repeatDelta(-1, 50))
        assertEquals(120, ScrollHoldPolicy.repeatDelta(1, -3))
    }
}
