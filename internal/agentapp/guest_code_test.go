package agentapp

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/guestcode"
)

func TestRunGuestCodeLoopWaitsForSignalOnline(t *testing.T) {
	codePath := filepath.Join(t.TempDir(), "managed-guest-code.json")
	a := &agent{
		guestCodePath: codePath,
		log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	var calls atomic.Int32
	trigger := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.runGuestCodeLoop(ctx, "dev-1", func(context.Context) (client.GuestCode, error) {
			calls.Add(1)
			return client.GuestCode{
				Code:      "123456789",
				ExpiresAt: time.Now().Add(10 * time.Minute).Unix(),
				Target:    client.Device{ID: "dev-1", Name: "TestPC", Platform: "windows"},
			}, nil
		}, trigger)
	}()

	time.Sleep(150 * time.Millisecond)
	if calls.Load() != 0 {
		cancel()
		<-done
		t.Fatalf("create called %d times while signal offline, want 0", calls.Load())
	}
	if _, err := os.Stat(codePath); !os.IsNotExist(err) {
		cancel()
		<-done
		t.Fatalf("guest code file should not exist while signal offline, err=%v", err)
	}

	a.setSignalConn(&client.SignalConn{})
	trigger <- struct{}{}

	deadline := time.Now().Add(2 * time.Second)
	var state guestcode.State
	var loadErr error
	for time.Now().Before(deadline) {
		state, loadErr = guestcode.Load(codePath)
		if loadErr == nil && state.Code == "123456789" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done

	if loadErr != nil {
		t.Fatalf("guestcode.Load after signal online: %v", loadErr)
	}
	if state.Code != "123456789" {
		t.Fatalf("guest code = %q, want 123456789", state.Code)
	}
	if calls.Load() != 1 {
		t.Fatalf("create calls = %d, want 1", calls.Load())
	}
}
