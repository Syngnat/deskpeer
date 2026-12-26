//go:build !windows

package agentcli

import (
	"os"
	"strings"
)

func windowsCodexAppxResourceDirs(string) []string { return nil }

func codexCLIPathEnv() string {
	return strings.TrimSpace(os.Getenv("CODEX_CLI_PATH"))
}
