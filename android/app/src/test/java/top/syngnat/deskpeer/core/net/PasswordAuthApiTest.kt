package top.syngnat.deskpeer.core.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.AuthCapabilitiesResponse
import top.syngnat.deskpeer.core.model.ChangePasswordBody
import top.syngnat.deskpeer.core.model.ChangePasswordResponse
import top.syngnat.deskpeer.core.model.PasswordResetConfirmBody
import top.syngnat.deskpeer.core.model.PasswordResetRequestBody
import top.syngnat.deskpeer.core.model.PasswordResetRequestResponse

class PasswordAuthApiTest {
    private val json = ApiClient.defaultJson

    @Test
    fun serializesPasswordResetAndChangeBodiesCleanly() {
        val reqBody = ApiClient.serializeRequestBody(
            json,
            PasswordResetRequestBody(email = "alice@example.com", locale = "zh-Hans"),
        )
        assertTrue(reqBody.contains("\"email\":\"alice@example.com\""))
        assertTrue(reqBody.contains("\"locale\":\"zh-Hans\""))

        val confirmBody = ApiClient.serializeRequestBody(
            json,
            PasswordResetConfirmBody(
                email = "alice@example.com",
                code = "482910",
                newPassword = "new-password-123",
            ),
        )
        assertTrue(confirmBody.contains("\"email\":\"alice@example.com\""))
        assertTrue(confirmBody.contains("\"code\":\"482910\""))
        assertTrue(confirmBody.contains("\"new_password\":\"new-password-123\""))

        val changeBody = ApiClient.serializeRequestBody(
            json,
            ChangePasswordBody(
                currentPassword = "old-password-123",
                newPassword = "new-password-456",
            ),
        )
        assertTrue(changeBody.contains("\"current_password\":\"old-password-123\""))
        assertTrue(changeBody.contains("\"new_password\":\"new-password-456\""))

        val registerBody = ApiClient.serializeRequestBody(
            json,
            linkedMapOf("email" to "bob@example.com", "password" to "secret-123", "code" to "654321"),
        )
        assertTrue(registerBody.contains("\"email\":\"bob@example.com\""))
        assertTrue(registerBody.contains("\"code\":\"654321\""))
    }

    @Test
    fun decodesPasswordResetAndChangeResponses() {
        val caps = json.decodeFromString<AuthCapabilitiesResponse>(
            """{"password_reset_enabled":true,"register_email_verification_required":true,"registration_open":true}""",
        )
        assertTrue(caps.passwordResetEnabled)
        assertTrue(caps.registerEmailVerificationRequired)
        assertTrue(caps.registrationOpen)
        val resetResp = json.decodeFromString<PasswordResetRequestResponse>(
            """{"ok":true,"cooldown_sec":60,"expires_in_sec":600}""",
        )
        assertTrue(resetResp.ok)
        assertEquals(60, resetResp.cooldownSec)
        assertEquals(600, resetResp.expiresInSec)

        val changeResp = json.decodeFromString<ChangePasswordResponse>(
            """{
                "ok": true,
                "access_token": "acc-new",
                "refresh_token": "ref-new",
                "token_type": "Bearer",
                "expires_in": 900,
                "user": {"id": "u1", "email": "alice@example.com", "role": "user"}
            }""",
        )
        val auth = changeResp.toAuthResponse()
        assertEquals("acc-new", auth.accessToken)
        assertEquals("ref-new", auth.refreshToken)
        assertEquals(900L, auth.expiresIn)
        assertEquals("alice@example.com", auth.user.email)
    }

    @Test
    fun parsesCooldownAndCurrentPasswordApiErrors() {
        val cool = ApiClient.parseApiError(
            json = json,
            status = 429,
            text = """{"error":{"code":"cooldown_active","message":"please wait 42 seconds"},"retry_after_sec":42}""",
            retryAfterHeader = "40",
        )
        assertEquals(429, cool.status)
        assertEquals("cooldown_active", cool.code)
        assertEquals(42, cool.retryAfterSec)

        val coolHeaderOnly = ApiClient.parseApiError(
            json = json,
            status = 429,
            text = """{"error":{"code":"cooldown_active","message":"please wait"}}""",
            retryAfterHeader = "37",
        )
        assertEquals("cooldown_active", coolHeaderOnly.code)
        assertEquals(37, coolHeaderOnly.retryAfterSec)

        val wrongCurrent = ApiClient.parseApiError(
            json = json,
            status = 401,
            text = """{"error":{"code":"invalid_current_password","message":"current password is incorrect"}}""",
        )
        assertEquals(401, wrongCurrent.status)
        assertEquals("invalid_current_password", wrongCurrent.code)
        assertNull(wrongCurrent.retryAfterSec)
    }
}
