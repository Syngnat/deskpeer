package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
)

func newTestCockpitSession(t *testing.T, locale string, appAppearance int) (*app, *controllerSession, func(), *[]protocol.AgentMessage, *sync.Mutex) {
	t.Helper()
	setupSettingsTestLocale(t, locale)
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appAppearance)
	cs := &controllerSession{
		app:                    a,
		targetID:               "dev-host-1",
		targetName:             "Dev Mac",
		targetPlatform:         "darwin",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	a.session = cs

	var mu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		mu.Lock()
		sent = append(sent, msg)
		mu.Unlock()
		return nil
	}

	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID:        "codex",
			DefaultCwd:            "/workspace/deskpeer",
			AllowedRoots:          []string{"/workspace/deskpeer"},
			DefaultApprovalPolicy: protocol.AgentApprovalPolicyBalanced,
			SupportsSnapshot:      true,
			SupportsTasks:         true,
			Agents: []protocol.AgentDescriptor{
				{ID: "codex", Name: "Codex CLI", Available: true, SupportsStream: true, SupportsPty: true, Modes: []string{"approve-for-me"}, DefaultMode: "approve-for-me"},
				{ID: "claude", Name: "Claude Code", Available: true, SupportsStream: true, SupportsPty: true},
			},
			ActiveTasks: []protocol.AgentTaskSummary{
				{TaskID: "task-bg-1", AgentID: "codex", AgentName: "Codex CLI", Cwd: "/workspace/deskpeer", Title: "Refactor auth", Status: protocol.AgentTaskStatusRunning, LastSeq: 12},
				{TaskID: "task-bg-2", AgentID: "claude", AgentName: "Claude Code", Cwd: "/workspace/deskpeer", Title: "Fix tests", Status: protocol.AgentTaskStatusDone, ChangedFiles: 3, LastSeq: 8},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()
	return a, cs, drain, &sent, &mu
}

func makeTinyPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeSamplePreviewPNG(t *testing.T) []byte {
	t.Helper()
	const w, h = 320, 200
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			switch {
			case y < 28:
				// Light window titlebar
				img.Set(x, y, color.RGBA{R: 238, G: 241, B: 248, A: 255})
			case x < 72:
				// Sidebar
				img.Set(x, y, color.RGBA{R: 245, G: 246, B: 251, A: 255})
			default:
				// Subtle indigo-tinted canvas
				r := uint8(248 - (y*12)/h)
				g := uint8(250 - (y*10)/h)
				b := uint8(255 - (x*6)/w)
				img.Set(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}
	// Traffic lights
	for i, c := range []color.RGBA{{239, 95, 86, 255}, {245, 189, 79, 255}, {98, 197, 84, 255}} {
		cx, cy := 16+i*16, 14
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				if dx*dx+dy*dy <= 16 {
					img.Set(cx+dx, cy+dy, c)
				}
			}
		}
	}
	// Accent hero banner & code/card blocks inside the mockup screenshot
	for y := 44; y < 84; y++ {
		for x := 88; x < 302; x++ {
			img.Set(x, y, color.RGBA{R: 79, G: 70, B: 229, A: 255})
		}
	}
	for row := 0; row < 3; row++ {
		y0 := 100 + row*28
		for y := y0; y < y0+16; y++ {
			barW := 240 - row*34
			for x := 88; x < barW; x++ {
				img.Set(x, y, color.RGBA{R: 199, G: 207, B: 230, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAgentCockpitHelpersAndMenus(t *testing.T) {
	refs := uibridge.ExtractFileRefs("Updated cmd/deskpeer/session_agent.go:42 and docs/architecture.md; ignore https://example.com/a.go")
	if len(refs) != 2 {
		t.Fatalf("expected 2 file refs, got %+v", refs)
	}
	if refs[0].Path != "cmd/deskpeer/session_agent.go" || refs[0].Line != 42 {
		t.Fatalf("unexpected first ref: %+v", refs[0])
	}

	// Markdown file:// links + tool-path matching + <truncated ...> fragment filtering
	ctxRefs := uibridge.ExtractFileRefsWithContext(
		"Fixed [DataSyncStudioApprovalModal.tsx](file:///d:/Work/CodeRepos/GoNavi/frontend/src/components/DataSyncStudioApprovalModal.tsx#L18-L25) and `row_diff.go` plus broken [DataSyncStudioExecutionView.tsx\n<truncated 1704 bytes>\nor.tsx).",
		`D:\Work\CodeRepos\GoNavi`,
		[]uibridge.AgentToolCardState{
			{Name: "read_file", Summary: `"d:\\Work\\CodeRepos\\GoNavi\\internal\\sync\\row_diff.go"`},
		},
	)
	if len(ctxRefs) != 2 {
		t.Fatalf("expected 2 clean context refs (filtering truncated or.tsx), got %+v", ctxRefs)
	}
	if ctxRefs[0].Path != "frontend/src/components/DataSyncStudioApprovalModal.tsx" || ctxRefs[0].Line != 18 || ctxRefs[0].Label != "DataSyncStudioApprovalModal.tsx:18" {
		t.Fatalf("unexpected markdown file:// ref: %+v", ctxRefs[0])
	}
	if ctxRefs[1].Path != "internal/sync/row_diff.go" || ctxRefs[1].Label != "row_diff.go" {
		t.Fatalf("expected bare row_diff.go resolved from tool summary, got %+v", ctxRefs[1])
	}
	if got := uibridge.CleanAgentToolSummary(`"d:\\Work\\CodeRepos\\GoNavi\\internal\\sync\\row_diff.go"`); got != `d:\Work\CodeRepos\GoNavi\internal\sync\row_diff.go` {
		t.Fatalf("unexpected CleanAgentToolSummary: %q", got)
	}
	verb, detail := uibridge.FormatAgentToolActivityHeader(uibridge.AgentToolCardState{
		Name: "read_file", Summary: `"d:\\Work\\CodeRepos\\GoNavi\\internal\\sync\\row_diff.go"`,
	}, nil)
	if verb != "Analyzed" || detail != "row_diff.go" {
		t.Fatalf("expected concise AGY file label, got verb=%q detail=%q", verb, detail)
	}
	if vis := uibridge.FilterVisibleAgentTools([]uibridge.AgentToolCardState{
		{Name: "update_focus"}, {Name: "run_command", Summary: "git status"}, {Name: "update_steps"},
	}); len(vis) != 1 || vis[0].Name != "run_command" {
		t.Fatalf("expected internal meta-tools filtered, got %+v", vis)
	}

	cmds := uibridge.FilterSlashCommands("/di", nil)
	if len(cmds) != 1 || cmds[0].Command != "/diff" {
		t.Fatalf("expected /diff slash match, got %+v", cmds)
	}

	q, active := uibridge.ExtractAtQuery("inspect @session_ag")
	if !active || q != "session_ag" {
		t.Fatalf("expected active @ query 'session_ag', got %q (%v)", q, active)
	}
	completed := uibridge.ApplyAtCompletion("inspect @session_ag", "cmd/deskpeer/session_agent.go")
	if completed != "inspect @cmd/deskpeer/session_agent.go " {
		t.Fatalf("unexpected @ completion: %q", completed)
	}
}

func TestAgentFilePreviewBareBasenameAutoResolvesViaSearchFilesOnLegacyHost(t *testing.T) {
	_, cs, drain, sent, mu := newTestCockpitSession(t, "en", appearanceLight)

	// Simulate clicking a bare basename chip against a v0.1.24 host that rejects root read.
	cs.openAgentFilePreview("DataSyncStudioApprovalModal.tsx", 12)
	drain()

	mu.Lock()
	if len(*sent) == 0 || (*sent)[len(*sent)-1].Type != protocol.AgentMsgReadFile {
		mu.Unlock()
		t.Fatalf("expected initial read_file request, got %+v", *sent)
	}
	firstReq := (*sent)[len(*sent)-1]
	mu.Unlock()

	errWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgError,
		RequestID: firstReq.RequestID,
		ErrorCode: "file_not_found",
		Error:     "workspace file not found",
	})
	cs.handleAgentMessage(errWire)
	drain()

	// Controller must automatically send search_files instead of showing an immediate error.
	mu.Lock()
	var searchReq *protocol.AgentMessage
	for i := range *sent {
		if (*sent)[i].Type == protocol.AgentMsgSearchFiles {
			searchReq = &(*sent)[i]
		}
	}
	mu.Unlock()
	if searchReq == nil || searchReq.Query != "DataSyncStudioApprovalModal.tsx" {
		t.Fatalf("expected fallback search_files query for bare basename, got %+v", *sent)
	}
	if snap := cs.agentSnapshot().Cockpit.FilePreview; !snap.Loading || snap.ErrorText != "" {
		t.Fatalf("expected file preview to remain loading while resolving basename, got %+v", snap)
	}

	// Host replies with nested workspace path -> controller must re-issue read_file with resolved path!
	searchResWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgSearchFilesResult,
		RequestID: searchReq.RequestID,
		Files: []protocol.AgentFileMatch{
			{Path: "frontend/src/components/data-sync/studio/DataSyncStudioApprovalModal.tsx", Name: "DataSyncStudioApprovalModal.tsx"},
		},
	})
	cs.handleAgentMessage(searchResWire)
	drain()

	mu.Lock()
	last := (*sent)[len(*sent)-1]
	mu.Unlock()
	if last.Type != protocol.AgentMsgReadFile || last.Path != "frontend/src/components/data-sync/studio/DataSyncStudioApprovalModal.tsx" {
		t.Fatalf("expected resolved read_file request, got %+v", last)
	}

	// Host returns preview -> modal displays content cleanly!
	previewWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgFilePreview,
		RequestID: last.RequestID,
		FilePreview: &protocol.AgentFilePreview{
			Path:       last.Path,
			Content:    "export function DataSyncStudioApprovalModal() {}",
			StartLine:  1,
			EndLine:    1,
			TotalLines: 1,
		},
	})
	cs.handleAgentMessage(previewWire)
	drain()

	fp := cs.agentSnapshot().Cockpit.FilePreview
	if fp.Loading || fp.ErrorText != "" || !strings.Contains(fp.Content, "DataSyncStudioApprovalModal") {
		t.Fatalf("expected resolved file preview content, got %+v", fp)
	}
}

