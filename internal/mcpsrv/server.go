package mcpsrv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

const (
	// DefaultProtocolVersion follows the MCP stdio specification supported by
	// Claude Code, Codex, Antigravity, Cursor, Gemini CLI, and OpenCode.
	DefaultProtocolVersion = "2024-11-05"
	maxJSONRPCLineBytes    = 8 << 20 // 8 MiB max incoming MCP request line
)

// ServerConfig controls DeskPeer MCP server runtime policy.
type ServerConfig struct {
	ServerURL     string
	ReadOnly      bool
	AllowDevices  []string
	AllowSelf     bool
	Version       string
	GuardrailPath string
	AuditPath     string
	Logger        *slog.Logger
}

// ToolContent represents a single MCP content item returned from tools/call.
type ToolContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// ToolResult is the MCP tools/call result envelope.
type ToolResult struct {
	Content []ToolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

// ToolDefinition describes one MCP tool exposed via tools/list.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ResourceDefinition describes one MCP resource exposed via resources/list.
type ResourceDefinition struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Backend abstracts the DeskPeer API + session operations so the JSON-RPC MCP
// server is 100% unit-testable without live network servers.
type Backend interface {
	ListDevices(ctx context.Context, onlineOnly bool, query string) ([]DeviceSummary, error)
	WakeDevice(ctx context.Context, deviceID, macAddress string) (map[string]any, error)
	ListSessions() []SessionSummary
	Connect(ctx context.Context, req ConnectRequest) (ConnectResponse, error)
	Disconnect(sessionID string) error
	Screenshot(ctx context.Context, req ScreenshotRequest) (ScreenshotResponse, error)
	SelectMonitor(ctx context.Context, sessionID string, monitorID int) (map[string]any, error)
	MouseMove(ctx context.Context, req MousePointRequest) error
	MouseClick(ctx context.Context, req MouseClickRequest) error
	MouseDrag(ctx context.Context, req MouseDragRequest) error
	MouseScroll(ctx context.Context, req MouseScrollRequest) error
	KeyboardType(ctx context.Context, req KeyboardTypeRequest) error
	KeyboardPress(ctx context.Context, req KeyboardPressRequest) error
	SystemAction(ctx context.Context, sessionID, action string) error
	ClipboardGet(ctx context.Context, sessionID string) (map[string]any, error)
	ClipboardSet(ctx context.Context, sessionID, text string) error
	ShellExec(ctx context.Context, req ShellExecRequest) (ShellExecResponse, error)
	FilesList(ctx context.Context, sessionID, path string) (map[string]any, error)
	FilesMkdir(ctx context.Context, sessionID, path string) error
	FilesDownload(ctx context.Context, req FilesDownloadRequest) (map[string]any, error)
	FilesUpload(ctx context.Context, req FilesUploadRequest) (map[string]any, error)
	AgentList(ctx context.Context, sessionID string) (map[string]any, error)
	AgentRun(ctx context.Context, req AgentRunRequest) (map[string]any, error)
	Close()
}

// Server implements the pure-Go JSON-RPC 2.0 MCP Server over stdio.
type Server struct {
	cfg     ServerConfig
	backend Backend
	log     *slog.Logger
	jobs    *jobManager

	writeMu sync.Mutex
	out     io.Writer

	inFlightMu sync.Mutex
	inFlight   map[string]context.CancelFunc
}

// NewServer creates an MCP server backed by the provided DeskPeer backend.
func NewServer(cfg ServerConfig, backend Backend) *Server {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = buildinfo.Version
	}
	return &Server{
		cfg:      cfg,
		backend:  backend,
		log:      logger,
		jobs:     newJobManager(),
		inFlight: make(map[string]context.CancelFunc),
	}
}

func (s *Server) ensureJobs() *jobManager {
	if s.jobs == nil {
		s.jobs = newJobManager()
	}
	return s.jobs
}

func (s *Server) effectiveGuardrailPath() string {
	if p := strings.TrimSpace(s.cfg.GuardrailPath); p != "" {
		return p
	}
	return hostsession.EffectiveMCPGuardrailPolicyPath()
}

func (s *Server) effectiveAuditPath() string {
	if p := strings.TrimSpace(s.cfg.AuditPath); p != "" {
		return p
	}
	return hostsession.EffectiveMCPAuditTimelinePath()
}

