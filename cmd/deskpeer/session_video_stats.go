package main

import (
	"time"

	"github.com/egoist/mygo"
)

// Video statistics and presentation-wake guards for videoDisplayLoop.
//
// Two classes of "0 fps" were reported on Windows -> Windows sessions while
// frames were actually flowing:
//
//  1. Measurement artefacts. videoDisplayLoop reported FPS over the window
//     since its previous report, and that window started when the loop
//     started (session start) or before a stall. The first report after the
//     first decoded frame (or after any stall) therefore divided a handful of
//     frames by several seconds and published renderedFPS=0 together with
//     hasMeasuredFPS=true: the top-bar capsule read "1080p · 0fps" right after
//     every connect, decoder restart or stall recovery. telemetryLoop also
//     zeroed BOTH decodedFPS and renderedFPS whenever the UI had not
//     *presented* for 2 s, even though the decoder kept producing frames
//     (window occluded, MyGo holdFrame, Win32 move/size modal loop).
//
//  2. A single-shot presentation wake latch. stageVideoFrame only calls
//     Window.Invalidate when redrawQueued flips false->true and only the UI
//     draw (commitPendingVideoFrame) flips it back. If one Invalidate never
//     produced a draw, every later frame saw redrawQueued==true, nothing
//     asked MyGo for a frame again, and the stage froze until an unrelated
//     UI rebuild happened (telemetry's one-time 0 fps rebuild at best).
const (
	// videoFPSWindowResetGap restarts the FPS measurement window when the
	// previous decoded frame is at least this old (first frame, stall
	// recovery), so the next report only covers time frames were flowing.
	videoFPSWindowResetGap = time.Second
	// videoFPSRecoveryReportAfter lets a session showing 0 fps publish a real
	// non-zero FPS promptly once frames resume rendering instead of leaving
	// "0fps" pinned in the top bar for a full second.
	videoFPSRecoveryReportAfter = 250 * time.Millisecond
	// videoDecodeStallZeroAfter is how long no frame may be decoded before
	// telemetry zeroes both decoded and presented FPS.
	videoDecodeStallZeroAfter = 2 * time.Second
	// videoIdleStreamMbps is the inbound bitrate below which a frame-less
	// stream means "desktop unchanged, encoder quiet" rather than a stall:
	// at 0.02 Mbps only RTCP/keyframe chatter is flowing.
	videoIdleStreamMbps = 0.02
	// videoDecoderSilentStallAfter is the hard bound: a stream that delivered
	// no frame at all for this long is stalled even with zero inbound bitrate
	// (a wedged encoder must not be mistaken for an idle desktop).
	videoDecoderSilentStallAfter = 10 * time.Second
	// videoPresentRearmAfter / videoPresentRearmMax bound how long a staged
	// frame may wait for the UI draw before the redraw request is re-issued
	// (exponential backoff while the window stays occluded or held).
	videoPresentRearmAfter = 100 * time.Millisecond
	videoPresentRearmMax   = 800 * time.Millisecond
)

func shouldPublishVideoFPSReport(elapsed time.Duration, hasMeasured bool, prevRenderedFPS int32, renderedDelta int) bool {
	if elapsed >= time.Second {
		return true
	}
	return hasMeasured && prevRenderedFPS == 0 && renderedDelta > 0 && elapsed >= videoFPSRecoveryReportAfter
}

// hasMoreVideoFramesToDraw reports whether either videoPresent.pending or
// videoDisplayLoop's bounded playout pacer already holds a decoded frame ready
// for the next VSync draw. Checking queuedCount avoids missing a 120 Hz VSync
// tick when commitPendingVideoFrame signals frameConsumed slightly before
// videoDisplayLoop gets scheduled to move the queued frame into pending, while
// remaining strictly false (zero idle AnimationFrame spin, L-073) whenever no
// decoded frame is waiting.
func (cs *controllerSession) hasMoreVideoFramesToDraw() bool {
	if cs == nil {
		return false
	}
	if cs.hasPendingVideoFrame() {
		return true
	}
	return cs.videoPresent.queuedCount.Load() > 0
}

// noteDecodedFrameArrival stamps a frame handed to the presentation pipeline
// and reports whether the FPS measurement window must restart because this is
// the first frame or the stream was stalled for videoFPSWindowResetGap.
func (cs *controllerSession) noteDecodedFrameArrival(now time.Time) bool {
	prev := cs.lastDecodedFrameAt.Swap(now.UnixNano())
	if prev == 0 {
		return true
	}
	return now.Sub(time.Unix(0, prev)) >= videoFPSWindowResetGap
}

// setVideoWaitingKeyframe mirrors the assembler latch and records when it rose
// so the UI can tell a brief keyframe wait (decoder restart, switch) from a
// genuine multi-second stall.
func (cs *controllerSession) setVideoWaitingKeyframe(waiting bool) {
	if cs == nil {
		return
	}
	if !waiting {
		cs.videoWaitingKeyframeEpoch.Store(0)
		cs.videoWaitingKeyframeReason.Store("")
	}
	if cs.videoWaitingKeyframe.Swap(waiting) == waiting {
		return
	}
	if waiting {
		cs.videoWaitingKeyframeSince.Store(time.Now().UnixNano())
		return
	}
	cs.videoWaitingKeyframeSince.Store(0)
}

