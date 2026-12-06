//go:build windows

package main

import (
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/winlock"
)

// startLocalTerminalSession launches an interactive terminal PTY, dropping
// from NT AUTHORITY\SYSTEM to the active console user's primary token whenever
// deskpeer-agent runs under DeskPeerService (failing closed if no interactive
// console user is logged in).
func startLocalTerminalSession(cols, rows int, shellPath string, shellArgs []string) (*terminal.Session, error) {
	opts := terminal.Options{
		Command:              shellPath,
		Args:                 shellArgs,
		DisableShellFallback: true,
		Cols:                 cols,
		Rows:                 rows,
	}
	if winlock.IsRunningAsSystem() {
		token, err := agentcli.AcquireActiveConsoleUserToken()
		if err != nil {
			return nil, err
		}
		defer token.Close()
		return terminal.StartWithToken(opts, token)
	}
	return terminal.Start(opts)
}
