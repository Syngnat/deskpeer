package winlock

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestParseServiceBinaryPathAndMatch(t *testing.T) {
	cmdLine := `"C:\Users\Alice\AppData\Local\Programs\DeskPeer\deskpeer-service.exe" run --agent "C:\Users\Alice\AppData\Local\Programs\DeskPeer\deskpeer-agent.exe" --config "C:\ProgramData\DeskPeer\service-agent.json" --owner-sid "S-1-5-21-100"`
	parsed := ParseServiceBinaryPath(cmdLine)
	if parsed.ServiceExe != `C:\Users\Alice\AppData\Local\Programs\DeskPeer\deskpeer-service.exe` {
		t.Fatalf("ServiceExe = %q", parsed.ServiceExe)
	}
	if parsed.AgentPath != `C:\Users\Alice\AppData\Local\Programs\DeskPeer\deskpeer-agent.exe` {
		t.Fatalf("AgentPath = %q", parsed.AgentPath)
	}
	if parsed.ConfigPath != `C:\ProgramData\DeskPeer\service-agent.json` {
		t.Fatalf("ConfigPath = %q", parsed.ConfigPath)
	}
	if parsed.OwnerSID != "S-1-5-21-100" {
		t.Fatalf("OwnerSID = %q, want S-1-5-21-100", parsed.OwnerSID)
	}

	if !ServiceConfigMatches(
		parsed,
		`c:/users/alice/appdata/local/programs/deskpeer/deskpeer-agent.exe`,
		`c:\programdata\deskpeer\service-agent.json`,
	) {
		t.Fatal("expected case- and slash-normalized Windows paths to match")
	}

	// Inline flag syntax including --owner-sid=
	inline := ParseServiceBinaryPath(`"D:\DeskPeer\deskpeer-service.exe" run --agent=D:\DeskPeer\deskpeer-agent.exe --config=C:\ProgramData\DeskPeer\service-agent.json --owner-sid=S-1-5-21-1-2-3-1001`)
	if !ServiceConfigMatches(inline, `D:\DeskPeer\deskpeer-agent.exe`, `C:\ProgramData\DeskPeer\service-agent.json`) {
		t.Fatal("expected inline --agent= / --config= form to match")
	}
	if inline.OwnerSID != "S-1-5-21-1-2-3-1001" {
		t.Fatalf("inline OwnerSID = %q, want S-1-5-21-1-2-3-1001", inline.OwnerSID)
	}

	// Stale 2026/11/28 install pointing to old agent.json and old directory
	stale := ParseServiceBinaryPath(`"C:\Old\2026-11-28\deskpeer-service.exe" run --agent "C:\Old\2026-11-28\deskpeer-agent.exe" --config "C:\Old\2026-11-28\agent.json"`)
	if ServiceConfigMatches(
		stale,
		`C:\Users\Alice\AppData\Local\Programs\DeskPeer\deskpeer-agent.exe`,
		`C:\ProgramData\DeskPeer\service-agent.json`,
	) {
		t.Fatal("stale config and agent paths should not match")
	}

	// Same agent path but stale config path must still fail
	staleCfgOnly := ParseServiceBinaryPath(`"C:\DeskPeer\deskpeer-service.exe" run --agent "C:\DeskPeer\deskpeer-agent.exe" --config "C:\Old\agent.json"`)
	if ServiceConfigMatches(staleCfgOnly, `C:\DeskPeer\deskpeer-agent.exe`, `C:\ProgramData\DeskPeer\service-agent.json`) {
		t.Fatal("mismatched config path should not match")
	}

	// Same config path but stale agent path must still fail
	staleAgentOnly := ParseServiceBinaryPath(`"C:\Old\deskpeer-service.exe" run --agent "C:\Old\deskpeer-agent.exe" --config "C:\ProgramData\DeskPeer\service-agent.json"`)
	if ServiceConfigMatches(staleAgentOnly, `C:\DeskPeer\deskpeer-agent.exe`, `C:\ProgramData\DeskPeer\service-agent.json`) {
		t.Fatal("mismatched agent path should not match")
	}

	// Missing required flags must fail
	missingFlags := ParseServiceBinaryPath(`"C:\DeskPeer\deskpeer-service.exe" run`)
	if ServiceConfigMatches(missingFlags, `C:\DeskPeer\deskpeer-agent.exe`, `C:\ProgramData\DeskPeer\service-agent.json`) {
		t.Fatal("missing --agent / --config flags should not match")
	}
	if ServiceConfigMatches(parsed, "", "") {
		t.Fatal("empty target paths should not match")
	}
}

func TestVerifyConsoleUserMatchesOwner(t *testing.T) {
	const owner = "S-1-5-21-1000-2000-3000-1001"
	const other = "S-1-5-21-1000-2000-3000-1002"

	// Legacy service without --owner-sid allows any console user.
	if err := VerifyConsoleUserMatchesOwner("", other); err != nil {
		t.Fatalf("empty ownerSID should allow console user, got %v", err)
	}
	// Exact and case-insensitive match succeeds.
	if err := VerifyConsoleUserMatchesOwner(owner, owner); err != nil {
		t.Fatalf("matching ownerSID failed: %v", err)
	}
	if err := VerifyConsoleUserMatchesOwner(owner, "s-1-5-21-1000-2000-3000-1001"); err != nil {
		t.Fatalf("case-insensitive ownerSID failed: %v", err)
	}
	// Multi-user mismatch must fail closed with ErrConsoleUserMismatch.
	if err := VerifyConsoleUserMatchesOwner(owner, other); !errors.Is(err, ErrConsoleUserMismatch) {
		t.Fatalf("mismatched console user err = %v, want ErrConsoleUserMismatch", err)
	}
	// Unknown/empty console SID when ownerSID is set must fail closed.
	if err := VerifyConsoleUserMatchesOwner(owner, ""); !errors.Is(err, ErrConsoleUserMismatch) {
		t.Fatalf("empty console SID with explicit owner err = %v, want ErrConsoleUserMismatch", err)
	}
}

func TestReparseCheckTargetsAndWithActiveConsoleUserFS(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "DeskPeer", "agent-cli-policy.json")
	targets := reparseCheckTargets(target)
	if len(targets) < 4 {
		t.Fatalf("reparseCheckTargets(%q) = %#v, want full ancestor chain (>= 4 entries)", target, targets)
	}
	if targets[0] != target || targets[1] != filepath.Join(base, "DeskPeer") || targets[2] != base {
		t.Fatalf("unexpected reparse targets prefix: %#v", targets)
	}
	if last := targets[len(targets)-1]; isRootPath(last) {
		t.Fatalf("reparseCheckTargets must stop before filesystem root, got last=%q", last)
	}
	if !isRootPath(`C:\`) || !isRootPath(`C:`) || !isRootPath(`/`) || isRootPath(`C:\Users`) {
		t.Fatal("isRootPath classification mismatch")
	}

	called := false
	if err := WithActiveConsoleUserFS(func() error {
		called = true
		return nil
	}); err != nil || !called {
		t.Fatalf("WithActiveConsoleUserFS failed: called=%v err=%v", called, err)
	}
	sentinel := errors.New("boom")
	if err := WithActiveConsoleUserFS(func() error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("WithActiveConsoleUserFS did not propagate error: %v", err)
	}
}