// Serve runs the JSON-RPC 2.0 stdio loop until stdin reaches EOF or ctx cancels.
// Stdout is strictly reserved for JSON-RPC frames; never log to stdout.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	s.out = out
	defer func() {
		s.cancelAllInFlight()
		if s.jobs != nil {
			s.jobs.cancelAll()
		}
		if s.backend != nil {
			s.backend.Close()
		}
	}()

	reader := bufio.NewReaderSize(in, 64*1024)
	var wg sync.WaitGroup
	defer wg.Wait()

	type lineItem struct {
		line []byte
		err  error
	}
	lines := make(chan lineItem, 8)
	go func() {
		defer close(lines)
		for {
			line, err := readBoundedLine(reader, maxJSONRPCLineBytes)
			if len(line) > 0 {
				lines <- lineItem{line: line}
			}
			if err != nil {
				lines <- lineItem{err: err}
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		case item, ok := <-lines:
			if !ok {
				return nil
			}
			if item.err != nil {
				if errors.Is(item.err, io.EOF) {
					return nil
				}
				s.log.Warn("mcp read error", "err", item.err)
				return item.err
			}
			raw := strings.TrimSpace(string(item.line))
			if raw == "" {
				continue
			}
			var req rpcRequest
			if err := json.Unmarshal([]byte(raw), &req); err != nil {
				s.sendError(json.RawMessage("null"), -32700, "Parse error: "+err.Error())
				continue
			}
			if req.Method == "" {
				if len(req.ID) > 0 {
					s.sendError(req.ID, -32600, "Invalid Request: method is required")
				}
				continue
			}
			// Handle notifications & cancellation inline, and dispatch tool/resource
			// requests concurrently so long-running agent/shell/connect calls do not
			// block ping, notifications/cancelled, or parallel tool calls.
			if len(req.ID) == 0 || string(req.ID) == "null" {
				s.handleNotification(req)
				continue
			}
			reqCopy := req
			wg.Add(1)
			go func() {
				defer wg.Done()
				s.handleRequest(ctx, reqCopy)
			}()
		}
	}
}

func readBoundedLine(r *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		part, isPrefix, err := r.ReadLine()
		if len(part) > 0 {
			if len(buf)+len(part) > limit {
				return nil, fmt.Errorf("json-rpc message exceeds %d bytes", limit)
			}
			buf = append(buf, part...)
		}
		if err != nil {
			return buf, err
		}
		if !isPrefix {
			return buf, nil
		}
	}
}

func normalizeRPCRequestID(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal([]byte(trimmed), &s); err == nil {
		return "s:" + s
	}
	var num json.Number
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&num); err == nil {
		return "n:" + num.String()
	}
	return trimmed
}

func (s *Server) handleNotification(req rpcRequest) {
	switch req.Method {
	case "notifications/initialized":
		s.log.Debug("mcp client initialized")
	case "notifications/cancelled":
		var params struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if err := json.Unmarshal(req.Params, &params); err == nil && len(params.RequestID) > 0 {
			key := normalizeRPCRequestID(params.RequestID)
			if key == "" {
				return
			}
			s.inFlightMu.Lock()
			cancel := s.inFlight[key]
			s.inFlightMu.Unlock()
			if cancel != nil {
				cancel()
			}
		}
	}
}

