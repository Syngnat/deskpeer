package agentapp

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/permission"
)

func TestFrameHasContent(t *testing.T) {
	black := image.NewRGBA(image.Rect(0, 0, 8, 8))
	if frameHasContent(black) {
		t.Fatal("all-black frame detected as content")
	}
	pixel := image.NewRGBA(image.Rect(0, 0, 8, 8))
	pixel.Set(7, 7, color.RGBA{R: 1, G: 2, B: 3, A: 255})
	if !frameHasContent(pixel) {
		t.Fatal("non-black frame not detected")
	}
}

func TestDoctorRepairRequiresRequest(t *testing.T) {
	err := runDoctor([]string{"--repair", "--capture=false", "--input=false"})
	if err == nil || !strings.Contains(err.Error(), "requires --request") {
		t.Fatalf("error = %v", err)
	}
}

func TestShouldResetScreenRecordingRespectsGrantWhenProbeDisabled(t *testing.T) {
	if shouldResetScreenRecording(permission.Snapshot{ScreenRecording: permission.StatusGranted}, false) {
		t.Fatal("granted screen recording should not reset when capture probe is disabled")
	}
	if !shouldResetScreenRecording(permission.Snapshot{ScreenRecording: permission.StatusDenied}, false) {
		t.Fatal("denied screen recording should reset")
	}
}
