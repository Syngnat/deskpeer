package hostsession

import (
	"strings"
	"testing"
	"time"
)

func TestIsAIMCPControllerName(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"exact DeskPeer MCP", "DeskPeer MCP", true},
		{"DeskPeer MCP with host", "DeskPeer MCP (Yang-MacBook)", true},
		{"trimmed lowercase mcp", "  mcp  ", true},
		{"custom MCP client", "Claude Code MCP Controller", true},
		{"hyphenated mcp", "deskpeer-mcp-client", true},
		{"empty", "", false},
		{"whitespace only", "   \t\n  ", false},
		{"normal desktop", "DESKTOP-P68O8P6", false},
		{"normal mac controller", "macmini.local (controller)", false},
		{"mobile phone", "OPPO PME110 (controller)", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsAIMCPControllerName(tc.in); got != tc.want {
				t.Fatalf("IsAIMCPControllerName(%q) = %v, want %v", tc.in, got, tc.want)
			}
			st := State{ControllerName: tc.in}
			if got := st.IsAIMCP(); got != tc.want {
				t.Fatalf("State{ControllerName:%q}.IsAIMCP() = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestLatestActivitySummary(t *testing.T) {
	ts1 := time.Date(2026, 12, 26, 14, 20, 5, 0, time.Local).Unix()
	ts2 := time.Date(2026, 12, 26, 14, 20, 9, 0, time.Local).Unix()

	t.Run("inactive session returns empty", func(t *testing.T) {
		st := State{
			Active: false,
			AuditEvents: []AuditEvent{
				{Timestamp: ts2, Kind: "mcp", Summary: "Clicked Submit (420, 300)"},
			},
		}
		if got := LatestActivitySummary(st); got != "" {
			t.Fatalf("inactive LatestActivitySummary = %q, want empty", got)
		}
	})

	t.Run("empty or boilerplate-only audit returns empty", func(t *testing.T) {
		st := State{
			Active: true,
			AuditEvents: []AuditEvent{
				{Timestamp: ts2, Kind: "mcp", Summary: "   "},
				{Timestamp: ts1, Kind: "session", Summary: "已建立端到端加密远程控制会话"},
				{Timestamp: ts1, Kind: "session", Summary: "Session started"},
			},
		}
		if got := LatestActivitySummary(st); got != "" {
			t.Fatalf("boilerplate-only LatestActivitySummary = %q, want empty", got)
		}
	})

	t.Run("prepended events pick newest meaningful and normalize whitespace", func(t *testing.T) {
		st := State{
			Active: true,
			AuditEvents: []AuditEvent{
				{Timestamp: ts2, Kind: "mcp", Summary: "  Clicked   \"Deploy\"\n(640, 420) \t "},
				{Timestamp: ts2, Kind: "mcp", Summary: "Captured screenshot (1920x1080)"},
				{Timestamp: ts1, Kind: "session", Summary: "已建立端到端加密远程控制会话"},
			},
		}
		got := LatestActivitySummary(st)
		want := "14:20:09 · Clicked \"Deploy\" (640, 420)"
		if got != want {
			t.Fatalf("LatestActivitySummary = %q, want %q", got, want)
		}
		if strings.ContainsAny(got, "\r\n\t") {
			t.Fatalf("LatestActivitySummary must stay single-line, got %q", got)
		}
	})

	t.Run("chronological events still pick highest timestamp", func(t *testing.T) {
		st := State{
			Active: true,
			AuditEvents: []AuditEvent{
				{Timestamp: ts1, Kind: "mcp", Summary: "Listed windows (6)"},
				{Timestamp: ts2, Kind: "mcp", Summary: "Focused Chrome window"},
			},
		}
		if got, want := LatestActivitySummary(st), "14:20:09 · Focused Chrome window"; got != want {
			t.Fatalf("LatestActivitySummary = %q, want %q", got, want)
		}
	})

	t.Run("zero timestamp omits clock prefix", func(t *testing.T) {
		st := State{
			Active: true,
			AuditEvents: []AuditEvent{
				{Kind: "mcp", Summary: "Typed search query"},
			},
		}
		if got, want := LatestActivitySummary(st), "Typed search query"; got != want {
			t.Fatalf("LatestActivitySummary = %q, want %q", got, want)
		}
	})
}