func TestAgentCockpitSixPillarsN4And12TENAndZH(t *testing.T) {
	for _, tc := range []struct {
		locale      string
		appearance  int
		wantDiff    string
		wantUndo    string
		wantApprove string
	}{
		{"en", appearanceLight, "Workspace Diff", "Undo Turn", "Approve Once"},
		{"zh-Hans", appearanceDark, "工作区变更", "撤销本轮", "仅本次允许"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			a, cs, drain, sent, mu := newTestCockpitSession(t, tc.locale, tc.appearance)

			// Pillar 3: Policy selector + run
			cs.selectApprovalPolicy(protocol.AgentApprovalPolicyStrict)
			if !cs.submitAgentDraft("fix bug in cmd/deskpeer/session_agent.go:10") {
				t.Fatal("submitAgentDraft failed")
			}
			drain()

			mu.Lock()
			var runID string
			for _, m := range *sent {
				if m.Type == protocol.AgentMsgRun {
					runID = m.RunID
					if m.ApprovalPolicy != protocol.AgentApprovalPolicyStrict {
						mu.Unlock()
						t.Fatalf("expected strict policy on run, got %q", m.ApprovalPolicy)
					}
				}
			}
			mu.Unlock()

			// Pillar 1 & 3: Stream tools, approval_request, turn_done with checkpoint + artifacts
			for _, ev := range []protocol.AgentStreamEvent{
				{Kind: protocol.AgentEventToolStart, ToolID: "t1", ToolName: "Read", ToolSummary: "session_agent.go", Seq: 1},
				{Kind: protocol.AgentEventToolEnd, ToolID: "t1", ToolName: "Read", Seq: 2},
				{Kind: protocol.AgentEventApprovalRequest, Seq: 3, Approval: &protocol.AgentApprovalRequest{
					ID: "ap-1", Action: "shell", Title: "Run rm -rf build", Detail: "rm -rf build", Risk: "high",
				}},
				{Kind: protocol.AgentEventTextDelta, Text: "Fixed cmd/deskpeer/session_agent.go:42 cleanly.", Seq: 4},
				{Kind: protocol.AgentEventTurnDone, Seq: 5, CheckpointID: "cp-1", ChangedFiles: 2, Additions: 10, Deletions: 3,
					Artifacts: []protocol.AgentArtifact{{ID: "art-1", Name: "report.png", IsImage: true, Size: 1024, Kind: "output"}}},
			} {
				e := ev
				w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{Type: protocol.AgentMsgEvent, RunID: runID, Event: &e})
				cs.handleAgentMessage(w)
			}
			drain()

			// Render N4 chat with approval card, checkpoint, artifact, file ref
			a.accountPrefs.ThemePreset = PresetIDN4
			ttN4 := ui.NewTester(func(c *ui.Context) {
				drain()
				a.renderN4SessionView(c)
			}, 1200, 800)
			if !ttN4.HasText(tc.wantApprove) {
				t.Fatalf("N4 missing approval button %q; texts=%v", tc.wantApprove, ttN4.Texts())
			}
			if !ttN4.HasText(tc.wantUndo) {
				t.Fatalf("N4 missing checkpoint undo %q; texts=%v", tc.wantUndo, ttN4.Texts())
			}

			// Render 12T chat before approval decision so Approve Once button is also verified in 12T
			a.accountPrefs.ThemePreset = "12t"
			tt12TPre := ui.NewTester(func(c *ui.Context) {
				drain()
				a.sessionView(c)
			}, 1200, 800)
			if !tt12TPre.HasText(tc.wantApprove) || !tt12TPre.HasText(tc.wantUndo) {
				t.Fatalf("12T missing approval/undo (%q / %q); texts=%v", tc.wantApprove, tc.wantUndo, tt12TPre.Texts())
			}

			// Approve once -> sends approval_decision
			cs.submitApprovalDecision(runID, runID, "ap-1", protocol.AgentApprovalAllowOnce)
			drain()

			// Pillar 2: Peek Host snapshot + SHA-256 verification + Attach to Prompt
			pngBytes := makeTinyPNGBytes(t)
			sum := sha256.Sum256(pngBytes)
			cs.captureHostSnapshot()
			metaW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type: protocol.AgentMsgArtifactMeta, ArtifactID: "snap-1",
				Artifact:   &protocol.AgentArtifact{ID: "snap-1", Name: "host.png", MimeType: "image/png", Size: int64(len(pngBytes)), IsImage: true, Kind: "snapshot", Width: 2, Height: 2, AttachmentID: "att-snap-1"},
				Attachment: &protocol.AgentAttachment{ID: "att-snap-1", Name: "host.png", MimeType: "image/png", Size: int64(len(pngBytes)), IsImage: true},
			})
			chunkW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type: protocol.AgentMsgArtifactChunk, ArtifactID: "snap-1", Data: protocol.EncodeAgentArtifactData(pngBytes),
			})
			doneW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type: protocol.AgentMsgArtifactDone, ArtifactID: "snap-1", Sha256: hex.EncodeToString(sum[:]), Size: int64(len(pngBytes)),
			})
			cs.handleAgentMessage(metaW)
			cs.handleAgentMessage(chunkW)
			cs.handleAgentMessage(doneW)
			cs.attachSnapshotToPrompt("snap-1")
			drain()
			if len(cs.agentSnapshot().PendingAttachments) != 1 {
				t.Fatalf("expected snapshot attached to prompt")
			}

			// Pillar 1: Open Diff drawer & render in N4 + 12T
			cs.openAgentDiffDrawer()
			diffW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type: protocol.AgentMsgGitDiffResult,
				GitDiff: &protocol.AgentGitDiff{
					IsGitRepo: true, Branch: "main", TotalFiles: 1, TotalAdditions: 2, TotalDeletions: 1,
					Files: []protocol.AgentGitFileDiff{{
						Path: "main.go", Status: "M", Additions: 2, Deletions: 1,
						Hunks: []protocol.AgentGitDiffHunk{{Header: "@@ -1,2 +1,3 @@", Lines: []string{"-old", "+new"}}},
					}},
				},
			})
			cs.handleAgentMessage(diffW)
			drain()

			ttN4Diff := ui.NewTester(func(c *ui.Context) {
				drain()
				a.renderN4SessionView(c)
			}, 1200, 800)
			if !ttN4Diff.HasText(tc.wantDiff) || !ttN4Diff.HasText("main.go") {
				t.Fatalf("N4 diff drawer missing %q or main.go; texts=%v", tc.wantDiff, ttN4Diff.Texts())
			}

			a.accountPrefs.ThemePreset = "12t"
			tt12T := ui.NewTester(func(c *ui.Context) {
				drain()
				a.sessionView(c)
			}, 1200, 800)
			if !tt12T.HasText(tc.wantDiff) || !tt12T.HasText("main.go") {
				t.Fatalf("12T missing cockpit diff UI (%q); texts=%v", tc.wantDiff, tt12T.Texts())
			}

			// Pillar 4 & 5: Tasks subscribe (initial SinceSeq=0, then after TaskSubscribed LastSeq=12 -> reconnect SinceSeq=12) & Cross-review
			cs.subscribeAgentTask("task-bg-1")
			subW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type: protocol.AgentMsgTaskSubscribed, TaskID: "task-bg-1", LastSeq: 12,
			})
			cs.handleAgentMessage(subW)
			cs.subscribeAgentTask("task-bg-1")
			cs.runAgentCrossReview("claude")
			revW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type: protocol.AgentMsgReviewResult,
				Review: &protocol.AgentReviewResult{
					ReviewerAgentID: "claude", ReviewerAgentName: "Claude Code", Summary: "1 issue",
					Findings: []protocol.AgentReviewFinding{{ID: "f1", Severity: "high", File: "main.go", Line: 10, Title: "Nil check"}},
				},
			})
			cs.handleAgentMessage(revW)
			drain()
			if len(cs.agentSnapshot().Cockpit.Review.Findings) != 1 {
				t.Fatalf("expected 1 cross-review finding")
			}

			mu.Lock()
			var hasSub, hasApproval, hasReview bool
			for _, m := range *sent {
				switch m.Type {
				case protocol.AgentMsgTaskSubscribe:
					hasSub = m.SinceSeq == 12
				case protocol.AgentMsgApprovalDecision:
					hasApproval = m.ApprovalID == "ap-1" && m.Decision == protocol.AgentApprovalAllowOnce
				case protocol.AgentMsgCrossReview:
					hasReview = m.AgentID == "claude"
				}
			}
			mu.Unlock()
			if !hasSub || !hasApproval || !hasReview {
				t.Fatalf("missing expected outgoing messages: sub=%v approval=%v review=%v", hasSub, hasApproval, hasReview)
			}
		})
	}
}

