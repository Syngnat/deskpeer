package winhello

import (
	"context"
	"errors"
)

// Availability describes whether Windows Hello user consent verification is
// available for the current Windows user.
type Availability int

const (
	AvailabilityUnsupported Availability = iota
	AvailabilityAvailable
	AvailabilityDeviceNotPresent
	AvailabilityNotConfiguredForUser
	AvailabilityDisabledByPolicy
	AvailabilityDeviceBusy
)

// VerificationResult describes the outcome of a Windows Hello verification prompt.
type VerificationResult int

const (
	ResultVerified VerificationResult = iota
	ResultDeviceNotPresent
	ResultNotConfiguredForUser
	ResultDisabledByPolicy
	ResultDeviceBusy
	ResultRetriesExhausted
	ResultCanceled
	ResultUnsupported
	ResultError
)

// Status summarizes Windows Hello availability and whether the Face provider is present.
type Status struct {
	Supported    bool
	Availability Availability
	HasFace      bool
	Error        string
}

// IsAvailable reports whether Windows Hello verification can be invoked right now.
func (s Status) IsAvailable() bool {
	return s.Supported && s.Availability == AvailabilityAvailable
}

var (
	// ErrUnsupported is returned outside Windows or on builds lacking WinRT UserConsentVerifier.
	ErrUnsupported = errors.New("Windows Hello is not supported on this platform")
	// ErrCanceled is returned when the user cancels the Windows Hello prompt or ctx is canceled.
	ErrCanceled = errors.New("Windows Hello verification was canceled")
	// ErrNotAvailable is returned when Windows Hello is unavailable, disabled, or not configured.
	ErrNotAvailable = errors.New("Windows Hello is not available")
)

func mapAvailability(code int32) Availability {
	switch code {
	case 0:
		return AvailabilityAvailable
	case 1:
		return AvailabilityDeviceNotPresent
	case 2:
		return AvailabilityNotConfiguredForUser
	case 3:
		return AvailabilityDisabledByPolicy
	case 4:
		return AvailabilityDeviceBusy
	default:
		return AvailabilityUnsupported
	}
}

func mapVerificationResult(code int32) VerificationResult {
	switch code {
	case 0:
		return ResultVerified
	case 1:
		return ResultDeviceNotPresent
	case 2:
		return ResultNotConfiguredForUser
	case 3:
		return ResultDisabledByPolicy
	case 4:
		return ResultDeviceBusy
	case 5:
		return ResultRetriesExhausted
	case 6:
		return ResultCanceled
	default:
		return ResultError
	}
}

// CheckStatus queries Windows Hello availability for the current user.
func CheckStatus(ctx context.Context) Status {
	if ctx == nil {
		ctx = context.Background()
	}
	return checkStatusPlatform(ctx)
}

// Verify prompts the user for Windows Hello verification (Face, Fingerprint, or PIN)
// anchored to hwnd when non-zero.
func Verify(ctx context.Context, hwnd uintptr, message string) (VerificationResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return verifyPlatform(ctx, hwnd, message)
}
