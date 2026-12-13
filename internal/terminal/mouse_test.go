package terminal

import (
	"bytes"
	"testing"
)

func TestScreenMouseTrackingModesAndReset(t *testing.T) {
	s := NewScreen(80, 24)
	if s.MouseMode() != MouseModeNone || s.SGRMouse() {
		t.Fatalf("expected initial mouse tracking off, got mode=%v sgr=%v", s.MouseMode(), s.SGRMouse())
	}

	s.Write([]byte("\x1b[?1000h\x1b[?1006h"))
	if s.MouseMode() != MouseModeNormal || !s.SGRMouse() {
		t.Fatalf("expected Normal+SGR, got mode=%v sgr=%v", s.MouseMode(), s.SGRMouse())
	}

	// Upgrading to 1002 and then disabling 1000 must NOT clobber 1002.
	s.Write([]byte("\x1b[?1002h\x1b[?1000l"))
	if s.MouseMode() != MouseModeButton {
		t.Fatalf("expected Button mode preserved after ?1000l, got %v", s.MouseMode())
	}

	s.Write([]byte("\x1b[?1003h"))
	if s.MouseMode() != MouseModeAny {
		t.Fatalf("expected Any mode after ?1003h, got %v", s.MouseMode())
	}

	// ESC c full terminal reset must turn mouse tracking and SGR back off.
	s.Write([]byte("\x1bc"))
	if s.MouseMode() != MouseModeNone || s.SGRMouse() {
		t.Fatalf("expected ESC c to reset mouse tracking, got mode=%v sgr=%v", s.MouseMode(), s.SGRMouse())
	}
}

func TestEncodeMouseEventSGRAndX10(t *testing.T) {
	// SGR press, release, drag, any-motion, wheel up/down.
	cases := []struct {
		name string
		mode MouseTrackingMode
		sgr  bool
		kind MouseEventKind
		btn  int
		col  int
		row  int
		mods MouseModifiers
		want []byte
	}{
		{
			name: "disabled",
			mode: MouseModeNone, sgr: true, kind: MousePress, btn: 0, col: 5, row: 3,
			want: nil,
		},
		{
			name: "sgr-left-press",
			mode: MouseModeNormal, sgr: true, kind: MousePress, btn: 0, col: 12, row: 5,
			want: []byte("\x1b[<0;12;5M"),
		},
		{
			name: "sgr-left-release",
			mode: MouseModeNormal, sgr: true, kind: MouseRelease, btn: 0, col: 12, row: 5,
			want: []byte("\x1b[<0;12;5m"),
		},
		{
			name: "sgr-right-press-with-ctrl",
			mode: MouseModeNormal, sgr: true, kind: MousePress, btn: 2, col: 8, row: 2, mods: MouseModCtrl,
			want: []byte("\x1b[<18;8;2M"),
		},
		{
			name: "sgr-drag-button-mode",
			mode: MouseModeButton, sgr: true, kind: MouseMove, btn: 0, col: 15, row: 6,
			want: []byte("\x1b[<32;15;6M"),
		},
		{
			name: "sgr-hover-ignored-in-button-mode",
			mode: MouseModeButton, sgr: true, kind: MouseMove, btn: -1, col: 15, row: 6,
			want: nil,
		},
		{
			name: "sgr-hover-reported-in-any-mode",
			mode: MouseModeAny, sgr: true, kind: MouseMove, btn: -1, col: 15, row: 6,
			want: []byte("\x1b[<35;15;6M"),
		},
		{
			name: "sgr-wheel-up",
			mode: MouseModeNormal, sgr: true, kind: MouseWheelUp, btn: 0, col: 10, row: 4,
			want: []byte("\x1b[<64;10;4M"),
		},
		{
			name: "sgr-wheel-down",
			mode: MouseModeNormal, sgr: true, kind: MouseWheelDown, btn: 0, col: 10, row: 4,
			want: []byte("\x1b[<65;10;4M"),
		},
		{
			name: "x10-left-press",
			mode: MouseModeNormal, sgr: false, kind: MousePress, btn: 0, col: 10, row: 4,
			want: []byte{0x1b, '[', 'M', 32, 42, 36},
		},
		{
			name: "x10-release",
			mode: MouseModeNormal, sgr: false, kind: MouseRelease, btn: 0, col: 10, row: 4,
			want: []byte{0x1b, '[', 'M', 35, 42, 36},
		},
		{
			name: "x10-clamps-coordinates-to-223",
			mode: MouseModeNormal, sgr: false, kind: MousePress, btn: 0, col: 300, row: 250,
			want: []byte{0x1b, '[', 'M', 32, 255, 255},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := EncodeMouseEvent(tc.mode, tc.sgr, tc.kind, tc.btn, tc.col, tc.row, tc.mods)
			if !bytes.Equal(got, tc.want) {
				t.Fatalf("EncodeMouseEvent = %q, want %q", got, tc.want)
			}
		})
	}
}
