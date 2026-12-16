//go:build !windows

package agentapp

func beginVideoHighResTimer() func() {
	return func() {}
}
