package mcpsrv

import (
	"fmt"
	"strings"
)

// PromptArgument describes an input parameter for an MCP prompt template.
type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// PromptDefinition describes one MCP prompt exposed via prompts/list.
type PromptDefinition struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

func builtInPrompts() []PromptDefinition {
	return []PromptDefinition{
		{
			Name:        "cross_machine_qa",
			Description: "Build, test, and visually verify an app across a remote Windows/macOS/Linux machine using parallel jobs, UI tree/OCR checks, and screenshots.",
			Arguments: []PromptArgument{
				{Name: "device_name", Description: "Target remote machine name or device ID.", Required: true},
				{Name: "repo_path", Description: "Absolute repository path on the remote machine.", Required: true},
				{Name: "test_goal", Description: "What to build, run, or verify visually.", Required: true},
			},
		},
		{
			Name:        "gui_app_automation",
			Description: "Zero-guesswork desktop GUI automation workflow using virtual display isolation, native UI tree / OCR, semantic background ui_action, batch_actions, and wait_for.",
			Arguments: []PromptArgument{
				{Name: "device_name", Description: "Target remote machine name or device ID.", Required: true},
				{Name: "app_name", Description: "Window title or app name to automate.", Required: true},
				{Name: "task", Description: "Goal to accomplish inside the remote application.", Required: true},
			},
		},
		{
			Name:        "remote_db_tunnel",
			Description: "Open an end-to-end encrypted DeskPeer TCP port-forward tunnel to access a database, Redis, SSH, or internal web service on a remote machine.",
			Arguments: []PromptArgument{
				{Name: "device_name", Description: "Target remote machine name or device ID.", Required: true},
				{Name: "remote_port", Description: "Remote TCP port (e.g. 5432, 3306, 6379, 8080).", Required: true},
				{Name: "remote_host", Description: "Remote host address reachable from the peer (default 127.0.0.1)."},
				{Name: "purpose", Description: "What query or check to perform over the tunnel."},
			},
		},
		{
			Name:        "remote_support_readonly",
			Description: "Non-destructive remote troubleshooting workflow strictly using read-only observation tools (windows, UI tree, OCR, screenshots, file stat/search, audit timeline).",
			Arguments: []PromptArgument{
				{Name: "device_name", Description: "Target remote machine name or device ID.", Required: true},
				{Name: "symptom", Description: "User-reported problem or error to diagnose.", Required: true},
			},
		},
	}
}

func renderPrompt(name string, args map[string]string) (string, []map[string]any, error) {
	arg := func(key, fallback string) string {
		if v := strings.TrimSpace(args[key]); v != "" {
			return v
		}
		return fallback
	}

	switch strings.TrimSpace(name) {
	case "cross_machine_qa":
		dev := arg("device_name", "<target-device>")
		repo := arg("repo_path", "<repo-path>")
		goal := arg("test_goal", "build and verify the application")
		text := fmt.Sprintf(`Run a cross-machine QA verification on DeskPeer device %q in repo %q.
Goal: %s

Recommended workflow:
1. Call deskpeer_list_devices to confirm %q is online (use deskpeer_wake_device if offline).
2. Connect once with deskpeer_connect(device_name=%q, kind="omni").
3. Launch long builds/tests asynchronously with deskpeer_job_start(kind="shell_exec", device_name=%q, cwd=%q, ...) and poll via deskpeer_job_status(wait_ms=5000).
4. If verifying GUI behavior, inspect via deskpeer_list_windows -> deskpeer_ui_tree / deskpeer_ocr -> deskpeer_wait_for(mode="screen_stable", return_screenshot=true).
5. Report pass/fail evidence, exact error logs, and disconnect cleanly via deskpeer_disconnect.`, dev, repo, goal, dev, dev, dev, repo)
		return "Cross-Machine QA Workflow", []map[string]any{
			{"role": "user", "content": map[string]any{"type": "text", "text": text}},
		}, nil

	case "gui_app_automation":
		dev := arg("device_name", "<target-device>")
		app := arg("app_name", "<target-app>")
		task := arg("task", "complete the requested UI workflow")
		text := fmt.Sprintf(`Automate %q on DeskPeer device %q.
Task: %s

Zero-guesswork GUI automation rules:
1. Connect with deskpeer_connect(device_name=%q, kind="omni", virtual_display=true) when headless isolation is desired.
2. Inspect windows via deskpeer_list_windows; optionally move %q onto a dedicated monitor via deskpeer_move_window_to_monitor.
3. Inspect controls with deskpeer_ui_tree(window_query=%q); for canvas/non-accessible UI, use deskpeer_ocr.
4. Prefer background semantic deskpeer_ui_action (invoke/set_value/toggle/select) to avoid stealing the cursor; fall back to deskpeer_batch_actions when pixel clicks/hotkeys are required.
5. Wait for state transitions with deskpeer_wait_for(mode="ui_node"|"ocr_text"|"screen_stable") instead of blind sleep loops, and use deskpeer_screenshot(diff_only=true) to minimize token cost.
6. Respect host AI app guardrails (if blocked by policy_blocked, stop and ask the user).`, app, dev, task, dev, app, app)
		return "GUI App Automation Playbook", []map[string]any{
			{"role": "user", "content": map[string]any{"type": "text", "text": text}},
		}, nil

	case "remote_db_tunnel":
		dev := arg("device_name", "<target-device>")
		port := arg("remote_port", "5432")
		host := arg("remote_host", "127.0.0.1")
		purpose := arg("purpose", "inspect service health safely")
		text := fmt.Sprintf(`Set up an E2EE TCP tunnel to %s:%s via DeskPeer device %q.
Purpose: %s

Steps:
1. Call deskpeer_port_forward_start(device_name=%q, remote_host=%q, remote_port=%s, local_port=0).
2. Connect local tooling to the returned 127.0.0.1:<local_port> address.
3. Perform the requested task without printing passwords or secrets.
4. Close the tunnel via deskpeer_port_forward_stop and disconnect the session when finished.`, host, port, dev, purpose, dev, host, port)
		return "Encrypted Remote Service Tunnel", []map[string]any{
			{"role": "user", "content": map[string]any{"type": "text", "text": text}},
		}, nil

	case "remote_support_readonly":
		dev := arg("device_name", "<target-device>")
		symptom := arg("symptom", "diagnose the reported issue")
		text := fmt.Sprintf(`Diagnose %q on DeskPeer device %q in STRICT READ-ONLY mode.
Symptom: %s

Read-only rules:
1. Connect with deskpeer_connect(device_name=%q, kind="omni", view_only=true).
2. Use only read-only inspection tools: deskpeer_list_windows, deskpeer_ui_tree, deskpeer_ocr, deskpeer_screenshot (with diff_only/crop), deskpeer_files_list, deskpeer_files_stat, deskpeer_files_search, deskpeer_files_download, and deskpeer://audit.
3. Do NOT click, type, patch/delete files, or run mutating shell commands. Summarize root cause and propose safe next steps to the user.`, symptom, dev, symptom, dev)
		return "Read-Only Remote Diagnostics", []map[string]any{
			{"role": "user", "content": map[string]any{"type": "text", "text": text}},
		}, nil

	default:
		return "", nil, fmt.Errorf("unknown prompt: %s", name)
	}
}
