package agentcli

import (
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func encodeTestProtoStringField1(s string) []byte {
	var out []byte
	out = append(out, 0x0a) // field 1, wire type 2 (bytes/string)
	var lenBuf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(lenBuf[:], uint64(len(s)))
	out = append(out, lenBuf[:n]...)
	out = append(out, s...)
	return out
}

func makeFileURIForTest(p string) string {
	slashed := filepath.ToSlash(p)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return "file://" + strings.ReplaceAll(slashed, " ", "%20")
}

func createSyntheticAgySummariesDB(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, ".gemini", "antigravity")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir agy dir: %v", err)
	}
	dbPath := filepath.Join(dir, "conversation_summaries.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open synthetic sqlite db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	const schema = `
CREATE TABLE conversation_summaries (
	conversation_id TEXT PRIMARY KEY,
	title TEXT,
	preview TEXT,
	last_modified_time DATETIME,
	workspace_uris TEXT,
	nesting_depth INTEGER DEFAULT 0,
	killed INTEGER DEFAULT 0,
	source TEXT DEFAULT '',
	raw_summary BLOB
);`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create table: %v", err)
	}
	return dbPath
}

func TestDiscoverNativeAgyCLIAndClientSessionsAndWorkspaces(t *testing.T) {
	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	projA := filepath.Join(allowedRoot, "proj-alpha")
	projB := filepath.Join(allowedRoot, "proj-beta")
	outside := filepath.Join(home, "outside-repo")
	for _, d := range []string{projA, projB, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	dbPath := createSyntheticAgySummariesDB(t, home)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer db.Close()

	insert := `INSERT INTO conversation_summaries
		(conversation_id, title, preview, last_modified_time, workspace_uris, nesting_depth, killed, source, raw_summary)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	uriA := `["` + makeFileURIForTest(projA) + `"]`
	uriB := `["` + makeFileURIForTest(projB) + `"]`
	uriOut := `["` + makeFileURIForTest(outside) + `"]`

	rows := [][]any{
		{"conv-cli-1", "", "Refactor transport framing", "2026-12-13 10:00:00+00:00", uriA, 0, 0, "CORTEX_TRAJECTORY_SOURCE_CLI", nil},
		{"conv-cli-proto", "", "", "2026-12-13 09:00:00+00:00", uriA, 0, 0, "CORTEX_TRAJECTORY_SOURCE_CLI", encodeTestProtoStringField1("Proto fallback CLI title")},
		{"conv-client-1", "Desktop IDE Session", "ignored preview", "2026-12-13 11:00:00+00:00", uriA, 0, 0, "", nil},
		{"conv-client-b", "Beta Workspace Session", "", "2026-12-13 08:00:00+00:00", uriB, 0, 0, "CORTEX_TRAJECTORY_SOURCE_IDE", nil},
		{"conv-subagent", "Subagent Helper", "", "2026-12-13 12:00:00+00:00", uriA, 1, 0, "", nil},
		{"conv-killed", "Deleted Session", "", "2026-12-13 12:05:00+00:00", uriA, 0, 1, "", nil},
		{"conv-outside", "Outside Session", "", "2026-12-13 12:10:00+00:00", uriOut, 0, 0, "CORTEX_TRAJECTORY_SOURCE_CLI", nil},
	}
	for _, r := range rows {
		if _, err := db.Exec(insert, r...); err != nil {
			t.Fatalf("insert row %v: %v", r[0], err)
		}
	}

	// Seed a Claude native session to verify agent filtering and balanced multi-agent catalog cap.
	claudeDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatalf("mkdir claude: %v", err)
	}
	claudeHist := `{"project":` + `"` + filepath.ToSlash(projA) + `"` + `,"sessionId":"claude-sess-1","display":"Claude history item","timestamp":1797160000}` + "\n"
	if err := os.WriteFile(filepath.Join(claudeDir, "history.jsonl"), []byte(claudeHist), 0o600); err != nil {
		t.Fatalf("write claude history: %v", err)
	}

	policy := Policy{AllowedRoots: []string{allowedRoot}}

	workspaces := DiscoverNativeWorkspacesForHome(home, policy)
	foundA := false
	foundOutside := false
	for _, ws := range workspaces {
		if strings.HasSuffix(filepath.ToSlash(ws.Path), "/proj-alpha") {
			foundA = true
			if !ws.Allowed {
				t.Fatalf("expected proj-alpha allowed=true, got %+v", ws)
			}
			hasAgy := false
			for _, id := range ws.AgentIDs {
				if id == KindAgy {
					hasAgy = true
				}
			}
			if !hasAgy {
				t.Fatalf("expected proj-alpha to include agy agent, got %+v", ws.AgentIDs)
			}
		}
		if strings.HasSuffix(filepath.ToSlash(ws.Path), "/outside-repo") {
			foundOutside = true
			if ws.Allowed {
				t.Fatalf("expected outside-repo allowed=false, got %+v", ws)
			}
		}
	}
	if !foundA || !foundOutside {
		t.Fatalf("expected both proj-alpha and outside-repo discovered, got %+v", workspaces)
	}

	// Filtered to agy: must return BOTH CLI and Client sessions, exclude subagent/killed/outside/claude.
	agyItems := ListHistoryWithNativeFilteredForHome("", home, policy, KindAgy, "", 50)
	if len(agyItems) != 4 {
		t.Fatalf("expected 4 allowed agy sessions (2 CLI + 2 Client), got %d: %+v", len(agyItems), agyItems)
	}
	byID := make(map[string]struct {
		origin string
		title  string
	})
	for _, it := range agyItems {
		if it.AgentID != KindAgy {
			t.Fatalf("expected only agy sessions when filtered by agy, got %+v", it)
		}
		if it.Source != HistorySourceNative {
			t.Fatalf("expected Source=native for agy DB row, got %+v", it)
		}
		byID[it.ConversationID] = struct {
			origin string
			title  string
		}{origin: it.Origin, title: it.Title}
	}
	if byID["conv-cli-1"].origin != HistoryOriginCLI || byID["conv-cli-1"].title != "Refactor transport framing" {
		t.Fatalf("unexpected conv-cli-1: %+v", byID["conv-cli-1"])
	}
	if byID["conv-cli-proto"].origin != HistoryOriginCLI || byID["conv-cli-proto"].title != "Proto fallback CLI title" {
		t.Fatalf("unexpected conv-cli-proto: %+v", byID["conv-cli-proto"])
	}
	if byID["conv-client-1"].origin != HistoryOriginClient || byID["conv-client-1"].title != "Desktop IDE Session" {
		t.Fatalf("unexpected conv-client-1: %+v", byID["conv-client-1"])
	}
	if byID["conv-client-b"].origin != HistoryOriginClient {
		t.Fatalf("unexpected conv-client-b: %+v", byID["conv-client-b"])
	}

	// Filtered to agy + projA: must exclude projB.
	projAItems := ListHistoryWithNativeFilteredForHome("", home, policy, KindAgy, projA, 50)
	if len(projAItems) != 3 {
		t.Fatalf("expected 3 agy sessions in projA, got %d: %+v", len(projAItems), projAItems)
	}

	// Unfiltered with small cap=2: balanced interleaving must include BOTH agy and claude!
	balanced := ListHistoryWithNativeFilteredForHome("", home, policy, "", "", 2)
	if len(balanced) != 2 {
		t.Fatalf("expected 2 balanced sessions, got %d: %+v", len(balanced), balanced)
	}
	agentsSeen := map[string]bool{}
	for _, it := range balanced {
		agentsSeen[it.AgentID] = true
	}
	if !agentsSeen[KindAgy] || !agentsSeen[KindClaude] {
		t.Fatalf("expected balanced cap to include both agy and claude, got %+v", balanced)
	}
}

