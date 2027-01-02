package agentcli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
)

// RunOrchSubcommand executes the loopback `deskpeer-agent orch <action>` CLI
// invoked by Coordinator and Worker AI Agents, returning a POSIX/Win32 process
// exit code (0 on success, 2 on CLI usage error, 1 on RPC or authorization failure).
func RunOrchSubcommand(args []string, env []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}

	cleanedArgs, asJSON := extractOrchGlobalJSONFlag(args)
	if len(cleanedArgs) == 0 || isOrchHelpArg(cleanedArgs[0]) {
		printOrchUsage(stdout)
		return 0
	}

	action := strings.ToLower(strings.TrimSpace(cleanedArgs[0]))
	subArgs := cleanedArgs[1:]
	if len(subArgs) == 1 && isOrchHelpArg(subArgs[0]) {
		printOrchSubcommandHelp(stdout, action)
		return 0
	}

	envMap := parseEnvSliceMap(env)
	req := OrchRPCRequest{
		Action:           action,
		CrewID:           envMap[OrchEnvCrewID],
		CallerDispatchID: envMap[OrchEnvDispatchID],
		CallerRole:       envMap[OrchEnvRole],
	}
	if err := parseOrchActionFlags(action, subArgs, &req); err != nil {
		fmt.Fprintf(stderr, "orch %s error: %v\n", action, err)
		return 2
	}

	resp, err := CallOrchRPC(context.Background(), envMap[OrchEnvURL], envMap[OrchEnvToken], req)
	if err != nil {
		if asJSON {
			_ = writeOrchJSON(stdout, OrchRPCResponse{OK: false, Action: action, Error: err.Error()})
		} else {
			fmt.Fprintf(stderr, "orch %s failed: %v\n", action, err)
		}
		return 1
	}
	if resp.Action == "" {
		resp.Action = action
	}
	if asJSON {
		_ = writeOrchJSON(stdout, resp)
		if !resp.OK {
			return 1
		}
		return 0
	}
	if !resp.OK {
		errText := strings.TrimSpace(resp.Error)
		if errText == "" {
			errText = strings.TrimSpace(resp.Message)
		}
		if errText == "" {
			errText = "request rejected by Crew host"
		}
		fmt.Fprintf(stderr, "orch %s failed: %s\n", action, errText)
		return 1
	}
	renderOrchHumanOutput(stdout, action, resp)
	return 0
}

func extractOrchGlobalJSONFlag(args []string) ([]string, bool) {
	out := make([]string, 0, len(args))
	asJSON := false
	for _, a := range args {
		trimmed := strings.TrimSpace(a)
		if trimmed == "--json" || trimmed == "-json" {
			asJSON = true
			continue
		}
		out = append(out, a)
	}
	return out, asJSON
}

func isOrchHelpArg(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "-h", "--help", "help":
		return true
	default:
		return false
	}
}

func parseEnvSliceMap(env []string) map[string]string {
	out := make(map[string]string, 8)
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if canonical, allowed := allowedOrchEnvKeys[strings.ToUpper(strings.TrimSpace(k))]; allowed {
			out[canonical] = strings.TrimSpace(v)
		}
	}
	return out
}

