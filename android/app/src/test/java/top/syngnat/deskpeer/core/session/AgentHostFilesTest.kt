package top.syngnat.deskpeer.core.session

import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.AgentAttachment
import top.syngnat.deskpeer.core.model.AgentCatalog
import top.syngnat.deskpeer.core.model.AgentDescriptor
import top.syngnat.deskpeer.core.model.AgentHostEntry
import top.syngnat.deskpeer.core.model.AgentHostRoot
import top.syngnat.deskpeer.core.model.AgentMessage
import top.syngnat.deskpeer.core.model.Wire

class AgentHostFilesTest {
    @Test
    fun hostBrowseAndAttachWireRoundTrip() {
        val msg = AgentMessage(
            type = Wire.AGENT_MSG_HOST_BROWSE_RESULT,
            requestId = "req-1",
            cwd = "/repo",
            path = "/Users/me/Desktop",
            parentPath = "/Users/me",
            hostRoots = listOf(
                AgentHostRoot(id = "workspace", label = "Workspace", path = "/repo", kind = "workspace"),
                AgentHostRoot(id = "all_disks", label = "All Disks", path = "", kind = "all"),
            ),
            hostEntries = listOf(
                AgentHostEntry(name = "logs", path = "/Users/me/Desktop/logs", isDir = true),
                AgentHostEntry(name = "bug.png", path = "/Users/me/Desktop/bug.png", isDir = false, size = 1234, isImage = true),
            ),
            truncated = true,
        )
        val raw = Wire.json.encodeToString(msg)
        val decoded = Wire.json.decodeFromString<AgentMessage>(raw)
        assertEquals(Wire.AGENT_MSG_HOST_BROWSE_RESULT, decoded.type)
        assertEquals("/Users/me", decoded.parentPath)
        assertEquals(2, decoded.hostRoots?.size)
        assertEquals(2, decoded.hostEntries?.size)
        assertTrue(decoded.hostEntries?.get(1)?.isImage == true)
        assertEquals(true, decoded.truncated)
    }

    @Test
    fun controllerBrowseAttachAndOldHostUpgradeHint() {
        val sent = mutableListOf<AgentMessage>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, run -> run() },
            resolveErrorCode = { code ->
                if (code == "host_browse_unsupported") "UPGRADE_HOST" else null
            },
        )

        // Seed catalog + workspace
        val cat = AgentMessage(
            type = Wire.AGENT_MSG_CATALOG,
            catalog = AgentCatalog(
                agents = listOf(AgentDescriptor(id = "codex", name = "Codex", available = true, supportsStream = true)),
                allowedRoots = listOf("/repo"),
                defaultAgentId = "codex",
                defaultCwd = "/repo",
            ),
        )
        controller.handleRawMessage(Wire.json.encodeToString(cat))
        sent.clear()

        // Browse workspace
        assertTrue(controller.browseHostFiles("/repo"))
        val browseReq = sent.last()
        assertEquals(Wire.AGENT_MSG_HOST_BROWSE, browseReq.type)
        assertEquals("/repo", browseReq.path)
        assertTrue(controller.state.value.hostBrowseLoading)

        // Stale browse response is ignored
        val staleResp = AgentMessage(
            type = Wire.AGENT_MSG_HOST_BROWSE_RESULT,
            requestId = "stale-req",
            path = "/old",
            hostEntries = listOf(AgentHostEntry(name = "old.txt", path = "/old/old.txt")),
        )
        controller.handleRawMessage(Wire.json.encodeToString(staleResp))
        assertTrue(controller.state.value.hostBrowseLoading)
        assertTrue(controller.state.value.hostBrowseEntries.isEmpty())

        // Matching browse response populates entries
        val fileEntry = AgentHostEntry(name = "trace.log", path = "/repo/trace.log", isDir = false, size = 512)
        val okResp = AgentMessage(
            type = Wire.AGENT_MSG_HOST_BROWSE_RESULT,
            requestId = browseReq.requestId,
            path = "/repo",
            parentPath = "/",
            hostRoots = listOf(AgentHostRoot(id = "workspace", label = "Workspace", path = "/repo", kind = "workspace")),
            hostEntries = listOf(fileEntry),
        )
        controller.handleRawMessage(Wire.json.encodeToString(okResp))
        assertFalse(controller.state.value.hostBrowseLoading)
        assertEquals("/repo", controller.state.value.hostBrowsePath)
        assertEquals(1, controller.state.value.hostBrowseEntries.size)

        // Attach remote file -> pending item added and attach_host_file sent -> upload_ack marks Ready
        assertTrue(controller.attachHostFile(fileEntry))
        val attachReq = sent.last()
        assertEquals(Wire.AGENT_MSG_ATTACH_HOST_FILE, attachReq.type)
        assertEquals("/repo/trace.log", attachReq.path)
        assertNotNull(attachReq.uploadId)
        assertEquals(1, controller.state.value.pendingAttachments.size)
        assertTrue(controller.state.value.pendingAttachments[0].uploading)

        val ack = AgentMessage(
            type = Wire.AGENT_MSG_UPLOAD_ACK,
            uploadId = attachReq.uploadId,
            attachment = AgentAttachment(id = attachReq.uploadId!!, name = "trace.log", size = 512, relPath = "trace.log"),
        )
        controller.handleRawMessage(Wire.json.encodeToString(ack))
        assertTrue(controller.state.value.pendingAttachments[0].ready)
        assertFalse(controller.state.value.pendingAttachments[0].uploading)
        assertNull(controller.state.value.hostBrowseError)

        // Failed attach removes failed pending host attachment and sets hostBrowseError
        val badEntry = AgentHostEntry(name = "secret.key", path = "/etc/secret.key", isDir = false, size = 64)
        assertTrue(controller.attachHostFile(badEntry))
        val badReq = sent.last()
        val failMsg = AgentMessage(
            type = Wire.AGENT_MSG_ERROR,
            uploadId = badReq.uploadId,
            errorCode = "path_forbidden",
            error = "path outside allowed roots",
        )
        controller.handleRawMessage(Wire.json.encodeToString(failMsg))
        assertEquals(1, controller.state.value.pendingAttachments.size)
        assertEquals("path outside allowed roots", controller.state.value.hostBrowseError)

        // Old-host invalid_message error maps to upgrade message
        assertTrue(controller.browseHostFiles("/other"))
        val oldHostReq = sent.last()
        val oldHostErr = AgentMessage(
            type = Wire.AGENT_MSG_ERROR,
            requestId = oldHostReq.requestId,
            errorCode = "invalid_message",
            error = "unknown agent message type \"host_browse\"",
        )
        controller.handleRawMessage(Wire.json.encodeToString(oldHostErr))
        assertFalse(controller.state.value.hostBrowseLoading)
        assertEquals("UPGRADE_HOST", controller.state.value.hostBrowseError)
    }
}