func TestDecodeWorkspaceURI(t *testing.T) {
	if got, ok := decodeWorkspaceURI("file:///tmp/my%20workspace"); !ok || got != "/tmp/my workspace" {
		t.Fatalf("unexpected POSIX URI decode: %q (ok=%v)", got, ok)
	}
	if got, ok := decodeWorkspaceURI("file:///C:/Users/dev/my%20app"); !ok || (got != `C:/Users/dev/my app` && got != `C:\Users\dev\my app`) {
		t.Fatalf("unexpected Windows URI decode: %q (ok=%v)", got, ok)
	}
	if got, ok := decodeWorkspaceURI("relative/path"); ok {
		t.Fatalf("expected relative path to be rejected, got %q", got)
	}
}

func TestDiscoverSlashCommandsForHome(t *testing.T) {
	home := t.TempDir()
	wfDir := filepath.Join(home, ".gemini", "antigravity", "global_workflows")
	if err := os.MkdirAll(wfDir, 0o755); err != nil {
		t.Fatalf("mkdir workflows: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wfDir, "deploy-check.md"), []byte("---\ndescription: Verify release readiness\n---\nBody"), 0o600); err != nil {
		t.Fatalf("write workflow: %v", err)
	}

	agyCmds := DiscoverSlashCommandsForHome(home, KindAgy)
	seen := make(map[string]string, len(agyCmds))
	for _, c := range agyCmds {
		seen[c.Command] = c.Description
	}
	if _, ok := seen["/plan"]; !ok {
		t.Fatalf("expected built-in /plan in agy commands, got %+v", agyCmds)
	}
	if _, ok := seen["/compact"]; !ok {
		t.Fatalf("expected built-in /compact in agy commands, got %+v", agyCmds)
	}
	if seen["/deploy-check"] != "Verify release readiness" {
		t.Fatalf("expected discovered custom command /deploy-check, got %+v", seen)
	}
}
