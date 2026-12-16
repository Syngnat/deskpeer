package agentapp

import (
	"reflect"
	"testing"
)

func TestParseAgentArgs(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		wantArgs   []string
		wantConfig string
	}{
		{name: "config separate", args: []string{"--config", `C:\DeskPeer\agent.json`}, wantArgs: []string{}, wantConfig: `C:\DeskPeer\agent.json`},
		{name: "config equals", args: []string{"--config=C:\\DeskPeer\\agent.json"}, wantArgs: []string{}, wantConfig: `C:\DeskPeer\agent.json`},
		{name: "autostart", args: []string{"autostart", "status", "--config", "agent.json"}, wantArgs: []string{"autostart", "status"}, wantConfig: "agent.json"},
		{name: "none", args: nil, wantArgs: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, config, err := parseAgentArgs(tc.args)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(args, tc.wantArgs) {
				t.Fatalf("args = %#v, want %#v", args, tc.wantArgs)
			}
			if config != tc.wantConfig {
				t.Fatalf("config = %q, want %q", config, tc.wantConfig)
			}
		})
	}
}

func TestParseAgentArgsRequiresConfigValue(t *testing.T) {
	if _, _, err := parseAgentArgs([]string{"--config"}); err == nil {
		t.Fatal("missing config value was accepted")
	}
}
