//go:build unix

package agentapp

import "syscall"

func reexecSelf(exePath string, argv, envv []string) error {
	return syscall.Exec(exePath, argv, envv)
}
