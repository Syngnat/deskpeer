package agentapp

import (
	"errors"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/permission"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestVideoFirstFrameTimeoutForBackend(t *testing.T) {
	cases := []struct {
		codec   protocol.VideoCodec
		backend string
		want    time.Duration
	}{
		{protocol.VideoCodecAV1, "sck", 6 * time.Second},
		{protocol.VideoCodecAV1, "dxgi", 6 * time.Second},
		{protocol.VideoCodecAV1, "cgdisplay", 6 * time.Second},
		{protocol.VideoCodecAV1, "wayland-pipewire", 6 * time.Second},
		{protocol.VideoCodecVP9, "sck", 5 * time.Second},
		{protocol.VideoCodecVP9, "cgdisplay", 5 * time.Second},
		{protocol.VideoCodecVP8, "dxgi", 5 * time.Second},
		{protocol.VideoCodecAV1, "avfoundation", 15 * time.Second},
		{protocol.VideoCodecAV1, "gdigrab", 15 * time.Second},
		{protocol.VideoCodecVP9, "avfoundation", 10 * time.Second},
		{protocol.VideoCodecVP8, "x11grab", 10 * time.Second},
	}
	for _, tc := range cases {
		if got := videoFirstFrameTimeoutForBackend(tc.codec, tc.backend); got != tc.want {
			t.Errorf("videoFirstFrameTimeoutForBackend(%s, %q) = %s, want %s", tc.codec, tc.backend, got, tc.want)
		}
	}
}

func TestHandleMidStreamStallEscalatesNativeThenAltEncoder(t *testing.T) {
	s := &liveSession{}
	isDisabled := func(name string) bool {
		s.disabledEncoderMu.Lock()
		defer s.disabledEncoderMu.Unlock()
		return s.disabledEncoders[name]
	}

	if err := s.handleMidStreamStall(protocol.VideoCodecAV1, "av1_nvenc", "dxgi", true); !errors.Is(err, errVideoReconfigure) {
		t.Fatalf("1st dxgi stall err = %v, want errVideoReconfigure", err)
	}
	if s.disableNativeCapture.Load() {
		t.Fatal("1st stall disabled native capture prematurely")
	}
	if isDisabled("av1_nvenc") {
		t.Fatal("1st stall disabled encoder prematurely")
	}

	if err := s.handleMidStreamStall(protocol.VideoCodecAV1, "av1_nvenc", "dxgi", true); !errors.Is(err, errVideoReconfigure) {
		t.Fatalf("2nd dxgi stall err = %v, want errVideoReconfigure", err)
	}
	if !s.disableNativeCapture.Load() {
		t.Fatal("2nd dxgi stall did not disable native capture")
	}
	if isDisabled("av1_nvenc") {
		t.Fatal("2nd dxgi stall should fall back capture backend before disabling encoder")
	}
	if s.videoMidStreamStalls.Load() != 0 {
		t.Fatalf("stalls counter after native fallback = %d, want 0", s.videoMidStreamStalls.Load())
	}

	if err := s.handleMidStreamStall(protocol.VideoCodecAV1, "av1_nvenc", "gdigrab", true); !errors.Is(err, errVideoReconfigure) {
		t.Fatalf("1st gdigrab stall err = %v, want errVideoReconfigure", err)
	}
	if isDisabled("av1_nvenc") {
		t.Fatal("1st gdigrab stall disabled encoder prematurely")
	}

	if err := s.handleMidStreamStall(protocol.VideoCodecAV1, "av1_nvenc", "gdigrab", true); !errors.Is(err, errVideoReconfigure) {
		t.Fatalf("2nd gdigrab stall err = %v, want errVideoReconfigure", err)
	}
	if !isDisabled("av1_nvenc") {
		t.Fatal("2nd gdigrab stall did not disable stalled encoder")
	}
	if s.videoMidStreamStalls.Load() != 0 {
		t.Fatalf("stalls counter after encoder fallback = %d, want 0", s.videoMidStreamStalls.Load())
	}
}

func TestClassifyVideoFailure(t *testing.T) {
	cases := []struct {
		name     string
		goos     string
		status   permission.Status
		err      error
		wantCode protocol.ErrorCode
		wantSub  string
	}{
		{
			name:     "darwin_denied_generic_eof_maps_to_screen_permission",
			goos:     "darwin",
			status:   permission.StatusDenied,
			err:      errors.New("vp8 encoder stopped: read IVF header: EOF"),
			wantCode: protocol.ErrorCodeScreenPermission,
			wantSub:  "Screen Recording access",
		},
		{
			name:     "darwin_denied_ffmpeg_option_error_preserves_video_error",
			goos:     "darwin",
			status:   permission.StatusDenied,
			err:      errors.New("vp8 encoder stopped: read IVF header: EOF; Option thread_queue_size cannot be applied to input url Capture screen 0:none\nError parsing options for input file"),
			wantCode: protocol.ErrorCodeVideo,
			wantSub:  "Option thread_queue_size",
		},
		{
			name:     "darwin_granted_stays_video_error",
			goos:     "darwin",
			status:   permission.StatusGranted,
			err:      errors.New("vp9 encoder exited without an error"),
			wantCode: protocol.ErrorCodeVideo,
			wantSub:  "RTP screen video failed:",
		},
		{
			name:     "windows_never_maps_to_mac_screen_permission",
			goos:     "windows",
			status:   permission.StatusDenied,
			err:      errors.New("gdigrab failed"),
			wantCode: protocol.ErrorCodeVideo,
			wantSub:  "gdigrab failed",
		},
		{
			name:     "linux_never_maps_to_mac_screen_permission",
			goos:     "linux",
			status:   permission.StatusUnknown,
			err:      errors.New("no monitor is available"),
			wantCode: protocol.ErrorCodeVideo,
			wantSub:  "no monitor is available",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, msg := classifyVideoFailure(tc.goos, tc.status, tc.err)
			if code != tc.wantCode {
				t.Fatalf("code = %q, want %q (msg=%q)", code, tc.wantCode, msg)
			}
			if !strings.Contains(msg, tc.wantSub) {
				t.Fatalf("message %q missing %q", msg, tc.wantSub)
			}
		})
	}
}

