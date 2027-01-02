package agentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	OrchEnvBin        = "DESKPEER_ORCH_BIN"
	OrchEnvURL        = "DESKPEER_ORCH_URL"
	OrchEnvToken      = "DESKPEER_ORCH_TOKEN"
	OrchEnvCrewID     = "DESKPEER_ORCH_CREW_ID"
	OrchEnvDispatchID = "DESKPEER_ORCH_DISPATCH_ID"
	OrchEnvRole       = "DESKPEER_ORCH_ROLE"
)

const (
	OrchActionStatus        = "status"
	OrchActionAgents        = "agents"
	OrchActionTaskCreate    = "task-create"
	OrchActionTaskList      = "task-list"
	OrchActionTaskUpdate    = "task-update"
	OrchActionWorkerStart   = "worker-start"
	OrchActionFanout        = "fanout"
	OrchActionSend          = "send"
	OrchActionReply         = "reply"
	OrchActionWorkerRead    = "worker-read"
	OrchActionWorkerStop    = "worker-stop"
	OrchActionWorkerRelease = "worker-release"
	OrchActionMergeCheck    = "merge-check"
	OrchActionMergeRun      = "merge-run"
	OrchActionGateAskUser   = "gate-ask-user"
	OrchActionFinish        = "finish"

	OrchActionNote  = "note"
	OrchActionAsk   = "ask"
	OrchActionDone  = "done"
	OrchActionInbox = "inbox"
)

const (
	OrchMaxNoteRunes       = 500
	orchMaxFileInputBytes  = 256 * 1024
	orchMaxRPCResponseSize = 4 * 1024 * 1024
	defaultOrchHTTPTimeout = 30 * time.Second
)

var allowedOrchEnvKeys = map[string]string{
	"DESKPEER_ORCH_BIN":         OrchEnvBin,
	"DESKPEER_ORCH_URL":         OrchEnvURL,
	"DESKPEER_ORCH_TOKEN":       OrchEnvToken,
	"DESKPEER_ORCH_CREW_ID":     OrchEnvCrewID,
	"DESKPEER_ORCH_DISPATCH_ID": OrchEnvDispatchID,
	"DESKPEER_ORCH_ROLE":        OrchEnvRole,
}

// IsAllowedOrchEnvKey reports whether key is one of the strictly allowlisted
// DESKPEER_ORCH_* child environment variables.
func IsAllowedOrchEnvKey(key string) bool {
	_, ok := allowedOrchEnvKeys[strings.ToUpper(strings.TrimSpace(key))]
	return ok
}

// SanitizeOrchEnvMap filters raw down to only the 6 allowlisted DESKPEER_ORCH_*
// variables and strips any control characters (NUL, CR, LF).
func SanitizeOrchEnvMap(raw map[string]string) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]string
	for k, v := range raw {
		canonical, ok := allowedOrchEnvKeys[strings.ToUpper(strings.TrimSpace(k))]
		if !ok {
			continue
		}
		if strings.ContainsAny(v, "\x00\r\n") {
			continue
		}
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			continue
		}
		if out == nil {
			out = make(map[string]string, len(raw))
		}
		out[canonical] = trimmed
	}
	return out
}

