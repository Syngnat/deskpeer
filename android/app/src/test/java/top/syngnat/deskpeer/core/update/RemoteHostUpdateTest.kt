package top.syngnat.deskpeer.core.update

import kotlinx.serialization.decodeFromString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.DeviceUpdateStatus
import top.syngnat.deskpeer.core.model.PresencePayload
import top.syngnat.deskpeer.core.model.Wire

class RemoteHostUpdateTest {
    @Test
    fun versionComparisonAndOutdatedPolicy() {
        assertEquals("0.1.18", normalizeHostVersion("v0.1.18"))
        assertEquals("", normalizeHostVersion("dev"))
        assertEquals("0.1.19", maxHostVersion("0.1.18", "v0.1.19"))
        assertEquals("0.1.18", maxHostVersion("0.1.18", "0.1.17"))

        assertTrue(isRemoteHostOutdated("", "0.1.18"))
        assertTrue(isRemoteHostOutdated("0.1.17", "0.1.18"))
        assertFalse(isRemoteHostOutdated("0.1.18", "0.1.18"))
        assertFalse(isRemoteHostOutdated("0.1.19", "0.1.18"))
        assertFalse(isRemoteHostOutdated("0.1.10", ""))
    }

    @Test
    fun fleetSummaryExcludesExternalMobileWolAndCountsInFlightSeparately() {
        val devices = listOf(
            Device(
                id = "win-1",
                name = "WinHost",
                platform = "windows",
                online = true,
                appVersion = "0.1.15",
                remoteUpdateCapable = true,
            ),
            Device(
                id = "mac-updating",
                name = "MacHost",
                platform = "darwin",
                online = true,
                appVersion = "0.1.16",
                remoteUpdateCapable = true,
                updateStatus = DeviceUpdateStatus(
                    deviceId = "mac-updating",
                    phase = "downloading",
                    progress = 48,
                ),
            ),
            Device(
                id = "linux-offline",
                name = "LinuxOffline",
                platform = "linux",
                online = false,
                appVersion = "0.1.14",
                remoteUpdateCapable = false,
            ),
            Device(
                id = "win-legacy",
                name = "LegacyWin",
                platform = "windows",
                online = true,
                appVersion = "0.1.12",
                remoteUpdateCapable = false,
            ),
            Device(
                id = "mac-latest",
                name = "LatestMac",
                platform = "darwin",
                online = true,
                appVersion = "0.1.18",
                remoteUpdateCapable = true,
            ),
            Device(
                id = "ext-1",
                name = "ExternalPC",
                platform = "windows",
                online = true,
                appVersion = "0.1.10",
                remoteUpdateCapable = true,
                accessScope = "external",
            ),
            Device(
                id = "wol-capable",
                name = "RouterNew",
                platform = "linux",
                role = "wol_relay",
                online = true,
                appVersion = "0.1.15",
                remoteUpdateCapable = true,
            ),
            Device(
                id = "wol-legacy",
                name = "RouterOld",
                platform = "linux",
                role = "wol_relay",
                online = true,
                appVersion = "0.1.10",
                remoteUpdateCapable = false,
            ),
            Device(
                id = "phone-1",
                name = "Android",
                platform = "android",
                role = "controller",
                online = true,
                appVersion = "0.1.10",
            ),
        )

        val summary = summarizeRemoteUpdateFleet(devices, "0.1.18")
        assertEquals("0.1.18", summary.targetVersion)
        assertEquals(6, summary.outdatedCount)
        assertEquals(2, summary.updatableOnlineCount)
        assertEquals(1, summary.updatingCount)
    }

    @Test
    fun decodesDevicePresenceAndUpdateStatusWireJson() {
        val rawDevice = """
            {
              "id": "dev-1",
              "name": "Office PC",
              "platform": "windows",
              "role": "target",
              "online": true,
              "app_version": "0.1.16",
              "remote_update_capable": true,
              "update_status": {
                "request_id": "req-1",
                "device_id": "dev-1",
                "phase": "downloading",
                "current_version": "0.1.16",
                "target_version": "0.1.18",
                "progress": 64,
                "updated_at": 1700000000
              }
            }
        """.trimIndent()
        val device = Wire.json.decodeFromString<Device>(rawDevice)
        assertEquals("0.1.16", device.appVersion)
        assertTrue(device.remoteUpdateCapable)
        assertNotNull(device.updateStatus)
        assertEquals("downloading", device.updateStatus?.phase)
        assertEquals(64, device.updateStatus?.progress)
        assertTrue(device.updateStatus?.isInFlight == true)

        val rawPresence = """
            {"device_id":"dev-1","online":true,"app_version":"0.1.18","remote_update_capable":true}
        """.trimIndent()
        val presence = Wire.json.decodeFromString<PresencePayload>(rawPresence)
        assertEquals("dev-1", presence.deviceId)
        assertEquals("0.1.18", presence.appVersion)
        assertTrue(presence.remoteUpdateCapable)
    }
}
