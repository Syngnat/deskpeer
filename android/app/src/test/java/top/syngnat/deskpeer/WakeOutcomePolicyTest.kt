package top.syngnat.deskpeer

import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.DeviceMACCandidate
import top.syngnat.deskpeer.core.model.WakeDeviceResponse
import top.syngnat.deskpeer.core.model.WakeRelayResult
import top.syngnat.deskpeer.core.net.WakeOutcomePolicy

class WakeOutcomePolicyTest {
    private val json = Json { ignoreUnknownKeys = true }

    private val wifiPC = Device(
        id = "pc-1",
        name = "Home-WinPC",
        platform = "windows",
        macAddress = "AC:DE:48:11:22:33",
        macCandidates = listOf(
            DeviceMACCandidate(mac = "AC:DE:48:11:22:33", iface = "WLAN", wired = false, primary = true),
            DeviceMACCandidate(mac = "70:85:C2:11:22:33", iface = "Ethernet", wired = true, primary = false),
        ),
    )

    @Test
    fun decodesFullAndLegacyMinimalWakeResponse() {
        val full = json.decodeFromString<WakeDeviceResponse>(
            """{"target_device_id":"pc-1","mac_address":"AC:DE:48:11:22:33","relays_tried":1,"relays_succeeded":1,"results":[{"relay_device_id":"gw-1","relay_device_name":"iStoreOS","relay_role":"wol_relay","ok":true,"method":"l2+udp"}],"offline_gateways":["LabRouter"],"target_mac_wired":false,"wired_mac_available":"70:85:C2:11:22:33"}""",
        )
        assertEquals("wol_relay", full.results.first().relayRole)
        assertEquals(listOf("LabRouter"), full.offlineGateways)
        assertEquals(false, full.targetMacWired)
        assertEquals("70:85:C2:11:22:33", full.wiredMacAvailable)

        val legacy = json.decodeFromString<WakeDeviceResponse>(
            """{"target_device_id":"pc-1","mac_address":"AC:DE:48:11:22:33"}""",
        )
        assertEquals(0, legacy.relaysTried)
        assertTrue(legacy.results.isEmpty())
        assertTrue(legacy.offlineGateways.isEmpty())
        assertNull(legacy.targetMacWired)
    }

    @Test
    fun flagsDedicatedGatewayFailureEvenIfPeerSucceeded() {
        assertTrue(wifiPC.isSelectedMacWireless)
        val eval = WakeOutcomePolicy.evaluate(
            resp = WakeDeviceResponse(
                targetDeviceId = "pc-1",
                macAddress = wifiPC.macAddress,
                relaysTried = 2,
                relaysSucceeded = 1,
                results = listOf(
                    WakeRelayResult(relayDeviceId = "gw-1", relayDeviceName = "iStoreOS", relayRole = "wol_relay", ok = false, error = "timeout"),
                    WakeRelayResult(relayDeviceId = "peer-1", relayDeviceName = "Mac", relayRole = "target", ok = true, method = "udp"),
                ),
            ),
            device = wifiPC,
        )
        assertTrue(eval.isError)
        assertTrue(eval.failedDetail.contains("iStoreOS: timeout"))
        assertTrue(eval.wirelessMacWarning)
    }

    @Test
    fun distinguishesOfflineGatewaysWhenNoRelaysTried() {
        val eval = WakeOutcomePolicy.evaluate(
            resp = WakeDeviceResponse(
                targetDeviceId = "pc-1",
                macAddress = wifiPC.macAddress,
                relaysTried = 0,
                relaysSucceeded = 0,
                offlineGateways = listOf("iStoreOS"),
            ),
            device = wifiPC,
        )
        assertTrue(eval.isError)
        assertTrue(eval.noRelaysTried)
        assertEquals(listOf("iStoreOS"), eval.offlineGateways)
        assertTrue(eval.wirelessMacWarning)
    }

    @Test
    fun succeedsCleanlyWhenDedicatedGatewaySucceedsOnWiredDevice() {
        val wiredPC = wifiPC.copy(macAddress = "70:85:C2:11:22:33")
        assertFalse(wiredPC.isSelectedMacWireless)
        val eval = WakeOutcomePolicy.evaluate(
            resp = WakeDeviceResponse(
                targetDeviceId = "pc-1",
                macAddress = wiredPC.macAddress,
                relaysTried = 1,
                relaysSucceeded = 1,
                results = listOf(
                    WakeRelayResult(relayDeviceId = "gw-1", relayDeviceName = "iStoreOS", relayRole = "wol_relay", ok = true, method = "l2+udp"),
                ),
                offlineGateways = listOf("BackupRouter"),
                targetMacWired = true,
            ),
            device = wiredPC,
        )
        assertFalse(eval.isError)
        assertEquals("iStoreOS", eval.succeededVia)
        assertTrue(eval.offlineGateways.isEmpty())
        assertFalse(eval.wirelessMacWarning)
    }
}
