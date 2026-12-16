package agentapp

import "testing"

func TestSessionTURNHostLifecycle(t *testing.T) {
	a := &agent{}
	a.setSessionTURNHost("sess-1", " 129.204.155.85 ")
	if got := a.takeSessionTURNHost("sess-1"); got != "129.204.155.85" {
		t.Fatalf("takeSessionTURNHost = %q, want 129.204.155.85", got)
	}
	if got := a.takeSessionTURNHost("sess-1"); got != "" {
		t.Fatalf("second takeSessionTURNHost = %q, want empty", got)
	}

	a.setSessionTURNHost("sess-2", "43.139.148.5")
	a.clearSessionTransport("sess-2")
	if got := a.takeSessionTURNHost("sess-2"); got != "" {
		t.Fatalf("cleared takeSessionTURNHost = %q, want empty", got)
	}
}
