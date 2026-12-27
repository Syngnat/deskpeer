package mcpsrv

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	maxAsyncJobs        = 64
	maxJobStatusWaitMs  = 15000
	jobStatusRunning    = "running"
	jobStatusCompleted  = "completed"
	jobStatusFailed     = "failed"
	jobStatusCanceled   = "canceled"
)

// AsyncJobInfo is the public JSON snapshot of one asynchronous background job.
type AsyncJobInfo struct {
	JobID      string    `json:"job_id"`
	Kind       string    `json:"kind"` // shell_exec | agent_run
	Status     string    `json:"status"`
	SessionID  string    `json:"session_id,omitempty"`
	DeviceID   string    `json:"device_id,omitempty"`
	DeviceName string    `json:"device_name,omitempty"`
	AgentID    string    `json:"agent_id,omitempty"`
	Command    string    `json:"command,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	DurationMs int64     `json:"duration_ms"`
	Result     any       `json:"result,omitempty"`
	Error      string    `json:"error,omitempty"`
}

type asyncJobRecord struct {
	info   AsyncJobInfo
	cancel context.CancelFunc
	doneCh chan struct{}
}

type jobManager struct {
	mu   sync.Mutex
	jobs map[string]*asyncJobRecord
}

func newJobManager() *jobManager {
	return &jobManager{
		jobs: make(map[string]*asyncJobRecord),
	}
}

func (m *jobManager) evictIfNeededLocked() {
	if len(m.jobs) < maxAsyncJobs {
		return
	}
	var oldestID string
	var oldestAt time.Time
	for id, rec := range m.jobs {
		if rec.info.Status == jobStatusRunning {
			continue
		}
		if oldestID == "" || rec.info.StartedAt.Before(oldestAt) {
			oldestID = id
			oldestAt = rec.info.StartedAt
		}
	}
	if oldestID != "" {
		delete(m.jobs, oldestID)
	}
}

func (m *jobManager) start(kind string, meta AsyncJobInfo, run func(ctx context.Context) (any, error)) (AsyncJobInfo, error) {
	m.mu.Lock()
	m.evictIfNeededLocked()
	if len(m.jobs) >= maxAsyncJobs {
		m.mu.Unlock()
		return AsyncJobInfo{}, fmt.Errorf("maximum concurrent background jobs (%d) reached", maxAsyncJobs)
	}
	jobCtx, cancel := context.WithCancel(context.Background())
	jobID := "job-" + protocol.NewID()[:10]
	now := time.Now()
	meta.JobID = jobID
	meta.Kind = kind
	meta.Status = jobStatusRunning
	meta.StartedAt = now
	meta.DurationMs = 0
	rec := &asyncJobRecord{
		info:   meta,
		cancel: cancel,
		doneCh: make(chan struct{}),
	}
	m.jobs[jobID] = rec
	snap := rec.info
	m.mu.Unlock()

	go func() {
		defer close(rec.doneCh)
		defer cancel()
		res, err := run(jobCtx)
		finished := time.Now()
		m.mu.Lock()
		rec.info.FinishedAt = finished
		rec.info.DurationMs = finished.Sub(rec.info.StartedAt).Milliseconds()
		if rec.info.Status == jobStatusCanceled || errors.Is(jobCtx.Err(), context.Canceled) {
			rec.info.Status = jobStatusCanceled
			if err != nil && rec.info.Error == "" {
				rec.info.Error = err.Error()
			}
		} else if err != nil {
			rec.info.Status = jobStatusFailed
			rec.info.Error = err.Error()
		} else {
			rec.info.Status = jobStatusCompleted
			rec.info.Result = res
		}
		m.mu.Unlock()
	}()

	return snap, nil
}

func (m *jobManager) get(ctx context.Context, jobID string, waitMs int) (AsyncJobInfo, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return AsyncJobInfo{}, errors.New("job_id is required")
	}
	m.mu.Lock()
	rec := m.jobs[jobID]
	if rec == nil {
		m.mu.Unlock()
		return AsyncJobInfo{}, fmt.Errorf("job %q not found", jobID)
	}
	doneCh := rec.doneCh
	m.mu.Unlock()

	if waitMs > 0 {
		if waitMs > maxJobStatusWaitMs {
			waitMs = maxJobStatusWaitMs
		}
		timer := time.NewTimer(time.Duration(waitMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-doneCh:
		case <-timer.C:
		case <-ctx.Done():
			return AsyncJobInfo{}, ctx.Err()
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	snap := rec.info
	if snap.Status == jobStatusRunning {
		snap.DurationMs = time.Since(snap.StartedAt).Milliseconds()
	}
	return snap, nil
}

func (m *jobManager) list() []AsyncJobInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AsyncJobInfo, 0, len(m.jobs))
	now := time.Now()
	for _, rec := range m.jobs {
		snap := rec.info
		if snap.Status == jobStatusRunning {
			snap.DurationMs = now.Sub(snap.StartedAt).Milliseconds()
		}
		out = append(out, snap)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].StartedAt.After(out[j].StartedAt)
	})
	return out
}

func (m *jobManager) cancel(jobID string) (AsyncJobInfo, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return AsyncJobInfo{}, errors.New("job_id is required")
	}
	m.mu.Lock()
	rec := m.jobs[jobID]
	if rec == nil {
		m.mu.Unlock()
		return AsyncJobInfo{}, fmt.Errorf("job %q not found", jobID)
	}
	if rec.info.Status == jobStatusRunning {
		rec.info.Status = jobStatusCanceled
		rec.info.FinishedAt = time.Now()
		rec.info.DurationMs = rec.info.FinishedAt.Sub(rec.info.StartedAt).Milliseconds()
		if rec.cancel != nil {
			rec.cancel()
		}
	}
	snap := rec.info
	m.mu.Unlock()
	return snap, nil
}

func (m *jobManager) cancelAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.jobs))
	for _, rec := range m.jobs {
		if rec.info.Status == jobStatusRunning && rec.cancel != nil {
			rec.info.Status = jobStatusCanceled
			cancels = append(cancels, rec.cancel)
		}
	}
	m.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}
