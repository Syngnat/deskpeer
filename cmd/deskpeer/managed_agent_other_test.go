//go:build !windows

package main

import "testing"

func TestMatchesOrphanUnixAgentCommandLineRejectsDesktopGUI(t *testing.T) {
	macExe := "/Applications/DeskPeer.app/Contents/MacOS/DeskPeer"
	if !matchesOrphanUnixAgentCommandLine(macExe+" --agent", macExe) {
		t.Fatal("expected macOS unified DeskPeer --agent to match")
	}
	if matchesOrphanUnixAgentCommandLine(macExe, macExe) {
		t.Fatal("GUI macOS DeskPeer process without --agent must NEVER match orphan cleanup")
	}

	linuxExe := "/home/user/.local/lib/deskpeer/deskpeer"
	if !matchesOrphanUnixAgentCommandLine(linuxExe+" --agent --config /tmp/a.json", linuxExe) {
		t.Fatal("expected Linux unified deskpeer --agent to match")
	}
	if matchesOrphanUnixAgentCommandLine(linuxExe, linuxExe) {
		t.Fatal("GUI Linux deskpeer process without --agent must NEVER match orphan cleanup")
	}

	legacyExe := "/Applications/DeskPeer.app/Contents/Resources/DeskPeerAgent.app/Contents/MacOS/deskpeer-agent"
	if !matchesOrphanUnixAgentCommandLine(legacyExe, macExe) {
		t.Fatal("legacy DeskPeerAgent.app process must match during upgrade")
	}
}
