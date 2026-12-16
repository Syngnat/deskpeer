package agentapp

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// asyncRawPipeWriter decouples large uncompressed BGRA/NV12 stdin pipe writes
// from the capture loop using a 3-slot triple buffer:
//   - at most 1 slot is actively being written to FFmpeg stdin (`writing`),
//   - at most 1 slot is the most recently published frame (`latestSlot`),
//   - the 3rd slot is always exclusively owned by the capture goroutine.
//
// This guarantees zero data races, zero missed VBlanks while FFmpeg drains the
// pipe, and zero extra memcpy when repeating static keepalive frames.
type asyncRawPipeWriter struct {
	slots          [3][]byte
	mu             sync.Mutex
	cond           *sync.Cond
	latestSlot     int
	writing        int
	seq            uint64
	writtenSeq     uint64
	closed         bool
	err            error
	done           chan struct{}
	enqueuedFrames atomic.Uint64
	droppedFrames  atomic.Uint64
	lastBlockedNs  atomic.Int64
}

type rawPipeWriterObserverContextKey struct{}

func withRawPipeWriterObserver(ctx context.Context, fn func(*asyncRawPipeWriter)) context.Context {
	if fn == nil {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, rawPipeWriterObserverContextKey{}, fn)
}

func rawPipeWriterObserverFromContext(ctx context.Context) func(*asyncRawPipeWriter) {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(rawPipeWriterObserverContextKey{}).(func(*asyncRawPipeWriter))
	return fn
}

func newAsyncRawPipeWriter(ctx context.Context, frameSize int, stdin io.Writer) *asyncRawPipeWriter {
	w := &asyncRawPipeWriter{
		slots: [3][]byte{
			make([]byte, frameSize),
			make([]byte, frameSize),
			make([]byte, frameSize),
		},
		latestSlot: -1,
		writing:    -1,
		done:       make(chan struct{}),
	}
	w.cond = sync.NewCond(&w.mu)
	go func() {
		defer close(w.done)
		var writtenSeq uint64
		for {
			w.mu.Lock()
			for !w.closed && w.seq == writtenSeq {
				w.cond.Wait()
			}
			if w.closed {
				w.mu.Unlock()
				return
			}
			slot := w.latestSlot
			writtenSeq = w.seq
			w.writtenSeq = writtenSeq
			w.writing = slot
			w.mu.Unlock()

			if slot < 0 {
				continue
			}
			writeStart := time.Now()
			_, werr := stdin.Write(w.slots[slot])
			if blockedNs := time.Since(writeStart).Nanoseconds(); blockedNs >= 0 {
				w.lastBlockedNs.Store(blockedNs)
			}
			w.mu.Lock()
			w.writing = -1
			if werr != nil {
				if ctx.Err() == nil && w.err == nil {
					w.err = werr
				}
				w.closed = true
				w.cond.Broadcast()
				w.mu.Unlock()
				return
			}
			w.cond.Broadcast()
			w.mu.Unlock()
		}
	}()
	if fn := rawPipeWriterObserverFromContext(ctx); fn != nil {
		fn(w)
	}
	return w
}

// captureBuffer returns a buffer slot that is guaranteed to be neither
// `writing` nor `latestSlot`, so the capture goroutine can safely write into
// it without holding any lock.
func (w *asyncRawPipeWriter) captureBuffer() (int, []byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return -1, nil, w.err
	}
	for i := 0; i < len(w.slots); i++ {
		if i != w.writing && i != w.latestSlot {
			return i, w.slots[i], nil
		}
	}
	// Unreachable with 3 slots and 2 busy markers.
	return 0, w.slots[0], nil
}

// submitFresh publishes slot as the latest captured frame and wakes the writer.
func (w *asyncRawPipeWriter) submitFresh(slot int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return w.err
	}
	if w.seq > w.writtenSeq {
		w.droppedFrames.Add(1)
	}
	w.latestSlot = slot
	w.seq++
	w.enqueuedFrames.Add(1)
	w.cond.Signal()
	return nil
}

// repeatLatest re-sends the most recently published slot without copying.
func (w *asyncRawPipeWriter) repeatLatest() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return nil, w.err
	}
	if w.latestSlot < 0 {
		return nil, nil
	}
	if w.seq > w.writtenSeq {
		w.droppedFrames.Add(1)
	}
	w.seq++
	w.enqueuedFrames.Add(1)
	w.cond.Signal()
	return w.slots[w.latestSlot], nil
}

func (w *asyncRawPipeWriter) EnqueuedFrames() uint64 {
	if w == nil {
		return 0
	}
	return w.enqueuedFrames.Load()
}

func (w *asyncRawPipeWriter) DroppedFrames() uint64 {
	if w == nil {
		return 0
	}
	return w.droppedFrames.Load()
}

func (w *asyncRawPipeWriter) LastBlockedNs() int64 {
	if w == nil {
		return 0
	}
	return w.lastBlockedNs.Load()
}

// seedLatest pre-populates the latest slot from a warm capture cache without
// immediately scheduling a write, so a static desktop can emit Frame #0 via
// repeatLatest() immediately if no fresh frame arrives on reattach.
func (w *asyncRawPipeWriter) seedLatest(frame []byte) {
	if len(frame) == 0 || len(frame) != len(w.slots[0]) {
		return
	}
	w.mu.Lock()
	if w.latestSlot < 0 && w.writing != 0 {
		copy(w.slots[0], frame)
		w.latestSlot = 0
	}
	w.mu.Unlock()
}

// snapshotLatest returns the most recently published frame buffer after close().
func (w *asyncRawPipeWriter) snapshotLatest() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.latestSlot < 0 {
		return nil
	}
	return w.slots[w.latestSlot]
}

func (w *asyncRawPipeWriter) close() error {
	w.mu.Lock()
	w.closed = true
	w.cond.Broadcast()
	w.mu.Unlock()
	<-w.done
	w.mu.Lock()
	err := w.err
	w.mu.Unlock()
	return err
}
