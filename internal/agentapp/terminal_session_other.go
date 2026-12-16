//go:build !windows

package agentapp

import "syngnat.top/deskpeer/internal/terminal"

func startLocalTerminalSession(cols, rows int, shellPath string, shellArgs []string) (*terminal.Session, error) {
	return startLocalTerminalSessionInDir(cols, rows, shellPath, shellArgs, "")
}

func startLocalTerminalSessionInDir(cols, rows int, shellPath string, shellArgs []string, dir string) (*terminal.Session, error) {
	return terminal.Start(terminal.Options{
		Command:              shellPath,
		Args:                 shellArgs,
		DisableShellFallback: true,
		Dir:                  dir,
		Cols:                 cols,
		Rows:                 rows,
	})
}
