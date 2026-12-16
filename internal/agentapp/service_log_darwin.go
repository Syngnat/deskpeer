//go:build darwin

package agentapp

import (
	"os"
	"path/filepath"
)

// defaultServiceAgentLogPath writes the macOS agent log to
// ~/Library/Logs/DeskPeer/agent.log. The agent used to be log-less on macOS
// (only stderr), which left field reports like "P2P 0 fps" and "input died"
// without any agent-side evidence.
func defaultServiceAgentLogPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	dir := filepath.Join(home, "Library", "Logs", "DeskPeer")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	return filepath.Join(dir, "agent.log")
}

func finalizeServiceAgentLogFile(_ string) {}