func TestAgentEscalationPropagatesInitialCwd(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)
	a, _ := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.user = client.User{ID: "u-1"}

	// Test FSMsgHello prefers msg.Path when initial_cwd is provided
	csFiles := &controllerSession{
		app:     a,
		fileMgr: newSessionFileManager(true),
		done:    make(chan struct{}),
	}
	csFiles.fileMgr.initialCwd = "/workspace/repo"
	helloBytes, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
		Type: filetransfer.FSMsgHello,
		OK:   true,
		Path: "/workspace/repo",
	})
	csFiles.handleFSMessage(helloBytes)
	listBytes, _ := filetransfer.EncodeFSMessage(filetransfer.FSMessage{
		Type: filetransfer.FSMsgList,
		OK:   true,
		Path: "/workspace/repo",
	})
	csFiles.handleFSMessage(listBytes)
	csFiles.fileMgr.mu.Lock()
	gotRemotePath := csFiles.fileMgr.remote.currentPath
	csFiles.fileMgr.mu.Unlock()
	if gotRemotePath != "/workspace/repo" {
		t.Fatalf("expected remote currentPath to honor initial_cwd, got %q", gotRemotePath)
	}

	// Test TerminalMsgOpen sends desiredCwd
	csTerm := &controllerSession{
		app:  a,
		term: newSessionTerminalStateForKind(protocol.SessionKindShell, ""),
		done: make(chan struct{}),
	}
	csTerm.term.desiredCwd = "/workspace/repo"
	var openedMsg protocol.TerminalMessage
	csTerm.term.sendFn = func(msg protocol.TerminalMessage) error {
		openedMsg = msg
		return nil
	}
	csTerm.openRemoteTerminal()
	if openedMsg.Type != protocol.TerminalMsgOpen || openedMsg.Cwd != "/workspace/repo" {
		t.Fatalf("expected TerminalMsgOpen with cwd=/workspace/repo, got %+v", openedMsg)
	}
	if !strings.EqualFold(openedMsg.Cwd, "/workspace/repo") {
		t.Fatalf("unexpected cwd: %q", openedMsg.Cwd)
	}
}

