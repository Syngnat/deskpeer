package agentcli

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const DefaultApprovalTimeout = 5 * time.Minute

var (
	ErrApprovalDenied   = errors.New("action denied by user approval policy")
	ErrApprovalTimeout  = errors.New("approval request timed out")
	ErrApprovalNotFound = errors.New("pending approval request not found")
)

type highRiskRule struct {
	reason  string
	title   string
	risk    string
	markers []string
}

var highRiskRules = []highRiskRule{
	{
		reason:  "force_push",
		title:   "Force push or history rewrite",
		risk:    protocol.AgentRiskHigh,
		markers: []string{"git push --force", "git push -f", "push --force-with-lease"},
	},
	{
		reason:  "hard_reset",
		title:   "Destructive Git reset or clean",
		risk:    protocol.AgentRiskHigh,
		markers: []string{"git reset --hard", "git clean -fd", "git clean -fdx", "git checkout -- ."},
	},
	{
		reason:  "destructive_delete",
		title:   "Recursive or root-level deletion",
		risk:    protocol.AgentRiskHigh,
		markers: []string{"rm -rf", "rm -fr", "rmdir /s", "del /f /s", "remove-item -recurse -force"},
	},
	{
		reason:  "privileged_exec",
		title:   "Privileged or system-level command",
		risk:    protocol.AgentRiskHigh,
		markers: []string{"sudo ", "mkfs", "dd if=", "shutdown", "reboot", "launchctl ", "systemctl ", "reg add ", "reg delete "},
	},
	{
		reason:  "network_pipe_exec",
		title:   "Remote script pipe execution",
		risk:    protocol.AgentRiskHigh,
		markers: []string{"curl | sh", "curl | bash", "wget | sh", "| bash", "| sh"},
	},
}

// EvaluateRunApproval checks whether an Agent CLI run requires interactive
// user approval under the given Graded Shield policy before spawning.
func EvaluateRunApproval(approvalPolicy, mode, prompt string) (*protocol.AgentApprovalRequest, bool) {
	policy := protocol.NormalizeAgentApprovalPolicy(approvalPolicy)
	normMode := strings.ToLower(strings.TrimSpace(mode))
	isReadOnly := normMode == "plan" || normMode == "read-only"

	if IsFullAccessAgentMode(normMode) && policy != protocol.AgentApprovalPolicyStrict {
		return nil, false
	}

	if rule, matched := matchPromptHighRiskRunCommand(prompt); matched {
		return &protocol.AgentApprovalRequest{
			ID:     protocol.NewID(),
			Action: "agent_run",
			Title:  rule.title,
			Detail: truncateUTF8(strings.TrimSpace(prompt), 360),
			Risk:   rule.risk,
			Reason: rule.reason,
		}, true
	}

	if policy == protocol.AgentApprovalPolicyStrict && !isReadOnly {
		return &protocol.AgentApprovalRequest{
			ID:     protocol.NewID(),
			Action: "agent_run",
			Title:  "Strict policy: confirm mutating Agent run",
			Detail: truncateUTF8(strings.TrimSpace(prompt), 360),
			Risk:   protocol.AgentRiskMedium,
			Reason: "strict_policy_mutating_run",
		}, true
	}

	return nil, false
}

// EvaluateRunApprovalForAgent behaves like EvaluateRunApproval while avoiding
// redundant pre-spawn prompts on natural-language multi-line chats when the
// selected adapter enforces live mid-turn interactive CLI tool permission gates.
func EvaluateRunApprovalForAgent(req StreamRunRequest, approvalPolicy string) (*protocol.AgentApprovalRequest, bool) {
	policy := protocol.NormalizeAgentApprovalPolicy(approvalPolicy)
	if shouldUseInteractiveStream(req) && req.OnApproval != nil && policy != protocol.AgentApprovalPolicyStrict {
		trimmed := strings.TrimSpace(req.Prompt)
		// Only gate pre-spawn if the entire single-line prompt is itself a direct
		// high-risk command; otherwise defer to the adapter's exact mid-turn tool gate.
		if strings.Contains(trimmed, "\n") || strings.Contains(trimmed, "?") {
			return nil, false
		}
	}
	return EvaluateRunApproval(approvalPolicy, req.Mode, req.Prompt)
}

