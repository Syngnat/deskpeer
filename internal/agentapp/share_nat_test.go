package agentapp

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/client"
)

func TestShareOnlyAgentParityForUnattendedSemAndHelloVersion(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ag := newShareOnlyAgent(client.New("https://example.invalid"), nil, logger)
	if ag == nil {
		t.Fatal("newShareOnlyAgent returned nil")
	}
	if ag.unattendedSem == nil || cap(ag.unattendedSem) < 2 {
		t.Fatalf("share-only agent unattendedSem must be buffered >= 2 so dispatchRequest never blocks listen(), got cap=%d", cap(ag.unattendedSem))
	}

	hello := shareOnlyHelloPayload([]string{"screen", "input"})
	if strings.TrimSpace(hello.AppVersion) == "" || hello.AppVersion != buildinfo.AppVersion() {
		t.Fatalf("shareOnlyHelloPayload.AppVersion = %q, want %q", hello.AppVersion, buildinfo.AppVersion())
	}
	if len(hello.Capabilities) != 2 {
		t.Fatalf("shareOnlyHelloPayload.Capabilities = %v, want 2 entries", hello.Capabilities)
	}
}
