//go:build !windows

package main

import "syngnat.top/deskpeer/internal/terminal"

func startLocalTerminalSession(cols, rows int, shellPath string, shellArgs []string) (*terminal.Session, error) {
	return terminal.Start(terminal.Options{
		Command:              shellPath,
		Args:                 shellArgs,
		DisableShellFallback: true,
		Cols:                 cols,
		Rows:                 rows,
	})
}
