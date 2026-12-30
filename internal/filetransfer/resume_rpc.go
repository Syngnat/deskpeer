package filetransfer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

const DefaultResumeQueryTimeout = 5 * time.Second

// ErrResumeProbeTransient marks a non-terminal failure while querying the peer
// for an existing resumable checkpoint (timeout, closed channel, or peer error)
// so callers keep existing .part/.meta files instead of truncating at offset 0.
var ErrResumeProbeTransient = errors.New("resume probe did not complete")

// ResumeQueryBroker correlates asynchronous FSMsgResumeQuery / FSMsgResumeAck
// exchanges over DataChannelFS with bounded timeouts and clean disconnect wakeup.
type ResumeQueryBroker struct {
	mu      sync.Mutex
	waiters map[string]chan FSMessage
	Timeout time.Duration
}

func (b *ResumeQueryBroker) timeout() time.Duration {
	if b != nil && b.Timeout > 0 {
		return b.Timeout
	}
	return DefaultResumeQueryTimeout
}

// DeliverAck delivers an incoming FSMsgResumeAck to its waiting Query caller.
func (b *ResumeQueryBroker) DeliverAck(msg FSMessage) {
	if b == nil || strings.TrimSpace(msg.RequestID) == "" {
		return
	}
	b.mu.Lock()
	ch, ok := b.waiters[msg.RequestID]
	if ok {
		delete(b.waiters, msg.RequestID)
	}
	b.mu.Unlock()
	if ok {
		select {
		case ch <- msg:
		default:
		}
	}
}

// FailAll wakes and removes every pending Query waiter (used on FS disconnect).
func (b *ResumeQueryBroker) FailAll() {
	if b == nil {
		return
	}
	b.mu.Lock()
	for reqID, ch := range b.waiters {
		close(ch)
		delete(b.waiters, reqID)
	}
	b.mu.Unlock()
}

// Query sends req (forcing Type=FSMsgResumeQuery) via send and waits for the
// matching FSMsgResumeAck, cancellation via ctxDone, session teardown via
// sessionDone, or timeout.
func (b *ResumeQueryBroker) Query(ctxDone, sessionDone <-chan struct{}, req FSMessage, send func(FSMessage) error) (ResumeProbeResult, error) {
	if b == nil || send == nil {
		return ResumeProbeResult{}, ErrResumeProbeTransient
	}
	reqID := strings.TrimSpace(req.RequestID)
	if reqID == "" {
		return ResumeProbeResult{}, fmt.Errorf("%w: missing request id", ErrResumeProbeTransient)
	}
	req.Type = FSMsgResumeQuery
	req.RequestID = reqID

	ch := make(chan FSMessage, 1)
	b.mu.Lock()
	if b.waiters == nil {
		b.waiters = make(map[string]chan FSMessage)
	}
	b.waiters[reqID] = ch
	b.mu.Unlock()

	cleanup := func() {
		b.mu.Lock()
		delete(b.waiters, reqID)
		b.mu.Unlock()
	}

	if err := send(req); err != nil {
		cleanup()
		return ResumeProbeResult{}, fmt.Errorf("%w: %v", ErrResumeProbeTransient, err)
	}

	timer := time.NewTimer(b.timeout())
	defer timer.Stop()
	select {
	case ack, ok := <-ch:
		if !ok {
			return ResumeProbeResult{}, ErrResumeProbeTransient
		}
		if !ack.OK {
			if strings.EqualFold(strings.TrimSpace(ack.ErrorCode), "resume_conflict") {
				return ResumeProbeResult{}, ErrResumeConflict
			}
			msg := strings.TrimSpace(ack.Error)
			if msg == "" {
				msg = ack.ErrorCode
			}
			return ResumeProbeResult{}, fmt.Errorf("%w: %s", ErrResumeProbeTransient, msg)
		}
		if !IsValidResumeKey(ack.ResumeKey) {
			return ResumeProbeResult{}, fmt.Errorf("%w: invalid resume key", ErrResumeProbeTransient)
		}
		return ResumeProbeResult{
			ResumeKey:    ack.ResumeKey,
			ResumeOffset: ack.ResumeOffset,
			TailSHA256:   ack.TailSHA256,
		}, nil
	case <-ctxDone:
		cleanup()
		return ResumeProbeResult{}, context.Canceled
	case <-sessionDone:
		cleanup()
		return ResumeProbeResult{}, ErrResumeProbeTransient
	case <-timer.C:
		cleanup()
		return ResumeProbeResult{}, fmt.Errorf("%w: timeout", ErrResumeProbeTransient)
	}
}

// PrepareStreamingSendOptions configures streaming checksum and resume fields
// on opts from an already-opened regular file and peer FS capabilities.
// Local stat/fingerprint/tail I/O errors are returned rather than silently
// downgrading to Offset=0 (which would truncate an existing receiver .part).
func PrepareStreamingSendOptions(
	file *os.File,
	peerCaps []string,
	opts SendOptions,
	probeFn func(size int64, fingerprint string) (ResumeProbeResult, error),
) (SendOptions, error) {
	if !HasCapability(peerCaps, FSCapLargeFiles) {
		opts.MaxFileSize = LegacyMaxFileSize
	}
	if !HasCapability(peerCaps, FSCapStreamingSHA256) {
		return opts, nil
	}
	if file == nil {
		return opts, errors.New("file handle is nil")
	}
	info, err := file.Stat()
	if err != nil {
		return opts, err
	}
	if !info.Mode().IsRegular() {
		return opts, errors.New("only regular files can be sent")
	}
	opts.StreamingSHA256 = true
	fp, err := FastFingerprint(file, info.Size())
	if err != nil {
		return opts, err
	}
	opts.Fingerprint = fp
	if info.Size() == 0 || !HasCapability(peerCaps, FSCapResumeV1) || probeFn == nil {
		return opts, nil
	}
	probe, err := probeFn(info.Size(), fp)
	if err != nil {
		return opts, err
	}
	opts.ResumeKey = probe.ResumeKey
	if probe.ResumeOffset > 0 && probe.ResumeOffset < info.Size() && probe.TailSHA256 != "" {
		srcTail, terr := TailSHA256(file, probe.ResumeOffset)
		if terr != nil {
			return opts, terr
		}
		if strings.EqualFold(srcTail, probe.TailSHA256) {
			opts.ResumeOffset = probe.ResumeOffset
		}
	}
	return opts, nil
}
