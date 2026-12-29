package repoguard

import (
	"regexp"
	"strings"
	"testing"
)

var (
	swiftOverlayOuterStrokeRe = regexp.MustCompile(`(?:\b(?:Capsule|RoundedRectangle|Circle)\([^)\n]*\)|\b(?:shape|cardShape|fieldShape|btnShape|rowShape))\s*\.stroke\(`)
	blockCommentStripRe       = regexp.MustCompile(`(?s)/\*.*?\*/`)
	lineCommentStripRe        = regexp.MustCompile(`(?m)//.*$`)
)

func stripCodeComments(src string) string {
	noBlock := blockCommentStripRe.ReplaceAllString(src, "")
	return lineCommentStripRe.ReplaceAllString(noBlock, "")
}

// TestMobileAgentComposerAndModelLayoutZeroClipping guards L-236:
// mobile remote Agent mode must never cram model/mode chips into a narrow single-row horizontal scroll
// or use outer-expanding SwiftUI .overlay(...stroke(...)) on bordered pills/cards (which clips borders inside containers).
func TestMobileAgentComposerAndModelLayoutZeroClipping(t *testing.T) {
	androidChips := stripCodeComments(readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "n4", "screens", "N4AgentModelChips.kt"))
	if strings.Contains(androidChips, "horizontalScroll(") {
		t.Errorf("Android N4AgentModelChips.kt must not use horizontalScroll; use dedicated zero-clipping N4AgentComposerConfigRow")
	}
	if !strings.Contains(androidChips, "fun N4AgentComposerConfigRow(") {
		t.Errorf("Android N4AgentModelChips.kt missing N4AgentComposerConfigRow")
	}
	if !strings.Contains(androidChips, "Modifier.weight(1f, fill = false)") {
		t.Errorf("Android N4AgentModelEffortPill text must use Modifier.weight(1f, fill = false) so capsule borders never clip on long model labels")
	}

	androidComposer := stripCodeComments(readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "n4", "screens", "N4AgentComposerAndTools.kt"))
	if !strings.Contains(androidComposer, "N4AgentComposerConfigRow(") {
		t.Errorf("Android N4AgentComposerAndTools.kt must render N4AgentComposerConfigRow in its own row")
	}
	if strings.Contains(androidComposer, "N4AgentComposerChipStrip(") {
		t.Errorf("Android N4AgentComposerAndTools.kt still references legacy squeezed N4AgentComposerChipStrip")
	}

	androidSheet := stripCodeComments(readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "n4", "screens", "N4AgentModelSheet.kt"))
	if !strings.Contains(androidSheet, "WindowInsets.navigationBars") {
		t.Errorf("Android N4AgentModelSheet.kt must apply navigationBars bottom inset padding")
	}

	androidPty := stripCodeComments(readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "n4", "screens", "N4AgentPtyPane.kt"))
	if !strings.Contains(androidPty, "N4AgentPtySubHeader(") {
		t.Errorf("Android N4AgentPtyPane.kt must render zero-clipping N4AgentPtySubHeader")
	}

	iosChrome := stripCodeComments(readRepoFile(t, "ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentSessionChrome.swift"))
	if strings.Contains(iosChrome, "ScrollView(.horizontal") {
		t.Errorf("iOS N4AgentSessionChrome.swift must not place composer model/mode chips inside ScrollView(.horizontal)")
	}
	if !strings.Contains(iosChrome, "N4AgentComposerConfigRow(") {
		t.Errorf("iOS N4AgentSessionChrome.swift must render N4AgentComposerConfigRow in its own row")
	}

	iosMenus := stripCodeComments(readRepoFile(t, "ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentModelEffortMenus.swift"))
	if strings.Contains(iosMenus, "ScrollView(.horizontal") {
		t.Errorf("iOS N4AgentModelEffortMenus.swift must use wrapping N4AgentWrapLayout instead of ScrollView(.horizontal) for effort pills")
	}
	if !strings.Contains(iosMenus, "N4AgentWrapLayout(") {
		t.Errorf("iOS N4AgentModelEffortMenus.swift missing N4AgentWrapLayout for auto-wrapping effort pills")
	}

	iosPty := stripCodeComments(readRepoFile(t, "ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentPtyView.swift"))
	if !strings.Contains(iosPty, "N4AgentPtySubHeaderBar(") {
		t.Errorf("iOS N4AgentPtyView.swift must render zero-clipping N4AgentPtySubHeaderBar")
	}

	iosBorderFiles := [][]string{
		{"ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentModelEffortMenus.swift"},
		{"ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentModePicker.swift"},
		{"ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentSessionChrome.swift"},
		{"ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentPtyView.swift"},
		{"ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentQueueAndGitPanels.swift"},
		{"ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentHostFilePicker.swift"},
		{"ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentAttachments.swift"},
		{"ios", "DeskPeerApp", "UI", "N4", "Screens", "N4AgentFilterRows.swift"},
	}
	for _, parts := range iosBorderFiles {
		src := stripCodeComments(readRepoFile(t, parts...))
		if swiftOverlayOuterStrokeRe.MatchString(src) {
			t.Errorf("%s uses outer-expanding .overlay(...stroke(...)); use .strokeBorder(...) to prevent border clipping", strings.Join(parts, "/"))
		}
	}
}
