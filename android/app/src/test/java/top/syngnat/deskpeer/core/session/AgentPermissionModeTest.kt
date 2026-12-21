package top.syngnat.deskpeer.core.session

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.AgentCatalog
import top.syngnat.deskpeer.core.model.AgentDescriptor
import top.syngnat.deskpeer.core.model.AgentMessage
import top.syngnat.deskpeer.core.model.Wire

class AgentPermissionModeTest {
    @Test
    fun normalizeTierCollapsesCanonicalAndLegacyModes() {
        assertEquals(AgentPermissionMode.ASK, AgentPermissionMode.normalizeTier(""))
        assertEquals(AgentPermissionMode.ASK, AgentPermissionMode.normalizeTier("ask"))
        assertEquals(AgentPermissionMode.ASK, AgentPermissionMode.normalizeTier("workspace-write"))
        assertEquals(AgentPermissionMode.ASK, AgentPermissionMode.normalizeTier("acceptEdits"))
        assertEquals(AgentPermissionMode.ASK, AgentPermissionMode.normalizeTier("accept-edits"))

        assertEquals(AgentPermissionMode.APPROVE_FOR_ME, AgentPermissionMode.normalizeTier("approve-for-me"))
        assertEquals(AgentPermissionMode.APPROVE_FOR_ME, AgentPermissionMode.normalizeTier("full-auto"))
        assertEquals(AgentPermissionMode.APPROVE_FOR_ME, AgentPermissionMode.normalizeTier("auto"))
        assertEquals(AgentPermissionMode.APPROVE_FOR_ME, AgentPermissionMode.normalizeTier("dontAsk"))

        assertEquals(AgentPermissionMode.FULL_ACCESS, AgentPermissionMode.normalizeTier("full-access"))
        assertEquals(AgentPermissionMode.FULL_ACCESS, AgentPermissionMode.normalizeTier("always-approve"))
        assertEquals(AgentPermissionMode.FULL_ACCESS, AgentPermissionMode.normalizeTier("bypassPermissions"))
        assertEquals(AgentPermissionMode.FULL_ACCESS, AgentPermissionMode.normalizeTier("yolo"))
        assertTrue(AgentPermissionMode.isFullAccess("full-access"))
        assertFalse(AgentPermissionMode.isFullAccess("approve-for-me"))
    }

    @Test
    fun resolveWireValueUsesCanonicalOnModernHostsAndMapsSafelyOnLegacyHosts() {
        val modernModes = listOf("ask", "approve-for-me", "full-access")
        assertEquals("ask", AgentPermissionMode.resolveWireValue("ask", modernModes))
        assertEquals("approve-for-me", AgentPermissionMode.resolveWireValue("approve-for-me", modernModes))
        assertEquals("full-access", AgentPermissionMode.resolveWireValue("full-access", modernModes))

        // Empty advertised modes (e.g. DeepSeek/Custom on old host) still emit canonical wire mode.
        assertEquals("full-access", AgentPermissionMode.resolveWireValue("full-access", emptyList()))

        // Legacy Codex host
        val legacyCodex = listOf("workspace-write", "read-only", "approve-for-me")
        assertEquals("workspace-write", AgentPermissionMode.resolveWireValue("ask", legacyCodex))
        assertEquals("approve-for-me", AgentPermissionMode.resolveWireValue("approve-for-me", legacyCodex))
        assertEquals("approve-for-me", AgentPermissionMode.resolveWireValue("full-access", legacyCodex))

        // Legacy Claude host
        val legacyClaude = listOf("acceptEdits", "plan", "dontAsk", "default")
        assertEquals("acceptEdits", AgentPermissionMode.resolveWireValue("ask", legacyClaude))
        assertEquals("dontAsk", AgentPermissionMode.resolveWireValue("approve-for-me", legacyClaude))
        assertEquals("dontAsk", AgentPermissionMode.resolveWireValue("full-access", legacyClaude))

        // Legacy Grok host
        val legacyGrok = listOf("acceptEdits", "auto", "plan", "always-approve", "default")
        assertEquals("acceptEdits", AgentPermissionMode.resolveWireValue("ask", legacyGrok))
        assertEquals("auto", AgentPermissionMode.resolveWireValue("approve-for-me", legacyGrok))
        assertEquals("always-approve", AgentPermissionMode.resolveWireValue("full-access", legacyGrok))
    }

    @Test
    fun reducerDefaultsEmptyModesToAskAndPreservesUnifiedSelectionAcrossCatalogRefresh() {
        val deepseek = AgentDescriptor(
            id = "deepseek",
            name = "DeepSeek Harness",
            kind = "deepseek",
            available = true,
            supportsStream = true,
            supportsPty = true,
        )
        val catMsg = AgentMessage(
            type = Wire.AGENT_MSG_CATALOG,
            catalog = AgentCatalog(
                agents = listOf(deepseek),
                allowedRoots = listOf("/work/repo"),
                defaultAgentId = "deepseek",
                defaultCwd = "/work/repo",
            ),
        )
        var state = AgentStreamReducer.reduce(AgentSessionState(), catMsg)
        assertEquals(AgentPermissionMode.ASK, state.selectedMode)

        state = AgentStreamReducer.onSelectAgentMode(state, AgentPermissionMode.FULL_ACCESS)
        assertEquals(AgentPermissionMode.FULL_ACCESS, state.selectedMode)

        // Refreshing catalog retains selected full-access mode.
        state = AgentStreamReducer.reduce(state, catMsg)
        assertEquals(AgentPermissionMode.FULL_ACCESS, state.selectedMode)
    }
}
