package top.syngnat.deskpeer.core.session

object InputMappings {
    val keyboardCapabilities = listOf("screen", "input")

    const val SYSTEM_ACTION_SHOW_ALL_WINDOWS = "show_all_windows"
    const val SYSTEM_ACTION_SHOW_DESKTOP = "show_desktop"
    const val SYSTEM_ACTION_REVEAL_PASSWORD_PROMPT = "reveal_password_prompt"
    const val SYSTEM_ACTION_COOLDOWN_MS = 350L

    enum class SystemActionDispatch {
        CONTROL_CHANNEL,
        KEYBOARD_FALLBACK,
    }

    val modifiers: Map<String, String> = linkedMapOf(
        "Ctrl" to "ctrl",
        "Alt" to "alt",
        "Shift" to "shift",
        "Win" to "win",
    )

    data class Shortcut(val label: String, val modifiers: List<String>, val key: String)

    fun isMacPlatform(platform: String): Boolean {
        val normalized = platform.trim().lowercase()
        return normalized == "darwin" || normalized == "macos"
    }

    fun isLinuxPlatform(platform: String): Boolean =
        platform.trim().lowercase() == "linux"

    fun resolveSystemActionDispatch(
        supportedActions: Set<String>,
        controlReady: Boolean,
        action: String,
    ): SystemActionDispatch {
        val normalized = action.trim().lowercase()
        return if (controlReady && normalized in supportedActions) {
            SystemActionDispatch.CONTROL_CHANNEL
        } else {
            SystemActionDispatch.KEYBOARD_FALLBACK
        }
    }

    fun shouldAllowSystemAction(
        lastTriggeredAtMs: Long?,
        nowMs: Long,
        cooldownMs: Long = SYSTEM_ACTION_COOLDOWN_MS,
    ): Boolean {
        val last = lastTriggeredAtMs ?: return true
        return nowMs - last >= cooldownMs
    }

    fun systemActionFallbackShortcut(platform: String, action: String): Shortcut? =
        when (action.trim().lowercase()) {
            SYSTEM_ACTION_SHOW_ALL_WINDOWS -> when {
                isMacPlatform(platform) -> Shortcut("Ctrl+↑", listOf("ctrl"), "up")
                isLinuxPlatform(platform) -> Shortcut("Super", emptyList(), "win")
                else -> Shortcut("Win+Tab", listOf("win"), "tab")
            }
            SYSTEM_ACTION_SHOW_DESKTOP -> when {
                isMacPlatform(platform) -> Shortcut("F11", emptyList(), "f11")
                isLinuxPlatform(platform) -> Shortcut("Super+D", listOf("win"), "d")
                else -> Shortcut("Win+D", listOf("win"), "d")
            }
            SYSTEM_ACTION_REVEAL_PASSWORD_PROMPT -> Shortcut("Enter", emptyList(), "enter")
            else -> null
        }

    val shortcuts: List<Shortcut> = listOf(
        Shortcut("Ctrl+C", listOf("ctrl"), "c"),
        Shortcut("Ctrl+V", listOf("ctrl"), "v"),
        Shortcut("Ctrl+X", listOf("ctrl"), "x"),
        Shortcut("Ctrl+Z", listOf("ctrl"), "z"),
        Shortcut("Ctrl+A", listOf("ctrl"), "a"),
        Shortcut("Alt+Tab", listOf("alt"), "tab"),
        Shortcut("Win", emptyList(), "win"),
        Shortcut("Esc", emptyList(), "escape"),
        Shortcut("Enter", emptyList(), "enter"),
        Shortcut("Tab", emptyList(), "tab"),
    )

    /*
     * Target-platform aware shortcut tables (single source for every mobile
     * shortcut strip). Wire modifier names are what the agent maps per OS:
     * on macOS "win" -> Command, "alt" -> Option, "ctrl" -> Control
     * (internal/input/macos_keys.go), so Windows combos such as Ctrl+C or
     * Alt+Tab silently do nothing on a Mac host. Unknown platforms fall back
     * to the Windows layout.
     */
    private val esc = Shortcut("Esc", emptyList(), "escape")
    private val tab = Shortcut("Tab", emptyList(), "tab")
    private val enter = Shortcut("Enter", emptyList(), "enter")
    private val ctrlAltDel = Shortcut("Ctrl+Alt+Del", listOf("ctrl", "alt"), "delete")

    private val macModifierChips = listOf("Cmd" to "win", "Ctrl" to "ctrl", "Opt" to "alt", "Shift" to "shift")
    private val linuxModifierChips = listOf("Ctrl" to "ctrl", "Alt" to "alt", "Shift" to "shift", "Super" to "win")

