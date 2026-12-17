package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildCommandQuotesPaths(t *testing.T) {
	command, err := BuildCommand(`C:\Program Files\DeskPeer\deskpeer-agent.exe`, `C:\Users\A\AppData\Roaming\DeskPeer\agent.json`)
	if err != nil {
		t.Fatal(err)
	}
	if command != `"C:\Program Files\DeskPeer\deskpeer-agent.exe" --config "C:\Users\A\AppData\Roaming\DeskPeer\agent.json"` {
		t.Fatalf("command = %q", command)
	}
}

func TestBuildCommandRejectsQuotes(t *testing.T) {
	if _, err := BuildCommand(`C:\bad"path.exe`, `C:\agent.json`); err == nil {
		t.Fatal("path containing quotes was accepted")
	}
}

func TestValidatePaths(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "deskpeer-agent.exe")
	config := filepath.Join(dir, "agent.json")
	for _, path := range []string{executable, config} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := ValidatePaths(executable, config); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePaths(executable, filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("missing config was accepted")
	}
}

func TestCommandDoesNotUseShellMetacharacters(t *testing.T) {
	command, err := BuildCommand(`C:\DeskPeer\agent.exe`, `C:\Users\A\agent.json`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(command, "&") || strings.Contains(command, "|") {
		t.Fatalf("unexpected shell metacharacter in %q", command)
	}
}

func TestBuildCommandAndSubcommandForEmbeddedDesktopBinary(t *testing.T) {
	if !IsEmbeddedAgentExecutable(`D:\DeskPeer\DeskPeer.exe`) {
		t.Fatal("expected DeskPeer.exe to be recognized as embedded agent binary")
	}
	if IsEmbeddedAgentExecutable(`D:\DeskPeer\deskpeer-agent.exe`) {
		t.Fatal("deskpeer-agent.exe should not be treated as embedded desktop binary")
	}
	cmd, err := BuildCommand(`D:\DeskPeer\DeskPeer.exe`, `C:\ProgramData\DeskPeer\service-agent.json`)
	if err != nil {
		t.Fatal(err)
	}
	want := `"D:\DeskPeer\DeskPeer.exe" --agent --config "C:\ProgramData\DeskPeer\service-agent.json"`
	if cmd != want {
		t.Fatalf("BuildCommand = %q, want %q", cmd, want)
	}
	sub := BuildSubcommand(`D:\DeskPeer\DeskPeer.exe`, "lock-screen")
	wantSub := `"D:\DeskPeer\DeskPeer.exe" --agent lock-screen`
	if sub != wantSub {
		t.Fatalf("BuildSubcommand = %q, want %q", sub, wantSub)
	}
	legacySub := BuildSubcommand(`D:\DeskPeer\deskpeer-agent.exe`, "lock-screen")
	if legacySub != `"D:\DeskPeer\deskpeer-agent.exe" lock-screen` {
		t.Fatalf("legacy BuildSubcommand = %q", legacySub)
	}
}

func TestEmbeddedDesktopBinaryAcrossMacOSLinuxAndDev(t *testing.T) {
	for _, exe := range []string{
		`/Applications/DeskPeer.app/Contents/MacOS/DeskPeer`,
		`/Applications/DeskPeer Dev.app/Contents/MacOS/DeskPeer Dev`,
		`/home/user/.local/lib/deskpeer/deskpeer`,
		`/usr/bin/deskpeer`,
		`D:\DeskPeer\DeskPeer.exe`,
	} {
		if !IsEmbeddedAgentExecutable(exe) {
			t.Fatalf("expected IsEmbeddedAgentExecutable(%q) = true", exe)
		}
	}
	for _, exe := range []string{
		`/Applications/DeskPeer.app/Contents/Resources/DeskPeerAgent.app/Contents/MacOS/deskpeer-agent`,
		`/usr/local/bin/deskpeer-agent`,
		`D:\DeskPeer\deskpeer-agent.exe`,
		`/tmp/deskpeer.test`,
	} {
		if IsEmbeddedAgentExecutable(exe) {
			t.Fatalf("expected IsEmbeddedAgentExecutable(%q) = false", exe)
		}
	}

	plist, err := RenderLaunchdPlist("/Applications/DeskPeer.app/Contents/MacOS/DeskPeer", "/Users/a/Library/Application Support/DeskPeer/agent.json", "/Users/a/Library/Logs/DeskPeer")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<string>/Applications/DeskPeer.app/Contents/MacOS/DeskPeer</string>",
		"<string>--agent</string>",
		"<string>--config</string>",
		"<string>/Users/a/Library/Application Support/DeskPeer/agent.json</string>",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("launchd plist missing %q:\n%s", want, plist)
		}
	}
	if got := ExtractLaunchdConfigPath(plist); got != "/Users/a/Library/Application Support/DeskPeer/agent.json" {
		t.Fatalf("ExtractLaunchdConfigPath = %q", got)
	}

	unit, err := RenderSystemdUnit("/home/user/.local/lib/deskpeer/deskpeer", "/home/user/.config/DeskPeer/agent.json")
	if err != nil {
		t.Fatal(err)
	}
	wantExec := `"/home/user/.local/lib/deskpeer/deskpeer" --agent --config "/home/user/.config/DeskPeer/agent.json"`
	if got := ExtractSystemdExecStart(unit); got != wantExec {
		t.Fatalf("ExtractSystemdExecStart = %q, want %q", got, wantExec)
	}
}