// IsAutoApproveAgentMode reports whether mode auto-approves routine tool
// permission requests ("approve-for-me", "full-access", or legacy equivalents).
func IsAutoApproveAgentMode(mode string) bool {
	if IsFullAccessAgentMode(mode) {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ModeApproveForMe, "full-auto", "auto", "dontask":
		return true
	default:
		return false
	}
}

// ShouldAutoApproveInteractiveRequest reports whether a mid-turn interactive
// CLI permission prompt should be auto-approved without blocking the user.
//   - "full-access" auto-approves all cli_permission prompts unless strict host
//     shield is explicitly enabled for high-risk commands.
//   - "approve-for-me" auto-approves low/medium cli_permission prompts while
//     still prompting on detected high-risk operations.
//   - "ask" always prompts the user.
func ShouldAutoApproveInteractiveRequest(mode, approvalPolicy string, req protocol.AgentApprovalRequest) bool {
	if !strings.EqualFold(strings.TrimSpace(req.Action), "cli_permission") {
		return false
	}
	policy := protocol.NormalizeAgentApprovalPolicy(approvalPolicy)
	isHigh := strings.EqualFold(strings.TrimSpace(req.Risk), protocol.AgentRiskHigh)
	if IsFullAccessAgentMode(mode) {
		if isHigh && policy == protocol.AgentApprovalPolicyStrict {
			return false
		}
		return true
	}
	if isHigh {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(mode), ModeAsk) {
		return false
	}
	if IsAutoApproveAgentMode(mode) {
		return policy != protocol.AgentApprovalPolicyStrict
	}
	return policy == protocol.AgentApprovalPolicySafeAuto
}

// SelectAutoApproveOption chooses the least-persistent non-deny option
// (preferring allow_once so permanent CLI rules are never silently persisted).
func SelectAutoApproveOption(req protocol.AgentApprovalRequest) (decision, optionID string) {
	for _, opt := range req.Options {
		if strings.EqualFold(strings.TrimSpace(opt.Decision), protocol.AgentApprovalAllowOnce) {
			return protocol.AgentApprovalAllowOnce, strings.TrimSpace(opt.ID)
		}
	}
	for _, opt := range req.Options {
		dec := strings.ToLower(strings.TrimSpace(opt.Decision))
		if dec != "" && dec != protocol.AgentApprovalDeny {
			return dec, strings.TrimSpace(opt.ID)
		}
	}
	return protocol.AgentApprovalAllowOnce, ""
}

type pendingApproval struct {
	req      protocol.AgentApprovalRequest
	resultCh chan approvalDecisionResult
}

type approvalDecisionResult struct {
	decision string
	optionID string
}

// ApprovalBroker coordinates interactive Graded Shield approval requests
// across a live session or background task, supporting allow_once, allow_session,
// deny, cancellation, and bounded timeouts.
type ApprovalBroker struct {
	mu             sync.Mutex
	pending        map[string]*pendingApproval
	sessionAllowMu *sync.Mutex
	sessionAllow   map[string]bool
	timeout        time.Duration
}

// NewApprovalBroker creates an ApprovalBroker with DefaultApprovalTimeout.
func NewApprovalBroker() *ApprovalBroker {
	return NewApprovalBrokerWithSessionAllow(nil, nil)
}

// NewApprovalBrokerWithSessionAllow creates an ApprovalBroker sharing a
// session-scoped allowlist map across multiple tasks in the same session.
func NewApprovalBrokerWithSessionAllow(mu *sync.Mutex, allow map[string]bool) *ApprovalBroker {
	if mu == nil {
		mu = &sync.Mutex{}
	}
	if allow == nil {
		allow = make(map[string]bool)
	}
	return &ApprovalBroker{
		pending:        make(map[string]*pendingApproval),
		sessionAllowMu: mu,
		sessionAllow:   allow,
		timeout:        DefaultApprovalTimeout,
	}
}

func approvalSessionKey(req protocol.AgentApprovalRequest) string {
	return strings.ToLower(strings.TrimSpace(req.Action)) + ":" + strings.ToLower(strings.TrimSpace(req.Reason))
}

// IsSessionAllowed reports whether an approval reason was already granted via
// allow_session in this session.
func (b *ApprovalBroker) IsSessionAllowed(req protocol.AgentApprovalRequest) bool {
	if b == nil {
		return false
	}
	key := approvalSessionKey(req)
	b.sessionAllowMu.Lock()
	defer b.sessionAllowMu.Unlock()
	return b.sessionAllow[key]
}

