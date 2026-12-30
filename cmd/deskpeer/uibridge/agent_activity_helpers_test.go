package uibridge

import (
	"strings"
	"testing"
)

func TestUnwrapAgentShellCommandAndPreviews(t *testing.T) {
	if got := UnwrapAgentShellCommand(`"C:\Program Files\PowerShell\7\pwsh.exe" -Command 'git status'`); got != "git status" {
		t.Fatalf("pwsh unwrap = %q, want 'git status'", got)
	}
	if got := UnwrapAgentShellCommand(`cmd /c "go test ./..."`); got != "go test ./..." {
		t.Fatalf("cmd unwrap = %q, want 'go test ./...'", got)
	}
	if got := UnwrapAgentShellCommand(`/bin/bash -lc 'ls -la'`); got != "ls -la" {
		t.Fatalf("bash unwrap = %q, want 'ls -la'", got)
	}

	raw := "line1\nline2\nline3\nline4\nline5\nline6\nline7"
	preview := LiveThinkingPreview(raw, 3, 200)
	if !strings.HasPrefix(preview, "… ") || !strings.Contains(preview, "line5") || !strings.Contains(preview, "line7") || strings.Contains(preview, "line2") {
		t.Fatalf("LiveThinkingPreview = %q", preview)
	}
	outPreview := LiveToolOutputPreview(raw, 2, 200)
	if !strings.HasPrefix(outPreview, "… ") || !strings.Contains(outPreview, "line6") || !strings.Contains(outPreview, "line7") || strings.Contains(outPreview, "line5") {
		t.Fatalf("LiveToolOutputPreview = %q", outPreview)
	}

	if got := FormatAgentElapsed(500); got != "" {
		t.Fatalf("FormatAgentElapsed(500) = %q, want empty", got)
	}
	if got := FormatAgentElapsed(9000); got != "9s" {
		t.Fatalf("FormatAgentElapsed(9000) = %q, want 9s", got)
	}
	if got := FormatAgentElapsed(84_000); got != "1m 24s" {
		t.Fatalf("FormatAgentElapsed(84000) = %q, want 1m 24s", got)
	}
	if got := FormatAgentElapsed(3_720_000); got != "1h 02m" {
		t.Fatalf("FormatAgentElapsed(3720000) = %q, want 1h 02m", got)
	}
}

func TestFormatAgentLiveActivityAndTerminalStatusAndCamelCaseTools(t *testing.T) {
	idTr := func(s string) string { return s }

	// CamelCase Codex tool recognition + shell unwrapping
	verb, detail := FormatAgentToolActivityHeader(AgentToolCardState{
		Name:    "commandExecution",
		Summary: `"C:\Program Files\PowerShell\7\pwsh.exe" -Command 'git rev-parse --short HEAD'`,
		Status:  "running",
	}, idTr)
	if verb != "Ran" || detail != "git rev-parse --short HEAD" {
		t.Fatalf("commandExecution header = (%q, %q)", verb, detail)
	}
	verb, detail = FormatAgentToolActivityHeader(AgentToolCardState{
		Name:    "fileChange",
		Summary: "cmd/deskpeer/session_agent.go",
		Status:  "success",
	}, idTr)
	if verb != "Edited" || detail != "session_agent.go" {
		t.Fatalf("fileChange header = (%q, %q)", verb, detail)
	}
	verb, _ = FormatAgentToolActivityHeader(AgentToolCardState{Name: "imageView", Summary: "ui.png"}, idTr)
	if verb != "Analyzed" {
		t.Fatalf("imageView verb = %q, want Analyzed", verb)
	}
	verb, _ = FormatAgentToolActivityHeader(AgentToolCardState{Name: "contextCompaction"}, idTr)
	if verb != "Compacted" {
		t.Fatalf("contextCompaction verb = %q, want Compacted", verb)
	}

	// Live activity priority: approval > question > running tool > thinking > text > statusText > starting
	msg := AgentChatMessageState{
		Streaming: true,
		Tools: []AgentToolCardState{{
			ID:      "c1",
			Name:    "commandExecution",
			Summary: `"C:\Program Files\PowerShell\7\pwsh.exe" -Command 'go test ./...'`,
			Status:  "running",
		}},
		ActivePhase: "tool",
	}
	if got := FormatAgentLiveActivity(msg, idTr); got != "Running: go test ./..." {
		t.Fatalf("running tool live activity = %q", got)
	}

	msg.Approvals = []AgentApprovalState{{ID: "ap-1", Title: "Apply patch"}}
	if got := FormatAgentLiveActivity(msg, idTr); got != "Waiting for approval · Apply patch" {
		t.Fatalf("approval live activity = %q", got)
	}

	thinkingMsg := AgentChatMessageState{Streaming: true, ActivePhase: "thinking", Thinking: "Analyzing"}
	if got := FormatAgentLiveActivity(thinkingMsg, idTr); got != "Thinking…" {
		t.Fatalf("thinking live activity = %q", got)
	}

	statusMsg := AgentChatMessageState{Streaming: true, StatusText: "Starting MCP server: deskpeer"}
	if got := FormatAgentLiveActivity(statusMsg, idTr); got != "Starting MCP server: deskpeer" {
		t.Fatalf("status live activity = %q", got)
	}

	// Settled terminal statuses
	if lbl, tone := FormatAgentTerminalStatus(AgentChatMessageState{Streaming: false}, idTr); lbl != "Completed" || tone != "success" {
		t.Fatalf("completed terminal status = (%q, %q)", lbl, tone)
	}
	if lbl, tone := FormatAgentTerminalStatus(AgentChatMessageState{Streaming: false, Cancelled: true}, idTr); lbl != "Stopped" || tone != "neutral" {
		t.Fatalf("cancelled terminal status = (%q, %q)", lbl, tone)
	}
	if lbl, tone := FormatAgentTerminalStatus(AgentChatMessageState{Streaming: false, ErrorText: "boom"}, idTr); lbl != "Failed" || tone != "danger" {
		t.Fatalf("failed terminal status = (%q, %q)", lbl, tone)
	}
}

func TestLocalizeAgentStatusTranslatesFixedAndStructuredCodexStatuses(t *testing.T) {
	zhTr := func(key string) string {
		m := map[string]string{
			"Codex thread error":      "Codex 线程异常",
			"Starting MCP server: %s": "正在启动 MCP 服务：%s",
			"Retrying: %s":            "正在重试：%s",
			"Step %s: %s":             "步骤 %s：%s",
			"Plan progress: %s":       "计划进度：%s",
		}
		if v, ok := m[key]; ok {
			return v
		}
		return key
	}

	cases := []struct {
		in   string
		want string
	}{
		{"Codex thread error", "Codex 线程异常"},
		{"Starting MCP server: deskpeer", "正在启动 MCP 服务：deskpeer"},
		{"Retrying: rate limit", "正在重试：rate limit"},
		{"Step 2/5: Run tests", "步骤 2/5：Run tests"},
		{"Plan progress: 3/5", "计划进度：3/5"},
	}
	for _, tc := range cases {
		if got := LocalizeAgentStatus(tc.in, zhTr); got != tc.want {
			t.Fatalf("LocalizeAgentStatus(%q) = %q, want %q", tc.in, got, tc.want)
		}
		msg := AgentChatMessageState{Streaming: true, StatusText: tc.in}
		if got := FormatAgentLiveActivity(msg, zhTr); got != tc.want {
			t.Fatalf("FormatAgentLiveActivity(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

