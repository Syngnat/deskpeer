//go:build !unix

package agentapp

import "os"

func (a *agent) installShutdownCleanup() func() {
	return a.installShutdownCleanupForSignals(os.Interrupt)
}
