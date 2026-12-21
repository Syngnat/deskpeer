//go:build !windows && !(darwin && cgo)

package mediaexec

func setCurrentProcessPowerThrottling(powerThrottlingState) error { return nil }

func setChildProcessPowerThrottling(int, powerThrottlingState) error { return nil }
