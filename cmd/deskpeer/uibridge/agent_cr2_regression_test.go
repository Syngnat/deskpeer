package uibridge

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBuildAgentMessageTimelineFallbackTextWhenNonTextBlocksExist(t *testing.T) {
	msg := AgentChatMessageState{
		ID:   "a-fallback-text",
		Text: "Final synthesized prose reply.",
		Tools: []AgentToolCardState{
			{ID: "t-1", Name: "commandExecution", Summary: "go test ./...", Status: "success"},
		},
		Blocks: []AgentMessageBlock{
			{Kind: "thinking", Text: "Checking workspace"},
			{Kind: "tool", ToolID: "t-1"},
		},
	}

	items := BuildAgentMessageTimeline(msg)
	if len(items) != 3 {
		t.Fatalf("expected 3 timeline items [thinking, tool_group, text], got %d: %+v", len(items), items)
	}
	if items[0].Kind != "thinking" || items[1].Kind != "tool_group" || items[2].Kind != "text" || items[2].Text != "Final synthesized prose reply." {
		t.Fatalf("unexpected timeline items: %+v", items)
	}
}

func TestAgentStickyScrollTrackerReengagesOnSimultaneousDownwardScrollAndCardCollapse(t *testing.T) {
	var tracker AgentStickyScrollTracker
	scroll := &ui.ScrollState{Y: 900, MaxY: 900}

	// Start auto-following at bottom, then detach by scrolling up.
	tracker.Sync(scroll, true, false)
	scroll.Y = 400
	scroll.MaxY = 900
	autoFollow, _ := tracker.Sync(scroll, false, false)
	if autoFollow {
		t.Fatal("expected AutoFollow=false after scrolling up")
	}

	// Pure collapse without downward scroll must NOT yank back to bottom.
	scroll.Y = 400
	scroll.MaxY = 415
	autoFollow, _ = tracker.Sync(scroll, false, false)
	if autoFollow || scroll.Y != 400 {
		t.Fatalf("pure collapse should keep AutoFollow=false, got auto=%v Y=%v", autoFollow, scroll.Y)
	}

	// Reset to scrolled up at Y=400, MaxY=900, then simultaneously collapse card
	// (MaxY shrinks 900 -> 500) AND actively scroll downward to bottom (Y=400 -> 490).
	scroll.Y = 400
	scroll.MaxY = 900
	tracker.Sync(scroll, false, false)

	scroll.Y = 490
	scroll.MaxY = 500
	autoFollow, hasNew := tracker.Sync(scroll, false, false)
	if !autoFollow || hasNew || scroll.Y != math.MaxFloat32 {
		t.Fatalf("simultaneous downward scroll + card collapse should re-engage AutoFollow, got auto=%v hasNew=%v Y=%v", autoFollow, hasNew, scroll.Y)
	}
}
