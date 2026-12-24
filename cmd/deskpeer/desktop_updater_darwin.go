//go:build darwin

package main

import (
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// macPostUpdateRelaunchScript replaces mygo.Updater's single-shot unretried
// `/usr/bin/open "$target"` after a macOS `.app` bundle swap (L-209).
//
// mygo's installAfterExit swaps `$target` as soon as `kill -0 "$pid"` fails,
// and immediately invokes `/usr/bin/open "$target"` without `-n`. On macOS,
// launchservicesd takes ~300-800ms after process death to retire the exiting
// GUI's ASN, so an immediate `open` races into `-600 (procNotFound)` on the
// dying PID and exits without launching the new version.
//
// By quitting via `mygo.App.Quit()` (letting mygo-update perform the atomic
// `.app` bundle swap without writing `$work/relaunch`) and running this
// detached helper in parallel, we wait for:
//  1. the exiting PID to terminate,
//  2. Info.plist CFBundleShortVersionString to match the installed update,
//  3. launchservicesd to retire the old PID's ASN (`lsappinfo`),
//  4. `lsregister -f` to refresh LaunchServices metadata, and
//  5. `open "$bundle"` with retry backoff and an `open -n "$bundle"` fallback
//     (in case an older pre-fix LaunchAgent still holds an un-signalled ASN).
const macPostUpdateRelaunchScript = `pid=$1
bundle=$2
want_ver=$3
plutil_bin="${DESKPEER_RELAUNCH_PLUTIL:-/usr/bin/plutil}"
lsappinfo_bin="${DESKPEER_RELAUNCH_LSAPPINFO:-/usr/bin/lsappinfo}"
lsregister_bin="${DESKPEER_RELAUNCH_LSREGISTER:-/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister}"
open_bin="${DESKPEER_RELAUNCH_OPEN:-/usr/bin/open}"
poll_sec="${DESKPEER_RELAUNCH_POLL_SEC:-0.1}"
retry_sec="${DESKPEER_RELAUNCH_RETRY_SEC:-0.3}"

trap '' HUP

i=0
while kill -0 "$pid" 2>/dev/null && [ "$i" -lt 400 ]; do
	sleep 0.05
	i=$((i + 1))
done

if [ -n "$want_ver" ]; then
	i=0
	while [ "$i" -lt 100 ]; do
		if [ -f "$bundle/Contents/Info.plist" ]; then
			cur="$("$plutil_bin" -extract CFBundleShortVersionString raw "$bundle/Contents/Info.plist" 2>/dev/null || true)"
			if [ "$cur" = "$want_ver" ]; then
				break
			fi
		fi
		sleep "$poll_sec"
		i=$((i + 1))
	done
else
	sleep 0.5
fi

if [ -x "$lsappinfo_bin" ]; then
	i=0
	while [ "$i" -lt 30 ]; do
		if ! "$lsappinfo_bin" info -app "$pid" 2>/dev/null | grep -q "bundleID"; then
			break
		fi
		sleep "$poll_sec"
		i=$((i + 1))
	done
fi

if [ -x "$lsregister_bin" ]; then
	"$lsregister_bin" -f "$bundle" >/dev/null 2>&1 || true
fi

i=0
while [ "$i" -lt 10 ]; do
	if "$open_bin" "$bundle" >/dev/null 2>&1; then
		exit 0
	fi
	sleep "$retry_sec"
	i=$((i + 1))
done

exec "$open_bin" -n "$bundle" >/dev/null 2>&1
`

func startMacPostUpdateRelaunchHelper(pid int, bundlePath, targetVersion string) error {
	cmd := exec.Command(
		"/bin/sh",
		"-c",
		macPostUpdateRelaunchScript,
		"deskpeer-mac-relaunch",
		strconv.Itoa(pid),
		bundlePath,
		strings.TrimPrefix(strings.TrimSpace(targetVersion), "v"),
	)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

func (a *app) relaunchMacAfterUpdate() bool {
	if appIsDev() {
		return false
	}
	bundlePath := macAppBundlePathFromExe(desktopUpdaterStartExeFn())
	if bundlePath == "" {
		return false
	}
	targetVersion := ""
	if a.updates.release != nil {
		targetVersion = strings.TrimPrefix(strings.TrimSpace(a.updates.release.Version), "v")
	}
	if err := startMacPostUpdateRelaunchHelper(os.Getpid(), bundlePath, targetVersion); err != nil {
		log.Printf("start macOS post-update relaunch helper failed (%v); falling back to mygo Relaunch", err)
		return false
	}
	a.beginQuit()
	return true
}