func (s *Server) cancelAllInFlight() {
	s.inFlightMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.inFlight))
	for _, fn := range s.inFlight {
		cancels = append(cancels, fn)
	}
	s.inFlight = make(map[string]context.CancelFunc)
	s.inFlightMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (s *Server) handleRequest(parent context.Context, req rpcRequest) {
	reqKey := normalizeRPCRequestID(req.ID)
	reqCtx, cancel := context.WithCancel(parent)
	if reqKey != "" {
		s.inFlightMu.Lock()
		s.inFlight[reqKey] = cancel
		s.inFlightMu.Unlock()
	}
	defer func() {
		cancel()
		if reqKey != "" {
			s.inFlightMu.Lock()
			delete(s.inFlight, reqKey)
			s.inFlightMu.Unlock()
		}
	}()

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		protoVer := DefaultProtocolVersion
		switch strings.TrimSpace(params.ProtocolVersion) {
		case "2024-11-05", "2025-03-26", "2025-06-18":
			protoVer = strings.TrimSpace(params.ProtocolVersion)
		}
		s.sendResult(req.ID, map[string]any{
			"protocolVersion": protoVer,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "deskpeer",
				"version": s.cfg.Version,
			},
			"instructions": "DeskPeer MCP Server gives you end-to-end encrypted remote desktop control (UI tree, host OCR, diff screenshots, smart wait_for, background semantic ui_action, virtual-display window routing, batched mouse/keyboard, clipboard), persistent interactive PTY shells, extended file operations (stat/search/move/patch/trash-safe delete), async background jobs, Android ADB host bridge control, TCP port forwarding, Wake-on-LAN, and cross-machine AI Agent delegation while honoring host AI app guardrails and audit logging.",
		})
	case "ping":
		s.sendResult(req.ID, map[string]any{})
	case "tools/list":
		s.sendResult(req.ID, map[string]any{
			"tools": s.toolDefinitions(),
		})
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			s.sendError(req.ID, -32602, "Invalid params: "+err.Error())
			return
		}
		res := s.callTool(reqCtx, strings.TrimSpace(params.Name), params.Arguments)
		s.sendResult(req.ID, res)
	case "prompts/list":
		s.sendResult(req.ID, map[string]any{
			"prompts": builtInPrompts(),
		})
	case "prompts/get":
		var params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			s.sendError(req.ID, -32602, "Invalid params: "+err.Error())
			return
		}
		desc, messages, err := renderPrompt(params.Name, params.Arguments)
		if err != nil {
			s.sendError(req.ID, -32602, err.Error())
			return
		}
		s.sendResult(req.ID, map[string]any{
			"description": desc,
			"messages":    messages,
		})
	case "resources/list":
		s.sendResult(req.ID, map[string]any{
			"resources": []ResourceDefinition{
				{
					URI:         "deskpeer://devices",
					Name:        "DeskPeer Devices",
					Description: "Live list of owned and external DeskPeer devices with online status and platform.",
					MimeType:    "application/json",
				},
				{
					URI:         "deskpeer://sessions",
					Name:        "Active MCP Sessions",
					Description: "Currently connected DeskPeer WebRTC remote sessions managed by this MCP server.",
					MimeType:    "application/json",
				},
				{
					URI:         "deskpeer://windows",
					Name:        "Active Remote Windows",
					Description: "Visible top-level windows across all currently connected desktop/omni sessions.",
					MimeType:    "application/json",
				},
				{
					URI:         "deskpeer://jobs",
					Name:        "Async Background Jobs",
					Description: "Running and recently finished asynchronous remote shell and AI Agent jobs.",
					MimeType:    "application/json",
				},
				{
					URI:         "deskpeer://audit",
					Name:        "AI Audit Timeline",
					Description: "Recent host-local AI MCP operation and guardrail block audit entries.",
					MimeType:    "application/json",
				},
				{
					URI:         "deskpeer://guardrails",
					Name:        "AI App Guardrail Policy",
					Description: "Current host-local AI app blacklist/whitelist and destructive filesystem guardrail settings.",
					MimeType:    "application/json",
				},
				{
					URI:         "deskpeer://skill",
					Name:        "DeskPeer Official Agent Skill",
					Description: "Best-practice workflow instructions for AI Computer Use, OCR, PTY Shell, Files, Jobs, Android ADB, and cross-machine AI Agent delegation.",
					MimeType:    "text/markdown",
				},
			},
		})
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			s.sendError(req.ID, -32602, "Invalid params: "+err.Error())
			return
		}
		s.handleReadResource(reqCtx, req.ID, strings.TrimSpace(params.URI))
	default:
		s.sendError(req.ID, -32601, fmt.Sprintf("Method not found: %s", req.Method))
	}
}

