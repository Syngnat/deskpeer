package top.syngnat.deskpeer.core.session

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AgentMarkdownParserTest {
    @Test
    fun parsesAiReplyBlocksAndNestedInlineFormatting() {
        val sample = """
            ---

            ### 修复方案建议

            无需改动 `release.sh` 和 `.env`，只需统一调整。

            1. **方案 A（推荐，保持统一格式 `YYYY-MM-DD_HH-MM-SS-startup.log`） **
              - 归档时间戳改为取**被归档文件最后一条日志的写入时间**（跟踪 `lastWriteTime`）。
                - 跨天切割 → `2026-12-11_23-59-59-startup.log`
            - [x] 完成 `snake_case_name` 校验与 ~~旧逻辑~~ 清理，详见 [文档](https://example.com)

            > 引用说明：保持 *向后兼容*

            | 方案 | 命名示例 |
            | --- | :---: |
            | **A** | `startup.log` |

            ```kotlin
            println("ok")
            ```
        """.trimIndent()

        val blocks = parseAgentRichMarkdownBlocks(sample)
        assertEquals(10, blocks.size)
        assertTrue(blocks[0] is AgentMarkdownBlock.HorizontalRule)
        assertEquals(AgentMarkdownBlock.Heading(3, "修复方案建议"), blocks[1])
        assertTrue(blocks[2] is AgentMarkdownBlock.Paragraph)
        val ordered = blocks[3] as AgentMarkdownBlock.OrderedItem
        assertEquals("1.", ordered.marker)
        assertEquals(1, (blocks[4] as AgentMarkdownBlock.BulletItem).indent)
        assertEquals(2, (blocks[5] as AgentMarkdownBlock.BulletItem).indent)
        val task = blocks[6] as AgentMarkdownBlock.TaskItem
        assertTrue(task.checked)
        assertTrue(blocks[7] is AgentMarkdownBlock.Blockquote)
        val table = blocks[8] as AgentMarkdownBlock.Table
        assertEquals(listOf("方案", "命名示例"), table.headers)
        assertEquals(listOf("left", "center"), table.aligns)
        assertEquals(1, table.rows.size)
        val code = blocks[9] as AgentMarkdownBlock.CodeBlock
        assertEquals("kotlin", code.language)
        assertEquals("""println("ok")""", code.code)

        // Nested inline code inside bold with trailing space before closing **
        val orderedSpans = parseAgentInlineMarkdown(ordered.text)
        assertTrue(orderedSpans.any { it.bold && !it.code && it.text.contains("方案 A") })
        assertTrue(orderedSpans.any { it.bold && it.code && it.text == "YYYY-MM-DD_HH-MM-SS-startup.log" })
        assertFalse(orderedSpans.any { it.text.contains("**") })

        // CJK-adjacent bold without surrounding spaces
        val nestedBullet = blocks[4] as AgentMarkdownBlock.BulletItem
        val bulletSpans = parseAgentInlineMarkdown(nestedBullet.text)
        assertTrue(bulletSpans.any { it.bold && it.text == "被归档文件最后一条日志的写入时间" })
        assertTrue(bulletSpans.any { it.code && it.text == "lastWriteTime" })

        // Task inline spans: snake_case preserved, strikethrough, link
        val taskSpans = parseAgentInlineMarkdown(task.text)
        assertTrue(taskSpans.any { it.code && it.text == "snake_case_name" && !it.italic })
        assertTrue(taskSpans.any { it.strike && it.text == "旧逻辑" })
        assertTrue(taskSpans.any { it.linkUrl == "https://example.com" && it.text == "文档" })
    }

    @Test
    fun keepsPlainSnakeCaseUnitalicizedAndHandlesStreamingUnclosedCodeFence() {
        val inline = parseAgentInlineMarkdown("check my_var_name and *em*")
        assertTrue(inline.any { !it.italic && it.text.contains("my_var_name") })
        assertTrue(inline.any { it.italic && it.text == "em" })

        val streaming = parseAgentRichMarkdownBlocks("```sh\necho hi")
        assertEquals(1, streaming.size)
        assertEquals(AgentMarkdownBlock.CodeBlock("sh", "echo hi"), streaming[0])
    }
}