func TestMatchesAgentProcessCommandLineAndArgv(t *testing.T) {
	cases := []struct {
		cmd  string
		want bool
	}{
		{"/Applications/DeskPeer.app/Contents/MacOS/DeskPeer --agent", true},
		{"/Applications/DeskPeer.app/Contents/MacOS/DeskPeer --agent --config /tmp/agent.json", true},
		{"/Applications/DeskPeer Dev.app/Contents/MacOS/DeskPeer Dev --agent", true},
		{"/Applications/DeskPeer.app/Contents/MacOS/DeskPeer", false},
		{"/Applications/DeskPeer Dev.app/Contents/MacOS/DeskPeer Dev", false},
		{"/home/u/.local/lib/deskpeer/deskpeer --agent --config /home/u/.config/DeskPeer/agent.json", true},
		{"/home/u/.local/lib/deskpeer/deskpeer", false},
		{"/Applications/DeskPeer.app/Contents/Resources/DeskPeerAgent.app/Contents/MacOS/deskpeer-agent --config /tmp/a.json", true},
		{"/Applications/My Apps/DeskPeerAgent.app/Contents/MacOS/deskpeer-agent --config /tmp/a.json", true},
		{"/usr/local/bin/deskpeer-agent --wol-relay", true},
		{"/usr/bin/python3 /Applications/DeskPeer.app/Contents/MacOS/DeskPeer --agent", false},
		{"/usr/bin/cat /usr/local/bin/deskpeer-agent", false},
		{"/usr/bin/python3 --agent", false},
		{"/Applications/DeskPeer.app/Contents/MacOS/DeskPeer --agent-foo", false},
	}
	for _, tc := range cases {
		if got := MatchesAgentProcessCommandLine(tc.cmd); got != tc.want {
			t.Fatalf("MatchesAgentProcessCommandLine(%q) = %v, want %v", tc.cmd, got, tc.want)
		}
	}

	if !MatchesAgentProcessArgv([]string{"/opt/deskpeer/deskpeer", "--agent", "--config", "/etc/agent.json"}) {
		t.Fatal("expected unified Linux argv with --agent to match")
	}
	if MatchesAgentProcessArgv([]string{"/opt/deskpeer/deskpeer"}) {
		t.Fatal("expected GUI Linux argv without --agent to be rejected")
	}
	if !MatchesAgentProcessArgv([]string{"/usr/local/bin/deskpeer-agent", "--config", "/etc/agent.json"}) {
		t.Fatal("expected standalone headless Linux deskpeer-agent argv to match")
	}
}
