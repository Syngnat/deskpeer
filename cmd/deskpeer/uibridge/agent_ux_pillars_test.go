package uibridge

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

func TestBuildAgentMessageTimelineInterleavesToolsThinkingAndText(t *testing.T) {
	msg := AgentChatMessageState{
		ID:        "a-1",
		Streaming: false,
		Tools: []AgentToolCardState{
			{ID: "t-1", Name: "commandExecution", Summary: "git status", Status: "success"},
			{ID: "t-2", Name: "commandExecution", Summary: "go test ./...", Status: "error", Output: "FAIL"},
			{ID: "t-3", Name: "fileChange", Summary: "cmd/deskpeer/main.go", Status: "success"},
		},
		Blocks: []AgentMessageBlock{
			{Kind: "thinking", Text: "First let me inspect git status and run tests."},
			{Kind: "text", Text: "Running repository checks now."},
			{Kind: "tool", ToolID: "t-1"},
			{Kind: "tool", ToolID: "t-2"},
			{Kind: "text", Text: "Tests failed; patching main.go."},
			{Kind: "thinking", Text: "Applying minimal fix to main.go."},
			{Kind: "tool", ToolID: "t-3"},
			{Kind: "text", Text: "Fix applied."},
		},
	}

	items := BuildAgentMessageTimeline(msg)
	wantKinds := []string{"thinking", "text", "tool_group", "text", "thinking", "tool_group", "text"}
	if len(items) != len(wantKinds) {
		t.Fatalf("timeline len = %d, want %d: %+v", len(items), len(wantKinds), items)
	}
	for i, want := range wantKinds {
		if items[i].Kind != want {
			t.Fatalf("items[%d].Kind = %q, want %q (all=%+v)", i, items[i].Kind, want, items)
		}
	}
	if len(items[2].Tools) != 2 || items[2].Tools[0].ID != "t-1" || items[2].Tools[1].ID != "t-2" {
		t.Fatalf("items[2] should group contiguous tools [t-1, t-2], got %+v", items[2].Tools)
	}
	if len(items[5].Tools) != 1 || items[5].Tools[0].ID != "t-3" {
		t.Fatalf("items[5] should hold single inline tool [t-3], got %+v", items[5].Tools)
	}

	// Settled >=2 tool group defaults to allExpanded=false, explicitlyCollapsed=false
	// (so callers auto-display error tool t-2 while collapsing t-1), and toggling
	// group 1 via BlockExpanded does not expand thinking block 2 or group 2.
	allExp, expCol, grpStream := ResolveTimelineToolGroupState(msg, items[2])
	if allExp || expCol || grpStream {
		t.Fatalf("settled untoggled tool_group state = (%v, %v, %v), want (false, false, false)", allExp, expCol, grpStream)
	}
	msg.BlockExpanded = map[string]bool{
		items[2].GroupKey: true,
		items[0].BlockKey: true,
	}
	allExp, expCol, _ = ResolveTimelineToolGroupState(msg, items[2])
	if !allExp || expCol {
		t.Fatalf("toggled tool_group should expand all: (%v, %v)", allExp, expCol)
	}
	t1Exp, _ := ResolveTimelineThinkingState(msg, items[0])
	t2Exp, _ := ResolveTimelineThinkingState(msg, items[4])
	if !t1Exp || t2Exp {
		t.Fatalf("independent thinking block toggle failed: t1=%v t2=%v", t1Exp, t2Exp)
	}
}

func TestBuildAgentMessageTimelineSynthesizesLegacyFallbackWithTools(t *testing.T) {
	msg := AgentChatMessageState{
		ID:       "a-legacy-tools",
		Thinking: "Legacy host thinking",
		Text:     "Legacy host reply",
		Tools: []AgentToolCardState{
			{ID: "ht-1", Name: "Bash", Summary: "ls -la", Status: "success"},
			{ID: "ht-2", Name: "Read", Summary: "README.md", Status: "success"},
		},
	}
	items := BuildAgentMessageTimeline(msg)
	if len(items) != 3 || items[0].Kind != "thinking" || items[1].Kind != "tool_group" || len(items[1].Tools) != 2 || items[2].Kind != "text" {
		t.Fatalf("expected fallback thinking -> tool_group(2) -> text, got %+v", items)
	}
}

