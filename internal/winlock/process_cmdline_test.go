package winlock

import "testing"

func TestIsEmbeddedAgentCommandLine(t *testing.T) {
	cases := []struct {
		cmdLine string
		want    bool
	}{
		{`"D:\DeskPeer\DeskPeer.exe" --agent`, true},
		{`"D:\DeskPeer\DeskPeer.exe" --agent --config "C:\ProgramData\DeskPeer\service-agent.json"`, true},
		{`"D:\DeskPeer\DeskPeer.exe" --AGENT`, true},
		{`"D:\DeskPeer\DeskPeer.exe"`, false},
		{`"D:\DeskPeer\DeskPeer.exe" capture-check`, false},
		{`"D:\DeskPeer\DeskPeer.exe" --agent-other`, false},
		{``, false},
	}
	for _, tc := range cases {
		if got := IsEmbeddedAgentCommandLine(tc.cmdLine); got != tc.want {
			t.Errorf("IsEmbeddedAgentCommandLine(%q) = %v, want %v", tc.cmdLine, got, tc.want)
		}
	}
}
