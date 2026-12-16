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
