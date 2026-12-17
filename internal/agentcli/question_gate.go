package agentcli

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

var (
	ErrQuestionCancelled = errors.New("question cancelled by user")
	ErrQuestionTimeout   = errors.New("question request timed out")
	ErrQuestionNotFound  = errors.New("pending question request not found")
)

type questionResolution struct {
	answers   []protocol.AgentQuestionAnswerItem
	cancelled bool
}

type pendingQuestion struct {
	req      protocol.AgentQuestionRequest
	resultCh chan questionResolution
}

// QuestionBroker coordinates interactive mid-turn AI questions / multiple-choice
// prompts across a live session or background task, supporting submission,
// cancellation, context abort, and bounded timeouts.
type QuestionBroker struct {
	mu      sync.Mutex
	pending map[string]*pendingQuestion
	timeout time.Duration
}

// NewQuestionBroker creates a QuestionBroker with DefaultApprovalTimeout.
func NewQuestionBroker() *QuestionBroker {
	return &QuestionBroker{
		pending: make(map[string]*pendingQuestion),
		timeout: DefaultApprovalTimeout,
	}
}

// Request blocks until the user answers/cancels req via Resolve, ctx is
// cancelled, or the timeout expires. onEmit is called immediately after
// registering the pending question so the client receives question_request.
func (b *QuestionBroker) Request(
	ctx context.Context,
	req protocol.AgentQuestionRequest,
	onEmit func(protocol.AgentQuestionRequest),
) ([]protocol.AgentQuestionAnswerItem, bool, error) {
	if b == nil {
		return nil, true, ErrQuestionCancelled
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

	ch := make(chan questionResolution, 1)
	b.mu.Lock()
	b.pending[req.ID] = &pendingQuestion{req: req, resultCh: ch}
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
		return nil, true, ctx.Err()
	case <-timer.C:
		return nil, true, ErrQuestionTimeout
	case res := <-ch:
		if res.cancelled {
			return nil, true, ErrQuestionCancelled
		}
		return res.answers, false, nil
	}
}

// Resolve delivers a user's selected answers (or cancellation) to a pending
// interactive question request.
func (b *QuestionBroker) Resolve(
	questionID string,
	answers []protocol.AgentQuestionAnswerItem,
	cancelled bool,
) (protocol.AgentQuestionRequest, error) {
	if b == nil {
		return protocol.AgentQuestionRequest{}, ErrQuestionNotFound
	}
	id := strings.TrimSpace(questionID)
	b.mu.Lock()
	pq, ok := b.pending[id]
	if ok {
		delete(b.pending, id)
	}
	b.mu.Unlock()
	if !ok {
		return protocol.AgentQuestionRequest{}, ErrQuestionNotFound
	}
	req := pq.req
	if cancelled {
		req.Status = protocol.AgentQuestionStatusCancelled
		req.Answers = nil
	} else {
		req.Status = protocol.AgentQuestionStatusSubmitted
		copied := make([]protocol.AgentQuestionAnswerItem, len(answers))
		for i, ans := range answers {
			copied[i] = protocol.AgentQuestionAnswerItem{
				QuestionID: strings.TrimSpace(ans.QuestionID),
				Selected:   append([]string(nil), ans.Selected...),
				OtherText:  strings.TrimSpace(ans.OtherText),
			}
		}
		req.Answers = copied
	}
	select {
	case pq.resultCh <- questionResolution{answers: req.Answers, cancelled: cancelled}:
	default:
	}
	return req, nil
}