func TestAgentCockpitVerifierRegressionsAndNarrowLayout(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetID:               "dev-host-1",
		targetName:             "Dev Mac",
		targetPlatform:         "darwin",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	a.session = cs

	var mu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		mu.Lock()
		sent = append(sent, msg)
		mu.Unlock()
		return nil
	}

	// 1. Host DefaultApprovalPolicy ("strict") is honored before user override
	catW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID:        "codex",
			DefaultCwd:            "/workspace/deskpeer",
			AllowedRoots:          []string{"/workspace/deskpeer"},
			DefaultApprovalPolicy: protocol.AgentApprovalPolicyStrict,
			Agents: []protocol.AgentDescriptor{
				{ID: "codex", Name: "Codex CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
		},
	})
	cs.handleAgentMessage(catW)
	drain()
	if got := cs.agentSnapshot().Cockpit.ApprovalPolicy; got != protocol.AgentApprovalPolicyStrict {
		t.Fatalf("expected host default approval policy strict, got %q", got)
	}

	// 2. /test Enter-submit slash command interception
	if !cs.submitAgentDraft("/test") {
		t.Fatal("submitAgentDraft(/test) returned false")
	}
	drain()
	mu.Lock()
	var testRunID string
	for _, m := range sent {
		if m.Type == protocol.AgentMsgRun && strings.Contains(m.Prompt, "project tests") {
			testRunID = m.RunID
		}
	}
	mu.Unlock()
	if testRunID == "" {
		t.Fatal("expected /test to trigger test run prompt")
	}

	// 3. Disconnect discards run, then task_subscribe un-discards and replays + hydrates PendingApproval
	cs.handleAgentChannelClosed()
	subW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:    protocol.AgentMsgTaskSubscribed,
		TaskID:  testRunID,
		LastSeq: 4,
		Task: &protocol.AgentTaskSummary{
			TaskID:  testRunID,
			RunID:   testRunID,
			AgentID: "codex",
			Cwd:     "/workspace/deskpeer",
			Status:  protocol.AgentTaskStatusAwaitingApproval,
			PendingApproval: &protocol.AgentApprovalRequest{
				ID: "ap-replay-1", Action: "shell", Title: "Allow test run", Risk: "medium",
			},
		},
	})
	cs.handleAgentMessage(subW)
	replayEvW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:   protocol.AgentMsgEvent,
		TaskID: testRunID,
		RunID:  testRunID,
		Seq:    5,
		Replay: true,
		Event:  &protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Replayed output"},
	})
	cs.handleAgentMessage(replayEvW)
	doneW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:   protocol.AgentMsgEvent,
		TaskID: testRunID,
		RunID:  testRunID,
		Seq:    6,
		Event: &protocol.AgentStreamEvent{
			Kind:      protocol.AgentEventTurnDone,
			Artifacts: []protocol.AgentArtifact{{ID: "art-out-1", Name: "trace.log", RelPath: "logs/trace.log", Size: 128}},
		},
	})
	cs.handleAgentMessage(doneW)
	drain()

	st := cs.agentSnapshot()
	lastMsg := st.Messages[len(st.Messages)-1]
	if !strings.Contains(lastMsg.Text, "Replayed output") || lastMsg.Approval == nil || lastMsg.Approval.ID != "ap-replay-1" {
		t.Fatalf("expected replayed text and hydrated approval, got text=%q approval=%+v", lastMsg.Text, lastMsg.Approval)
	}

	// 4. turn_done output artifact Preview seeds loading + sends RelPath
	cs.openArtifactPreview("art-out-1")
	drain()
	if prev := cs.agentSnapshot().Cockpit.PreviewArtifact; prev == nil || !prev.Loading || prev.RelPath != "logs/trace.log" {
		t.Fatalf("expected loading preview artifact with RelPath, got %+v", prev)
	}
	mu.Lock()
	var dlReq *protocol.AgentMessage
	for i := range sent {
		if sent[i].Type == protocol.AgentMsgDownloadArtifact && sent[i].ArtifactID == "art-out-1" {
			cp := sent[i]
			dlReq = &cp
		}
	}
	mu.Unlock()
	if dlReq == nil || dlReq.Path != "logs/trace.log" {
		t.Fatalf("expected download_artifact with RelPath logs/trace.log, got %+v", dlReq)
	}

	// 5. Narrow 1060x700 N4 layout: Disconnect button stays within x <= 1060
	a.accountPrefs.ThemePreset = PresetIDN4
	tt := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1060, 700)
	rect, ok := tt.Find("Disconnect")
	if !ok {
		t.Fatalf("Disconnect button not found in 1060x700 N4 layout; texts=%v", tt.Texts())
	}
	if rect.X+rect.W > 1060 {
		t.Fatalf("Disconnect button overflows 1060px width: rect=%+v", rect)
	}
}