func applyOrchEnvOverlay(raw map[string]string) func([]string) []string {
	clean := SanitizeOrchEnvMap(raw)
	if len(clean) == 0 {
		return nil
	}
	keys := make([]string, 0, len(clean))
	for k := range clean {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return func(base []string) []string {
		out := make([]string, 0, len(base)+len(keys))
		for _, kv := range base {
			k, _, ok := strings.Cut(kv, "=")
			if !ok {
				continue
			}
			if _, replace := clean[strings.ToUpper(strings.TrimSpace(k))]; replace {
				continue
			}
			out = append(out, kv)
		}
		for _, k := range keys {
			out = append(out, k+"="+clean[k])
		}
		return out
	}
}

// OrchFanoutItem describes one parallel task + worker dispatch entry in
// `orch fanout --plan-file <json>`.
type OrchFanoutItem struct {
	TaskID       string   `json:"task_id,omitempty"`
	Title        string   `json:"title,omitempty"`
	Spec         string   `json:"spec,omitempty"`
	Deps         []string `json:"deps,omitempty"`
	AgentID      string   `json:"agent_id,omitempty"`
	Model        string   `json:"model,omitempty"`
	Role         string   `json:"role,omitempty"`
	WorktreeMode string   `json:"worktree_mode,omitempty"`
	Label        string   `json:"label,omitempty"`
	KeepOpen     bool     `json:"keep_open,omitempty"`
}

// UnmarshalJSON accepts both canonical field names (`task_id`, `agent_id`,
// `worktree_mode`) and common shorthand aliases (`task`, `agent`, `worktree`)
// produced by LLM coordinators.
func (f *OrchFanoutItem) UnmarshalJSON(data []byte) error {
	type plain OrchFanoutItem
	var aux struct {
		plain
		TaskAlias     string `json:"task"`
		AgentAlias    string `json:"agent"`
		WorktreeAlias string `json:"worktree"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*f = OrchFanoutItem(aux.plain)
	if strings.TrimSpace(f.TaskID) == "" && strings.TrimSpace(aux.TaskAlias) != "" {
		f.TaskID = strings.TrimSpace(aux.TaskAlias)
	}
	if strings.TrimSpace(f.AgentID) == "" && strings.TrimSpace(aux.AgentAlias) != "" {
		f.AgentID = strings.TrimSpace(aux.AgentAlias)
	}
	if strings.TrimSpace(f.WorktreeMode) == "" && strings.TrimSpace(aux.WorktreeAlias) != "" {
		f.WorktreeMode = strings.TrimSpace(aux.WorktreeAlias)
	}
	return nil
}

// OrchMailItem represents one inbox message, worker question, reply, or user
// steer message delivered via `orch inbox` or Coordinator wakeup.
type OrchMailItem struct {
	ID        string   `json:"id"`
	From      string   `json:"from,omitempty"`
	To        string   `json:"to,omitempty"`
	Kind      string   `json:"kind,omitempty"`
	Body      string   `json:"body,omitempty"`
	Options   []string `json:"options,omitempty"`
	Interrupt bool     `json:"interrupt,omitempty"`
	CreatedAt int64    `json:"created_at,omitempty"`
}

// OrchRPCRequest is the JSON request body posted by `deskpeer-agent orch` to
// the host's loopback Crew RPC endpoint (`DESKPEER_ORCH_URL`).
type OrchRPCRequest struct {
	Action           string           `json:"action"`
	CrewID           string           `json:"crew_id,omitempty"`
	CallerDispatchID string           `json:"caller_dispatch_id,omitempty"`
	CallerRole       string           `json:"caller_role,omitempty"`
	TaskID           string           `json:"task_id,omitempty"`
	TaskIDs          []string         `json:"task_ids,omitempty"`
	Title            string           `json:"title,omitempty"`
	Spec             string           `json:"spec,omitempty"`
	Deps             []string         `json:"deps,omitempty"`
	AgentID          string           `json:"agent_id,omitempty"`
	Model            string           `json:"model,omitempty"`
	Role             string           `json:"role,omitempty"`
	Status           string           `json:"status,omitempty"`
	Result           string           `json:"result,omitempty"`
	ReadyOnly        bool             `json:"ready_only,omitempty"`
	DispatchID       string           `json:"dispatch_id,omitempty"`
	WorktreeMode     string           `json:"worktree_mode,omitempty"`
	Label            string           `json:"label,omitempty"`
	KeepOpen         bool             `json:"keep_open,omitempty"`
	RetryOf          string           `json:"retry_of,omitempty"`
	Plan             []OrchFanoutItem `json:"plan,omitempty"`
	To               string           `json:"to,omitempty"`
	ReplyToID        string           `json:"reply_to_id,omitempty"`
	Body             string           `json:"body,omitempty"`
	Interrupt        bool             `json:"interrupt,omitempty"`
	Worktrees        []string         `json:"worktrees,omitempty"`
	Question         string           `json:"question,omitempty"`
	Options          []string         `json:"options,omitempty"`
	Text             string           `json:"text,omitempty"`
	Outcome          string           `json:"outcome,omitempty"`
	Summary          string           `json:"summary,omitempty"`
	Limit            int              `json:"limit,omitempty"`
}

// OrchRPCResponse is the JSON response returned by the host's loopback Crew RPC
// server to `deskpeer-agent orch`.
type OrchRPCResponse struct {
	OK          bool                          `json:"ok"`
	Action      string                        `json:"action,omitempty"`
	Message     string                        `json:"message,omitempty"`
	Error       string                        `json:"error,omitempty"`
	ErrorCode   string                        `json:"error_code,omitempty"`
	Crew        *protocol.AgentCrewRunSummary `json:"crew,omitempty"`
	Agents      []protocol.AgentDescriptor    `json:"agents,omitempty"`
	Task        *protocol.AgentCrewTask       `json:"task,omitempty"`
	Tasks       []protocol.AgentCrewTask      `json:"tasks,omitempty"`
	Worker      *protocol.AgentCrewWorker     `json:"worker,omitempty"`
	Workers     []protocol.AgentCrewWorker    `json:"workers,omitempty"`
	Gate        *protocol.AgentCrewGate       `json:"gate,omitempty"`
	MergeReport *WorktreeMergeReport          `json:"merge_report,omitempty"`
	Transcript  string                        `json:"transcript,omitempty"`
	Inbox       []OrchMailItem                `json:"inbox,omitempty"`
	ReplyID     string                        `json:"reply_id,omitempty"`
}

// ValidateOrchLoopbackURL enforces that rawURL is an explicit HTTP numeric
// loopback endpoint (`http://127.0.0.1:<port>/...`), refusing external hosts,
// DNS hostnames (`localhost`), userinfo tricks, non-HTTP schemes, and 0.0.0.0.
func ValidateOrchLoopbackURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("DESKPEER_ORCH_URL is not set")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid DESKPEER_ORCH_URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return nil, fmt.Errorf("refusing non-http DESKPEER_ORCH_URL scheme %q", u.Scheme)
	}
	if u.User != nil {
		return nil, errors.New("refusing DESKPEER_ORCH_URL with userinfo")
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		return nil, errors.New("DESKPEER_ORCH_URL requires explicit loopback IP and port")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return nil, errors.New("DESKPEER_ORCH_URL port is out of range")
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("refusing non-loopback DESKPEER_ORCH_URL host %q", host)
	}
	return u, nil
}

// CallOrchRPC posts req to the validated 127.0.0.1 loopback Crew RPC endpoint
// with Bearer authentication, bypassing all environment HTTP proxies and
// refusing redirects so DESKPEER_ORCH_TOKEN can never leak off loopback.
func CallOrchRPC(ctx context.Context, rawURL, token string, req OrchRPCRequest) (OrchRPCResponse, error) {
	u, err := ValidateOrchLoopbackURL(rawURL)
	if err != nil {
		return OrchRPCResponse{}, err
	}
	cleanTok := strings.TrimSpace(token)
	if cleanTok == "" || strings.ContainsAny(cleanTok, "\x00\r\n") {
		return OrchRPCResponse{}, errors.New("DESKPEER_ORCH_TOKEN is missing or invalid")
	}
	bodyBytes, err := json.Marshal(req)
	if err != nil {
		return OrchRPCResponse{}, err
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), defaultOrchHTTPTimeout)
		defer cancel()
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(bodyBytes))
	if err != nil {
		return OrchRPCResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+cleanTok)

	client := &http.Client{
		Timeout: defaultOrchHTTPTimeout,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	httpResp, err := client.Do(httpReq)
	if err != nil {
		return OrchRPCResponse{}, fmt.Errorf("orch loopback RPC failed: %w", err)
	}
	defer httpResp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(httpResp.Body, orchMaxRPCResponseSize+1))
	if err != nil {
		return OrchRPCResponse{}, fmt.Errorf("read orch RPC response: %w", err)
	}
	if len(respBytes) > orchMaxRPCResponseSize {
		return OrchRPCResponse{}, errors.New("orch RPC response exceeded maximum size")
	}
	var out OrchRPCResponse
	if len(bytes.TrimSpace(respBytes)) > 0 {
		if jErr := json.Unmarshal(respBytes, &out); jErr != nil {
			if httpResp.StatusCode >= 400 {
				return OrchRPCResponse{}, fmt.Errorf("orch RPC HTTP %d: %s", httpResp.StatusCode, strings.TrimSpace(string(respBytes)))
			}
			return OrchRPCResponse{}, fmt.Errorf("decode orch RPC response: %w", jErr)
		}
	}
	if httpResp.StatusCode >= 400 && out.Error == "" {
		out.OK = false
		out.Error = fmt.Sprintf("orch RPC HTTP %d", httpResp.StatusCode)
	}
	return out, nil
}