    val macShortcuts: List<Shortcut> = listOf(
        Shortcut("Cmd+C", listOf("win"), "c"),
        Shortcut("Cmd+V", listOf("win"), "v"),
        Shortcut("Cmd+X", listOf("win"), "x"),
        Shortcut("Cmd+Z", listOf("win"), "z"),
        Shortcut("Cmd+A", listOf("win"), "a"),
        Shortcut("Cmd+Space", listOf("win"), "space"),
        Shortcut("Cmd+Tab", listOf("win"), "tab"),
        Shortcut("Esc", emptyList(), "escape"),
        Shortcut("Enter", emptyList(), "enter"),
        Shortcut("Tab", emptyList(), "tab"),
    )

    private val windowsQuickStrip = listOf(
        esc,
        tab,
        Shortcut("Ctrl+C", listOf("ctrl"), "c"),
        Shortcut("Ctrl+V", listOf("ctrl"), "v"),
        Shortcut("Alt+Tab", listOf("alt"), "tab"),
        Shortcut("Win", emptyList(), "win"),
        ctrlAltDel,
    )

    private val macQuickStrip = listOf(
        esc,
        tab,
        enter,
        Shortcut("Cmd+C", listOf("win"), "c"),
        Shortcut("Cmd+V", listOf("win"), "v"),
        Shortcut("Cmd+Tab", listOf("win"), "tab"),
        Shortcut("Cmd+Space", listOf("win"), "space"),
        Shortcut("Cmd+Opt+Esc", listOf("win", "alt"), "escape"),
    )

    private val linuxQuickStrip = listOf(
        esc,
        tab,
        Shortcut("Ctrl+C", listOf("ctrl"), "c"),
        Shortcut("Ctrl+V", listOf("ctrl"), "v"),
        Shortcut("Alt+Tab", listOf("alt"), "tab"),
        Shortcut("Super", emptyList(), "win"),
    )

    private val windowsKeyboardQuick = listOf(
        Shortcut("Ctrl+C", listOf("ctrl"), "c"),
        Shortcut("Ctrl+V", listOf("ctrl"), "v"),
        Shortcut("Ctrl+A", listOf("ctrl"), "a"),
        Shortcut("Ctrl+Z", listOf("ctrl"), "z"),
        Shortcut("Alt+Tab", listOf("alt"), "tab"),
        ctrlAltDel,
    )

    private val macKeyboardQuick = listOf(
        Shortcut("Cmd+C", listOf("win"), "c"),
        Shortcut("Cmd+V", listOf("win"), "v"),
        Shortcut("Cmd+A", listOf("win"), "a"),
        Shortcut("Cmd+Z", listOf("win"), "z"),
        Shortcut("Cmd+Tab", listOf("win"), "tab"),
        Shortcut("Cmd+Opt+Esc", listOf("win", "alt"), "escape"),
    )

    /** Modifier chips (label to wire name) shown for the target host OS. */
    fun modifierChips(platform: String): List<Pair<String, String>> = when {
        isMacPlatform(platform) -> macModifierChips
        isLinuxPlatform(platform) -> linuxModifierChips
        else -> modifiers.toList()
    }

    /** Session quick strip (Esc / Tab / copy / paste / app switch / launcher / secure key). */
    fun quickStrip(platform: String): List<Shortcut> = when {
        isMacPlatform(platform) -> macQuickStrip
        isLinuxPlatform(platform) -> linuxQuickStrip
        else -> windowsQuickStrip
    }

    /** Shortcut chips docked above the system IME. */
    fun keyboardQuickShortcuts(platform: String): List<Shortcut> = when {
        isMacPlatform(platform) -> macKeyboardQuick
        isLinuxPlatform(platform) -> windowsKeyboardQuick.filterNot { it.key == "delete" }
        else -> windowsKeyboardQuick
    }

    fun shortcuts(platform: String): List<Shortcut> = when {
        isMacPlatform(platform) -> macShortcuts
        isLinuxPlatform(platform) -> shortcuts.map { if (it.key == "win") it.copy(label = "Super") else it }
        else -> shortcuts
    }

    val specialKeys: List<Pair<String, String>> = listOf(
        "Esc" to "escape",
        "Tab" to "tab",
        "Space" to "space",
        "Enter" to "enter",
        "Backspace" to "backspace",
        "Delete" to "delete",
        "←" to "left",
        "↑" to "up",
        "↓" to "down",
        "→" to "right",
        "Home" to "home",
        "End" to "end",
        "PgUp" to "pageup",
        "PgDn" to "pagedown",
    )
}