func TestTransientCaptureWarningUsesNonFatalDesktopUnavailableCode(t *testing.T) {
	code, msg := transientCaptureWarningError()
	if code != protocol.ErrorCodeDesktopUnavailable {
		t.Fatalf("transientCaptureWarningError code = %q, want %q (must never emit fatal %q)", code, protocol.ErrorCodeDesktopUnavailable, protocol.ErrorCodeVideo)
	}
	if !strings.Contains(strings.ToLower(msg), "temporarily unavailable") {
		t.Fatalf("transientCaptureWarningError message = %q", msg)
	}
	if got := transientCaptureRetryDelay(1); got != 150*time.Millisecond {
		t.Fatalf("attempt 1 delay = %s, want 150ms", got)
	}
	if got := transientCaptureRetryDelay(2); got != 350*time.Millisecond {
		t.Fatalf("attempt 2 delay = %s, want 350ms", got)
	}
	if got := transientCaptureRetryDelay(3); got != 750*time.Millisecond {
		t.Fatalf("attempt 3 delay = %s, want 750ms", got)
	}
}

func TestShouldUseDXGICaptureForEnvAllowsDefaultAndHonorsGdigrabOverride(t *testing.T) {
	if !shouldUseDXGICaptureForEnv("") {
		t.Fatal("default env should allow DXGI capture (including under LocalSystem)")
	}
	if !shouldUseDXGICaptureForEnv("dxgi") {
		t.Fatal("dxgi env should allow DXGI capture")
	}
	if shouldUseDXGICaptureForEnv("gdigrab") || shouldUseDXGICaptureForEnv(" GDIGRAB ") {
		t.Fatal("explicit gdigrab override must disable DXGI capture")
	}
}

func TestClassifyInputErrorSeparatesSecureDesktopFromUIPI(t *testing.T) {
	sasCode, sasMsg := classifyInputError("windows", permission.StatusUnknown, input.ErrSASRequiresService)
	if sasCode != protocol.ErrorCodeInputSASService || !strings.Contains(sasMsg, "Ctrl+Alt+Del") || strings.Contains(strings.ToLower(sasMsg), "in settings") {
		t.Fatalf("SAS classification = (%q, %q)", sasCode, sasMsg)
	}
	secCode, secMsg := classifyInputError("windows", permission.StatusUnknown, input.ErrSecureDesktopBlocked)
	if secCode != protocol.ErrorCodeInputSecureDesktop || !strings.Contains(secMsg, "lock screen") || strings.Contains(strings.ToLower(secMsg), "in settings") {
		t.Fatalf("secure desktop classification = (%q, %q), want %q", secCode, secMsg, protocol.ErrorCodeInputSecureDesktop)
	}
	uipiCode, uipiMsg := classifyInputError("windows", permission.StatusUnknown, input.ErrPrivilegeBlocked)
	if uipiCode != protocol.ErrorCodeInputPrivilege || !strings.Contains(uipiMsg, "UIPI") {
		t.Fatalf("UIPI classification = (%q, %q), want %q", uipiCode, uipiMsg, protocol.ErrorCodeInputPrivilege)
	}
	secureInputCode, secureInputMsg := classifyInputError("darwin", permission.StatusGranted, input.ErrSecureInput)
	if secureInputCode != protocol.ErrorCodeInputSecureInput || !strings.Contains(secureInputMsg, "secure keyboard entry") {
		t.Fatalf("secure input classification = (%q, %q), want %q", secureInputCode, secureInputMsg, protocol.ErrorCodeInputSecureInput)
	}
}

func TestDXGIStartTransientErrorDoesNotFallBackToGdigrab(t *testing.T) {
	accessDenied := errors.Join(capture.ErrDXGIAccessLost, errors.New("OpenInputDesktop access denied"))
	if shouldFallbackFromDXGIStartError(accessDenied) {
		t.Fatal("ErrDXGIAccessLost must not fall back to gdigrab (would kill privacy curtain and loop error 5)")
	}
	if !shouldFallbackFromDXGIStartError(errors.New("IDXGIOutput1.DuplicateOutput failed: 0x887a0004")) {
		t.Fatal("permanent DXGI_ERROR_UNSUPPORTED should still fall back to gdigrab")
	}
	if shouldDisableNativeCaptureOnFirstFrameTimeout("dxgi", false, true) {
		t.Fatal("locked Windows session first-frame timeout must not permanently disable DXGI")
	}
	if shouldDisableNativeCaptureOnFirstFrameTimeout("dxgi", true, false) {
		t.Fatal("transient first-frame timeout must not permanently disable DXGI")
	}
	if !shouldDisableNativeCaptureOnFirstFrameTimeout("dxgi", false, false) {
		t.Fatal("unlocked non-transient first-frame timeout should allow native fallback")
	}
}
