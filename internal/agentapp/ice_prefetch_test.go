package agentapp

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/client"
)

func TestICEPrefetchReturnsCredentialsForSession(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ice" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"urls":["turn:turn.example.test:3478?transport=udp"],"username":"user","credential":"secret","expires_at":1}`))
	}))
	defer server.Close()

	api := client.New(server.URL)
	api.SetSession("access", "refresh", time.Now().Add(time.Hour))
	a := &agent{
		client: api,
		log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.startICEPrefetch("session-1")

	creds, err, ok := a.takeICEPrefetch(context.Background(), "session-1")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("prefetched ICE credentials were not found")
	}
	if len(creds.URLs) != 1 || creds.URLs[0] != "turn:turn.example.test:3478?transport=udp" {
		t.Fatalf("credentials = %#v", creds)
	}
}
