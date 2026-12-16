//go:build unix

package agentapp

import (
	"os"
	"syscall"
)

func (a *agent) installShutdownCleanup() func() {
	return a.installShutdownCleanupForSignals(os.Interrupt, syscall.SIGTERM)
}