func parseOrchActionFlags(action string, args []string, req *OrchRPCRequest) error {
	fs := flag.NewFlagSet("orch "+action, flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	switch action {
	case OrchActionStatus, OrchActionAgents, OrchActionInbox:
		return fs.Parse(args)

	case OrchActionTaskCreate:
		title := fs.String("title", "", "task title")
		spec := fs.String("spec", "", "task specification")
		specFile := fs.String("spec-file", "", "path to task specification file")
		deps := fs.String("deps", "", "comma-separated dependency task IDs")
		agent := fs.String("agent", "", "preferred agent ID")
		role := fs.String("role", "", "worker role")
		if err := fs.Parse(args); err != nil {
			return err
		}
		resolvedSpec, err := resolveInlineOrFileText(*spec, *specFile)
		if err != nil {
			return err
		}
		if strings.TrimSpace(*title) == "" {
			return errors.New("--title is required")
		}
		req.Title = strings.TrimSpace(*title)
		req.Spec = resolvedSpec
		req.Deps = splitCSVTokens(*deps)
		req.AgentID = strings.TrimSpace(*agent)
		req.Role = strings.TrimSpace(*role)
		return nil

	case OrchActionTaskList:
		ready := fs.Bool("ready", false, "only ready tasks")
		if err := fs.Parse(args); err != nil {
			return err
		}
		req.ReadyOnly = *ready
		return nil

	case OrchActionTaskUpdate:
		id := fs.String("id", "", "task ID")
		status := fs.String("status", "", "new task status")
		result := fs.String("result", "", "task result summary")
		resultFile := fs.String("result-file", "", "path to result summary file")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if strings.TrimSpace(*id) == "" {
			return errors.New("--id is required")
		}
		resText, err := resolveInlineOrFileText(*result, *resultFile)
		if err != nil {
			return err
		}
		if strings.TrimSpace(*status) != "" && !protocol.IsValidAgentCrewTaskStatus(*status) {
			return fmt.Errorf("invalid task --status %q", *status)
		}
		req.TaskID = strings.TrimSpace(*id)
		req.Status = strings.ToLower(strings.TrimSpace(*status))
		req.Result = resText
		return nil

	case OrchActionWorkerStart:
		task := fs.String("task", "", "task ID")
		agent := fs.String("agent", "", "agent ID")
		model := fs.String("model", "", "model ID")
		wt := fs.String("worktree", protocol.AgentCrewWorktreeNewChild, "new-child|current|integration")
		label := fs.String("label", "", "worker display label")
		keepOpen := fs.Bool("keep-open", false, "keep worker dormant after turn")
		retryOf := fs.String("retry-of", "", "prior failed dispatch ID")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if strings.TrimSpace(*task) == "" {
			return errors.New("--task is required")
		}
		wtMode, err := normalizeOrchWorktreeMode(*wt)
		if err != nil {
			return err
		}
		req.TaskID = strings.TrimSpace(*task)
		req.AgentID = strings.TrimSpace(*agent)
		req.Model = strings.TrimSpace(*model)
		req.WorktreeMode = wtMode
		req.Label = strings.TrimSpace(*label)
		req.KeepOpen = *keepOpen
		req.RetryOf = strings.TrimSpace(*retryOf)
		return nil

	case OrchActionFanout:
		planFile := fs.String("plan-file", "", "JSON plan file")
		tasks := fs.String("tasks", "", "comma-separated task IDs")
		agent := fs.String("agent", "", "default agent ID")
		model := fs.String("model", "", "default model ID")
		wt := fs.String("worktree", protocol.AgentCrewWorktreeNewChild, "default worktree mode")
		keepOpen := fs.Bool("keep-open", false, "keep workers open")
		if err := fs.Parse(args); err != nil {
			return err
		}
		wtMode, err := normalizeOrchWorktreeMode(*wt)
		if err != nil {
			return err
		}
		req.AgentID = strings.TrimSpace(*agent)
		req.Model = strings.TrimSpace(*model)
		req.WorktreeMode = wtMode
		req.KeepOpen = *keepOpen
		req.TaskIDs = splitCSVTokens(*tasks)
		if strings.TrimSpace(*planFile) != "" {
			items, pErr := loadOrchFanoutPlanFile(*planFile)
			if pErr != nil {
				return pErr
			}
			req.Plan = items
		}
		if len(req.Plan) == 0 && len(req.TaskIDs) == 0 {
			return errors.New("fanout requires --plan-file <json> or --tasks t1,t2,...")
		}
		return nil

	case OrchActionSend:
		to := fs.String("to", "", "dispatch_id|@all|@idle")
		body := fs.String("body", "", "message text")
		bodyFile := fs.String("body-file", "", "message text file")
		interrupt := fs.Bool("interrupt", false, "interrupt in-flight turn")
		if err := fs.Parse(args); err != nil {
			return err
		}
		resolvedBody, err := resolveInlineOrFileText(*body, *bodyFile)
		if err != nil {
			return err
		}
		if strings.TrimSpace(*to) == "" || strings.TrimSpace(resolvedBody) == "" {
			return errors.New("send requires --to and --body/--body-file")
		}
		req.To = strings.TrimSpace(*to)
		req.Body = resolvedBody
		req.Interrupt = *interrupt
		return nil

	case OrchActionReply:
		id := fs.String("id", "", "gate or mail ID")
		body := fs.String("body", "", "reply text")
		bodyFile := fs.String("body-file", "", "reply text file")
		if err := fs.Parse(args); err != nil {
			return err
		}
		resolvedBody, err := resolveInlineOrFileText(*body, *bodyFile)
		if err != nil {
			return err
		}
		if strings.TrimSpace(*id) == "" || strings.TrimSpace(resolvedBody) == "" {
			return errors.New("reply requires --id and --body/--body-file")
		}
		req.ReplyToID = strings.TrimSpace(*id)
		req.Body = resolvedBody
		return nil

	case OrchActionWorkerRead, OrchActionWorkerStop, OrchActionWorkerRelease:
		dispatch := fs.String("dispatch", "", "worker dispatch ID")
		limit := fs.Int("limit", 0, "optional line limit")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if strings.TrimSpace(*dispatch) == "" {
			return errors.New("--dispatch is required")
		}
		req.DispatchID = strings.TrimSpace(*dispatch)
		req.Limit = *limit
		return nil

	case OrchActionMergeCheck, OrchActionMergeRun:
		wts := fs.String("worktrees", "", "comma-separated dispatch IDs or worktree paths")
		if err := fs.Parse(args); err != nil {
			return err
		}
		req.Worktrees = splitCSVTokens(*wts)
		return nil

	case OrchActionGateAskUser, OrchActionAsk:
		q := fs.String("question", "", "question text")
		qFile := fs.String("question-file", "", "question text file")
		opts := fs.String("options", "", "comma-separated choices")
		if err := fs.Parse(args); err != nil {
			return err
		}
		qText, err := resolveInlineOrFileText(*q, *qFile)
		if err != nil {
			return err
		}
		if strings.TrimSpace(qText) == "" {
			return errors.New("--question (or --question-file) is required")
		}
		req.Question = strings.TrimSpace(qText)
		req.Options = splitCSVTokens(*opts)
		return nil

	case OrchActionFinish:
		sum := fs.String("summary", "", "final summary")
		sumFile := fs.String("summary-file", "", "final summary file")
		if err := fs.Parse(args); err != nil {
			return err
		}
		resolved, err := resolveInlineOrFileText(*sum, *sumFile)
		if err != nil {
			return err
		}
		if strings.TrimSpace(resolved) == "" {
			return errors.New("finish requires --summary or --summary-file")
		}
		req.Summary = resolved
		return nil

	case OrchActionNote:
		textFlag := fs.String("text", "", "progress note (<= 500 chars)")
		if err := fs.Parse(args); err != nil {
			return err
		}
		note := strings.TrimSpace(*textFlag)
		if note == "" && fs.NArg() > 0 {
			note = strings.TrimSpace(strings.Join(fs.Args(), " "))
		}
		if note == "" {
			return errors.New("note requires <text> or --text")
		}
		if utf8.RuneCountInString(note) > OrchMaxNoteRunes {
			return fmt.Errorf("note exceeds %d characters", OrchMaxNoteRunes)
		}
		req.Text = note
		return nil

	case OrchActionDone:
		outcome := fs.String("outcome", protocol.AgentCrewOutcomeSucceeded, "succeeded|failed")
		sum := fs.String("summary", "", "completion summary")
		sumFile := fs.String("summary-file", "", "completion summary file")
		if err := fs.Parse(args); err != nil {
			return err
		}
		normOut := strings.ToLower(strings.TrimSpace(*outcome))
		if normOut != protocol.AgentCrewOutcomeSucceeded && normOut != protocol.AgentCrewOutcomeFailed {
			return fmt.Errorf("--outcome must be %q or %q", protocol.AgentCrewOutcomeSucceeded, protocol.AgentCrewOutcomeFailed)
		}
		resolved, err := resolveInlineOrFileText(*sum, *sumFile)
		if err != nil {
			return err
		}
		req.Outcome = normOut
		req.Summary = resolved
		return nil

	default:
		return fmt.Errorf("unknown orch subcommand %q (run `orch --help`)", action)
	}
}

func normalizeOrchWorktreeMode(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return protocol.AgentCrewWorktreeNewChild, nil
	}
	switch v {
	case protocol.AgentCrewWorktreeNewChild, protocol.AgentCrewWorktreeCurrent, protocol.AgentCrewWorktreeIntegration:
		return v, nil
	default:
		return "", fmt.Errorf("--worktree must be new-child, current, or integration (got %q)", raw)
	}
}

