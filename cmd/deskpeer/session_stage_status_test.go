package main

import (
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestBuildSessionStageStatusHiddenAfterFirstFrame(t *testing.T) {
	cs := &controllerSession{
		targetName: "Office-Mac",
		status:     "VP9 stream: 60 fps · 1920x1080",
	}
	cs.firstFrameReady.Store(true)

	got := buildSessionStageStatus(cs, "", "")
	if got.Visible {
		t.Fatalf("expected centered overlay hidden after first frame, got %+v", got)
	}
}

func TestBuildSessionStageStatusTransitionsBeforeFirstFrame(t *testing.T) {
	prevLocale := appLocale
	prevChosen := appChosenLocale
	appLocale = func() string { return "en-US" }
	appChosenLocale = func() string { return "en" }
	t.Cleanup(func() {
		appLocale = prevLocale
		appChosenLocale = prevChosen
	})

	t.Run("nil session uses app status during retry", func(t *testing.T) {
		got := buildSessionStageStatus(nil, "P2P direct connection blocked; retrying once automatically…", "")
		if !got.Visible || !got.ShowProgress {
			t.Fatalf("expected visible progressing overlay, got %+v", got)
		}
		if got.Title != "P2P direct connection blocked; retrying once automatically…" {
			t.Fatalf("Title = %q", got.Title)
		}
		if got.ActionLabel != "Cancel connection" {
			t.Fatalf("ActionLabel = %q, want Cancel connection", got.ActionLabel)
		}
	})

	t.Run("accepted status maps to prominent connecting card", func(t *testing.T) {
		cs := &controllerSession{
			targetName: "Studio-Mac",
			status:     "Accepted",
			forceRelay: true,
			pathLabel:  "relay ↔ srflx",
		}
		got := buildSessionStageStatus(cs, "", "")
		if !got.Visible || !got.ShowProgress {
			t.Fatalf("expected visible progressing overlay for Accepted, got %+v", got)
		}
		if got.TargetName != "Studio-Mac" || got.TransportTag != "TURN" || got.TransportTone != badgeAccent {
			t.Fatalf("unexpected header metadata: %+v", got)
		}
		if got.Title != "Request accepted" || got.Detail == "" {
			t.Fatalf("unexpected title/detail: %+v", got)
		}
		if got.PathLabel != "relay ↔ srflx" {
			t.Fatalf("PathLabel = %q, want relay ↔ srflx", got.PathLabel)
		}
	})

	t.Run("connected waiting for screen uses success tone", func(t *testing.T) {
		cs := &controllerSession{
			targetName: "Work-PC",
			status:     "Connected; waiting for screen…",
		}
		cs.mediaConnected.Store(true)
		got := buildSessionStageStatus(cs, "", "")
		if !got.Visible || !got.ShowProgress || got.StatusTone != badgeSuccess {
			t.Fatalf("expected visible success waiting overlay, got %+v", got)
		}
		if got.Title != "Connected — waiting for first video frame…" {
			t.Fatalf("Title = %q", got.Title)
		}
	})

	t.Run("remote warning switches card to danger and stops progress", func(t *testing.T) {
		cs := &controllerSession{
			targetName:         "Office-Mac",
			status:             "Connected; waiting for screen…",
			remoteWarningCode:  protocol.ErrorCodeScreenPermission,
			remoteWarning:      "Screen Recording access is required.",
			remoteWarningUntil: time.Now().Add(time.Minute),
		}
		cs.mediaConnected.Store(true)
		got := buildSessionStageStatus(cs, "", "")
		if !got.Visible || got.ShowProgress || got.StatusTone != badgeDanger {
			t.Fatalf("expected danger non-progress overlay on remote warning, got %+v", got)
		}
		if got.Warning == "" {
			t.Fatalf("expected warning text populated, got %+v", got)
		}
	})

	t.Run("disconnected session shows close action without spinner", func(t *testing.T) {
		cs := &controllerSession{
			targetName: "Office-Mac",
			status:     "Closed by peer",
		}
		got := buildSessionStageStatus(cs, "", "")
		if !got.Visible || got.ShowProgress || got.StatusTone != badgeDanger {
			t.Fatalf("expected danger terminal overlay, got %+v", got)
		}
		if got.ActionLabel != "Close window" {
			t.Fatalf("ActionLabel = %q, want Close window", got.ActionLabel)
		}
	})
}

func TestBuildSessionStageStatusUsesModeSpecificCopyForNonDesktopSessions(t *testing.T) {
	prevLocale := appLocale
	prevChosen := appChosenLocale
	appLocale = func() string { return "en-US" }
	appChosenLocale = func() string { return "en" }
	t.Cleanup(func() {
		appLocale = prevLocale
		appChosenLocale = prevChosen
	})

	modes := []struct {
		name         string
		makeSession  func() *controllerSession
		wantKeyword  string
		wantTitleCon string
	}{
		{
			name: "files",
			makeSession: func() *controllerSession {
				cs := &controllerSession{targetName: "Work-PC", fileMgr: newSessionFileManager(true)}
				cs.fileMgrPtr.Store(cs.fileMgr) // atomic mirror read by the hot path (L-112)
				return cs
			},
			wantKeyword:  "file",
			wantTitleCon: "Connecting file transfer channel…",
		},
		{
			name: "shell",
			makeSession: func() *controllerSession {
				return &controllerSession{targetName: "Work-PC", term: newSessionTerminalStateForKind(protocol.SessionKindShell, "")}
			},
			wantKeyword:  "shell",
			wantTitleCon: "Connecting Remote Shell channel…",
		},
		{
			name: "agent",
			makeSession: func() *controllerSession {
				return &controllerSession{targetName: "Work-PC", agent: newSessionAgentStateForKind(protocol.SessionKindAgent)}
			},
			wantKeyword:  "agent cli",
			wantTitleCon: "Connecting Agent CLI channel…",
		},
	}
	phases := []string{
		"",
		"Negotiating…",
		"Waiting for remote approval…",
		"Negotiating unattended access…",
		"Connecting directly…",
		"Accepted",
		"Exchanging ICE candidates…",
		"Connecting media…",
		"Connected; waiting for screen…",
	}

	for _, mode := range modes {
		for _, phase := range phases {
			cs := mode.makeSession()
			cs.status = phase
			got := buildSessionStageStatus(cs, "", "")
			combined := strings.ToLower(got.Title + " " + got.Detail)
			for _, forbidden := range []string{"media", "video", "screen"} {
				if strings.Contains(combined, forbidden) {
					t.Errorf("%s mode phase %q leaked desktop wording %q in (%q / %q)", mode.name, phase, forbidden, got.Title, got.Detail)
				}
			}
			if phase == "Connecting media…" && got.Title != mode.wantTitleCon {
				t.Errorf("%s Connecting media… title = %q, want %q", mode.name, got.Title, mode.wantTitleCon)
			}
			if !strings.Contains(combined, mode.wantKeyword) && phase != "Waiting for remote approval…" {
				t.Errorf("%s phase %q expected %q in (%q / %q)", mode.name, phase, mode.wantKeyword, got.Title, got.Detail)
			}
		}
	}
}