func (s *Server) handleReadResource(ctx context.Context, id json.RawMessage, uri string) {
	switch uri {
	case "deskpeer://skill":
		s.sendResult(id, map[string]any{
			"contents": []map[string]any{
				{
					"uri":      uri,
					"mimeType": "text/markdown",
					"text":     OfficialSkillMarkdown(),
				},
			},
		})
	case "deskpeer://sessions":
		data, _ := json.MarshalIndent(s.backend.ListSessions(), "", "  ")
		s.sendResult(id, map[string]any{
			"contents": []map[string]any{
				{
					"uri":      uri,
					"mimeType": "application/json",
					"text":     string(data),
				},
			},
		})
	case "deskpeer://devices":
		devs, err := s.backend.ListDevices(ctx, false, "")
		if err != nil {
			s.sendError(id, -32000, err.Error())
			return
		}
		data, _ := json.MarshalIndent(devs, "", "  ")
		s.sendResult(id, map[string]any{
			"contents": []map[string]any{
				{
					"uri":      uri,
					"mimeType": "application/json",
					"text":     string(data),
				},
			},
		})
	case "deskpeer://jobs":
		jobs := s.ensureJobs().list()
		data, _ := json.MarshalIndent(map[string]any{
			"count": len(jobs),
			"jobs":  jobs,
		}, "", "  ")
		s.sendResult(id, map[string]any{
			"contents": []map[string]any{
				{
					"uri":      uri,
					"mimeType": "application/json",
					"text":     string(data),
				},
			},
		})
	case "deskpeer://audit":
		entries, err := hostsession.LoadMCPAuditTimeline(s.effectiveAuditPath(), 50)
		if err != nil {
			s.sendError(id, -32000, err.Error())
			return
		}
		if entries == nil {
			entries = []hostsession.MCPAuditEntry{}
		}
		data, _ := json.MarshalIndent(map[string]any{
			"count":   len(entries),
			"entries": entries,
		}, "", "  ")
		s.sendResult(id, map[string]any{
			"contents": []map[string]any{
				{
					"uri":      uri,
					"mimeType": "application/json",
					"text":     string(data),
				},
			},
		})
	case "deskpeer://guardrails":
		pol, err := hostsession.LoadMCPGuardrailPolicy(s.effectiveGuardrailPath())
		if err != nil {
			s.sendError(id, -32000, err.Error())
			return
		}
		data, _ := json.MarshalIndent(pol, "", "  ")
		s.sendResult(id, map[string]any{
			"contents": []map[string]any{
				{
					"uri":      uri,
					"mimeType": "application/json",
					"text":     string(data),
				},
			},
		})
	case "deskpeer://windows":
		pb, _ := s.backend.(PowerBackend)
		sessions := s.backend.ListSessions()
		var snapshots []map[string]any
		for _, sess := range sessions {
			if sess.Kind != protocol.SessionKindDesktop && sess.Kind != SessionKindOmni {
				continue
			}
			item := map[string]any{
				"session_id":  sess.SessionID,
				"device_id":   sess.DeviceID,
				"device_name": sess.DeviceName,
			}
			if pb != nil {
				if wRes, wErr := pb.ListWindows(ctx, ListWindowsRequest{SessionID: sess.SessionID}); wErr == nil {
					item["count"] = wRes.Count
					item["windows"] = wRes.Windows
				} else {
					item["error"] = wErr.Error()
				}
			}
			snapshots = append(snapshots, item)
		}
		if snapshots == nil {
			snapshots = []map[string]any{}
		}
		data, _ := json.MarshalIndent(map[string]any{
			"sessions": snapshots,
		}, "", "  ")
		s.sendResult(id, map[string]any{
			"contents": []map[string]any{
				{
					"uri":      uri,
					"mimeType": "application/json",
					"text":     string(data),
				},
			},
		})
	default:
		s.sendError(id, -32002, "Unknown resource URI: "+uri)
	}
}

func (s *Server) sendResult(id json.RawMessage, result any) {
	s.writeResponse(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	})
}

func (s *Server) sendError(id json.RawMessage, code int, message string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	s.writeResponse(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error: &rpcError{
			Code:    code,
			Message: message,
		},
	})
}

func (s *Server) writeResponse(resp rpcResponse) {
	data, err := json.Marshal(resp)
	if err != nil {
		return
	}
	data = append(data, '\n')
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.out != nil {
		_, _ = s.out.Write(data)
	}
}

func toolError(msg string) ToolResult {
	return ToolResult{
		Content: []ToolContent{{Type: "text", Text: msg}},
		IsError: true,
	}
}

func toolJSON(v any) ToolResult {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return toolError("marshal result: " + err.Error())
	}
	return ToolResult{
		Content: []ToolContent{{Type: "text", Text: string(raw)}},
	}
}