func TestAgentStickyScrollTrackerNeverYanksOnCollapsingToolCard(t *testing.T) {
	var tracker AgentStickyScrollTracker
	scroll := &ui.ScrollState{Y: 400, MaxY: 400}

	// 1. Initial streaming delta auto-follows to bottom.
	scroll.MaxY = 900
	autoFollow, hasNew := tracker.Sync(scroll, true, false)
	if !autoFollow || hasNew || scroll.Y != math.MaxFloat32 {
		t.Fatalf("expected initial auto-follow at bottom, got auto=%v hasNew=%v Y=%v", autoFollow, hasNew, scroll.Y)
	}

	// 2. Simulate layout clamping Y to 900, then user scrolling up above (MaxY - 48).
	scroll.Y = 500
	scroll.MaxY = 900
	autoFollow, hasNew = tracker.Sync(scroll, false, false)
	if autoFollow || hasNew || scroll.Y != 500 {
		t.Fatalf("expected scroll-up to latch AutoFollow=false, got auto=%v hasNew=%v Y=%v", autoFollow, hasNew, scroll.Y)
	}

	// 3. New streaming output arrives while latched false -> sets HasNewOutput=true without moving scroll.Y.
	scroll.MaxY = 960
	autoFollow, hasNew = tracker.Sync(scroll, true, false)
	if autoFollow || !hasNew || scroll.Y != 500 {
		t.Fatalf("expected delta while scrolled up to flag HasNewOutput without yanking, got auto=%v hasNew=%v Y=%v", autoFollow, hasNew, scroll.Y)
	}

	// 4. Critical regression check: a tool card collapses and shrinks MaxY from 960 -> 510
	// so scroll.Y (500) is suddenly within 10px of MaxY (510). AutoFollow MUST remain false!
	scroll.MaxY = 510
	autoFollow, hasNew = tracker.Sync(scroll, false, false)
	if autoFollow || scroll.Y != 500 {
		t.Fatalf("collapsing tool card shrank MaxY and wrongly yanked user back to bottom: auto=%v Y=%v", autoFollow, scroll.Y)
	}

	// 5. User actively scrolls downward within 24px of MaxY -> re-engages AutoFollow=true.
	scroll.Y = 506
	scroll.MaxY = 510
	autoFollow, hasNew = tracker.Sync(scroll, false, false)
	if !autoFollow || hasNew || scroll.Y != math.MaxFloat32 {
		t.Fatalf("expected active downward scroll near bottom to re-engage AutoFollow, got auto=%v hasNew=%v Y=%v", autoFollow, hasNew, scroll.Y)
	}

	// 6. Scroll up again, then explicit force=true (ScrollToBottom / Send) re-engages immediately.
	scroll.Y = 120
	scroll.MaxY = 800
	autoFollow, _ = tracker.Sync(scroll, true, false)
	if autoFollow {
		t.Fatal("expected AutoFollow=false after scrolling to Y=120")
	}
	autoFollow, hasNew = tracker.Sync(scroll, false, true)
	if !autoFollow || hasNew || scroll.Y != math.MaxFloat32 {
		t.Fatalf("expected force=true to re-engage AutoFollow and jump to bottom, got auto=%v hasNew=%v Y=%v", autoFollow, hasNew, scroll.Y)
	}
}

func TestCapToolOutputForDisplayCaps64KBLogsAndPreservesUTF8(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 500; i++ {
		fmt.Fprintf(&b, "line-%03d: 正在构建与验证远程工作区日志输出 payload-%03d-%s\n", i, i, strings.Repeat("x", 110))
	}
	raw := b.String()
	if len(raw) < 64*1024 {
		t.Fatalf("fixture too small: %d bytes", len(raw))
	}

	capped, truncated, canToggle := CapToolOutputForDisplay(raw, false)
	if !truncated || !canToggle {
		t.Fatalf("expected 64KB output to be truncated with toggle, got truncated=%v canToggle=%v", truncated, canToggle)
	}
	if !utf8.ValidString(capped) {
		t.Fatal("capped output split a multi-byte UTF-8 rune")
	}
	if len(capped) > MaxInlineToolOutputBytes+32 {
		t.Fatalf("capped output exceeded byte budget: %d bytes", len(capped))
	}
	if lines := strings.Count(capped, "\n") + 1; lines > MaxInlineToolOutputLines+2 {
		t.Fatalf("capped output exceeded line budget: %d lines", lines)
	}
	if !strings.Contains(capped, "line-500:") || strings.Contains(capped, "line-001:") {
		t.Fatalf("expected tail lines preserved and head lines omitted, got len=%d", len(capped))
	}

	full, truncatedFull, canToggleFull := CapToolOutputForDisplay(raw, true)
	if truncatedFull || !canToggleFull || full != strings.TrimSpace(raw) {
		t.Fatalf("expected showFull=true to return full output with toggle remaining available: truncated=%v canToggle=%v len=%d", truncatedFull, canToggleFull, len(full))
	}
}

