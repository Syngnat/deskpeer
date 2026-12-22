package autostart

import (
	"strings"
	"testing"
)

func TestRenderSystemdUnit(t *testing.T) {
	unit, err := RenderSystemdUnit(`C:\Program Files\DeskPeer\agent.exe`, `C:\Users\A\agent.json`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unit, `ExecStart="C:\Program Files\DeskPeer\agent.exe" --config "C:\Users\A\agent.json"`) {
		t.Fatalf("unit = %s", unit)
	}
	if !strings.Contains(unit, "WantedBy=default.target") {
		t.Fatalf("unit = %s", unit)
	}
	if !strings.Contains(unit, "RestartPreventExitStatus=3 4") {
		t.Fatalf("systemd unit missing RestartPreventExitStatus=3 4:\n%s", unit)
	}
}

func TestRenderSystemdUnitEscapesPercent(t *testing.T) {
	unit, err := RenderSystemdUnit(`C:\100%\agent.exe`, `C:\config\agent.json`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unit, `100%%`) {
		t.Fatalf("unit = %s", unit)
	}
}

func TestRenderLaunchdPlist(t *testing.T) {
	plist, err := RenderLaunchdPlist(`/Applications/A&B/agent`, `/Users/a/agent.json`, `/Users/a/Library/Logs/DeskPeer`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<string>" + LaunchdLabel + "</string>",
		"A&amp;B",
		"<string>--config</string>",
		"<string>/Users/a/agent.json</string>",
		"<key>DESKPEER_LAUNCHD_AGENT</key><string>1</string>",
		"RunAtLoad",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("plist missing %q:\n%s", want, plist)
		}
	}
}
