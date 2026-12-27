package uiauto

import (
	"image"
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestNormalizeUIActionAndComputeMovedWindowRect(t *testing.T) {
	cases := map[string]string{
		"":          UIActionInvoke,
		"click":     UIActionInvoke,
		"press":     UIActionInvoke,
		"invoke":    UIActionInvoke,
		"set_value": UIActionSetValue,
		"set_text":  UIActionSetValue,
		"toggle":    UIActionToggle,
		"select":    UIActionSelect,
		"focus":     UIActionFocus,
	}
	for in, want := range cases {
		got, err := NormalizeUIAction(in)
		if err != nil || got != want {
			t.Fatalf("NormalizeUIAction(%q) = (%q, %v), want %q", in, got, err, want)
		}
	}
	if _, err := NormalizeUIAction("destroy"); err == nil {
		t.Fatalf("expected invalid ui action rejected")
	}

	// Virtual secondary monitor positioned at X=[1920, 3840), Y=[0, 1080).
	virt := image.Rect(1920, 0, 3840, 1080)
	oversizedWin := protocol.UIWindowInfo{X: 100, Y: 100, Width: 2560, Height: 1440}
	moved := ComputeMovedWindowRect(oversizedWin, virt)
	if moved != virt {
		t.Fatalf("expected oversized window clamped to virtual display %v, got %v", virt, moved)
	}
	normalWin := protocol.UIWindowInfo{X: 100, Y: 100, Width: 1000, Height: 600}
	centered := ComputeMovedWindowRect(normalWin, virt)
	if centered.Min.X != 1920+460 || centered.Min.Y != 240 || centered.Dx() != 1000 || centered.Dy() != 600 {
		t.Fatalf("expected centered window on virtual monitor, got %v", centered)
	}
}