func TestAgentCockpitVisualThemeHarmonyAndEmptyReplyFallback(t *testing.T) {
	previewDir := os.Getenv("DESKPEER_AGENT_PREVIEW_DIR")
	cases := []struct {
		name       string
		preset     string
		appearance int
		wantDark   bool
	}{
		{"12t-light", PresetID12T, appearanceLight, false},
		{"12t-dark", PresetID12T, appearanceDark, true},
		{"n4-light", PresetIDN4, appearanceLight, false},
		{"n4-dark", PresetIDN4, appearanceDark, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, drain, _, _ := newTestCockpitSession(t, "zh-Hans", tc.appearance)
			a.accountPrefs.ThemePreset = tc.preset
			cs.targetName = "DESKTOP-P68O8P6"
			// Simulate realistic host: 1 available + 3 unavailable agents (matches user's Windows PC)
			catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type: protocol.AgentMsgCatalog,
				Catalog: &protocol.AgentCatalog{
					DefaultAgentID:        "agy",
					DefaultCwd:            `C:\Users\dev\deskpeer`,
					AllowedRoots:          []string{`C:\Users\dev\deskpeer`},
					DefaultApprovalPolicy: protocol.AgentApprovalPolicyBalanced,
					SupportsSnapshot:      true,
					SupportsTasks:         true,
					Agents: []protocol.AgentDescriptor{
						{ID: "agy", Name: "Antigravity CLI", Available: true, SupportsStream: true, SupportsPty: true, Modes: []string{"accept-edits", "plan", "auto"}, DefaultMode: "accept-edits"},
						{ID: "codex", Name: "OpenAI Codex CLI", Available: false, StatusReason: "Not found in PATH"},
						{ID: "claude", Name: "Claude Code CLI", Available: false, StatusReason: "Not found in PATH"},
						{ID: "gemini", Name: "Gemini CLI", Available: false, StatusReason: "Not found in PATH"},
					},
				},
			})
			cs.handleAgentMessage(catWire)
			drain()

			render := func(c *ui.Context) {
				drain()
				if tc.preset == PresetIDN4 {
					a.renderN4SessionView(c)
				} else {
					a.sessionView(c)
				}
			}

			// 1. Empty state: must NOT render pitch-black backdrop in Light Mode and must NOT say "隐私屏"
			ttEmpty := ui.NewTester(render, 1280, 800)
			if ttEmpty.HasText("隐私屏") {
				t.Fatalf("%s rendered mistranslated '隐私屏'; texts=%v", tc.name, ttEmpty.Texts())
			}
			if !ttEmpty.HasText("请求批准") {
				t.Fatalf("%s missing unified composer mode '请求批准'; texts=%v", tc.name, ttEmpty.Texts())
			}
			if ttEmpty.HasText("审批: 均衡") {
				t.Fatalf("%s must not render duplicate Overview '审批: 均衡'; texts=%v", tc.name, ttEmpty.Texts())
			}
			if !ttEmpty.HasText("其余 3 个不可用") {
				t.Fatalf("%s expected collapsed unavailable agents pill; texts=%v", tc.name, ttEmpty.Texts())
			}
			imgEmpty := ttEmpty.Image()
			// Sample the sidebar's left canvas padding (x=4) below header — avoids
			// landing on toolbar/filter controls as the sidebar gains new rows.
			bgSample := color.NRGBAModel.Convert(imgEmpty.At(4, 260)).(color.NRGBA)
			if tc.wantDark {
				if bgSample.R > 60 || bgSample.G > 60 || bgSample.B > 70 {
					t.Fatalf("%s expected dark canvas at (24,260), got %+v", tc.name, bgSample)
				}
			} else {
				if bgSample.R < 215 || bgSample.G < 215 || bgSample.B < 215 {
					t.Fatalf("%s expected light canvas at (24,260), got %+v", tc.name, bgSample)
				}
			}
			if previewDir != "" {
				_ = os.MkdirAll(previewDir, 0o755)
				if f, err := os.Create(filepath.Join(previewDir, tc.name+"-empty.png")); err == nil {
					_ = png.Encode(f, imgEmpty)
					_ = f.Close()
				}
			}

			// 2. Populated chat with code block, grouped tools, checkpoint, approval + diff drawer
			cs.submitAgentDraft("你好，帮我检查下 cmd/deskpeer/session_agent_view.go:223 的配色并修复")
			drain()
			cs.agent.mu.Lock()
			runID := cs.agent.activeRunID
			cs.agent.mu.Unlock()
			for _, ev := range []protocol.AgentStreamEvent{
				{Kind: protocol.AgentEventToolStart, ToolID: "t1", ToolName: "Read", ToolSummary: "session_agent_view.go", Seq: 1},
				{Kind: protocol.AgentEventToolEnd, ToolID: "t1", ToolName: "Read", Seq: 2},
				{Kind: protocol.AgentEventToolStart, ToolID: "t2", ToolName: "Edit", ToolSummary: "Background(p.OpaqueBG)", Seq: 3},
				{Kind: protocol.AgentEventToolEnd, ToolID: "t2", ToolName: "Edit", Seq: 4},
				{Kind: protocol.AgentEventTextDelta, Text: "已定位问题：`cmd/deskpeer/session_agent_view.go:223` 误用了视频黑底 `p.StageBG`。\n\n```go\nui.Box(c).Fill().Background(p.OpaqueBG)\n```\n\n现已改为随主题自适应画布并重构顶部工具栏与底部输入卡片。", Seq: 5},
				{Kind: protocol.AgentEventTurnDone, Seq: 6, DurationMs: 2400, InputTokens: 1240, OutputTokens: 186, CheckpointID: "cp-ui-1", ChangedFiles: 2, Additions: 48, Deletions: 22},
			} {
				e := ev
				w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{Type: protocol.AgentMsgEvent, RunID: runID, Event: &e})
				cs.handleAgentMessage(w)
			}
			drain()

			ttChat := ui.NewTester(render, 1280, 800)
			if previewDir != "" {
				if f, err := os.Create(filepath.Join(previewDir, tc.name+"-chat.png")); err == nil {
					_ = png.Encode(f, ttChat.Image())
					_ = f.Close()
				}
			}

			// 2b. Multi-turn conversation (Turn 2 with inline image thumbnail + pending composer thumbnail + Approval card)
			samplePNG := makeSamplePreviewPNG(t)
			cs.submitAgentDraft("顺便把浅色模式下的审批按钮文案也改掉，然后跑一遍单测验证")
			drain()
			cs.agent.mu.Lock()
			runID2 := cs.agent.activeRunID
			if len(cs.agent.messages) >= 2 {
				cs.agent.messages[len(cs.agent.messages)-2].attachments = []uibridge.AgentAttachmentState{
					{ID: "att-1", Name: "screenshot.png", MimeType: "image/png", IsImage: true, Size: int64(len(samplePNG)), Ready: true, PreviewData: samplePNG},
				}
			}
			cs.agent.pendingAttachments = []*agentPendingAttachment{
				{id: "att-pending-1", name: "ui_detail.png", mimeType: "image/png", size: int64(len(samplePNG)), isImage: true, ready: true, previewData: samplePNG},
			}
			cs.agent.mu.Unlock()
			for _, ev := range []protocol.AgentStreamEvent{
				{Kind: protocol.AgentEventToolStart, ToolID: "t3", ToolName: "Edit", ToolSummary: "cmd/deskpeer/i18n.go", Seq: 7},
				{Kind: protocol.AgentEventToolEnd, ToolID: "t3", ToolName: "Edit", Seq: 8},
				{Kind: protocol.AgentEventTextDelta, Text: "已将 `Shield` 替换为独立文案 `Safety`（中文「审批」），接下来需要运行全量校验命令：", Seq: 9},
				{Kind: protocol.AgentEventApprovalRequest, Seq: 10, Approval: &protocol.AgentApprovalRequest{
					ID: "ap-ui-1", Action: "shell", Title: "执行全量测试命令", Detail: "go test -count=1 ./internal/repoguard ./cmd/deskpeer", Risk: "medium",
				}},
			} {
				e := ev
				w, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{Type: protocol.AgentMsgEvent, RunID: runID2, Event: &e})
				cs.handleAgentMessage(w)
			}
			drain()

			ttMulti := ui.NewTester(render, 1280, 800)
			if !ttMulti.HasText("screenshot.png") || !ttMulti.HasText("ui_detail.png") {
				t.Fatalf("%s expected both sent and pending image attachment thumbnails; texts=%v", tc.name, ttMulti.Texts())
			}
			if previewDir != "" {
				if f, err := os.Create(filepath.Join(previewDir, tc.name+"-multiturn.png")); err == nil {
					_ = png.Encode(f, ttMulti.Image())
					_ = f.Close()
				}
			}

			// 2b-ii. Clicking the inline image thumbnail opens the full-size image lightbox immediately from local preview data
			cs.openArtifactPreview("att-1")
			drain()
			if prev := cs.agentSnapshot().Cockpit.PreviewArtifact; prev == nil || prev.Loading || len(prev.Data) == 0 || !prev.IsImage {
				t.Fatalf("%s expected immediate local image lightbox preview, got %+v", tc.name, prev)
			}
			ttLightbox := ui.NewTester(render, 1280, 800)
			if !ttLightbox.HasText("screenshot.png") {
				t.Fatalf("%s expected image lightbox title screenshot.png; texts=%v", tc.name, ttLightbox.Texts())
			}
			if previewDir != "" {
				if f, err := os.Create(filepath.Join(previewDir, tc.name+"-img-lightbox.png")); err == nil {
					_ = png.Encode(f, ttLightbox.Image())
					_ = f.Close()
				}
			}
			cs.closeArtifactPreview()
			cs.agent.mu.Lock()
			cs.agent.pendingAttachments = nil
			cs.agent.mu.Unlock()
			drain()

			// 2c. Open floating Diff drawer over the multi-turn chat
			cs.openAgentDiffDrawer()
			diffW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type: protocol.AgentMsgGitDiffResult,
				GitDiff: &protocol.AgentGitDiff{
					IsGitRepo: true, Branch: "feat/v0.0.72", TotalFiles: 2, TotalAdditions: 48, TotalDeletions: 22,
					Files: []protocol.AgentGitFileDiff{
						{
							Path: "cmd/deskpeer/session_agent_view.go", Status: "M", Additions: 36, Deletions: 18,
							Hunks: []protocol.AgentGitDiffHunk{{
								Header: "@@ -221,4 +221,5 @@ func renderLegacyAgentStage",
								Lines: []string{
									"- ui.Column(c).Fill().Padding(12).Background(p.StageBG)",
									"+ ui.Box(c).Fill().Background(p.OpaqueBG).Children(func() {",
									"+   ui.Column(c).Fill().Padding(12, 16, 14, 16).Gap(10)",
								},
							}},
						},
						{
							Path: "cmd/deskpeer/i18n.go", Status: "M", Additions: 12, Deletions: 4,
							Hunks: []protocol.AgentGitDiffHunk{{
								Header: "@@ -1982,2 +1982,4 @@",
								Lines: []string{
									`+ "Safety": "审批",`,
									`+ "Shell":  "终端",`,
								},
							}},
						},
					},
				},
			})
			cs.handleAgentMessage(diffW)
			drain()
			ttDiffDrawer := ui.NewTester(render, 1280, 800)
			if previewDir != "" {
				if f, err := os.Create(filepath.Join(previewDir, tc.name+"-diff-drawer.png")); err == nil {
					_ = png.Encode(f, ttDiffDrawer.Image())
					_ = f.Close()
				}
			}
			cs.closeAgentDiffDrawer()
			drain()

			// 3. Old-host empty reply fallback (SupportsTasks=false + turn_done with 0 text)
			cs.agent.mu.Lock()
			cs.agent.cockpit.supportsTasks = false
			cs.agent.messages = nil
			cs.agent.mu.Unlock()
			cs.submitAgentDraft("你好")
			drain()
			cs.agent.mu.Lock()
			emptyRunID := cs.agent.activeRunID
			cs.agent.mu.Unlock()
			doneW, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:  protocol.AgentMsgEvent,
				RunID: emptyRunID,
				Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, DurationMs: 13700},
			})
			cs.handleAgentMessage(doneW)
			drain()
			ttFallback := ui.NewTester(render, 1280, 800)
			if !ttFallback.HasText("切换原版终端") {
				t.Fatalf("%s expected old-host empty reply fallback button '切换原版终端'; texts=%v", tc.name, ttFallback.Texts())
			}
		})
	}
}
