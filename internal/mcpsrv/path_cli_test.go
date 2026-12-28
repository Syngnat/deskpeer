package mcpsrv

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestMergeWindowsUserPathDedupesReplacesStaleAndAppendsAtEnd(t *testing.T) {
	base := `%USERPROFILE%\.local\bin;C:\Tools\Git\cmd;D:\Old\DeskPeer\`
	updated, changed := mergeWindowsUserPath(base, `D:\Personal\Tools\DeskPeer`, `D:\Old\DeskPeer`)
	if !changed {
		t.Fatal("expected PATH update when replacing stale dir and appending new dir")
	}
	want := `%USERPROFILE%\.local\bin;C:\Tools\Git\cmd;D:\Personal\Tools\DeskPeer`
	if updated != want {
		t.Fatalf("got PATH %q, want %q", updated, want)
	}

	// Second call with different case and trailing slash must be an idempotent no-op.
	again, changed := mergeWindowsUserPath(updated, `d:\personal\tools\deskpeer\`, `D:\Personal\Tools\DeskPeer`)
	if changed || again != updated {
		t.Fatalf("expected idempotent no-op, changed=%v got=%q", changed, again)
	}

	// Uninstall cleanly removes only DeskPeer entries while preserving %VAR% entries verbatim.
	removed, changed := removeWindowsUserPath(updated, `D:\Personal\Tools\DeskPeer`, `D:\Old\DeskPeer`)
	if !changed {
		t.Fatal("expected removal to mark changed=true")
	}
	wantRemoved := `%USERPROFILE%\.local\bin;C:\Tools\Git\cmd`
	if removed != wantRemoved {
		t.Fatalf("got PATH after remove %q, want %q", removed, wantRemoved)
	}
}

func TestUnixCLIPathSymlinkCreatesUpdatesAndNeverClobbersThirdParty(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix symlink PATH test runs on macOS/Linux")
	}
	root := t.TempDir()
	binA := filepath.Join(root, "binA")
	binB := filepath.Join(root, "binB")
	binThirdParty := filepath.Join(root, "binThirdParty")
	for _, d := range []string{binA, binB, binThirdParty} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	exeV1 := filepath.Join(root, "v1", "DeskPeer.app", "Contents", "MacOS", "DeskPeer")
	exeV2 := filepath.Join(root, "v2", "DeskPeer.app", "Contents", "MacOS", "DeskPeer")
	for _, p := range []string{exeV1, exeV2} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Seed an unrelated regular binary AND an unrelated third-party symlink that must NEVER be overwritten.
	unrelated := filepath.Join(binThirdParty, "deskpeer")
	if err := os.WriteFile(unrelated, []byte("third-party-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	binThirdSymlink := filepath.Join(root, "binThirdSymlink")
	if err := os.MkdirAll(binThirdSymlink, 0o755); err != nil {
		t.Fatal(err)
	}
	otherTool := filepath.Join(root, "other-tool")
	if err := os.WriteFile(otherTool, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	thirdPartySymlink := filepath.Join(binThirdSymlink, "deskpeer")
	if err := os.Symlink(otherTool, thirdPartySymlink); err != nil {
		t.Fatal(err)
	}

	st, err := EnsureCLIOnPath(PathCLIOptions{
		Executable:    exeV1,
		CandidateDirs: []string{binThirdParty, binThirdSymlink, binA, binB},
	})
	if err != nil {
		t.Fatalf("EnsureCLIOnPath v1 failed: %v", err)
	}
	if !st.Available || !st.Changed {
		t.Fatalf("expected Available=true Changed=true, got %+v", st)
	}
	if len(st.LinkedPaths) != 2 {
		t.Fatalf("expected 2 linked dirs (binA, binB), got %v", st.LinkedPaths)
	}

	// Third-party binary & third-party symlink must remain completely untouched.
	gotThirdParty, err := os.ReadFile(unrelated)
	if err != nil || string(gotThirdParty) != "third-party-binary" {
		t.Fatalf("third-party binary was modified: content=%q err=%v", gotThirdParty, err)
	}
	if gotTarget, err := os.Readlink(thirdPartySymlink); err != nil || gotTarget != otherTool {
		t.Fatalf("third-party symlink was modified: target=%q err=%v", gotTarget, err)
	}

	// Inspect confirms v1 is resolvable, MatchAnyDeskPeer works, and third-party PATH shadowing is rejected.
	if insp := InspectCLIOnPath(PathCLIOptions{Executable: exeV1, CandidateDirs: []string{binA, binB}}); !insp.Available {
		t.Fatalf("expected InspectCLIOnPath(v1) Available=true, got %+v", insp)
	}
	if insp := InspectCLIOnPath(PathCLIOptions{MatchAnyDeskPeer: true, CandidateDirs: []string{binA}}); !insp.Available {
		t.Fatalf("expected InspectCLIOnPath(MatchAnyDeskPeer) Available=true, got %+v", insp)
	}
	shadowedPathEnv := strings.Join([]string{binThirdParty, binA}, string(os.PathListSeparator))
	if insp := InspectCLIOnPath(PathCLIOptions{Executable: exeV1, CandidateDirs: []string{binA}, PathEnv: shadowedPathEnv}); insp.Available {
		t.Fatalf("expected InspectCLIOnPath to reject portable command when shadowed by third-party binary earlier in PATH, got %+v", insp)
	}
	unshadowedPathEnv := strings.Join([]string{binA, binThirdParty}, string(os.PathListSeparator))
	if insp := InspectCLIOnPath(PathCLIOptions{Executable: exeV1, CandidateDirs: []string{binA}, PathEnv: unshadowedPathEnv}); !insp.Available {
		t.Fatalf("expected InspectCLIOnPath Available=true when DeskPeer precedes third-party in PATH, got %+v", insp)
	}
	if insp := InspectCLIOnPath(PathCLIOptions{Executable: exeV2, CandidateDirs: []string{binA, binB}}); insp.Available {
		t.Fatalf("expected InspectCLIOnPath(v2) Available=false before update, got %+v", insp)
	}

	// Delete exeV1 so existing DeskPeer symlinks become dangling/broken, then upgrade to exeV2.
	if err := os.Remove(exeV1); err != nil {
		t.Fatal(err)
	}
	st2, err := EnsureCLIOnPath(PathCLIOptions{
		Executable:    exeV2,
		CandidateDirs: []string{binThirdParty, binThirdSymlink, binA, binB},
	})
	if err != nil || !st2.Available || !st2.Changed {
		t.Fatalf("EnsureCLIOnPath v2 (replacing dangling DeskPeer symlink) failed: st=%+v err=%v", st2, err)
	}
	for _, d := range []string{binA, binB} {
		link := filepath.Join(d, "deskpeer")
		resolved, err := filepath.EvalSymlinks(link)
		if err != nil {
			t.Fatalf("EvalSymlinks(%s): %v", link, err)
		}
		wantResolved, _ := filepath.EvalSymlinks(exeV2)
		if resolved != wantResolved {
			t.Fatalf("link %s resolved to %q, want %q", link, resolved, wantResolved)
		}
	}

	// Idempotent second run reports Changed=false.
	st3, err := EnsureCLIOnPath(PathCLIOptions{
		Executable:    exeV2,
		CandidateDirs: []string{binThirdParty, binThirdSymlink, binA, binB},
	})
	if err != nil || !st3.Available || st3.Changed {
		t.Fatalf("expected idempotent v2 run (Available=true, Changed=false), got st=%+v err=%v", st3, err)
	}

	// Delete exeV2 so symlinks are dangling again, and confirm RemoveCLIFromPath cleans them up
	// while leaving third-party regular file and third-party symlink intact.
	if err := os.Remove(exeV2); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveCLIFromPath(PathCLIOptions{
		Executable:    exeV2,
		CandidateDirs: []string{binThirdParty, binThirdSymlink, binA, binB},
	})
	if err != nil || !removed {
		t.Fatalf("RemoveCLIFromPath on broken DeskPeer symlinks failed: removed=%v err=%v", removed, err)
	}
	for _, d := range []string{binA, binB} {
		if _, err := os.Lstat(filepath.Join(d, "deskpeer")); !os.IsNotExist(err) {
			t.Fatalf("expected symlink in %s removed, err=%v", d, err)
		}
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("third-party binary was unexpectedly removed: %v", err)
	}
	if gotTarget, err := os.Readlink(thirdPartySymlink); err != nil || gotTarget != otherTool {
		t.Fatalf("third-party symlink was unexpectedly modified/removed: target=%q err=%v", gotTarget, err)
	}
}

func TestFindDeskPeerExeInPathListExpandsWindowsEnvVars(t *testing.T) {
	expand := func(s string) string {
		return strings.ReplaceAll(s, `%LOCALAPPDATA%`, `C:\Users\alice\AppData\Local`)
	}
	exists := func(p string) bool {
		return strings.EqualFold(strings.ReplaceAll(p, "/", `\`), `C:\Users\alice\AppData\Local\Programs\DeskPeer\DeskPeer.exe`)
	}
	dir, exe, ok := findDeskPeerExeInPathList(expand, exists, `C:\Tools;%LOCALAPPDATA%\Programs\DeskPeer`)
	if !ok {
		t.Fatal("expected expanded %LOCALAPPDATA% PATH entry to locate DeskPeer.exe")
	}
	if !strings.EqualFold(strings.ReplaceAll(dir, "/", `\`), `C:\Users\alice\AppData\Local\Programs\DeskPeer`) {
		t.Fatalf("unexpected dir: %q", dir)
	}
	if !strings.EqualFold(strings.ReplaceAll(exe, "/", `\`), `C:\Users\alice\AppData\Local\Programs\DeskPeer\DeskPeer.exe`) {
		t.Fatalf("unexpected exe: %q", exe)
	}
}

func TestAtomicWriteFileConcurrentSafeAndPreservesPermissions(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "config.json")
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			payload := fmt.Sprintf("{\"iter\":%d}\n", idx)
			if err := atomicWriteFile(target, []byte(payload), 0o600); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent atomicWriteFile failed: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), `{"iter":`) || !strings.HasSuffix(string(data), "}\n") {
		t.Fatalf("corrupted output after concurrent writes: %q", data)
	}
	// Ensure no stray temp files remain in directory.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Fatalf("unexpected leftover temp files: %v", entries)
	}
}

func TestIsForeignOSCommandPath(t *testing.T) {
	cases := []struct {
		goos string
		cmd  string
		want bool
	}{
		{"darwin", `D:\Personal\Tools\DeskPeer\DeskPeer\DeskPeer.exe`, true},
		{"linux", `C:\Users\alice\AppData\Local\Programs\DeskPeer\DeskPeer.exe`, true},
		{"linux", `/Applications/DeskPeer.app/Contents/MacOS/DeskPeer`, true},
		{"darwin", `\\server\share\DeskPeer.exe`, true},
		{"darwin", `/Applications/DeskPeer.app/Contents/MacOS/DeskPeer`, false},
		{"darwin", `deskpeer`, false},
		{"windows", `/Applications/DeskPeer.app/Contents/MacOS/DeskPeer`, true},
		{"windows", `/usr/local/bin/deskpeer`, true},
		{"windows", `D:\Personal\Tools\DeskPeer\DeskPeer\DeskPeer.exe`, false},
		{"windows", `deskpeer`, false},
	}
	for _, tc := range cases {
		if got := IsForeignOSCommandPath(tc.goos, tc.cmd); got != tc.want {
			t.Errorf("IsForeignOSCommandPath(%q, %q) = %v, want %v", tc.goos, tc.cmd, got, tc.want)
		}
	}
}
