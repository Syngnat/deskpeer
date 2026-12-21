package uibridge

import "testing"

func TestBuildAgentMessageTimelineInterleavesChronologicallyAndGroupsResolvedApprovals(t *testing.T) {
	msg := AgentChatMessageState{
		ID: "a-1",
		Blocks: []AgentMessageBlock{
			{Kind: "text", Text: "Checking DeskPeer files…"},
			{Kind: "approval", ApprovalID: "ap-1"},
			{Kind: "tool", ToolID: "t-1"},
			{Kind: "approval", ApprovalID: "ap-2"},
			{Kind: "tool", ToolID: "t-2"},
			{Kind: "approval", ApprovalID: "ap-3"},
			{Kind: "text", Text: "Found version 0.1.40."},
			{Kind: "question", QuestionID: "q-1"},
			{Kind: "text", Text: "Proceeding with update."},
			{Kind: "approval", ApprovalID: "ap-4"},
		},
		Approvals: []AgentApprovalState{
			{ID: "ap-1", Title: "Run shell command", Detail: "cmd 1", Decision: "allow_once"},
			{ID: "ap-2", Title: "Run shell command", Detail: "cmd 2", Decision: "allow_always"},
			{ID: "ap-3", Title: "Run shell command", Detail: "cmd 3", Decision: "deny"},
			{ID: "ap-4", Title: "Run shell command", Detail: "cmd 4", Decision: ""},
		},
		Questions: []AgentQuestionState{
			{ID: "q-1", Title: "Confirm target", Status: "submitted"},
		},
	}

	items := BuildAgentMessageTimeline(msg)
	if len(items) != 6 {
		t.Fatalf("expected 6 chronological timeline items, got %d: %+v", len(items), items)
	}
	if items[0].Kind != "text" || items[0].Text != "Checking DeskPeer files…" {
		t.Fatalf("item[0] = %+v", items[0])
	}
	if items[1].Kind != "resolved_approvals" || len(items[1].ResolvedApprovals) != 3 {
		t.Fatalf("item[1] should group 3 consecutive resolved approvals across tools, got %+v", items[1])
	}
	if !HasAnyDeniedApproval(items[1].ResolvedApprovals) {
		t.Fatal("expected HasAnyDeniedApproval=true for mixed group")
	}
	if got := FormatResolvedApprovalsGroupLabel(items[1].ResolvedApprovals, nil); got != "3 permissions handled (1 rejected)" {
		t.Fatalf("unexpected group label: %q", got)
	}
	if items[2].Kind != "text" || items[2].Text != "Found version 0.1.40." {
		t.Fatalf("item[2] = %+v", items[2])
	}
	if items[3].Kind != "question" || items[3].Question == nil || items[3].Question.ID != "q-1" {
		t.Fatalf("item[3] = %+v", items[3])
	}
	if items[4].Kind != "text" || items[4].Text != "Proceeding with update." {
		t.Fatalf("item[4] = %+v", items[4])
	}
	if items[5].Kind != "approval" || items[5].Approval == nil || items[5].Approval.ID != "ap-4" {
		t.Fatalf("item[5] should be pending approval ap-4, got %+v", items[5])
	}
}

func TestBuildAgentMessageTimelineBackwardCompatWithoutBlocks(t *testing.T) {
	msg := AgentChatMessageState{
		ID:   "a-legacy",
		Text: "Summary text",
		Approvals: []AgentApprovalState{
			{ID: "ap-a", Title: "Cmd A", Decision: "allow_once"},
			{ID: "ap-b", Title: "Cmd B", Decision: "allow_once"},
		},
	}
	items := BuildAgentMessageTimeline(msg)
	if len(items) != 2 || items[0].Kind != "text" || items[1].Kind != "resolved_approvals" || len(items[1].ResolvedApprovals) != 2 {
		t.Fatalf("unexpected legacy timeline: %+v", items)
	}
	if got := FormatResolvedApprovalsGroupLabel(items[1].ResolvedApprovals, nil); got != "2 permissions approved" {
		t.Fatalf("unexpected approved label: %q", got)
	}
}
