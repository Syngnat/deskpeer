//go:build !windows

package winhello

import "context"

func checkStatusPlatform(context.Context) Status {
	return Status{
		Supported:    false,
		Availability: AvailabilityUnsupported,
	}
}

func verifyPlatform(context.Context, uintptr, string) (VerificationResult, error) {
	return ResultUnsupported, ErrUnsupported
}