// Request blocks until the user resolves req via Resolve/ResolveOption, ctx is
// cancelled, or the approval timeout expires. onEmit is called immediately
// after registering the pending approval so the client receives approval_request.
func (b *ApprovalBroker) Request(
	ctx context.Context,
	req protocol.AgentApprovalRequest,
	onEmit func(protocol.AgentApprovalRequest),
) (string, error) {
	dec, _, err := b.RequestWithOption(ctx, req, onEmit)
	return dec, err
}

// RequestWithOption behaves like Request and additionally returns the CLI-native
// option_id selected by the user (when any). For CLI-originated mid-turn tool
// prompts (action != "agent_run"), DeskPeer does not auto-bypass via its coarse
// sessionAllow cache so the CLI's own fine-grained rule engine stays authoritative.
func (b *ApprovalBroker) RequestWithOption(
	ctx context.Context,
	req protocol.AgentApprovalRequest,
	onEmit func(protocol.AgentApprovalRequest),
) (string, string, error) {
	if b == nil {
		return protocol.AgentApprovalAllowOnce, "", nil
	}
	useSessionAllow := strings.EqualFold(strings.TrimSpace(req.Action), "agent_run")
	if useSessionAllow && b.IsSessionAllowed(req) {
		return protocol.AgentApprovalAllowSession, "", nil
	}
	if req.ID == "" {
		req.ID = protocol.NewID()
	}
	timeout := b.timeout
	if timeout <= 0 {
		timeout = DefaultApprovalTimeout
	}
	if req.ExpiresAt == 0 {
		req.ExpiresAt = time.Now().UTC().Add(timeout).Unix()
	}

	ch := make(chan approvalDecisionResult, 1)
	b.mu.Lock()
	b.pending[req.ID] = &pendingApproval{req: req, resultCh: ch}
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		delete(b.pending, req.ID)
		b.mu.Unlock()
	}()

	if onEmit != nil {
		onEmit(req)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return protocol.AgentApprovalDeny, "", ctx.Err()
	case <-timer.C:
		return protocol.AgentApprovalDeny, "", ErrApprovalTimeout
	case res := <-ch:
		if useSessionAllow && (res.decision == protocol.AgentApprovalAllowSession || res.decision == protocol.AgentApprovalAllowAlways) {
			b.sessionAllowMu.Lock()
			b.sessionAllow[approvalSessionKey(req)] = true
			b.sessionAllowMu.Unlock()
		}
		if res.decision == protocol.AgentApprovalDeny {
			return res.decision, res.optionID, ErrApprovalDenied
		}
		return res.decision, res.optionID, nil
	}
}

// Resolve delivers a user decision to a pending approval request.
func (b *ApprovalBroker) Resolve(approvalID, decision string) (protocol.AgentApprovalRequest, error) {
	return b.ResolveOption(approvalID, decision, "")
}

// ResolveOption delivers a user decision and optional CLI option_id to a
// pending approval request.
func (b *ApprovalBroker) ResolveOption(approvalID, decision, optionID string) (protocol.AgentApprovalRequest, error) {
	if b == nil {
		return protocol.AgentApprovalRequest{}, ErrApprovalNotFound
	}
	id := strings.TrimSpace(approvalID)
	dec := strings.ToLower(strings.TrimSpace(decision))
	optID := strings.TrimSpace(optionID)

	b.mu.Lock()
	pa, ok := b.pending[id]
	if !ok {
		b.mu.Unlock()
		return protocol.AgentApprovalRequest{}, ErrApprovalNotFound
	}
	if optID != "" && len(pa.req.Options) > 0 {
		for _, opt := range pa.req.Options {
			if opt.ID == optID && protocol.IsValidAgentApprovalDecision(opt.Decision) {
				dec = strings.ToLower(strings.TrimSpace(opt.Decision))
				break
			}
		}
	}
	if !protocol.IsValidAgentApprovalDecision(dec) {
		b.mu.Unlock()
		return protocol.AgentApprovalRequest{}, errors.New("invalid approval decision")
	}
	delete(b.pending, id)
	b.mu.Unlock()

	req := pa.req
	req.Decision = dec
	req.OptionID = optID
	select {
	case pa.resultCh <- approvalDecisionResult{decision: dec, optionID: optID}:
	default:
	}
	return req, nil
}
