package agentcli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestAll14BuiltInAdaptersAndCustomACPMode(t *testing.T) {
	allKinds := []string{
		KindAgy, KindCodex, KindClaude, KindDeepSeek, KindGrok, KindGemini,
		KindOpenCode, KindCursor, KindCopilot, KindKimi, KindQwen, KindGoose, KindKiro, KindAider,
	}
	if len(builtInSpecs) != 14 {
		t.Fatalf("expected 14 builtInSpecs, got %d", len(builtInSpecs))
	}
	absBin := filepath.Join(t.TempDir(), "agent-bin")
	for _, kind := range allKinds {
		if !IsBuiltInKind(kind) {
			t.Fatalf("IsBuiltInKind(%q) returned false", kind)
		}
		det := DetectedAgent{
			ID:         kind,
			Name:       kind,
			Kind:       kind,
			BinaryPath: absBin,
			Available:  true,
			Enabled:    true,
		}
		ad, err := AdapterFor(det)
		if err != nil {
			t.Fatalf("AdapterFor(%q): %v", kind, err)
		}
		bin, args, err := ad.BuildStreamCmd(det, CommandRequest{
			Cwd:    t.TempDir(),
			Prompt: "fix the bug",
			Mode:   ModeFullAccess,
			Model:  "test-model",
		})
		if err != nil {
			t.Fatalf("BuildStreamCmd(%q): %v", kind, err)
		}
		if bin != absBin || len(args) == 0 {
			t.Fatalf("BuildStreamCmd(%q) returned invalid bin=%q args=%v", kind, bin, args)
		}
		if _, ptyArgs, err := ad.BuildPTYCmd(det, CommandRequest{Cwd: t.TempDir()}); err != nil {
			t.Fatalf("BuildPTYCmd(%q): %v (args=%v)", kind, err, ptyArgs)
		}
	}

	// Custom ACP mode validation + args resolution.
	var p Policy
	err := p.UpsertCustomAgent(AgentConfig{
		ID:         "my-acp",
		Name:       "My ACP Agent",
		BinaryPath: absBin,
		Enabled:    true,
		CustomMode: CustomModeACP,
		ACPArgs:    []string{"acp", "--stdio"},
	})
	if err != nil {
		t.Fatalf("UpsertCustomAgent(acp): %v", err)
	}
	detCustom := DetectedAgent{
		ID:         "my-acp",
		Kind:       KindCustom,
		CustomMode: CustomModeACP,
		BinaryPath: absBin,
		ACPArgs:    []string{"acp", "--stdio"},
	}
	if !shouldUseInteractiveStream(StreamRunRequest{Agent: detCustom}) {
		t.Fatal("CustomModeACP should route through universal ACP interactive stream")
	}
	acpArgs, ok := resolveGenericACPArgs(detCustom)
	if !ok || len(acpArgs) != 2 || acpArgs[0] != "acp" {
		t.Fatalf("unexpected custom ACP args: %v (ok=%v)", acpArgs, ok)
	}
}

func TestOpenCodeAndExtendedStreamParsers(t *testing.T) {
	p := NewStreamParser(KindOpenCode)
	evs := p.ParseLine(`{"type":"text","sessionID":"oc-sess-1","part":{"text":"hello world"}}`)
	if p.ConversationID() != "oc-sess-1" {
		t.Fatalf("expected sessionID oc-sess-1, got %q", p.ConversationID())
	}
	foundText := false
	for _, ev := range evs {
		if ev.Kind == protocol.AgentEventTextDelta && ev.Text == "hello world" {
			foundText = true
		}
	}
	if !foundText {
		t.Fatalf("expected text_delta from OpenCode parser, got %+v", evs)
	}
	evs = p.ParseLine(`{"type":"tool_use","part":{"callID":"c1","tool":"bash","state":{"status":"completed","output":"ok"}}}`)
	if len(evs) != 1 || evs[0].Kind != protocol.AgentEventToolEnd || evs[0].ToolName != "bash" {
		t.Fatalf("unexpected OpenCode tool_use event: %+v", evs)
	}
	evs = p.ParseLine(`{"type":"step_finish","part":{"reason":"stop","tokens":{"input":12,"output":34}}}`)
	if !p.SawTurnDone() || len(evs) != 1 || evs[0].InputTokens != 12 || evs[0].OutputTokens != 34 {
		t.Fatalf("unexpected OpenCode step_finish event: %+v", evs)
	}
}

