package agentcli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestWithActiveConsoleUserFSWrapper(t *testing.T) {
	ran := false
	if err := WithActiveConsoleUserFS(func() error {
		ran = true
		return nil
	}); err != nil || !ran {
		t.Fatalf("WithActiveConsoleUserFS = %v (ran=%v)", err, ran)
	}
	wantErr := errors.New("fs error")
	if err := WithActiveConsoleUserFS(func() error { return wantErr }); !errors.Is(err, wantErr) {
		t.Fatalf("WithActiveConsoleUserFS err = %v, want %v", err, wantErr)
	}
}

func TestStripWindowsVerbatimPrefixAndContainment(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`\\?\C:\Users\Alice\repo`, `C:\Users\Alice\repo`},
		{`\\?\c:\Users\Alice`, `c:\Users\Alice`},
		{`\\?\D:`, `D:`},
		{`\\?\UNC\fileserver\share\repo`, `\\fileserver\share\repo`},
		{`\\?\unc\FileServer\Share`, `\\FileServer\Share`},
		{`//?/C:/Users/Alice/repo`, `C:/Users/Alice/repo`},
		{`//?/UNC/srv/share/dir`, `//srv/share/dir`},
		{`\\?\Volume{1234-5678}\foo`, `\\?\Volume{1234-5678}\foo`},
		{`/Users/alice/repo`, `/Users/alice/repo`},
		{`C:\Users\Alice`, `C:\Users\Alice`},
	}
	for _, tc := range cases {
		if got := stripWindowsVerbatimPrefix(tc.in); got != tc.want {
			t.Errorf("stripWindowsVerbatimPrefix(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Cross-platform Windows containment checks with \\?\ prefixes and case differences.
	if !isPathWithinRootForOS("windows", `C:\Users\Alice`, `\\?\c:\users\alice\proj`) {
		t.Fatal("expected verbatim drive child path to match root")
	}
	if !isPathWithinRootForOS("windows", `\\?\C:\Users\Alice`, `C:\Users\Alice\proj`) {
		t.Fatal("expected standard child path to match verbatim drive root")
	}
	if !isPathWithinRootForOS("windows", `\\?\UNC\srv\share`, `\\SRV\SHARE\sub\dir`) {
		t.Fatal("expected UNC child path to match verbatim UNC root")
	}
	if isPathWithinRootForOS("windows", `C:\Users\Alice`, `\\?\C:\Users\Alice2\proj`) {
		t.Fatal("sibling prefix spoof must be rejected")
	}
	if isPathWithinRootForOS("windows", `C:\Users\Alice`, `\\?\D:\Users\Alice\proj`) {
		t.Fatal("different drive letter must be rejected")
	}

}

func TestClaudeParserMultiBlockDedupNoDuplicateTextOrThinking(t *testing.T) {
	p := NewStreamParser(KindClaude)
	// Stream thinking + text deltas, then emit an intermediate assistant message containing
	// ONLY a tool_use block, then emit a later assistant message containing the full thinking + text.
	lines := []string{
		`{"type":"system","subtype":"init","session_id":"c-mb-1","model":"claude-sonnet-4-5"}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Plan step"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Working on it"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"tu-mb","name":"Bash","input":{}}}}`,
		// Intermediate assistant frame with ONLY tool_use must NOT clear claudeStreamedText / claudeStreamedThinking!
		`{"type":"assistant","session_id":"c-mb-1","message":{"content":[{"type":"tool_use","id":"tu-mb","name":"Bash","input":{"command":"ls"}}]}}`,
		// Follow-up assistant frame repeating already-streamed thinking and text must NOT duplicate either!
		`{"type":"assistant","session_id":"c-mb-1","message":{"content":[{"type":"thinking","thinking":"Plan step"},{"type":"text","text":"Working on it"}]}}`,
	}
	var textParts, thinkParts []string
	for _, line := range lines {
		for _, ev := range p.ParseLine(line) {
			switch ev.Kind {
			case protocol.AgentEventTextDelta:
				textParts = append(textParts, ev.Text)
			case protocol.AgentEventThinkingDelta:
				thinkParts = append(thinkParts, ev.Text)
			}
		}
	}
	if strings.Join(textParts, "") != "Working on it" {
		t.Fatalf("claude duplicated text across multi-block assistant frames: %#v", textParts)
	}
	if strings.Join(thinkParts, "") != "Plan step" {
		t.Fatalf("claude duplicated thinking across multi-block assistant frames: %#v", thinkParts)
	}
}

func TestHistoryRecordPreservesInitialTitleOnFollowUpTurns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-cli-sessions.json")
	if _, err := RecordHistory(path, protocol.AgentHistoryItem{
		AgentID:        KindClaude,
		Cwd:            "/work/app",
		ConversationID: "conv-keep-title",
		Title:          "Refactor authentication middleware",
		UpdatedAt:      1000,
	}); err != nil {
		t.Fatalf("initial RecordHistory: %v", err)
	}
	// Follow-up short prompts ("ok", "continue") must NOT overwrite the initial title.
	updated, err := RecordHistory(path, protocol.AgentHistoryItem{
		AgentID:        KindClaude,
		Cwd:            "/work/app",
		ConversationID: "conv-keep-title",
		Title:          "continue",
		UpdatedAt:      2000,
	})
	if err != nil {
		t.Fatalf("follow-up RecordHistory: %v", err)
	}
	if len(updated) != 1 || updated[0].Title != "Refactor authentication middleware" || updated[0].UpdatedAt != 2000 {
		t.Fatalf("follow-up overwrote initial title: %+v", updated)
	}
}

func TestResolveSystemCandidateInputsMergesUserPathAndGuardsSystemProfile(t *testing.T) {
	// 1. When active console user home + PATH succeed, user PATH is merged and user AppData is used.
	gotPath, gotHome, gotLocal, gotApp := resolveSystemCandidateInputs(
		"windows",
		true,
		`C:\Windows\System32`,
		`C:\Windows\System32\config\systemprofile`,
		`C:\Windows\System32\config\systemprofile\AppData\Local`,
		`C:\Windows\System32\config\systemprofile\AppData\Roaming`,
		func() (string, error) { return `C:\Users\Alice`, nil },
		func() (string, error) { return `C:\Users\Alice\AppData\Roaming\npm;C:\CustomTools`, nil },
	)
	if gotHome != `C:\Users\Alice` || gotLocal != `C:\Users\Alice\AppData\Local` || gotApp != `C:\Users\Alice\AppData\Roaming` {
		t.Fatalf("user dirs mismatch: home=%q local=%q app=%q", gotHome, gotLocal, gotApp)
	}
	if !strings.Contains(gotPath, `C:\CustomTools`) || !strings.Contains(gotPath, `C:\Windows\System32`) {
		t.Fatalf("merged PATH missing user or system dirs: %q", gotPath)
	}
	dirs := candidateSearchDirsFor("windows", gotPath, gotHome, gotLocal, gotApp)
	var hasCustom bool
	for _, d := range dirs {
		if strings.Contains(strings.ToLower(d), "systemprofile") {
			t.Fatalf("systemprofile leaked into candidateSearchDirs: %v", dirs)
		}
		if strings.EqualFold(d, `C:\CustomTools`) {
			hasCustom = true
		}
	}
	if !hasCustom {
		t.Fatalf("expected user PATH dir C:\\CustomTools in %v", dirs)
	}

	// 2. When active console user resolution fails (no user or owner mismatch),
	// home/localAppData/appData MUST be cleared to "" instead of falling back to systemprofile.
	pathCalled := false
	_, failHome, failLocal, failApp := resolveSystemCandidateInputs(
		"windows",
		true,
		`C:\Windows\System32`,
		`C:\Windows\System32\config\systemprofile`,
		`C:\Windows\System32\config\systemprofile\AppData\Local`,
		`C:\Windows\System32\config\systemprofile\AppData\Roaming`,
		func() (string, error) { return "", errors.New("owner mismatch") },
		func() (string, error) { pathCalled = true; return `C:\OtherUser\bin`, nil },
	)
	if failHome != "" || failLocal != "" || failApp != "" {
		t.Fatalf("failed active console lookup must clear profile dirs, got home=%q local=%q app=%q", failHome, failLocal, failApp)
	}
	if pathCalled {
		t.Fatal("activePathFn must not be called when activeHomeFn fails")
	}
}

func TestNativeDiscoveryW6OversizedLinesMtimeSortSidechainAndCodexMeta(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	allowedRoot := filepath.Join(base, "work")
	wsNewest := filepath.Join(allowedRoot, "newest-repo")
	wsCodex := filepath.Join(allowedRoot, "codex-repo")
	for _, d := range []string{
		home,
		wsNewest,
		wsCodex,
		filepath.Join(home, ".claude", "projects"),
		filepath.Join(home, ".codex", "sessions", "2026", "12", "06"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Oversized (>600 KiB) line in Claude history.jsonl must be skipped so later entries survive.
	hugePrompt := strings.Repeat("A", 620*1024)
	claudeHist := strings.Join([]string{
		fmt.Sprintf(`{"project":%q,"sessionId":"claude-huge","display":%q,"timestamp":1765000001000}`, wsNewest, hugePrompt),
		fmt.Sprintf(`{"project":%q,"sessionId":"claude-after-huge","display":"Survived oversized line","timestamp":1765000002000}`, wsNewest),
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(home, ".claude", "history.jsonl"), []byte(claudeHist), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. >48 Claude project directories: "zzz-newest" is alphabetically last (#55) but has the newest mtime.
	oldTime := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 54; i++ {
		dirPath := filepath.Join(home, ".claude", "projects", fmt.Sprintf("aaa-old-%02d", i))
		if err := os.MkdirAll(dirPath, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(dirPath, oldTime, oldTime)
	}
	newestDir := filepath.Join(home, ".claude", "projects", "zzz-newest")
	if err := os.MkdirAll(newestDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// agent-*.jsonl must be skipped.
	agentSub := filepath.Join(newestDir, "agent-subagent-1.jsonl")
	_ = os.WriteFile(agentSub, []byte(fmt.Sprintf(`{"cwd":%q,"sessionId":"agent-sub-1","summary":"Subagent","timestamp":"2026-12-06T01:00:00Z"}`+"\n", wsNewest)), 0o600)
	// isSidechain: true must be skipped.
	sidechain := filepath.Join(newestDir, "sidechain-1.jsonl")
	_ = os.WriteFile(sidechain, []byte(fmt.Sprintf(`{"cwd":%q,"sessionId":"side-1","isSidechain":true,"summary":"Sidechain","timestamp":"2026-12-06T01:00:00Z"}`+"\n", wsNewest)), 0o600)
	// Prompt-only transcript with old header timestamp but newer file mtime.
	promptOnly := filepath.Join(newestDir, "prompt-only.jsonl")
	promptLines := strings.Join([]string{
		fmt.Sprintf(`{"type":"system","cwd":%q,"sessionId":"claude-prompt-fallback","timestamp":"2025-06-01T00:00:00Z"}`, wsNewest),
		fmt.Sprintf(`{"type":"user","cwd":%q,"sessionId":"claude-prompt-fallback","message":{"role":"user","content":"Implement remote shell mode"}}`, wsNewest),
	}, "\n") + "\n"
	if err := os.WriteFile(promptOnly, []byte(promptLines), 0o600); err != nil {
		t.Fatal(err)
	}
	recentMtime := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	_ = os.Chtimes(promptOnly, recentMtime, recentMtime)
	_ = os.Chtimes(newestDir, recentMtime, recentMtime)

	// 3. Oversized (>600 KiB) line in Codex session_index.jsonl + multi-line rollout where line 1 is NOT session_meta.
	codexIdx := strings.Join([]string{
		fmt.Sprintf(`{"id":"codex-huge","thread_name":%q,"updated_at":"2026-12-06T01:00:00Z"}`, hugePrompt),
		`{"id":"codex-real-meta","thread_name":"After oversized codex line","updated_at":"2026-12-06T09:00:00Z"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(home, ".codex", "session_index.jsonl"), []byte(codexIdx), 0o600); err != nil {
		t.Fatal(err)
	}
	codexRolloutLines := strings.Join([]string{
		// Line 1 is NOT session_meta and has an unrelated payload.id — must NOT be mistaken for the session ID!
		fmt.Sprintf(`{"type":"turn_context","timestamp":"2026-12-06T08:00:00Z","payload":{"id":"turn-item-wrong","cwd":%q}}`, wsCodex),
		// Line 2 is session_meta with the real thread ID (no cwd on this line; combined with line 1 cwd).
		`{"type":"session_meta","timestamp":"2026-12-06T08:00:01Z","payload":{"id":"codex-real-meta"}}`,
	}, "\n") + "\n"
	codexRolloutPath := filepath.Join(home, ".codex", "sessions", "2026", "12", "06", "rollout-meta.jsonl")
	if err := os.WriteFile(codexRolloutPath, []byte(codexRolloutLines), 0o600); err != nil {
		t.Fatal(err)
	}
	codexMtime := time.Date(2026, 12, 6, 8, 30, 0, 0, time.UTC)
	_ = os.Chtimes(codexRolloutPath, codexMtime, codexMtime)

	policy := DefaultPolicy()
	policy.Enabled = true
	policy.AllowedRoots = []string{allowedRoot}

	sessions := DiscoverNativeSessions(home, policy, "", 50)
	byID := make(map[string]protocol.AgentHistoryItem, len(sessions))
	for _, s := range sessions {
		byID[s.AgentID+":"+s.ConversationID] = s
	}

	if _, ok := byID[KindClaude+":claude-after-huge"]; !ok {
		t.Fatalf("claude session after oversized >512KiB line was dropped: %+v", sessions)
	}
	if _, leaked := byID[KindClaude+":agent-sub-1"]; leaked {
		t.Fatalf("agent-*.jsonl subagent transcript should be skipped: %+v", sessions)
	}
	if _, leaked := byID[KindClaude+":side-1"]; leaked {
		t.Fatalf("isSidechain:true transcript should be skipped: %+v", sessions)
	}
	pf, ok := byID[KindClaude+":claude-prompt-fallback"]
	if !ok {
		t.Fatalf("newest Claude project dir (#55 alphabetically) was dropped before mtime sort: %+v", sessions)
	}
	if pf.Title != "Implement remote shell mode" {
		t.Fatalf("Claude prompt fallback title = %q, want %q", pf.Title, "Implement remote shell mode")
	}
	if pf.UpdatedAt != recentMtime.Unix() {
		t.Fatalf("Claude UpdatedAt = %d, want max(ts, mtime) = %d", pf.UpdatedAt, recentMtime.Unix())
	}

	if _, wrong := byID[KindCodex+":turn-item-wrong"]; wrong {
		t.Fatalf("Codex non-session_meta payload.id was falsely adopted: %+v", sessions)
	}
	cm, ok := byID[KindCodex+":codex-real-meta"]
	if !ok {
		t.Fatalf("Codex multi-line session_meta + index after oversized line missing: %+v", sessions)
	}
	if cm.Title != "After oversized codex line" {
		t.Fatalf("Codex title = %q, want %q", cm.Title, "After oversized codex line")
	}
}

func TestW7CustomAdapterExtraArgsFlagsAndParsers(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "custom-cli")

	t.Run("custom_adapter_extra_args_and_prompt_flag_cases", func(t *testing.T) {
		cases := []struct {
			name       string
			promptArgs []string
			ptyArgs    []string
			extraArgs  []string
			prompt     string
			wantStream []string
			wantPTY    []string
			wantErr    bool
		}{
			{
				name:       "boolean_verbose_normal_prompt_and_extra",
				promptArgs: []string{"--verbose", "{{prompt}}"},
				ptyArgs:    []string{"--tui"},
				extraArgs:  []string{"--model", "m1"},
				prompt:     "hello world",
				wantStream: []string{"--verbose", "hello world", "--model", "m1"},
				wantPTY:    []string{"--tui", "--model", "m1"},
			},
			{
				name:       "boolean_verbose_dash_bullet_isolated",
				promptArgs: []string{"--verbose", "{{prompt}}"},
				extraArgs:  []string{"--model", "m1"},
				prompt:     "- list files",
				wantStream: []string{"--verbose", "--model", "m1", "--", "- list files"},
				wantPTY:    []string{"--model", "m1"},
			},
			{
				name:       "bound_flag_accepts_dash_bullet",
				promptArgs: []string{"--format=json", "{{prompt}}"},
				prompt:     "- fix bug",
				wantStream: []string{"--format=json", "--", "- fix bug"},
			},
			{
				name:       "trailing_flag_normal_prompt_preserves_flag",
				promptArgs: []string{"run", "{{prompt}}", "--json"},
				extraArgs:  []string{"--quiet"},
				prompt:     "explain code",
				wantStream: []string{"run", "explain code", "--json", "--quiet"},
				wantPTY:    []string{"--quiet"},
			},
			{
				name:       "trailing_flag_blocks_leading_dash_injection",
				promptArgs: []string{"run", "{{prompt}}", "--json"},
				prompt:     "--dangerously-skip-permissions",
				wantErr:    true,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ag := DetectedAgent{
					ID: "custom-w7", Kind: KindCustom, BinaryPath: bin,
					Available: true, Enabled: true, Custom: true,
					CustomMode: CustomModePromptFlag,
					PromptArgs: tc.promptArgs,
					PTYArgs:    tc.ptyArgs,
					ExtraArgs:  tc.extraArgs,
				}
				ad, err := AdapterFor(ag)
				if err != nil {
					t.Fatalf("AdapterFor: %v", err)
				}
				_, gotStream, err := ad.BuildStreamCmd(ag, CommandRequest{Cwd: dir, Prompt: tc.prompt})
				if tc.wantErr {
					if !errors.Is(err, ErrPromptOptionInjection) {
						t.Fatalf("err = %v, want ErrPromptOptionInjection (args=%#v)", err, gotStream)
					}
					return
				}
				if err != nil {
					t.Fatalf("BuildStreamCmd: %v", err)
				}
				if !reflect.DeepEqual(gotStream, tc.wantStream) {
					t.Fatalf("stream args = %#v\nwant        = %#v", gotStream, tc.wantStream)
				}
				if tc.wantPTY != nil {
					_, gotPTY, err := ad.BuildPTYCmd(ag, CommandRequest{Cwd: dir})
					if err != nil {
						t.Fatalf("BuildPTYCmd: %v", err)
					}
					if !reflect.DeepEqual(gotPTY, tc.wantPTY) {
						t.Fatalf("pty args = %#v\nwant     = %#v", gotPTY, tc.wantPTY)
					}
				}
			})
		}
	})

	t.Run("codex_mcp_tool_call_object_result_error_and_declined", func(t *testing.T) {
		p := NewStreamParser(KindCodex)
		okEvs := p.ParseLine(`{"type":"item.completed","item":{"id":"mcp-1","type":"mcp_tool_call","tool":"github.list_issues","status":"completed","result":{"content":[{"type":"text","text":"Issue #1"},{"type":"text","text":"Issue #2"}]}}}`)
		var okEnd *protocol.AgentStreamEvent
		for i := range okEvs {
			if okEvs[i].Kind == protocol.AgentEventToolEnd {
				okEnd = &okEvs[i]
			}
		}
		if okEnd == nil || okEnd.ToolOutput != "Issue #1\nIssue #2" || okEnd.ToolSuccess == nil || !*okEnd.ToolSuccess {
			t.Fatalf("codex mcp_tool_call success mismatch: %+v", okEvs)
		}

		errEvs := p.ParseLine(`{"type":"item.completed","item":{"id":"mcp-2","type":"mcp_tool_call","tool":"fs.write","status":"completed","error":{"message":"permission denied"}}}`)
		var errEnd *protocol.AgentStreamEvent
		for i := range errEvs {
			if errEvs[i].Kind == protocol.AgentEventToolEnd {
				errEnd = &errEvs[i]
			}
		}
		if errEnd == nil || errEnd.ToolSuccess == nil || *errEnd.ToolSuccess || !strings.Contains(errEnd.ToolOutput, "permission denied") {
			t.Fatalf("codex mcp_tool_call with item.error must set ToolSuccess=false: %+v", errEvs)
		}

		for _, status := range []string{"declined", "cancelled"} {
			evs := p.ParseLine(fmt.Sprintf(`{"type":"item.completed","item":{"id":"cmd-%s","type":"command_execution","command":"rm -rf","status":%q}}`, status, status))
			var endEv *protocol.AgentStreamEvent
			for i := range evs {
				if evs[i].Kind == protocol.AgentEventToolEnd {
					endEv = &evs[i]
				}
			}
			if endEv == nil || endEv.ToolSuccess == nil || *endEv.ToolSuccess {
				t.Fatalf("codex status %q must set ToolSuccess=false: %+v", status, evs)
			}
		}
	})

	t.Run("gemini_and_agy_object_error_on_result_emits_error_before_turn_done", func(t *testing.T) {
		for _, kind := range []string{KindGemini, KindAgy} {
			p := NewStreamParser(kind)
			evs := p.ParseLine(`{"type":"result","error":{"message":"Quota exceeded","code":429}}`)
			if len(evs) != 2 {
				t.Fatalf("%s object error result len = %d, want 2 (error + turn_done): %+v", kind, len(evs), evs)
			}
			if evs[0].Kind != protocol.AgentEventError || evs[0].Error != "Quota exceeded" {
				t.Fatalf("%s evs[0] = %+v, want AgentEventError", kind, evs[0])
			}
			if evs[1].Kind != protocol.AgentEventTurnDone || evs[1].Error != "Quota exceeded" {
				t.Fatalf("%s evs[1] = %+v, want AgentEventTurnDone with Error", kind, evs[1])
			}
		}
	})
}

func TestW8AddAllowedRootStoresCanonicalRealPathAndCustomAgentExpandsTilde(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real-workspace")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wantReal, err := filepath.EvalSymlinks(realDir)
	if err != nil {
		t.Fatal(err)
	}
	wantReal = filepath.Clean(wantReal)

	linkDir := filepath.Join(base, "symlink-workspace")
	if err := os.Symlink(realDir, linkDir); err == nil {
		p := DefaultPolicy()
		if runtime.GOOS == "windows" {
			// On Windows, reparse points (symlinks/junctions) are rejected before EvalSymlinks.
			if _, err := p.AddAllowedRoot(linkDir); err == nil {
				t.Fatal("AddAllowedRoot(symlink) on Windows should reject reparse point")
			}
			added, err := p.AddAllowedRoot(realDir)
			if err != nil {
				t.Fatalf("AddAllowedRoot(realDir): %v", err)
			}
			if added != wantReal {
				t.Fatalf("AddAllowedRoot returned %q, want canonical realPath %q", added, wantReal)
			}
		} else {
			added, err := p.AddAllowedRoot(linkDir)
			if err != nil {
				t.Fatalf("AddAllowedRoot(symlink): %v", err)
			}
			if added != wantReal {
				t.Fatalf("AddAllowedRoot returned %q, want canonical realPath %q", added, wantReal)
			}
			if len(p.AllowedRoots) != 1 || p.AllowedRoots[0] != wantReal {
				t.Fatalf("p.AllowedRoots = %#v, want [%q]", p.AllowedRoots, wantReal)
			}
		}
	}

	// UpsertCustomAgent expands ~/ against effective user home directory.
	fakeHome := filepath.Join(base, "user-home")
	if err := os.MkdirAll(filepath.Join(fakeHome, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)

	p := DefaultPolicy()
	if err := p.UpsertCustomAgent(AgentConfig{
		ID:         "tilde-cli",
		Name:       "Tilde CLI",
		Enabled:    true,
		BinaryPath: "~/bin/my-agent",
		CustomMode: CustomModePTYOnly,
	}); err != nil {
		t.Fatalf("UpsertCustomAgent(~/bin/my-agent): %v", err)
	}
	cfg, ok := p.FindAgentConfig("tilde-cli")
	if !ok {
		t.Fatal("expected tilde-cli in policy")
	}
	wantBin := filepath.Join(fakeHome, "bin", "my-agent")
	if cfg.BinaryPath != wantBin {
		t.Fatalf("UpsertCustomAgent expanded BinaryPath = %q, want %q", cfg.BinaryPath, wantBin)
	}

	// Ensure unused json import stays used via round-trip sanity check.
	if _, err := json.Marshal(p); err != nil {
		t.Fatal(err)
	}
}
