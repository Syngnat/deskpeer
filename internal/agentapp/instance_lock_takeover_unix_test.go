//go:build !windows

package agentapp

import "testing"

func TestMatchesUnixAgentProcessRecognizesUnifiedAndRejectsGUI(t *testing.T) {
	if !matchesUnixAgentProcCmdline([]byte("/home/user/.local/lib/deskpeer/deskpeer\x00--agent\x00--config\x00/tmp/a.json\x00")) {
		t.Fatal("expected Linux /proc cmdline for unified deskpeer --agent to match")
	}
	if matchesUnixAgentProcCmdline([]byte("/home/user/.local/lib/deskpeer/deskpeer\x00")) {
		t.Fatal("GUI Linux deskpeer process without --agent must not match lock takeover")
	}
	if !matchesUnixAgentProcCmdline([]byte("/usr/local/bin/deskpeer-agent\x00--config\x00/tmp/a.json\x00")) {
		t.Fatal("standalone headless Linux deskpeer-agent must still match")
	}
	if !matchesUnixAgentPSLine("/Applications/DeskPeer.app/Contents/MacOS/DeskPeer --agent") {
		t.Fatal("expected macOS unified DeskPeer --agent ps line to match")
	}
	if matchesUnixAgentPSLine("/Applications/DeskPeer.app/Contents/MacOS/DeskPeer") {
		t.Fatal("GUI macOS DeskPeer process without --agent must not match lock takeover")
	}
	if !matchesUnixAgentPSLine("/Applications/DeskPeer.app/Contents/Resources/DeskPeerAgent.app/Contents/MacOS/deskpeer-agent") {
		t.Fatal("legacy macOS DeskPeerAgent.app ps line must match during upgrade")
	}
}
