package winhello

import (
	"context"
	"errors"
	"runtime"
	"testing"
)

func TestAvailabilityAndResultMappings(t *testing.T) {
	availCases := []struct {
		code int32
		want Availability
	}{
		{0, AvailabilityAvailable},
		{1, AvailabilityDeviceNotPresent},
		{2, AvailabilityNotConfiguredForUser},
		{3, AvailabilityDisabledByPolicy},
		{4, AvailabilityDeviceBusy},
		{99, AvailabilityUnsupported},
	}
	for _, tc := range availCases {
		if got := mapAvailability(tc.code); got != tc.want {
			t.Fatalf("mapAvailability(%d) = %v, want %v", tc.code, got, tc.want)
		}
	}

	resultCases := []struct {
		code int32
		want VerificationResult
	}{
		{0, ResultVerified},
		{1, ResultDeviceNotPresent},
		{2, ResultNotConfiguredForUser},
		{3, ResultDisabledByPolicy},
		{4, ResultDeviceBusy},
		{5, ResultRetriesExhausted},
		{6, ResultCanceled},
		{99, ResultError},
	}
	for _, tc := range resultCases {
		if got := mapVerificationResult(tc.code); got != tc.want {
			t.Fatalf("mapVerificationResult(%d) = %v, want %v", tc.code, got, tc.want)
		}
	}

	if !(Status{Supported: true, Availability: AvailabilityAvailable}).IsAvailable() {
		t.Fatal("expected supported+available status to report IsAvailable()=true")
	}
	if (Status{Supported: false, Availability: AvailabilityAvailable}).IsAvailable() {
		t.Fatal("expected unsupported status to report IsAvailable()=false")
	}
	if (Status{Supported: true, Availability: AvailabilityNotConfiguredForUser}).IsAvailable() {
		t.Fatal("expected not-configured status to report IsAvailable()=false")
	}
}

func TestNonWindowsStub(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("non-Windows stub test")
	}
	st := CheckStatus(context.Background())
	if st.Supported || st.IsAvailable() || st.Availability != AvailabilityUnsupported {
		t.Fatalf("unexpected non-Windows CheckStatus: %+v", st)
	}
	res, err := Verify(context.Background(), 0, "test")
	if res != ResultUnsupported || !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Verify off Windows = (%v, %v), want (ResultUnsupported, ErrUnsupported)", res, err)
	}
}