func resolveInlineOrFileText(inline, filePath string) (string, error) {
	if strings.TrimSpace(filePath) != "" {
		raw, err := readSafeRegularFileBounded(filePath, orchMaxFileInputBytes)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", filePath, err)
		}
		return strings.TrimSpace(string(raw)), nil
	}
	return strings.TrimSpace(inline), nil
}

func loadOrchFanoutPlanFile(filePath string) ([]OrchFanoutItem, error) {
	raw, err := readSafeRegularFileBounded(filePath, orchMaxFileInputBytes)
	if err != nil {
		return nil, fmt.Errorf("read --plan-file: %w", err)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, errors.New("--plan-file is empty")
	}
	var items []OrchFanoutItem
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
			return nil, fmt.Errorf("parse --plan-file JSON array: %w", err)
		}
	} else {
		var wrapper struct {
			Plan    []OrchFanoutItem `json:"plan"`
			Tasks   []OrchFanoutItem `json:"tasks"`
			Workers []OrchFanoutItem `json:"workers"`
		}
		if err := json.Unmarshal([]byte(trimmed), &wrapper); err != nil {
			return nil, fmt.Errorf("parse --plan-file JSON object: %w", err)
		}
		switch {
		case len(wrapper.Plan) > 0:
			items = wrapper.Plan
		case len(wrapper.Workers) > 0:
			items = wrapper.Workers
		default:
			items = wrapper.Tasks
		}
	}
	for i := range items {
		mode, mErr := normalizeOrchWorktreeMode(items[i].WorktreeMode)
		if mErr != nil {
			return nil, mErr
		}
		items[i].WorktreeMode = mode
	}
	return items, nil
}

func splitCSVTokens(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func writeOrchJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
