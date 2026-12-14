package auth_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/auth"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// LESSONS L-020: switching Sign in / Create account / QR login must not move the
// card or the fields shared between modes. The old centered layout keyed by
// Mode shifted the whole card by half of the height delta on every switch.

const anchorTolerance = 0.5

type authHarness struct {
	t  *testing.T
	tt *ui.Tester
	st *uibridge.AppState
}

func newAuthHarness(t *testing.T, reduceMotion bool) *authHarness {
	t.Helper()
	st := &uibridge.AppState{}
	st.Auth.Email = "user@example.com"
	tok := styles.Resolve(false, false)
	act := uibridge.Actions{
		SetAuthMode: func(m uibridge.AuthTab) {
			st.Auth.Mode = m
			st.Auth.ResetOpen = false
		},
		OpenPasswordReset: func() {
			st.Auth.ResetOpen = true
		},
		ClosePasswordReset: func() {
			st.Auth.ResetOpen = false
			st.Auth.Mode = uibridge.AuthTabSignIn
		},
	}.Safe()
	view := func(c *ui.Context) {
		ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(tok.ColorCanvasBG).Children(func() {
			auth.Render(c, tok, *st, act, reduceMotion)
		})
	}
	return &authHarness{t: t, tt: ui.NewTester(view, 960, 900), st: st}
}

func (h *authHarness) y(label string) float32 {
	h.t.Helper()
	r, ok := h.tt.Find(label)
	if !ok {
		h.t.Fatalf("%q not found; texts: %v", label, h.tt.Texts())
	}
	return r.Y
}

// switchAndWatch clicks a mode tab and samples every anchor across the whole
// transition, failing on the first frame where one has moved.
func (h *authHarness) switchAndWatch(tab string, want uibridge.AuthTab, anchors map[string]float32) {
	h.t.Helper()
	if err := h.tt.Click(tab); err != nil {
		h.t.Fatalf("click %q: %v", tab, err)
	}
	if h.st.Auth.Mode != want {
		h.t.Fatalf("mode = %d after clicking %q, want %d", h.st.Auth.Mode, tab, want)
	}
	for frame := 0; frame <= 45; frame++ {
		for label, base := range anchors {
			if got := h.y(label); got < base-anchorTolerance || got > base+anchorTolerance {
				h.t.Fatalf("switching to %q: %q moved from y=%.1f to y=%.1f at frame %d (+%dms)",
					tab, label, base, got, frame, frame*16)
			}
		}
		h.tt.Advance(16 * time.Millisecond)
	}
}

func testAuthModeSwitchKeepsAnchors(t *testing.T, reduceMotion bool) {
	h := newAuthHarness(t, reduceMotion)
	segment := h.y("Sign in")
	email := h.y("Email")

	h.switchAndWatch("Create account", uibridge.AuthTabRegister, map[string]float32{"Sign in": segment, "Email": email})
	if !h.tt.HasText("Confirm password") {
		t.Fatal("register mode should show the confirm password field")
	}

	h.switchAndWatch("Sign in", uibridge.AuthTabSignIn, map[string]float32{"Sign in": segment, "Email": email})
	h.tt.Advance(time.Second)
	if h.tt.HasText("Confirm password") {
		t.Fatal("sign-in mode should hide the confirm password field once collapsed")
	}

	h.switchAndWatch("QR login", uibridge.AuthTabQR, map[string]float32{"Sign in": segment})
	h.switchAndWatch("Sign in", uibridge.AuthTabSignIn, map[string]float32{"Sign in": segment})
	h.tt.Advance(time.Second)
	if got := h.y("Email"); got < email-anchorTolerance || got > email+anchorTolerance {
		t.Fatalf("after QR round trip the email field settled at y=%.1f, want %.1f", got, email)
	}
}

func TestAuthModeSwitchKeepsCardAndSharedFieldsStill(t *testing.T) {
	testAuthModeSwitchKeepsAnchors(t, false)
}

func TestAuthModeSwitchKeepsAnchorsWithReduceMotion(t *testing.T) {
	testAuthModeSwitchKeepsAnchors(t, true)
}

func TestAuthForgotPasswordFlowKeepsCardAnchorStable(t *testing.T) {
	h := newAuthHarness(t, true)
	segment := h.y("Sign in")

	if err := h.tt.Click("Forgot password?"); err != nil {
		t.Fatalf("click Forgot password?: %v", err)
	}
	if !h.st.Auth.ResetOpen {
		t.Fatal("expected ResetOpen=true after clicking Forgot password?")
	}
	h.tt.Advance(500 * time.Millisecond)
	if got := h.y("Sign in"); got < segment-anchorTolerance || got > segment+anchorTolerance {
		t.Fatalf("opening password reset moved Sign in anchor from y=%.1f to y=%.1f", segment, got)
	}
	for _, want := range []string{"Verification code", "Send code", "New password", "Confirm new password", "Reset password", "Back to sign in"} {
		if !h.tt.HasText(want) {
			t.Fatalf("reset password view missing %q; texts=%v", want, h.tt.Texts())
		}
	}
	if err := h.tt.Click("Back to sign in"); err != nil {
		t.Fatalf("click Back to sign in: %v", err)
	}
	if h.st.Auth.ResetOpen {
		t.Fatal("expected ResetOpen=false after clicking Back to sign in")
	}
}
