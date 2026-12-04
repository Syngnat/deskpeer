package top.syngnat.deskpeer.core.update

import java.util.Locale

internal fun selectAndroidApkName(assetNames: List<String>, primaryAbi: String): String? {
    if (primaryAbi == "arm64-v8a") {
        assetNames.firstOrNull { it.endsWith("-arm64-v8a.apk") }?.let { return it }
    }
    return assetNames.firstOrNull { it.endsWith("-universal.apk") }
}

internal fun compareUpdateVersions(left: String, right: String): Int {
    val a = versionParts(left)
    val b = versionParts(right)
    for (index in 0 until maxOf(a.size, b.size)) {
        val diff = (a.getOrElse(index) { 0 }).compareTo(b.getOrElse(index) { 0 })
        if (diff != 0) return diff
    }
    return 0
}

private fun versionParts(value: String): List<Int> =
    value.trim().removePrefix("v").substringBefore('+').split('.', '-').map { it.toIntOrNull() ?: 0 }

private val MARKDOWN_LINK_REGEX = Regex("\\[([^\\]]+)]\\(([^)]+)\\)")
private val MARKDOWN_HEADING_REGEX = Regex("^#{1,6}\\s+")
private val MARKDOWN_BULLET_REGEX = Regex("^[-*]\\s+")

private fun parseMarkdownHeading(trimmedLine: String): String? {
    if (!trimmedLine.startsWith("##")) return null
    val rest = trimmedLine.trimStart('#')
    if (rest == trimmedLine || rest.isEmpty() || (rest[0] != ' ' && rest[0] != '\t')) {
        return null
    }
    return rest.trim()
}

private fun classifyReleaseNotesHeading(title: String): String {
    return when (title.trim().lowercase(Locale.ROOT)) {
        "中文", "简体中文", "中文说明", "更新说明", "zh", "zh-cn", "zh-hans" -> "zh"
        "english", "en", "en-us" -> "en"
        else -> ""
    }
}

private fun isDownloadsHeading(title: String): Boolean {
    return when (title.trim().lowercase(Locale.ROOT)) {
        "downloads", "download", "下载", "安装包下载" -> true
        else -> false
    }
}

private fun stripDownloadsSection(normalized: String): String {
    val kept = mutableListOf<String>()
    var skipping = false
    for (raw in normalized.split('\n')) {
        val heading = parseMarkdownHeading(raw.trim())
        if (heading != null) {
            if (isDownloadsHeading(heading)) {
                skipping = true
                continue
            }
            skipping = false
        }
        if (!skipping) {
            kept += raw
        }
    }
    return kept.joinToString("\n").trim()
}

internal fun selectLocalizedReleaseNotes(raw: String, localeTag: String = Locale.getDefault().toLanguageTag()): String {
    val normalized = raw.replace("\r\n", "\n").replace('\r', '\n').trim()
    if (normalized.isEmpty()) return ""

    val zhLines = mutableListOf<String>()
    val enLines = mutableListOf<String>()
    var hasZh = false
    var hasEn = false
    var section = ""

    for (line in normalized.split('\n')) {
        val heading = parseMarkdownHeading(line.trim())
        if (heading != null) {
            section = when (classifyReleaseNotesHeading(heading)) {
                "zh" -> {
                    hasZh = true
                    "zh"
                }
                "en" -> {
                    hasEn = true
                    "en"
                }
                else -> ""
            }
            continue
        }
        when (section) {
            "zh" -> zhLines += line
            "en" -> enLines += line
        }
    }

    if (!hasZh && !hasEn) {
        return stripDownloadsSection(normalized)
    }

    val zhBody = zhLines.joinToString("\n").trim()
    val enBody = enLines.joinToString("\n").trim()
    val preferZh = localeTag.trim().lowercase(Locale.ROOT).startsWith("zh")
    return if (preferZh) {
        when {
            zhBody.isNotEmpty() -> zhBody
            enBody.isNotEmpty() -> enBody
            else -> ""
        }
    } else {
        when {
            enBody.isNotEmpty() -> enBody
            zhBody.isNotEmpty() -> zhBody
            else -> ""
        }
    }
}

internal fun formatReleaseNotes(
    raw: String,
    localeTag: String = Locale.getDefault().toLanguageTag(),
): String {
    val localized = selectLocalizedReleaseNotes(raw, localeTag)
    if (localized.isEmpty()) return ""
    val cleanedLines = localized.lines().map { line ->
        var text = line.trimEnd()
        val trimmedStart = text.trimStart()
        val indent = text.length - trimmedStart.length
        var content = trimmedStart
            .replace(MARKDOWN_HEADING_REGEX, "")
            .replace(MARKDOWN_BULLET_REGEX, "• ")
        content = content
            .replace(MARKDOWN_LINK_REGEX, "$1")
            .replace("**", "")
            .replace("__", "")
            .replace("`", "")
        if (indent > 0 && content.isNotBlank()) "  $content" else content
    }
    val collapsed = mutableListOf<String>()
    var blankRun = 0
    for (line in cleanedLines) {
        if (line.isBlank()) {
            blankRun++
            if (blankRun <= 1) collapsed += ""
        } else {
            blankRun = 0
            collapsed += line
        }
    }
    return collapsed.joinToString("\n").trim()
}
