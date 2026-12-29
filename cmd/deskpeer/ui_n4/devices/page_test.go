package devices

import (
	"testing"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
)

func TestDisplayAuthPolicyCoversCanonicalStoreValues(t *testing.T) {
	act := uibridge.Actions{}
	cases := []struct {
		policy string
		want   string
	}{
		{policy: "pin", want: "Unattended"},
		{policy: "PIN", want: "Unattended"},
		{policy: "unattended", want: "Unattended"},
		{policy: "trusted", want: "Trusted"},
		{policy: "attended", want: "Approval"},
		{policy: "", want: "Approval"},
	}
	for _, tc := range cases {
		if got := displayAuthPolicy(tc.policy, act); got != tc.want {
			t.Errorf("displayAuthPolicy(%q) = %q, want %q", tc.policy, got, tc.want)
		}
	}
}
