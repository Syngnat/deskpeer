package main

import (
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	videoPlayoutQueueCap      = 2
	videoPlayoutDefaultFPS    = 60
	videoPlayoutMaxFPS        = 240
	videoPlayoutSinglePacePct = 85
	videoPlayoutBurstPacePct  = 75
	videoPlayoutIdleMultiples = 2
)

// videoPlayoutPacer is a bounded 2-frame adaptive playout queue that presents
// immediately with 0 delay after idle periods while smoothing 5-15ms network
// jitter bursts during continuous motion. Depth never exceeds 2 frames so
// end-to-end queuing latency stays strictly bounded to <= 1 frame.
type videoPlayoutPacer struct {
	buf             [videoPlayoutQueueCap]*decodedVideoFrame
	count           int
	lastPresentedAt time.Time
}

func playoutFrameInterval(targetFPS int) time.Duration {
	if targetFPS <= 0 {
		targetFPS = videoPlayoutDefaultFPS
	}
	if targetFPS > videoPlayoutMaxFPS {
		targetFPS = videoPlayoutMaxFPS
	}
	return time.Second / time.Duration(targetFPS)
}

func (p *videoPlayoutPacer) len() int {
	return p.count
}

func (p *videoPlayoutPacer) push(frame *decodedVideoFrame) (dropped *decodedVideoFrame) {
	if frame == nil {
		return nil
	}
	if p.count < videoPlayoutQueueCap {
		p.buf[p.count] = frame
		p.count++
		return nil
	}
	dropped = p.buf[0]
	p.buf[0] = p.buf[1]
	p.buf[1] = frame
	return dropped
}

func (p *videoPlayoutPacer) nextAction(now time.Time, targetFPS int, hasPending bool) (ready bool, wait time.Duration) {
	if p.count == 0 {
		return false, 0
	}
	// Never add artificial pacing delay when there is only a single newest frame
	// and nothing waiting in videoPresent.pending; VSync Draw consumes cleanly at
	// 1 frame per refresh.
	if p.count == 1 && !hasPending {
		return true, 0
	}
	// When videoPresent.pending holds an unconsumed frame and only 1 frame is
	// queued in the pacer, wait for commitPendingVideoFrame() to signal
	// frameConsumed instead of clobbering videoPresent.pending via an
	// 0.85*interval beat frequency against VSync. Drop oldest only once >= 2
	// frames back up in the pacer.
	if p.count == 1 && hasPending {
		return false, 0
	}
	interval := playoutFrameInterval(targetFPS)
	if p.lastPresentedAt.IsZero() || now.Sub(p.lastPresentedAt) >= videoPlayoutIdleMultiples*interval {
		return true, 0
	}
	pace := interval * time.Duration(videoPlayoutBurstPacePct) / 100
	elapsed := now.Sub(p.lastPresentedAt)
	if elapsed >= pace {
		return true, 0
	}
	return false, pace - elapsed
}

func (p *videoPlayoutPacer) pop(now time.Time) *decodedVideoFrame {
	if p.count == 0 {
		return nil
	}
	frame := p.buf[0]
	p.buf[0] = p.buf[1]
	p.buf[1] = nil
	p.count--
	p.lastPresentedAt = now
	return frame
}

func (p *videoPlayoutPacer) drain(recycle func(*decodedVideoFrame)) {
	for i := 0; i < p.count; i++ {
		if recycle != nil && p.buf[i] != nil {
			recycle(p.buf[i])
		}
		p.buf[i] = nil
	}
	p.count = 0
}

func formatVideoStreamStatus(codec protocol.VideoCodec, chroma444 bool, presentedFPS, decodedFPS, width, height int) string {
	chromaLabel := ""
	if chroma444 {
		chromaLabel = " 4:4:4"
	}
	if decodedFPS > presentedFPS+3 && decodedFPS > 0 {
		return fmt.Sprintf("%s%s stream: %d fps (dec %d) · %dx%d", strings.ToUpper(string(codec)), chromaLabel, presentedFPS, decodedFPS, width, height)
	}
	return fmt.Sprintf("%s%s stream: %d fps · %dx%d", strings.ToUpper(string(codec)), chromaLabel, presentedFPS, width, height)
}
