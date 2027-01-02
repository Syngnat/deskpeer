package agentcli

import (
	"fmt"
	"io"
	"runtime"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

// CoordinatorPreambleParams configures BuildCoordinatorPreamble for a Crew lead Brain.
type CoordinatorPreambleParams struct {
	CrewID          string
	Objective       string
	OrchBin         string
	WorkspaceCwd    string
	BaseRef         string
	IntegrationPath string
	MaxParallel     int
	AllowedAgents   []protocol.AgentDescriptor
}

// WorkerDispatchPreambleParams configures BuildWorkerDispatchPreamble for an
// isolated Crew sub-agent worker turn.
type WorkerDispatchPreambleParams struct {
	CrewID            string
	DispatchID        string
	TaskID            string
	Label             string
	Role              string
	Title             string
	Spec              string
	OrchBin           string
	WorktreeMode      string
	WorktreePath      string
	Branch            string
	KeepOpen          bool
	PriorAttempts     int
	DependencyContext string
}

// CoordinatorWakeupParams configures BuildCoordinatorWakeupPrompt when the
// parked Brain is woken by worker completions, questions, or user gates.
type CoordinatorWakeupParams struct {
	CrewID   string
	Reason   string
	OrchBin  string
	Events   []string
	Inbox    []OrchMailItem
	Snapshot *protocol.AgentCrewRunSummary
}

func formatOrchInvocationHint(orchBin string) string {
	if runtime.GOOS == "windows" {
		if strings.TrimSpace(orchBin) != "" {
			return fmt.Sprintf(`& %q orch`, strings.TrimSpace(orchBin))
		}
		return `& $env:DESKPEER_ORCH_BIN orch`
	}
	if strings.TrimSpace(orchBin) != "" {
		return fmt.Sprintf(`%q orch`, strings.TrimSpace(orchBin))
	}
	return `"$DESKPEER_ORCH_BIN" orch`
}

// BuildCoordinatorPreamble produces the system/turn preamble teaching the Crew
// Coordinator Brain zero-polling DAG fanout, worktree isolation, gate handling,
// 3-way integration merge verification, and completion protocol.
func BuildCoordinatorPreamble(p CoordinatorPreambleParams) string {
	inv := formatOrchInvocationHint(p.OrchBin)
	maxPar := p.MaxParallel
	if maxPar <= 0 {
		maxPar = 4
	}
	var b strings.Builder
	b.WriteString("[DeskPeer Agent Crew — Coordinator Brain Protocol]\n")
	if strings.TrimSpace(p.CrewID) != "" {
		fmt.Fprintf(&b, "Crew ID: %s\n", strings.TrimSpace(p.CrewID))
	}
	if strings.TrimSpace(p.WorkspaceCwd) != "" {
		fmt.Fprintf(&b, "Workspace: %s", strings.TrimSpace(p.WorkspaceCwd))
		if strings.TrimSpace(p.BaseRef) != "" {
			fmt.Fprintf(&b, " (base_ref=%s)", strings.TrimSpace(p.BaseRef))
		}
		b.WriteByte('\n')
	}
	if strings.TrimSpace(p.IntegrationPath) != "" {
		fmt.Fprintf(&b, "Pre-Integration Worktree: %s\n", strings.TrimSpace(p.IntegrationPath))
	}
	fmt.Fprintf(&b, "Max Parallel Workers: %d\n", maxPar)
	fmt.Fprintf(&b, "Orchestrator CLI: %s <subcommand> (add --json for structured JSON)\n", inv)

	if len(p.AllowedAgents) > 0 {
		b.WriteString("\nAvailable Agent Team:\n")
		for _, a := range p.AllowedAgents {
			modelHint := strings.TrimSpace(a.DefaultModel)
			if modelHint != "" {
				fmt.Fprintf(&b, "- %s (%s, default_model=%s)\n", a.ID, a.Name, modelHint)
			} else {
				fmt.Fprintf(&b, "- %s (%s)\n", a.ID, a.Name)
			}
		}
	}

	b.WriteString("\nMANDATORY ORCHESTRATION DISCIPLINE:\n")
	b.WriteString("1. DECOMPOSE & FAN OUT: Inspect repository structure briefly if needed, break the objective into file-disjoint tasks with clear acceptance specs, and launch parallel workers in `new-child` worktrees using ONE `" + inv + " fanout --plan-file <path>` call (or `task-create` + `worker-start`). Prefer `--plan-file`, `--spec-file`, `--body-file`, and `--summary-file` over inline multi-line shell quotes.\n")
	b.WriteString("2. ZERO POLLING — END YOUR TURN IMMEDIATELY: Right after starting workers (or opening a user gate), STOP and END YOUR TURN immediately. NEVER run `sleep`, polling loops, or repeated `orch status` / `orch worker-read` while workers are running. You consume 0 tokens while parked; DeskPeer wakes you automatically when workers settle, fail, or ask a question.\n")
	b.WriteString("3. WAKEUP & GATES: When woken by a worker `ask`, answer technical/codebase questions directly via `" + inv + " reply --id <id> --body-file <file>`. Escalate ONLY genuine product/UX trade-offs or destructive choices to the human via `" + inv + " gate-ask-user --question <q> --options \"A,B\"` and end your turn.\n")
	b.WriteString("4. CIRCUIT BREAKER: Never blindly retry an identical failing task more than twice; inspect `" + inv + " worker-read --dispatch <id>`, narrow scope, or switch agent/strategy.\n")
	b.WriteString("5. PRE-INTEGRATION MERGE & VERIFY: Do NOT edit the user's main workspace directly for worker slices. Once tasks complete, run `" + inv + " merge-check` and `" + inv + " merge-run` to 3-way merge worker branches into the integration worktree, verify build/tests on the integration worktree (dispatching a `--worktree integration` fixer/verifier if needed), then call `" + inv + " finish --summary-file <file>`.\n")

	if strings.TrimSpace(p.Objective) != "" {
		b.WriteString("\nUSER OBJECTIVE:\n")
		b.WriteString(strings.TrimSpace(p.Objective))
		b.WriteByte('\n')
	}
	return b.String()
}

// BuildWorkerDispatchPreamble produces the focused assignment prompt for a
// dispatched sub-agent worker running inside an isolated worktree.
func BuildWorkerDispatchPreamble(p WorkerDispatchPreambleParams) string {
	inv := formatOrchInvocationHint(p.OrchBin)
	var b strings.Builder
	b.WriteString("[DeskPeer Agent Crew — Dispatched Worker Assignment]\n")
	fmt.Fprintf(&b, "Crew ID: %s | Dispatch ID: %s | Task ID: %s\n",
		strings.TrimSpace(p.CrewID), strings.TrimSpace(p.DispatchID), strings.TrimSpace(p.TaskID))
	if strings.TrimSpace(p.Label) != "" || strings.TrimSpace(p.Role) != "" {
		fmt.Fprintf(&b, "Worker: %s (role=%s)\n", nonEmptyOrDefault(p.Label, p.DispatchID), nonEmptyOrDefault(p.Role, protocol.AgentCrewRoleWorker))
	}
	if strings.TrimSpace(p.WorktreePath) != "" {
		fmt.Fprintf(&b, "Assigned Worktree: %s (mode=%s, branch=%s)\n",
			strings.TrimSpace(p.WorktreePath),
			nonEmptyOrDefault(p.WorktreeMode, protocol.AgentCrewWorktreeNewChild),
			strings.TrimSpace(p.Branch))
	}
	if p.PriorAttempts > 0 {
		fmt.Fprintf(&b, "Retry Attempt: #%d (diagnose prior failure carefully before editing)\n", p.PriorAttempts+1)
	}
	fmt.Fprintf(&b, "Orchestrator CLI: %s <note|ask|inbox|done>\n", inv)

	b.WriteString("\nWORKER RULES:\n")
	b.WriteString("1. Stay strictly within your assigned task scope and files inside your worktree. Never modify `.deskpeer-*` directories.\n")
	b.WriteString("2. Report concise progress milestones (`<= 500` chars) at key transitions via `" + inv + " note \"<milestone>\"`.\n")
	b.WriteString("3. If blocked on a cross-module contract or ambiguity, ask the Coordinator via `" + inv + " ask --question \"...\" --options \"A,B\"` (and check `" + inv + " inbox` when resumed).\n")
	b.WriteString("4. Run relevant build/unit tests for your changes before finishing. Report completion via `" + inv + " done --outcome succeeded --summary-file <file>` (or `--outcome failed` if unrecoverable) right before ending your turn.\n")

	if strings.TrimSpace(p.Title) != "" {
		fmt.Fprintf(&b, "\nTASK TITLE: %s\n", strings.TrimSpace(p.Title))
	}
	if strings.TrimSpace(p.DependencyContext) != "" {
		fmt.Fprintf(&b, "\nUPSTREAM DEPENDENCY CONTEXT:\n%s\n", strings.TrimSpace(p.DependencyContext))
	}
	if strings.TrimSpace(p.Spec) != "" {
		fmt.Fprintf(&b, "\nTASK SPECIFICATION:\n%s\n", strings.TrimSpace(p.Spec))
	}
	return b.String()
}

// BuildCoordinatorWakeupPrompt constructs the reactive wakeup prompt delivered
// to the Coordinator Brain when workers finish, fail, ask questions, or when
// the user resolves a gate.
func BuildCoordinatorWakeupPrompt(p CoordinatorWakeupParams) string {
	inv := formatOrchInvocationHint(p.OrchBin)
	var b strings.Builder
	b.WriteString("[DeskPeer Agent Crew — Coordinator Wakeup]\n")
	if strings.TrimSpace(p.CrewID) != "" {
		fmt.Fprintf(&b, "Crew ID: %s\n", strings.TrimSpace(p.CrewID))
	}
	if strings.TrimSpace(p.Reason) != "" {
		fmt.Fprintf(&b, "Wakeup Reason: %s\n", strings.TrimSpace(p.Reason))
	}

	if len(p.Events) > 0 {
		b.WriteString("\nNew Events:\n")
		for _, ev := range p.Events {
			if t := strings.TrimSpace(ev); t != "" {
				fmt.Fprintf(&b, "- %s\n", t)
			}
		}
	}
	if len(p.Inbox) > 0 {
		b.WriteString("\nPending Inbox / Questions:\n")
		for _, m := range p.Inbox {
			fmt.Fprintf(&b, "- [id=%s from=%s kind=%s] %s\n", m.ID, m.From, nonEmptyOrDefault(m.Kind, "mail"), strings.TrimSpace(m.Body))
			if len(m.Options) > 0 {
				fmt.Fprintf(&b, "  options: %s\n", strings.Join(m.Options, " | "))
			}
		}
	}
	if p.Snapshot != nil {
		fmt.Fprintf(&b, "\nDAG Snapshot (status=%s):\n", nonEmptyOrDefault(p.Snapshot.Status, protocol.AgentCrewStatusWakingBrain))
		for _, t := range p.Snapshot.Tasks {
			cb := ""
			if t.CircuitBroken {
				cb = " [CIRCUIT-BROKEN]"
			}
			fmt.Fprintf(&b, "- Task %s (%s): status=%s failures=%d%s\n", t.TaskID, t.Title, t.Status, t.FailureCount, cb)
		}
		for _, w := range p.Snapshot.Workers {
			fmt.Fprintf(&b, "- Worker %s (%s · %s): lifecycle=%s outcome=%s diff=%d files (+%d/-%d) note=%q\n",
				w.DispatchID, nonEmptyOrDefault(w.Label, w.TaskID), w.AgentID, w.Lifecycle, w.Outcome, w.ChangedFiles, w.Additions, w.Deletions, w.ProgressNote)
		}
	}
	b.WriteString("\nNEXT ACTION: Handle any pending questions (`" + inv + " reply`), dispatch newly ready tasks (`" + inv + " worker-start` / `fanout`) and END YOUR TURN IMMEDIATELY if workers are running, OR when all tasks succeeded run `" + inv + " merge-run`, verify the integration worktree, and call `" + inv + " finish --summary-file <file>`.\n")
	return b.String()
}

func nonEmptyOrDefault(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func renderOrchHumanOutput(w io.Writer, action string, resp OrchRPCResponse) {
	if strings.TrimSpace(resp.Message) != "" {
		fmt.Fprintln(w, strings.TrimSpace(resp.Message))
	}
	if resp.Crew != nil {
		fmt.Fprintf(w, "Crew %s [%s] tasks=%d workers=%d gates=%d merge_clean=%t\n",
			resp.Crew.CrewID, resp.Crew.Status, len(resp.Crew.Tasks), len(resp.Crew.Workers), len(resp.Crew.Gates), resp.Crew.MergeClean)
	}
	for _, a := range resp.Agents {
		fmt.Fprintf(w, "- %s (%s) available=%t stream=%t model=%s\n", a.ID, a.Name, a.Available, a.SupportsStream, a.DefaultModel)
	}
	if resp.Task != nil {
		fmt.Fprintf(w, "Task %s [%s]: %s\n", resp.Task.TaskID, resp.Task.Status, resp.Task.Title)
	}
	for _, t := range resp.Tasks {
		fmt.Fprintf(w, "- %s [%s] %s (deps=%s)\n", t.TaskID, t.Status, t.Title, strings.Join(t.Deps, ","))
	}
	if resp.Worker != nil {
		fmt.Fprintf(w, "Worker %s [%s] agent=%s task=%s wt=%s\n",
			resp.Worker.DispatchID, resp.Worker.Lifecycle, resp.Worker.AgentID, resp.Worker.TaskID, resp.Worker.WorktreePath)
	}
	for _, wk := range resp.Workers {
		fmt.Fprintf(w, "- %s [%s] agent=%s task=%s wt=%s\n", wk.DispatchID, wk.Lifecycle, wk.AgentID, wk.TaskID, wk.WorktreePath)
	}
	if resp.MergeReport != nil {
		fmt.Fprintf(w, "Merge clean=%t files=%d (+%d/-%d) conflicts=%s\n",
			resp.MergeReport.Clean, resp.MergeReport.ChangedFiles, resp.MergeReport.Additions, resp.MergeReport.Deletions,
			strings.Join(resp.MergeReport.ConflictFiles, ", "))
	}
	if resp.Gate != nil {
		fmt.Fprintf(w, "Gate %s [%s]: %s\n", resp.Gate.GateID, resp.Gate.Status, resp.Gate.Question)
	}
	for _, m := range resp.Inbox {
		fmt.Fprintf(w, "- [%s] from=%s kind=%s: %s\n", m.ID, m.From, m.Kind, m.Body)
	}
	if strings.TrimSpace(resp.Transcript) != "" {
		fmt.Fprintln(w, strings.TrimSpace(resp.Transcript))
	}
}

func printOrchUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage: deskpeer-agent orch [--json] <subcommand> [flags]

Coordinator subcommands:
  status         Inspect live Crew DAG, workers, gates, and merge state
  agents         List enabled/available Agent CLIs for this Crew
  task-create    --title <t> [--spec <s> | --spec-file <p>] [--deps id1,id2] [--agent <id>] [--role <r>]
  task-list      [--ready]
  task-update    --id <task_id> [--status <st>] [--result <r> | --result-file <p>]
  worker-start   --task <id> [--agent <id>] [--model <m>] [--worktree new-child|current|integration] [--label <l>] [--keep-open] [--retry-of <d>]
  fanout         --plan-file <json> | --tasks t1,t2,... [--agent <id>] [--worktree new-child|current|integration]
  send           --to <dispatch_id|@all|@idle> (--body <text> | --body-file <p>) [--interrupt]
  reply          --id <gate_or_mail_id> (--body <text> | --body-file <p>)
  worker-read    --dispatch <dispatch_id> [--limit <n>]
  worker-stop    --dispatch <dispatch_id>
  worker-release --dispatch <dispatch_id>
  merge-check    [--worktrees d1,d2,...]
  merge-run      [--worktrees d1,d2,...]
  gate-ask-user  (--question <q> | --question-file <p>) [--options "A,B"]
  finish         (--summary <s> | --summary-file <p>)

Worker subcommands:
  note           <text <= 500 chars> | --text <text>
  ask            (--question <q> | --question-file <p>) [--options "A,B"]
  done           [--outcome succeeded|failed] (--summary <s> | --summary-file <p>)
  inbox          Fetch unread messages/replies addressed to this worker`)
}

func printOrchSubcommandHelp(w io.Writer, action string) {
	fmt.Fprintf(w, "deskpeer-agent orch %s — see full flag summary below:\n\n", action)
	printOrchUsage(w)
}
