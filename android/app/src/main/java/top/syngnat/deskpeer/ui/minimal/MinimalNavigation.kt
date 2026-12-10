package top.syngnat.deskpeer.ui.minimal

import top.syngnat.deskpeer.ui.ROUTE_GUEST
import top.syngnat.deskpeer.ui.ROUTE_HOME
import top.syngnat.deskpeer.ui.ROUTE_SETTINGS
import top.syngnat.deskpeer.ui.ROUTE_WELCOME

internal const val ROUTE_MINIMAL_ME = "minimal_me"

enum class MinimalTab {
    DEVICES,
    ASSIST,
    ME,
}

internal fun minimalRouteForTab(tab: MinimalTab, loggedIn: Boolean): String = when (tab) {
    MinimalTab.DEVICES -> if (loggedIn) ROUTE_HOME else ROUTE_WELCOME
    MinimalTab.ASSIST -> ROUTE_GUEST
    MinimalTab.ME -> ROUTE_MINIMAL_ME
}

internal fun minimalTabForRoute(route: String?): MinimalTab = when (route) {
    ROUTE_GUEST -> MinimalTab.ASSIST
    ROUTE_MINIMAL_ME, ROUTE_SETTINGS -> MinimalTab.ME
    else -> MinimalTab.DEVICES
}