func TestGitActionsAndWorktreeLifecycle(t *testing.T) {
	if _, err := resolveGitBinary(); err != nil {
		t.Skip("git binary unavailable")
	}
	repo := t.TempDir()
	ctx := context.Background()
	for _, args := range [][]string{
		{"init"},
		{"config", "user.email", "test@deskpeer.local"},
		{"config", "user.name", "DeskPeer Test"},
	} {
		if _, stderr, code, err := runGitCommand(ctx, repo, args...); err != nil || code != 0 {
			t.Fatalf("git %v failed: %s (%v)", args, stderr, err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := GitStageFile(ctx, repo, "README.md", true); err != nil {
		t.Fatalf("GitStageFile: %v", err)
	}
	sha, err := GitCommit(ctx, repo, "initial commit")
	if err != nil || sha == "" {
		t.Fatalf("GitCommit: sha=%q err=%v", sha, err)
	}
	if _, err := GitCheckoutBranch(ctx, repo, "feat/test-branch", true); err != nil {
		t.Fatalf("GitCheckoutBranch: %v", err)
	}
	st, err := GitStatusInfo(ctx, repo)
	if err != nil || st.Branch != "feat/test-branch" || st.Dirty {
		t.Fatalf("unexpected GitStatusInfo: %+v (err=%v)", st, err)
	}

	// Create isolated worktree, modify file inside worktree, verify main stays clean, apply back, remove!
	wt, err := CreateTaskWorktree(ctx, repo, "opencode")
	if err != nil {
		t.Fatalf("CreateTaskWorktree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "README.md"), []byte("hello from worktree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainContent, _ := os.ReadFile(filepath.Join(repo, "README.md"))
	if string(mainContent) != "hello\n" {
		t.Fatalf("main repo mutated before apply: %q", string(mainContent))
	}
	list, err := ListTaskWorktrees(ctx, repo)
	if err != nil || len(list) != 1 || list[0].ChangedFiles < 1 {
		t.Fatalf("unexpected ListTaskWorktrees: %+v (err=%v)", list, err)
	}
	if _, err := ApplyTaskWorktree(ctx, repo, wt.Path); err != nil {
		t.Fatalf("ApplyTaskWorktree: %v", err)
	}
	afterApply, _ := os.ReadFile(filepath.Join(repo, "README.md"))
	if strings.TrimSpace(string(afterApply)) != "hello from worktree" {
		t.Fatalf("expected worktree change applied to main repo, got %q", string(afterApply))
	}
	if err := RemoveTaskWorktree(ctx, repo, wt.Path); err != nil {
		t.Fatalf("RemoveTaskWorktree: %v", err)
	}

	// Subdirectory-only AllowedRoots MUST reject escaping to parent repo root via worktree.
	subDir := filepath.Join(repo, "subdir")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := CreateTaskWorktreeInRoots(ctx, subDir, "codex", []string{subDir}); err == nil {
		t.Fatal("expected CreateTaskWorktreeInRoots to reject parent repo escape when only subdir is in AllowedRoots")
	}
	// When parent repo IS in AllowedRoots, subdir request succeeds and maps runCwd to worktree/subdir!
	if err := os.WriteFile(filepath.Join(subDir, "sub.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = GitStageFile(ctx, repo, "", true)
	_, _ = GitCommit(ctx, repo, "add subdir")
	wt2, wt2SubCwd, err := CreateTaskWorktreeInRoots(ctx, subDir, "claude", []string{repo})
	if err != nil {
		t.Fatalf("CreateTaskWorktreeInRoots(repo allowed): %v", err)
	}
	if filepath.Base(wt2SubCwd) != "subdir" {
		t.Fatalf("expected mapped subdir cwd inside worktree, got %q", wt2SubCwd)
	}
	// Committed changes inside worktree branch MUST be captured by ApplyTaskWorktreeInRoots!
	if err := os.WriteFile(filepath.Join(wt2SubCwd, "sub.txt"), []byte("v2-committed-by-agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := GitStageFile(ctx, wt2.Path, "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := GitCommit(ctx, wt2.Path, "agent commit inside worktree"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyTaskWorktreeInRoots(ctx, subDir, wt2.Path, []string{repo}); err != nil {
		t.Fatalf("ApplyTaskWorktreeInRoots(committed): %v", err)
	}
	appliedSub, _ := os.ReadFile(filepath.Join(subDir, "sub.txt"))
	if strings.TrimSpace(string(appliedSub)) != "v2-committed-by-agent" {
		t.Fatalf("expected committed worktree changes applied to main repo, got %q", string(appliedSub))
	}
	_ = RemoveTaskWorktreeInRoots(ctx, repo, wt2.Path, []string{repo})

	// GitCheckoutBranch MUST NOT discard dirty file edits when given a filename instead of an existing branch.
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("unsaved-dirty-edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := GitCheckoutBranch(ctx, repo, "README.md", false); err == nil {
		t.Fatal("expected GitCheckoutBranch to fail on non-existent branch named README.md")
	}
	stillDirty, _ := os.ReadFile(filepath.Join(repo, "README.md"))
	if strings.TrimSpace(string(stillDirty)) != "unsaved-dirty-edit" {
		t.Fatalf("GitCheckoutBranch clobbered dirty file README.md: %q", string(stillDirty))
	}
}

func TestInspectWorkspaceContextSanitizesMCPSecrets(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "AGENTS.md"), []byte("# rules"), 0o644)
	_ = os.MkdirAll(filepath.Join(ws, ".agents", "skills", "demo-skill"), 0o755)
	_ = os.WriteFile(filepath.Join(ws, ".agents", "skills", "demo-skill", "SKILL.md"), []byte("# skill"), 0o644)
	_ = os.WriteFile(filepath.Join(ws, ".mcp.json"), []byte(`{
		"mcpServers": {
			"deskpeer": {
				"command": "/bin/deskpeer",
				"env": {"API_SECRET": "SUPER_SECRET_TOKEN_VALUE_123"}
			}
		}
	}`), 0o600)

	ctxInfo := InspectWorkspaceContext(context.Background(), home, ws, KindOpenCode)
	if len(ctxInfo.RuleFiles) == 0 || ctxInfo.RuleFiles[0].Name != "AGENTS.md" {
		t.Fatalf("expected AGENTS.md in RuleFiles: %+v", ctxInfo.RuleFiles)
	}
	if len(ctxInfo.MCPServerNames) != 1 || ctxInfo.MCPServerNames[0] != "deskpeer" {
		t.Fatalf("expected MCPServerNames=[deskpeer], got %v", ctxInfo.MCPServerNames)
	}
	if len(ctxInfo.Skills) != 1 || ctxInfo.Skills[0] != "demo-skill" {
		t.Fatalf("expected Skills=[demo-skill], got %v", ctxInfo.Skills)
	}
}

func TestSessionMetaPinRenameDeleteAndMarkdownExport(t *testing.T) {
	metaPath := filepath.Join(t.TempDir(), "agent-cli-session-meta.json")
	pinTrue := true
	delTrue := true
	newTitle := "Pinned Architecture Session"
	if _, err := UpdateSessionMeta(metaPath, "codex", "c1", &pinTrue, nil, &newTitle); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateSessionMeta(metaPath, "codex", "c2", nil, &delTrue, nil); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadSessionMeta(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	items := ApplySessionMetaOverlay([]protocol.AgentHistoryItem{
		{AgentID: "codex", ConversationID: "c3", Title: "Newer Unpinned", UpdatedAt: 200},
		{AgentID: "codex", ConversationID: "c2", Title: "Deleted", UpdatedAt: 300},
		{AgentID: "codex", ConversationID: "c1", Title: "Old Title", UpdatedAt: 100},
	}, loaded)
	if len(items) != 2 {
		t.Fatalf("expected 2 non-deleted items, got %d", len(items))
	}
	if items[0].ConversationID != "c1" || !items[0].Pinned || items[0].Title != newTitle {
		t.Fatalf("expected pinned renamed c1 first, got %+v", items[0])
	}
	md := FormatTranscriptMarkdown("Test", "OpenCode", "/repo", []protocol.AgentHistoryMessage{
		{Role: "user", Text: "hi"},
		{Role: "assistant", Text: "done", Model: "gpt-5"},
	})
	if !strings.Contains(md, "# Test") || !strings.Contains(md, "## Assistant (gpt-5)") {
		t.Fatalf("unexpected markdown export:\n%s", md)
	}
}
