package top.syngnat.deskpeer.core.update

import top.syngnat.deskpeer.core.model.Device

data class RemoteUpdateFleetSummary(
    val targetVersion: String,
    val outdatedCount: Int,
    val updatableOnlineCount: Int,
    val updatingCount: Int,
)

fun normalizeHostVersion(raw: String): String {
    val trimmed = raw.trim().removePrefix("v").removePrefix("V")
    if (trimmed.isEmpty()) return ""
    val core = trimmed.substringBefore('+').substringBefore('-')
    val parts = core.split('.')
    if (parts.isEmpty() || parts.any { it.isEmpty() || it.any { ch -> !ch.isDigit() } }) {
        return ""
    }
    return trimmed
}

fun maxHostVersion(left: String, right: String): String {
    val a = normalizeHostVersion(left)
    val b = normalizeHostVersion(right)
    if (a.isEmpty()) return b
    if (b.isEmpty()) return a
    return if (compareUpdateVersions(a, b) >= 0) a else b
}

fun isRemoteHostOutdated(hostVersion: String, latestVersion: String): Boolean {
    val latest = normalizeHostVersion(latestVersion)
    if (latest.isEmpty()) return false
    val host = normalizeHostVersion(hostVersion)
    if (host.isEmpty()) return true
    return compareUpdateVersions(host, latest) < 0
}

fun summarizeRemoteUpdateFleet(devices: List<Device>, latestVersion: String): RemoteUpdateFleetSummary {
    val target = normalizeHostVersion(latestVersion)
    var outdated = 0
    var updatableOnline = 0
    var updating = 0
    for (device in devices) {
        if (!device.isOwnedRemoteUpdateTarget) continue
        val inFlight = device.updateStatus?.isInFlight == true
        if (inFlight) {
            updating++
        }
        val isOutdated = isRemoteHostOutdated(device.appVersion, target)
        if (isOutdated) {
            outdated++
            if (device.online && device.remoteUpdateCapable && !inFlight) {
                updatableOnline++
            }
        }
    }
    return RemoteUpdateFleetSummary(
        targetVersion = target,
        outdatedCount = outdated,
        updatableOnlineCount = updatableOnline,
        updatingCount = updating,
    )
}
