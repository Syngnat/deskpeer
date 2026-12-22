package agentapp

import (
	"errors"
	"strings"

	"syngnat.top/deskpeer/internal/autostart"
)

var (
	errAgentMissingCredentials       = errors.New("DESKPEER_EMAIL and DESKPEER_PASSWORD, or DESKPEER_CREDENTIALS_FILE, are required")
	configureAgentBackgroundPolicyFn = configureAgentBackgroundPolicy
)

// isLaunchdAutostartAgent reports whether this process is running as the macOS
// launchd user LaunchAgent (top.syngnat.deskpeer.agent) rather than as a
// GUI-managed child process or manual CLI invocation.
//
// launchd always sets XPC_SERVICE_NAME to the job label (even on existing
// unmigrated plists already installed on user Macs), and newly rendered plists
// also set DESKPEER_LAUNCHD_AGENT=1.
func isLaunchdAutostartAgent(goos string, getenv func(string) string) bool {
	if goos != "darwin" || getenv == nil {
		return false
	}
	if strings.TrimSpace(getenv("DESKPEER_PARENT_PID")) != "" {
		return false
	}
	if strings.TrimSpace(getenv("DESKPEER_LAUNCHD_AGENT")) == "1" {
		return true
	}
	return strings.TrimSpace(getenv("XPC_SERVICE_NAME")) == autostart.LaunchdLabel
}

// isSystemdAutostartAgent reports whether this process is running under a Linux
// systemd unit rather than as a GUI-managed child or interactive CLI run.
func isSystemdAutostartAgent(goos string, getenv func(string) string) bool {
	if goos != "linux" || getenv == nil {
		return false
	}
	if strings.TrimSpace(getenv("DESKPEER_PARENT_PID")) != "" {
		return false
	}
	return strings.TrimSpace(getenv("INVOCATION_ID")) != ""
}

// agentProcessExitCode maps an agent run error to the process exit status.
//
// Under macOS launchd (KeepAlive: {SuccessfulExit: false}), any non-zero exit
// code forces an infinite 10-second respawn loop. Non-retryable terminal
// conditions (another DeskPeer agent already owns the instance lock, auth was
// permanently revoked, or the user is signed out with no credentials) therefore
// exit 0 under launchd so launchd disarms cleanly until the next login or
// explicit kickstart, while transient network/runtime failures still exit 1 so
// launchd retries.
//
// GUI-managed child processes (DESKPEER_PARENT_PID set), Windows
// DeskPeerService children, and Linux systemd units (which use
// RestartPreventExitStatus=3 4) keep distinct exit codes 3 and 4.
func agentProcessExitCode(err error, goos string, getenv func(string) string) int {
	if err == nil {
		return 0
	}
	launchd := isLaunchdAutostartAgent(goos, getenv)
	if errors.Is(err, errAgentAlreadyRunning) {
		if launchd {
			return 0
		}
		return agentExitAlreadyRunning
	}
	if errors.Is(err, errAgentAuthExit) {
		if launchd {
			return 0
		}
		return agentExitAuthExpired
	}
	if errors.Is(err, errAgentMissingCredentials) {
		if launchd {
			return 0
		}
		if isSystemdAutostartAgent(goos, getenv) {
			return agentExitAuthExpired
		}
		return 1
	}
	return 1
}

// shouldWriteAgentExitError reports whether Run should log err to stderr and
// the agent error log. Clean launchd yields (exit 0 on errAgentAlreadyRunning)
// write an informational stdout line instead of spamming agent.err.log.
func shouldWriteAgentExitError(err error, exitCode int) bool {
	if err == nil {
		return false
	}
	if exitCode == 0 && errors.Is(err, errAgentAlreadyRunning) {
		return false
	}
	return true
}
