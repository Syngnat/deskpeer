package uibridge

import "testing"

func TestParseAgentMarkdownBlocksAndInlineSpans(t *testing.T) {
	sample := "---\n\n### 修复方案建议\n\n无需改动 `release.sh` 和 `.env`，只需统一调整。\n\n" +
		"1. **方案 A（推荐，保持统一格式 `YYYY-MM-DD_HH-MM-SS-startup.log`） **\n" +
		"  - 归档时间戳改为取**被归档文件最后一条日志的写入时间**（跟踪 `lastWriteTime`）。\n" +
		"    - 跨天切割 → `2026-12-11_23-59-59-startup.log`\n" +
		"- [x] 完成 `snake_case_name` 校验与 ~~旧逻辑~~ 清理，详见 [文档](https://example.com)\n\n" +
		"> 引用说明：保持 *向后兼容*\n\n" +
		"| 方案 | 命名示例 |\n| --- | :---: |\n| **A** | `startup.log` |\n\n" +
		"```go\nfmt.Println(\"ok\")\n```"

	blocks := ParseAgentMarkdownBlocks(sample)
	if len(blocks) != 10 {
		t.Fatalf("expected 10 markdown blocks, got %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Kind != MarkdownHorizontalRule {
		t.Fatalf("block[0] = %+v, want HR", blocks[0])
	}
	if blocks[1].Kind != MarkdownHeading || blocks[1].Level != 3 || blocks[1].Text != "修复方案建议" {
		t.Fatalf("block[1] = %+v, want H3 修复方案建议", blocks[1])
	}
	if blocks[3].Kind != MarkdownOrderedItem || blocks[3].Marker != "1." {
		t.Fatalf("block[3] = %+v, want ordered item 1.", blocks[3])
	}
	if blocks[4].Kind != MarkdownBulletItem || blocks[4].Level != 1 {
		t.Fatalf("block[4] = %+v, want nested bullet level 1", blocks[4])
	}
	if blocks[5].Kind != MarkdownBulletItem || blocks[5].Level != 2 {
		t.Fatalf("block[5] = %+v, want nested bullet level 2", blocks[5])
	}
	if blocks[6].Kind != MarkdownTaskItem || !blocks[6].Checked {
		t.Fatalf("block[6] = %+v, want checked task item", blocks[6])
	}
	if blocks[7].Kind != MarkdownBlockquote {
		t.Fatalf("block[7] = %+v, want blockquote", blocks[7])
	}
	if blocks[8].Kind != MarkdownTable || len(blocks[8].Headers) != 2 || len(blocks[8].Rows) != 1 || blocks[8].Aligns[1] != "center" {
		t.Fatalf("block[8] = %+v, want 2-col table", blocks[8])
	}
	if blocks[9].Kind != MarkdownCodeBlock || blocks[9].Lang != "go" {
		t.Fatalf("block[9] = %+v, want go code block", blocks[9])
	}

	// Verify nested inline code inside bold & snake_case preservation.
	spans := BuildMarkdownRichSpans(blocks[3].Text, MarkdownInlineStyle{MonoFont: "monospace", BaseFontSize: 14})
	var sawBoldText, sawBoldCode bool
	for _, sp := range spans {
		if sp.Weight == 700 && sp.Font == "" && sp.Text != "" {
			sawBoldText = true
		}
		if sp.Weight == 700 && sp.Font == "monospace" && sp.Text == "YYYY-MM-DD_HH-MM-SS-startup.log" {
			sawBoldCode = true
		}
	}
	if !sawBoldText || !sawBoldCode {
		t.Fatalf("expected nested bold text + bold inline code, got %+v", spans)
	}

	taskSpans := BuildMarkdownRichSpans(blocks[6].Text, MarkdownInlineStyle{MonoFont: "monospace", BaseFontSize: 14})
	var sawCodeSnake, sawStrike, sawLink bool
	for _, sp := range taskSpans {
		if sp.Font == "monospace" && sp.Text == "snake_case_name" && !sp.Italic {
			sawCodeSnake = true
		}
		if sp.Strikethrough && sp.Text == "旧逻辑" {
			sawStrike = true
		}
		if sp.Underline && sp.Text == "文档" {
			sawLink = true
		}
	}
	if !sawCodeSnake || !sawStrike || !sawLink {
		t.Fatalf("expected inline code, strike, and link spans, got %+v", taskSpans)
	}
}
