package top.syngnat.deskpeer.core.update

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class UpdateAssetsTest {
    private val assets = listOf(
        "SHA256SUMS",
        "deskpeer-android-0.0.12-universal.apk",
        "deskpeer-android-0.0.12-arm64-v8a.apk",
    )

    @Test
    fun arm64PrefersTheSmallerAbiApk() {
        assertEquals(
            "deskpeer-android-0.0.12-arm64-v8a.apk",
            selectAndroidApkName(assets, "arm64-v8a"),
        )
    }

    @Test
    fun otherAbisUseTheUniversalApk() {
        assertEquals(
            "deskpeer-android-0.0.12-universal.apk",
            selectAndroidApkName(assets, "armeabi-v7a"),
        )
        assertEquals(
            "deskpeer-android-0.0.12-universal.apk",
            selectAndroidApkName(assets, "x86_64"),
        )
    }

    @Test
    fun arm64FallsBackWhenTheAbiApkIsMissing() {
        assertEquals(
            "deskpeer-android-0.0.12-universal.apk",
            selectAndroidApkName(assets.filterNot { it.contains("-arm64-v8a.") }, "arm64-v8a"),
        )
    }

    @Test
    fun noCompatibleApkReturnsNull() {
        assertNull(selectAndroidApkName(listOf("SHA256SUMS"), "arm64-v8a"))
    }

    @Test
    fun compareUpdateVersionsOrdersSemverProperly() {
        assertEquals(0, compareUpdateVersions("0.0.43", "v0.0.43"))
        assertEquals(-1, compareUpdateVersions("0.0.9", "0.0.43"))
        assertEquals(1, compareUpdateVersions("0.1.0", "0.0.99"))
        assertEquals(0, compareUpdateVersions("1.2.0-dev", "1.2.0"))
    }

    @Test
    fun formatReleaseNotesCleansMarkdownAndBlankLines() {
        val raw = """
            ## What's Changed
            - **Android**: Added [update dialog](https://example.com)
            * `iOS`: Fixed crash


            ### Notes
            Plain line
        """.trimIndent()
        val expected = """
            What's Changed
            • Android: Added update dialog
            • iOS: Fixed crash

            Notes
            Plain line
        """.trimIndent()
        assertEquals(expected, formatReleaseNotes(raw))
        assertEquals("", formatReleaseNotes("   \r\n  "))
    }

    @Test
    fun formatReleaseNotesFollowsLocaleAndStripsDownloads() {
        val releaseBody = """
            ## Downloads

            Windows x64: [DeskPeer 0.0.48 installer](https://github.com/Syngnat/deskpeer/releases/download/v0.0.48/deskpeer-setup-0.0.48-amd64.exe)
            Android arm64 (recommended): [DeskPeer 0.0.48 arm64-v8a APK](https://github.com/Syngnat/deskpeer/releases/download/v0.0.48/deskpeer-android-0.0.48-arm64-v8a.apk)
            iOS (unsigned IPA): [DeskPeer 0.0.48 unsigned IPA](https://github.com/Syngnat/deskpeer/releases/download/v0.0.48/deskpeer-ios-0.0.48-unsigned.ipa)

            ### 中文

            - 自动迁移历史默认信令地址。
            - 校验 Windows 旧目录系统服务。

            ### English

            - Automatically migrate legacy default signaling URLs.
            - Detect stale Windows system services.
        """.trimIndent()

        assertEquals(
            "• 自动迁移历史默认信令地址。\n• 校验 Windows 旧目录系统服务。",
            formatReleaseNotes(releaseBody, "zh-CN"),
        )
        assertEquals(
            "• 自动迁移历史默认信令地址。\n• 校验 Windows 旧目录系统服务。",
            formatReleaseNotes(releaseBody, "zh-Hans"),
        )
        assertEquals(
            "• Automatically migrate legacy default signaling URLs.\n• Detect stale Windows system services.",
            formatReleaseNotes(releaseBody, "en-US"),
        )
        assertEquals(
            "• Automatically migrate legacy default signaling URLs.\n• Detect stale Windows system services.",
            formatReleaseNotes(releaseBody, ""),
        )

        val zhOnly = "### 中文\n\n- 仅中文说明"
        assertEquals("• 仅中文说明", formatReleaseNotes(zhOnly, "en-US"))

        val enOnly = "### English\n\n- English only note"
        assertEquals("• English only note", formatReleaseNotes(enOnly, "zh-CN"))

        val legacyWithDownloads = """
            ## Downloads
            - Windows x64: [Setup](https://example.com/setup.exe)

            ## What's Changed
            - Fixed crash
        """.trimIndent()
        assertEquals("What's Changed\n• Fixed crash", formatReleaseNotes(legacyWithDownloads, "zh-CN"))
    }
}
