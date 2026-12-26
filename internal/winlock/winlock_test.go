package winlock

import (
	"runtime"
	"strings"
	"testing"
)

func TestValidateCredentialAllowsUnicodeAndSpaces(t *testing.T) {
	for _, valid := range []string{"1234", "p@ss word ", "密码123!"} {
		if err := ValidateCredential(valid); err != nil {
			t.Fatalf("ValidateCredential(%q) unexpected error: %v", valid, err)
		}
	}
	if err := ValidateCredential(""); err == nil {
		t.Fatal("ValidateCredential(\"\") succeeded, want error")
	}
	if err := ValidateCredential(strings.Repeat("a", 257)); err == nil {
		t.Fatal("ValidateCredential(>256) succeeded, want error")
	}
}

func TestCredentialPathEnvOverrideAndStubBehavior(t *testing.T) {
	custom := t.TempDir() + "/unlock.bin"
	t.Setenv("DESKPEER_UNLOCK_CRED_PATH", custom)
	got := CredentialPath()
	if !strings.HasSuffix(strings.ReplaceAll(got, "\\", "/"), "/unlock.bin") {
		t.Fatalf("CredentialPath() = %q", got)
	}
	if runtime.GOOS != "windows" {
		if Supported() {
			t.Fatal("Supported() must be false off Windows")
		}
		if err := SaveCredential(custom, "1234"); err != ErrUnsupported {
			t.Fatalf("SaveCredential off Windows = %v, want ErrUnsupported", err)
		}
		if _, err := LoadCredential(custom); err != ErrUnsupported {
			t.Fatalf("LoadCredential off Windows = %v, want ErrUnsupported", err)
		}
		if _, err := ActiveConsoleUserHomeDir(); err != ErrUnsupported {
			t.Fatalf("ActiveConsoleUserHomeDir off Windows = %v, want ErrUnsupported", err)
		}
		if _, err := ActiveConsoleUserSID(); err != ErrUnsupported {
			t.Fatalf("ActiveConsoleUserSID off Windows = %v, want ErrUnsupported", err)
		}
		if _, err := ActiveConsoleUserEnvVar("CODEX_CLI_PATH"); err != ErrUnsupported {
			t.Fatalf("ActiveConsoleUserEnvVar off Windows = %v, want ErrUnsupported", err)
		}
	}
}

func TestActiveConsoleUserEnvVarEmptyName(t *testing.T) {
	for _, name := range []string{"", "   "} {
		val, err := ActiveConsoleUserEnvVar(name)
		if runtime.GOOS == "windows" {
			if err != nil || val != "" {
				t.Fatalf("ActiveConsoleUserEnvVar(%q) on Windows = (%q, %v), want (\"\", nil)", name, val, err)
			}
		} else {
			if err != ErrUnsupported || val != "" {
				t.Fatalf("ActiveConsoleUserEnvVar(%q) off Windows = (%q, %v), want (\"\", ErrUnsupported)", name, val, err)
			}
		}
	}
}

func TestIsSystemProfileDir(t *testing.T) {
	systemPaths := []string{
		`C:\Windows\System32\config\systemprofile`,
		`c:\windows\syswow64\config\systemprofile\Downloads\DeskPeer`,
		`C:/Windows/System32/config/systemprofile`,
	}
	for _, p := range systemPaths {
		if !IsSystemProfileDir(p) {
			t.Fatalf("IsSystemProfileDir(%q) = false, want true", p)
		}
	}
	normalPaths := []string{
		"",
		`C:\Users\alice`,
		`/Users/alice`,
	}
	for _, p := range normalPaths {
		if IsSystemProfileDir(p) {
			t.Fatalf("IsSystemProfileDir(%q) = true, want false", p)
		}
	}
}

func TestBuildLockedFileSDDL(t *testing.T) {
	if got := buildLockedFileSDDL(""); got != "D:P(A;;FA;;;SY)(A;;FA;;;BA)" {
		t.Fatalf("buildLockedFileSDDL(\"\") = %q", got)
	}
	if got := buildLockedFileSDDL(" S-1-5-21-1-2-3-1001 "); got != "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;S-1-5-21-1-2-3-1001)" {
		t.Fatalf("buildLockedFileSDDL(owner) = %q", got)
	}
}

func TestCandidateCredentialPathsCoversProgramDataAndConsoleUserAppData(t *testing.T) {
	paths := CandidateCredentialPaths(
		`C:\ProgramData\DeskPeer\unlock-cred.bin`,
		`C:\ProgramData`,
		`C:\Users\alice`,
	)
	if len(paths) != 2 {
		t.Fatalf("len(paths) = %d (%v), want 2 deduplicated paths", len(paths), paths)
	}
	if paths[0] != `C:\ProgramData\DeskPeer\unlock-cred.bin` {
		t.Fatalf("paths[0] = %q, want ProgramData path", paths[0])
	}
	if paths[1] != `C:\Users\alice\AppData\Roaming\DeskPeer\unlock-cred.bin` {
		t.Fatalf("paths[1] = %q, want user AppData fallback path", paths[1])
	}

	// When configuredPath points inside systemprofile, deprioritize it behind ProgramData and user AppData.
	sysPaths := CandidateCredentialPaths(
		`C:\Windows\System32\config\systemprofile\AppData\Roaming\DeskPeer\unlock-cred.bin`,
		`C:\ProgramData`,
		`C:\Users\alice`,
	)
	if len(sysPaths) != 3 || sysPaths[0] != `C:\ProgramData\DeskPeer\unlock-cred.bin` || sysPaths[1] != `C:\Users\alice\AppData\Roaming\DeskPeer\unlock-cred.bin` {
		t.Fatalf("systemprofile candidate order = %v", sysPaths)
	}
}