// syncVideoWaitingKeyframe updates the waiting-for-keyframe latch together with
// the assembler's monotonic waitEpoch and entry reason. When a single pushBatch
// transitions true -> false -> true (for example recovering a keyframe and then
// hitting a recoverable drop or later gap in the same batch), waitEpoch advances
// so videoWaitingKeyframeSince resets to now instead of staying stale and
// reporting "stalled (last decoded frame 200ms ago)".
func (cs *controllerSession) syncVideoWaitingKeyframe(waiting bool, waitEpoch uint64, reason string) {
	if cs == nil {
		return
	}
	if reason != "" {
		cs.videoWaitingKeyframeReason.Store(reason)
	}
	prevWaiting := cs.videoWaitingKeyframe.Swap(waiting)
	prevEpoch := cs.videoWaitingKeyframeEpoch.Swap(waitEpoch)
	if waiting {
		if !prevWaiting || (waitEpoch != 0 && waitEpoch != prevEpoch) || cs.videoWaitingKeyframeSince.Load() == 0 {
			cs.videoWaitingKeyframeSince.Store(time.Now().UnixNano())
		}
		return
	}
	cs.videoWaitingKeyframeSince.Store(0)
}

func (cs *controllerSession) videoWaitingKeyframeReasonSnapshot() string {
	if cs == nil {
		return ""
	}
	if s, ok := cs.videoWaitingKeyframeReason.Load().(string); ok {
		return s
	}
	return ""
}

// videoDecodeStalled reports whether the stream (not merely the UI
// presentation) is genuinely stuck. Three cases:
//   - the assembler has been waiting for a keyframe for at least
//     videoDecodeStallZeroAfter (a short wait during decoder restart is not a
//     fault);
//   - no frame for a while while the encoder keeps sending bytes (we fail to
//     decode);
//   - no frame at all for videoDecoderSilentStallAfter: a fully silent stream
//     is indistinguishable from an idle desktop in the bitrate alone, so the
//     hard bound wins and reports a stall.
//
// A background tab is never reported: it is not on screen and its frames are
// intentionally recycled.
func (cs *controllerSession) videoDecodeStalled(now time.Time) bool {
	if cs == nil || !cs.firstFrameReady.Load() {
		return false
	}
	if !cs.isActiveTab() {
		return false
	}
	if cs.videoWaitingKeyframe.Load() {
		if since := cs.videoWaitingKeyframeSince.Load(); since > 0 && now.Sub(time.Unix(0, since)) >= videoDecodeStallZeroAfter {
			return true
		}
	}
	last := cs.lastDecodedFrameAt.Load()
	if last == 0 {
		last = cs.lastRenderedFrameAt.Load()
	}
	if last == 0 {
		return false
	}
	age := now.Sub(time.Unix(0, last))
	if age < videoDecodeStallZeroAfter {
		return false
	}
	if age >= videoDecoderSilentStallAfter {
		return true
	}
	_, _, mbps := cs.telemetrySnapshot()
	return mbps >= videoIdleStreamMbps
}

// pendingVideoFrameAge returns how long the currently staged frame (or the
// oldest of a chain of replaced staged frames) has waited for a UI draw.
func (v *videoPresentState) pendingVideoFrameAge(now time.Time) (time.Duration, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pending == nil || v.pendingSince.IsZero() {
		return 0, false
	}
	return now.Sub(v.pendingSince), true
}

// forceVideoRedraw re-issues the redraw request even though redrawQueued is
// still latched from a request that never produced a draw.
func (cs *controllerSession) forceVideoRedraw(sessionWin *mygo.Window) {
	if cs == nil {
		return
	}
	cs.videoPresent.redrawQueued.Store(false)
	cs.requestVideoRedraw(sessionWin)
}

// videoPresentRearm is videoDisplayLoop's timer that re-requests a redraw
// while a staged frame waits too long for the UI draw.
type videoPresentRearm struct {
	timer   *time.Timer
	C       <-chan time.Time
	backoff time.Duration
}

func (r *videoPresentRearm) arm(d time.Duration) {
	if d < time.Millisecond {
		d = time.Millisecond
	}
	if r.timer == nil {
		r.timer = time.NewTimer(d)
		r.C = r.timer.C
		return
	}
	if !r.timer.Stop() {
		select {
		case <-r.timer.C:
		default:
		}
	}
	r.timer.Reset(d)
	r.C = r.timer.C
}

// ensureArmed starts watching a freshly staged frame unless already armed.
func (r *videoPresentRearm) ensureArmed() {
	if r.C != nil {
		return
	}
	if r.backoff <= 0 {
		r.backoff = videoPresentRearmAfter
	}
	r.arm(r.backoff)
}

func (r *videoPresentRearm) stop() {
	if r.timer != nil && !r.timer.Stop() {
		select {
		case <-r.timer.C:
		default:
		}
	}
	r.C = nil
	r.backoff = 0
}

// onFire handles a timer tick: it re-requests the redraw when the staged
// frame has waited at least the current backoff and re-arms with a doubled
// backoff; it waits out the remainder for a younger staged frame; and it
// disarms once nothing is pending. It reports whether a redraw was forced.
func (r *videoPresentRearm) onFire(cs *controllerSession, now time.Time, sessionWin *mygo.Window) bool {
	r.C = nil
	if r.backoff <= 0 {
		r.backoff = videoPresentRearmAfter
	}
	age, pending := cs.videoPresent.pendingVideoFrameAge(now)
	if !pending {
		r.backoff = 0
		return false
	}
	if age < r.backoff {
		r.arm(r.backoff - age)
		return false
	}
	cs.forceVideoRedraw(sessionWin)
	r.backoff = min(r.backoff*2, videoPresentRearmMax)
	r.arm(r.backoff)
	return true
}
