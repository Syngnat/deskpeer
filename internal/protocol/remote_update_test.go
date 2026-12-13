package protocol

import "testing"

func TestRemoteUpdateEnvelopeAndPhases(t *testing.T) {
	reqEnv, err := NewEnvelope(TypeDeviceUpdateRequest, "", "", "dev-1", DeviceUpdateRequestPayload{
		RequestID:     "req-1",
		TargetVersion: "0.1.19",
	})
	if err != nil {
		t.Fatalf("NewEnvelope(TypeDeviceUpdateRequest): %v", err)
	}
	if err := reqEnv.Validate(); err != nil {
		t.Fatalf("Validate(TypeDeviceUpdateRequest): %v", err)
	}
	var decodedReq DeviceUpdateRequestPayload
	if err := reqEnv.DecodePayload(&decodedReq); err != nil {
		t.Fatalf("DecodePayload(request): %v", err)
	}
	if decodedReq.RequestID != "req-1" || decodedReq.TargetVersion != "0.1.19" {
		t.Fatalf("unexpected decodedReq: %+v", decodedReq)
	}

	stEnv, err := NewEnvelope(TypeDeviceUpdateStatus, "", "dev-1", "", DeviceUpdateStatusPayload{
		RequestID:      "req-1",
		DeviceID:       "dev-1",
		Phase:          RemoteUpdatePhaseDownloading,
		CurrentVersion: "0.1.18",
		TargetVersion:  "0.1.19",
		Progress:       42,
	})
	if err != nil {
		t.Fatalf("NewEnvelope(TypeDeviceUpdateStatus): %v", err)
	}
	if err := stEnv.Validate(); err != nil {
		t.Fatalf("Validate(TypeDeviceUpdateStatus): %v", err)
	}

	if !IsValidRemoteUpdatePhase(RemoteUpdatePhaseDownloading) || !IsRemoteUpdateInFlight(RemoteUpdatePhaseDownloading) {
		t.Fatal("downloading must be valid and in-flight")
	}
	if !IsValidRemoteUpdatePhase(RemoteUpdatePhaseFailed) || IsRemoteUpdateInFlight(RemoteUpdatePhaseFailed) {
		t.Fatal("failed must be valid and terminal")
	}
	if IsValidRemoteUpdatePhase("bogus") {
		t.Fatal("bogus must be invalid phase")
	}
}