func TestCleanProjectTreeSanitizedTitlesStageLocalizationAndNeedsYou(t *testing.T) {
	discovered := []AgentDiscoveredWorkspaceOption{
		{Path: `C:\`, AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 0, LastUsedAt: 9999},
		{Path: `D:\`, AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 0, LastUsedAt: 9998},
		{Path: `/`, AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 0, LastUsedAt: 9997},
		{Path: `D:\Work\empty-noise`, AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 0, LastUsedAt: 9000},
		{Path: `D:\Work\recent-proj`, AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 2, LastUsedAt: 5000},
		{Path: `D:\Work\current-empty`, AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 0, LastUsedAt: 100},
		{Path: `D:\Work\bg-active`, AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 1, LastUsedAt: 200},
	}
	groups := BuildAgentProjectTree(
		"agy",
		`D:\Work\current-empty`,
		discovered,
		nil,
		nil,
		"",
		"",
		AgentProjectTreeOptions{
			HideEmpty:  true,
			ActiveCwds: []string{`D:\Work\bg-active`},
		},
	)
	if len(groups) != 3 {
		t.Fatalf("expected 3 clean groups (bg-active, current-empty, recent-proj), got %+v", groups)
	}
	if groups[0].Name != "bg-active" || groups[1].Name != "current-empty" || groups[2].Name != "recent-proj" {
		t.Fatalf("expected sort order [bg-active (active), current-empty (CurrentCwd), recent-proj (UpdatedAt)], got [%s, %s, %s]",
			groups[0].Name, groups[1].Name, groups[2].Name)
	}

	// Title sanitization strips XML wrappers and rejects UUIDs / "Agent task".
	trZH := func(s string) string {
		if s == "New conversation" {
			return "新对话"
		}
		return s
	}
	if got := FormatAgentSessionTitle("<system-reminder>ignore</system-reminder><USER_REQUEST>\n  Fix flaky reconnect test \n</USER_REQUEST>", "conv-1", trZH); got != "Fix flaky reconnect test" {
		t.Fatalf("expected unwrapped USER_REQUEST title, got %q", got)
	}
	for _, noisy := range []string{
		"",
		"Agent task",
		"550e8400-e29b-41d4-a716-446655440000",
		"conv-550e8400-e29b-41d4-a716-446655440000",
		"0123456789abcdef0123456789abcdef",
	} {
		if got := FormatAgentSessionTitle(noisy, noisy, trZH); got != "新对话" {
			t.Fatalf("expected noisy title %q to fallback to 新对话, got %q", noisy, got)
		}
	}

	// Stage status localization & 00:00 / 00:04 timer formatting.
	trStage := func(s string) string {
		switch s {
		case "Preparing workspace checkpoint…":
			return "正在准备工作区检查点…"
		case "Waiting for model response…":
			return "正在等待模型响应…"
		case "Starting %s…":
			return "正在启动 %s…"
		default:
			return s
		}
	}
	if got := LocalizeAgentStatus("Preparing workspace checkpoint...", trStage); got != "正在准备工作区检查点…" {
		t.Fatalf("LocalizeAgentStatus checkpoint = %q", got)
	}
	if got := LocalizeAgentStatus("Starting Codex…", trStage); got != "正在启动 Codex…" {
		t.Fatalf("LocalizeAgentStatus starting = %q", got)
	}
	if got := LocalizeAgentStatus("Waiting for model response...", trStage); got != "正在等待模型响应…" {
		t.Fatalf("LocalizeAgentStatus waiting = %q", got)
	}
	if FormatAgentLiveTimer(0) != "00:00" || FormatAgentLiveTimer(4300) != "00:04" || FormatAgentLiveTimer(84000) != "01:24" {
		t.Fatalf("unexpected FormatAgentLiveTimer values: 0=%q 4300=%q 84000=%q",
			FormatAgentLiveTimer(0), FormatAgentLiveTimer(4300), FormatAgentLiveTimer(84000))
	}

	// Cross-conversation Needs-You helper ignores foreground conversation and surfaces background conversation.
	ag := AgentSessionState{
		SelectedAgentID: "agy",
		ConversationID:  "conv-fg",
		RecentSessions: []AgentHistoryOption{
			{AgentID: "agy", ConversationID: "conv-bg", Title: "<USER_REQUEST>Deploy staging</USER_REQUEST>"},
		},
		Cockpit: AgentCockpitState{
			Tasks: []AgentTaskState{
				{TaskID: "t-fg", ConversationID: "conv-fg", Status: "awaiting_approval", Title: "Foreground"},
				{TaskID: "t-bg", AgentID: "agy", ConversationID: "conv-bg", Status: "awaiting_approval", Title: "Agent task"},
			},
		},
	}
	ny, ok := FirstBackgroundNeedsYou(ag, nil)
	if !ok || ny.ConversationID != "conv-bg" || ny.BannerText != "Background chat 'Deploy staging' is waiting for your confirmation" {
		t.Fatalf("unexpected FirstBackgroundNeedsYou: ok=%v ny=%+v", ok, ny)
	}
}
