package agentapp

import "testing"

func TestResolveAgentServerURLMigratesLegacyDefaults(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{raw: "", want: defaultServerURL},
		{raw: "   ", want: defaultServerURL},
		{raw: "https://signal.syngnat.top:8443", want: defaultServerURL},
		{raw: "HTTPS://SIGNAL.SYNGNAT.TOP:8443/", want: defaultServerURL},
		{raw: "https://signal.syngnat.top", want: defaultServerURL},
		{raw: "https://signal-direct.syngnat.top:8443", want: defaultServerURL},
		{raw: "https://signal-direct.syngnat.top/", want: defaultServerURL},
		{raw: defaultServerURL, want: defaultServerURL},
		{raw: "https://custom.example:8443/", want: "https://custom.example:8443"},
	}
	for _, tc := range cases {
		if got := resolveAgentServerURL(tc.raw); got != tc.want {
			t.Fatalf("resolveAgentServerURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
		t.Setenv("DESKPEER_URL", tc.raw)
		if got := normalizedAgentServerURL(); got != tc.want {
			t.Fatalf("normalizedAgentServerURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
