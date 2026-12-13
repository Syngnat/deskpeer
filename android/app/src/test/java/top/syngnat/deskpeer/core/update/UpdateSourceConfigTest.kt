package top.syngnat.deskpeer.core.update

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException

class UpdateSourceConfigTest {
    private val mirrorBase = "https://203.0.113.10:8443"
    private val apkUrl = "https://github.com/Syngnat/deskpeer/releases/download/v0.1.18/deskpeer-android-0.1.18-arm64-v8a.apk"

    @Test
    fun `source mode wire round trip defaults to AUTO`() {
        assertEquals(UpdateSourceMode.AUTO, UpdateSourceMode.fromWire(null))
        assertEquals(UpdateSourceMode.AUTO, UpdateSourceMode.fromWire(""))
        assertEquals(UpdateSourceMode.AUTO, UpdateSourceMode.fromWire("unknown"))
        assertEquals(UpdateSourceMode.MIRROR, UpdateSourceMode.fromWire("mirror"))
        assertEquals(UpdateSourceMode.GITHUB, UpdateSourceMode.fromWire("GITHUB"))
    }

    @Test
    fun `mirror url rewrites deskpeer release paths and rejects foreign hosts`() {
        assertEquals(
            "https://203.0.113.10:8443/Syngnat/deskpeer/releases/download/v0.1.18/deskpeer-android-0.1.18-arm64-v8a.apk",
            UpdateMirrorPolicy.mirrorUrl(apkUrl, "$mirrorBase/"),
        )
        assertNull(UpdateMirrorPolicy.mirrorUrl("https://example.com/Syngnat/deskpeer/releases/download/v1/a.apk", mirrorBase))
        assertNull(UpdateMirrorPolicy.mirrorUrl("https://github.com/other/repo/releases/download/v1/a.apk", mirrorBase))
        assertNull(UpdateMirrorPolicy.mirrorUrl(apkUrl, ""))
    }

    @Test
    fun `auto mode orders Shenzhen mirror before GitHub fallback`() {
        val auto = UpdateMirrorPolicy.assetDownloadCandidates(apkUrl, mirrorBase, UpdateSourceMode.AUTO)
        assertEquals(2, auto.size)
        assertTrue(auto[0].startsWith(mirrorBase))
        assertEquals(apkUrl, auto[1])

        val mirrorOnly = UpdateMirrorPolicy.assetDownloadCandidates(apkUrl, mirrorBase, UpdateSourceMode.MIRROR)
        assertEquals(listOf(auto[0]), mirrorOnly)
        assertTrue(UpdateMirrorPolicy.assetDownloadCandidates(apkUrl, "", UpdateSourceMode.MIRROR).isEmpty())

        val githubOnly = UpdateMirrorPolicy.assetDownloadCandidates(apkUrl, mirrorBase, UpdateSourceMode.GITHUB)
        assertEquals(listOf(apkUrl), githubOnly)

        assertEquals(
            "https://203.0.113.10:8443/Syngnat/deskpeer/releases/latest/download/mobile-release.json",
            UpdateMirrorPolicy.mobileManifestUrl("Syngnat/deskpeer", mirrorBase),
        )
    }

    @Test
    fun `parseDialHostPort and probeSources measure mirror and github independently`() = runBlocking {
        assertEquals("203.0.113.10" to 8443, UpdateMirrorPolicy.parseDialHostPort(mirrorBase))
        assertEquals("mirror.example.com" to 443, UpdateMirrorPolicy.parseDialHostPort("https://mirror.example.com"))
        assertEquals("mirror.example.com" to 80, UpdateMirrorPolicy.parseDialHostPort("http://mirror.example.com/path"))
        assertNull(UpdateMirrorPolicy.parseDialHostPort(""))

        val ok = UpdateMirrorPolicy.probeSources(mirrorBase) { host, port, _ ->
            when (host) {
                "203.0.113.10" -> {
                    assertEquals(8443, port)
                    26
                }
                "github.com" -> {
                    assertEquals(443, port)
                    186
                }
                else -> throw IOException("unexpected host $host")
            }
        }
        assertTrue(ok.mirror.configured && ok.mirror.reachable)
        assertEquals(26, ok.mirror.rttMs)
        assertTrue(ok.github.configured && ok.github.reachable)
        assertEquals(186, ok.github.rttMs)

        val fallback = UpdateMirrorPolicy.probeSources(mirrorBase) { host, _, _ ->
            if (host == "203.0.113.10") throw IOException("timeout")
            142
        }
        assertTrue(fallback.mirror.configured)
        assertFalse(fallback.mirror.reachable)
        assertTrue(fallback.github.reachable)
        assertEquals(142, fallback.github.rttMs)
    }

    @Test
    fun `canonicalizeReleaseUrl rewrites draft untagged URLs and detects mirror URLs`() {
        val draftAsset = "https://github.com/Syngnat/deskpeer/releases/download/untagged-1f6f0ed42ca79b4a0568/deskpeer-android-0.1.20-universal.apk"
        assertEquals(
            "https://github.com/Syngnat/deskpeer/releases/download/v0.1.20/deskpeer-android-0.1.20-universal.apk",
            UpdateMirrorPolicy.canonicalizeReleaseUrl(draftAsset, "v0.1.20"),
        )
        val draftTag = "https://github.com/Syngnat/deskpeer/releases/tag/untagged-1f6f0ed42ca79b4a0568"
        assertEquals(
            "https://github.com/Syngnat/deskpeer/releases/tag/v0.1.20",
            UpdateMirrorPolicy.canonicalizeReleaseUrl(draftTag, "v0.1.20"),
        )
        // Canonical URLs and invalid/untagged tag names stay untouched.
        assertEquals(apkUrl, UpdateMirrorPolicy.canonicalizeReleaseUrl(apkUrl, "v0.1.18"))
        assertEquals(draftAsset, UpdateMirrorPolicy.canonicalizeReleaseUrl(draftAsset, "untagged-abc"))
        assertEquals(draftAsset, UpdateMirrorPolicy.canonicalizeReleaseUrl(draftAsset, "../v0.1.20"))

        assertTrue(
            UpdateMirrorPolicy.isMirrorUrl(
                "https://203.0.113.10:8443/Syngnat/deskpeer/releases/latest/download/mobile-release.json",
                mirrorBase,
            ),
        )
        assertFalse(UpdateMirrorPolicy.isMirrorUrl(apkUrl, mirrorBase))
        assertFalse(UpdateMirrorPolicy.isMirrorUrl("http://203.0.113.10:8443/Syngnat/deskpeer/a.apk", mirrorBase))
        assertFalse(UpdateMirrorPolicy.isMirrorUrl("https://203.0.113.10:9443/Syngnat/deskpeer/a.apk", mirrorBase))
        assertFalse(UpdateMirrorPolicy.isMirrorUrl("https://203.0.113.10:8443/a.apk", ""))
    }
}
