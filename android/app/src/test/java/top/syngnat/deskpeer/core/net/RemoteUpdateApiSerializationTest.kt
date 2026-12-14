package top.syngnat.deskpeer.core.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.AccountPreferences
import top.syngnat.deskpeer.core.model.ChangePasswordBody
import top.syngnat.deskpeer.core.model.CreateDeviceRequest
import top.syngnat.deskpeer.core.model.CustomIceRequest
import top.syngnat.deskpeer.core.model.DevicePatch
import top.syngnat.deskpeer.core.model.PasswordResetConfirmBody
import top.syngnat.deskpeer.core.model.PasswordResetRequestBody
import top.syngnat.deskpeer.core.model.RemoteUpdateAllRequest
import top.syngnat.deskpeer.core.model.RemoteUpdateAllResponse
import top.syngnat.deskpeer.core.model.RemoteUpdateDeviceRequest
import top.syngnat.deskpeer.core.model.RemoteUpdateDeviceResult
import top.syngnat.deskpeer.core.model.UpdatePreferencesRequest
import top.syngnat.deskpeer.core.model.WakeDeviceRequest

/**
 * Guards L-147: every request body DTO sent by ApiClient (especially remote host
 * single-device and batch update requests) MUST be handled by serializeRequestBody
 * so triggering updates from Android never throws "unsupported request body type".
 */
class RemoteUpdateApiSerializationTest {
    private val json = ApiClient.defaultJson

    @Test
    fun serializesRemoteUpdateSingleAndBatchRequestsCleanly() {
        val singleBody = ApiClient.serializeRequestBody(
            json,
            RemoteUpdateDeviceRequest(targetVersion = "0.1.22"),
        )
        assertTrue(singleBody.contains("\"target_version\":\"0.1.22\""))

        val batchBody = ApiClient.serializeRequestBody(
            json,
            RemoteUpdateAllRequest(
                targetVersion = "0.1.22",
                excludeDeviceId = "dev-self",
                deviceIds = listOf("dev-1", "dev-2"),
            ),
        )
        assertTrue(batchBody.contains("\"target_version\":\"0.1.22\""))
        assertTrue(batchBody.contains("\"exclude_device_id\":\"dev-self\""))
        assertTrue(batchBody.contains("\"device_ids\":[\"dev-1\",\"dev-2\"]"))

        val decodedSingle = json.decodeFromString<RemoteUpdateDeviceResult>(
            """{"request_id":"req-1","device_id":"dev-1","device_name":"MacMini","current_version":"0.1.21","accepted":true}""",
        )
        assertEquals("req-1", decodedSingle.requestId)
        assertEquals("dev-1", decodedSingle.deviceId)
        assertTrue(decodedSingle.accepted)

        val decodedBatch = json.decodeFromString<RemoteUpdateAllResponse>(
            """{"request_id":"req-2","dispatched":2,"skipped":0,"results":[{"device_id":"dev-1","accepted":true},{"device_id":"dev-2","accepted":true}]}""",
        )
        assertEquals("req-2", decodedBatch.requestId)
        assertEquals(2, decodedBatch.dispatched)
        assertEquals(2, decodedBatch.results.size)
    }

    @Test
    fun serializesEveryApiClientRequestBodyTypeWithoutThrowing() {
        val allBodies: List<Any> = listOf(
            CreateDeviceRequest(name = "Pixel", platform = "android", publicKey = "pk", role = "controller"),
            CustomIceRequest(mode = "off"),
            AccountPreferences(),
            UpdatePreferencesRequest(),
            DevicePatch(name = "MacMini"),
            WakeDeviceRequest(macAddress = "AA:BB:CC:DD:EE:FF"),
            RemoteUpdateDeviceRequest(targetVersion = "0.1.22"),
            RemoteUpdateAllRequest(targetVersion = "0.1.22"),
            PasswordResetRequestBody(email = "user@example.com", locale = "zh-Hans"),
            PasswordResetConfirmBody(email = "user@example.com", code = "123456", newPassword = "newpassword"),
            ChangePasswordBody(currentPassword = "oldpassword", newPassword = "newpassword"),
            mapOf("code" to "123456"),
        )
        for (body in allBodies) {
            val encoded = ApiClient.serializeRequestBody(json, body)
            assertTrue("expected JSON object for ${body::class.java.simpleName}, got $encoded", encoded.startsWith("{") && encoded.endsWith("}"))
        }
    }
}
