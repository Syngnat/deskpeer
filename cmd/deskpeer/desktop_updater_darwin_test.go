//go:build darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMacAppBundlePathFromExe(t *testing.T) {
	dir := t.TempDir()
	bundle := filepath.Join(dir, "DeskPeer.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "DeskPeer")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantBundle, _ := filepath.EvalSymlinks(bundle)
	if got := macAppBundlePathFromExe(exe); got != wantBundle {
		t.Fatalf("macAppBundlePathFromExe(%q) = %q, want %q", exe, got, wantBundle)
	}
	if got := macAppBundlePathFromExe(filepath.Join(dir, "deskpeer")); got != "" {
		t.Fatalf("non-bundle exe returned %q, want empty", got)
	}
	if got := macAppBundlePathFromExe(""); got != "" {
		t.Fatalf("empty exe returned %q, want empty", got)
	}
}

func TestMacPostUpdateRelaunchScriptWaitsForSwapAndASNAndRetriesOpen(t *testing.T) {
	dir := t.TempDir()
	bundle := filepath.Join(dir, "DeskPeer.app")
	plistPath := filepath.Join(bundle, "Contents", "Info.plist")
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plistPath, []byte("0.1.49"), 0o644); err != nil {
		t.Fatal(err)
	}

	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(dir, "state")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	openLog := filepath.Join(stateDir, "open.log")
	lsregLog := filepath.Join(stateDir, "lsreg.log")
	asnCalls := filepath.Join(stateDir, "asn.count")
	openCalls := filepath.Join(stateDir, "open.count")

	writeExec := func(name, body string) string {
		p := filepath.Join(binDir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	plutilBin := writeExec("plutil", `cat "$4"`)
	lsappinfoBin := writeExec("lsappinfo", fmt.Sprintf(`
c=0
[ -f %q ] && c="$(cat %q)"
c=$((c + 1))
echo "$c" > %q
if [ "$c" -le 2 ]; then
  echo 'bundleID="top.syngnat.deskpeer"'
fi
exit 0
`, asnCalls, asnCalls, asnCalls))
	lsregisterBin := writeExec("lsregister", fmt.Sprintf(`echo "$@" >> %q; exit 0`, lsregLog))
	openBin := writeExec("open", fmt.Sprintf(`
echo "$@" >> %q
c=0
[ -f %q ] && c="$(cat %q)"
c=$((c + 1))
echo "$c" > %q
if [ "$c" -le 2 ]; then
  echo "_LSOpenURLsWithCompletionHandler() failed with error -600." >&2
  exit 1
fi
exit 0
`, openLog, openCalls, openCalls, openCalls))

	// Spawn a short-lived dummy process representing the exiting GUI PID.
	sleeper := exec.Command("/bin/sleep", "0.2")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	oldPID := sleeper.Process.Pid
	go func() {
		_ = sleeper.Wait()
		// Simulate mygo-update swapping Info.plist shortly after GUI exits.
		time.Sleep(150 * time.Millisecond)
		_ = os.WriteFile(plistPath, []byte("0.1.50"), 0o644)
	}()

	cmd := exec.Command("/bin/sh", "-c", macPostUpdateRelaunchScript, "deskpeer-mac-relaunch", strconv.Itoa(oldPID), bundle, "0.1.50")
	cmd.Env = append(os.Environ(),
		"DESKPEER_RELAUNCH_PLUTIL="+plutilBin,
		"DESKPEER_RELAUNCH_LSAPPINFO="+lsappinfoBin,
		"DESKPEER_RELAUNCH_LSREGISTER="+lsregisterBin,
		"DESKPEER_RELAUNCH_OPEN="+openBin,
		"DESKPEER_RELAUNCH_POLL_SEC=0.05",
		"DESKPEER_RELAUNCH_RETRY_SEC=0.05",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("relaunch script failed: %v\n%s", err, string(out))
	}

	rawOpen, err := os.ReadFile(openLog)
	if err != nil {
		t.Fatalf("read open.log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawOpen)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 open attempts (2 transient -600 + 1 success), got %d: %q", len(lines), string(rawOpen))
	}
	for _, ln := range lines {
		if ln != bundle {
			t.Fatalf("unexpected open args %q, want %q", ln, bundle)
		}
	}
	rawLsreg, err := os.ReadFile(lsregLog)
	if err != nil || !strings.Contains(string(rawLsreg), "-f "+bundle) {
		t.Fatalf("expected lsregister -f %q to run, got %q (err=%v)", bundle, string(rawLsreg), err)
	}
}

func TestMacPostUpdateRelaunchScriptFallsBackToOpenNewInstanceOnPersistent600(t *testing.T) {
	dir := t.TempDir()
	bundle := filepath.Join(dir, "DeskPeer.app")
	plistPath := filepath.Join(bundle, "Contents", "Info.plist")
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plistPath, []byte("0.1.50"), 0o644); err != nil {
		t.Fatal(err)
	}

	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	openLog := filepath.Join(dir, "open.log")
	writeExec := func(name, body string) string {
		p := filepath.Join(binDir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	plutilBin := writeExec("plutil", `cat "$4"`)
	lsappinfoBin := writeExec("lsappinfo", `exit 0`)
	lsregisterBin := writeExec("lsregister", `exit 0`)
	openBin := writeExec("open", fmt.Sprintf(`
echo "$@" >> %q
if [ "$1" = "-n" ]; then
  exit 0
fi
exit 1
`, openLog))

	// Use an already-exited PID (999999 won't exist).
	cmd := exec.Command("/bin/sh", "-c", macPostUpdateRelaunchScript, "deskpeer-mac-relaunch", "999999", bundle, "0.1.50")
	cmd.Env = append(os.Environ(),
		"DESKPEER_RELAUNCH_PLUTIL="+plutilBin,
		"DESKPEER_RELAUNCH_LSAPPINFO="+lsappinfoBin,
		"DESKPEER_RELAUNCH_LSREGISTER="+lsregisterBin,
		"DESKPEER_RELAUNCH_OPEN="+openBin,
		"DESKPEER_RELAUNCH_POLL_SEC=0.01",
		"DESKPEER_RELAUNCH_RETRY_SEC=0.01",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("relaunch script fallback failed: %v\n%s", err, string(out))
	}

	rawOpen, err := os.ReadFile(openLog)
	if err != nil {
		t.Fatalf("read open.log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawOpen)), "\n")
	if len(lines) != 11 || lines[len(lines)-1] != "-n "+bundle {
		t.Fatalf("expected 10 normal open attempts + final -n fallback, got %d lines: %q", len(lines), string(rawOpen))
	}
}
