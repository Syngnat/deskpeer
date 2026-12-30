package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"math"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/rtp/codecs/av1/obu"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

const (
	maxY4MWidth  = 8192
	maxY4MHeight = 8192
	maxY4MPixels = 16_777_216

	videoPeriodicPLIInterval         = 2000 * time.Millisecond
	videoRenderStallPLIThreshold     = 2500 * time.Millisecond
	videoHardwareStartupStallTimeout = 3 * time.Second
	videoSoftwareStartupStallTimeout = 6 * time.Second
	videoDecoderStallTimeout         = 6 * time.Second
	videoDecoderStallMinFrames       = 3
)

// Y4M line prefixes as byte slices so the per-frame header scan allocates nothing
// (bufio.ReadSlice returns a view; round-2 CR replaced ReadString+TrimSpace).
var (
	y4mMagicPrefix   = []byte("YUV4MPEG2")
	frameMagicPrefix = []byte("FRAME")
)

func (cs *controllerSession) attachVideoTrack(track *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
	if track == nil || track.Kind() != webrtc.RTPCodecTypeVideo {
		return
	}
	codec := session.VideoCodecFromMime(track.Codec().MimeType)
	if codec == protocol.VideoCodecAuto {
		return
	}
	startRTCP := false
	cs.mu.Lock()
	cs.videoTracks[codec] = track
	cs.videoReceivers[codec] = receiver
	if receiver != nil {
		if cs.rtcpReceivers == nil {
			cs.rtcpReceivers = make(map[*webrtc.RTPReceiver]bool)
		}
		if !cs.rtcpReceivers[receiver] {
			cs.rtcpReceivers[receiver] = true
			startRTCP = true
		}
	}
	if cs.activeVideoCodec == codec || cs.activeVideoCodec == protocol.VideoCodecAuto {
		cs.remoteVideoTrack = track
		cs.videoReceiver = receiver
	}
	cs.mu.Unlock()
	if startRTCP {
		go cs.readVideoRTCP(receiver)
	}
	if cs.peer != nil {
		if pair, err := cs.peer.SelectedCandidatePair(); err == nil && pair != nil {
			cs.wanDirectActive.Store(isWANDirectCandidatePair(pair))
		}
	}
	go cs.syncVideoDecoder()
}

func (cs *controllerSession) readVideoRTCP(receiver *webrtc.RTPReceiver) {
	if receiver == nil {
		return
	}
	buf := make([]byte, 1500)
	for {
		if cs.closed.Load() {
			return
		}
		if _, _, err := receiver.Read(buf); err != nil {
			return
		}
	}
}

func (cs *controllerSession) syncVideoDecoder() {
	cs.videoRestartMu.Lock()
	defer cs.videoRestartMu.Unlock()
	cs.syncVideoDecoderLocked()
}

func (cs *controllerSession) maybeStartVideoDecoder() {
	cs.videoRestartMu.Lock()
	defer cs.videoRestartMu.Unlock()
	cs.syncVideoDecoderLocked()
}

func (cs *controllerSession) syncVideoDecoderLocked() {
	for {
		cs.mu.Lock()
		closed := cs.closed.Load()
		fallback := cs.videoFallbackPending.Load()
		codec := cs.activeVideoCodec
		width, height := cs.videoSettings.Width, cs.videoSettings.Height
		track := cs.videoTracks[codec]
		running := cs.videoDecoderStarted
		cs.mu.Unlock()

		if closed || fallback || cs.bgVideoPaused.Load() || codec == protocol.VideoCodecAuto || track == nil || width <= 0 || height <= 0 {
			if running {
				cs.stopVideoDecoderLocked()
			}
			return
		}

		eval := cs.evaluateActiveDecoderState()
		cs.mu.Lock()
		closed = cs.closed.Load()
		fallback = cs.videoFallbackPending.Load()
		codec = cs.activeVideoCodec
		transport := cs.videoTransport
		width, height = cs.videoSettings.Width, cs.videoSettings.Height
		chroma444 := cs.videoChroma444Active.Load()
		outW, outH := cs.desiredDecoderOutputSizeLocked(width, height)
		track = cs.videoTracks[codec]
		running = cs.videoDecoderStarted
		matches := running &&
			cs.videoDecoderCodec == codec &&
			cs.videoDecoderMode == eval.EffectiveMode &&
			cs.videoDecoderHardware == eval.HardwareDevice &&
			cs.videoDecoderTransport == transport &&
			cs.videoDecoderWidth == width &&
			cs.videoDecoderHeight == height &&
			cs.videoDecoderOutWidth == outW &&
			cs.videoDecoderOutHeight == outH &&
			cs.videoDecoderChroma444 == chroma444
		cs.mu.Unlock()

		if closed || fallback || cs.bgVideoPaused.Load() || codec == protocol.VideoCodecAuto || track == nil || width <= 0 || height <= 0 {
			if running {
				cs.stopVideoDecoderLocked()
			}
			return
		}
		if matches {
			return
		}
		if running {
			cs.stopVideoDecoderLocked()
			continue
		}
		cs.startVideoDecoderLocked()
		return
	}
}

func resolveDesktopDecoderForStart(userMode string, codec protocol.VideoCodec, chroma444, blocked bool) desktopDecoderEval {
	hardwareDevice := ""
	hardwareAvailable := false
	if !blocked && (userMode != desktopDecoderModeSoftware || isRouteBNativeOnlyCodec(codec)) {
		switch {
		case codec == protocol.VideoCodecHEVC && chroma444:
			hardwareDevice, hardwareAvailable = desktopHEVC444DecodeDevice()
		case codec == protocol.VideoCodecH264 || codec == protocol.VideoCodecHEVC:
			if !chroma444 {
				hardwareDevice, hardwareAvailable = desktopHardwareDecodeDevice(codec)
			}
		default:
			if !chroma444 {
				hardwareDevice, hardwareAvailable = desktopHardwareDecodeDevice(codec)
			}
		}
	}
	return evaluateDesktopDecoderForCodec(userMode, codec, chroma444, blocked, hardwareDevice, hardwareAvailable)
}

func (cs *controllerSession) startVideoDecoderLocked() {
	cs.mu.Lock()
	codec := cs.activeVideoCodec
	track := cs.videoTracks[codec]
	if cs.closed.Load() || cs.videoFallbackPending.Load() || cs.bgVideoPaused.Load() || cs.videoDecoderStarted || track == nil || codec == protocol.VideoCodecAuto || cs.videoSettings.Width <= 0 || cs.videoSettings.Height <= 0 {
		cs.mu.Unlock()
		return
	}
	userMode := normalizeDesktopDecoderMode(cs.decoderMode)
	blocked := cs.hardwareDecodeBlocked[codec] || cs.isNativeDecodeBlocked(codec)
	chroma444 := cs.videoChroma444Active.Load()
	cs.mu.Unlock()

	eval := resolveDesktopDecoderForStart(userMode, codec, chroma444, blocked)
	hardwareDevice := eval.HardwareDevice
	allowStart := eval.AllowStart
	effectiveMode := eval.EffectiveMode

	cs.mu.Lock()
	track = cs.videoTracks[codec]
	if cs.closed.Load() || cs.videoFallbackPending.Load() || cs.bgVideoPaused.Load() || cs.videoDecoderStarted || track == nil || cs.activeVideoCodec != codec || normalizeDesktopDecoderMode(cs.decoderMode) != userMode || cs.videoChroma444Active.Load() != chroma444 || cs.videoSettings.Width <= 0 || cs.videoSettings.Height <= 0 {
		cs.mu.Unlock()
		return
	}
	if !allowStart {
		generation := cs.videoDecoderGeneration
		cs.mu.Unlock()
		if isRouteBNativeOnlyCodec(codec) {
			cs.markNativeDecodeBlocked(codec)
			cs.triggerNativeOnlyCodecFallback(generation, codec, eval.Hint)
			return
		}
		cs.switchHardwareModeToAuto(eval.Hint, false)
		return
	}
	cs.remoteVideoTrack = track
	cs.videoReceiver = cs.videoReceivers[codec]
	cs.nativeMedia.av1FFmpegFallback.Store(false)
	width, height := cs.videoSettings.Width, cs.videoSettings.Height
	outW, outH := cs.desiredDecoderOutputSizeLocked(width, height)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	generation := cs.videoDecoderGeneration + 1
	cs.videoDecoderGeneration = generation
	cs.videoDecoderStarted = true
	cs.videoDecoderCodec = codec
	cs.videoDecoderMode = effectiveMode
	cs.videoDecoderHardware = hardwareDevice
	cs.videoDecoderTransport = cs.videoTransport
	cs.videoDecoderWidth = width
	cs.videoDecoderHeight = height
	cs.videoDecoderOutWidth = outW
	cs.videoDecoderOutHeight = outH
	cs.videoDecoderChroma444 = chroma444
	cs.videoDecoderCancel = cancel
	cs.videoDecoderDone = done
	cs.mu.Unlock()
	go cs.runVideoDecoder(ctx, cancel, track, codec, width, height, outW, outH, chroma444, hardwareDevice, generation, done)
}

func resolveDesktopDecoderBackendForStream(goos, mode string, codec protocol.VideoCodec, blocked, chroma444 bool, hardwareDevice string, hardwareAvailable bool) (string, bool) {
	// Route B: H.264 and HEVC (including HEVC 4:4:4) decode strictly via native
	// OS/GPU hardware APIs and never fall back to FFmpeg software decoding.
	if codec == protocol.VideoCodecH264 || codec == protocol.VideoCodecHEVC {
		return resolveDesktopDecoderBackendForCodec(goos, mode, codec, blocked, hardwareDevice, hardwareAvailable)
	}
	// Royalty-free 4:4:4 full-chroma streams (VP9) require FFmpeg software
	// decoding because FFmpeg GPU hwaccel pipelines target 4:2:0 NV12.
	if chroma444 {
		return "", true
	}
	return resolveDesktopDecoderBackendForCodec(goos, mode, codec, blocked, hardwareDevice, hardwareAvailable)
}

func (cs *controllerSession) stopVideoDecoder() {
	cs.videoRestartMu.Lock()
	defer cs.videoRestartMu.Unlock()
	cs.stopVideoDecoderLocked()
}

func (cs *controllerSession) stopVideoDecoderLocked() {
	cs.mu.Lock()
	cancel := cs.videoDecoderCancel
	track := cs.remoteVideoTrack
	done := cs.videoDecoderDone
	cs.videoDecoderGeneration++
	cs.videoDecoderCancel = nil
	cs.videoDecoderDone = nil
	cs.videoDecoderStarted = false
	cs.videoDecoderCodec = ""
	cs.videoDecoderMode = ""
	cs.videoDecoderHardware = ""
	cs.videoDecoderTransport = ""
	cs.videoDecoderWidth = 0
	cs.videoDecoderHeight = 0
	cs.videoDecoderOutWidth = 0
	cs.videoDecoderOutHeight = 0
	cs.videoDecoderChroma444 = false
	cs.nativeMedia.av1FFmpegFallback.Store(false)
	cs.mu.Unlock()
	cs.setVideoWaitingKeyframe(false)
	if cancel != nil {
		cancel()
	}
	if track != nil {
		_ = track.SetReadDeadline(time.Now())
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}

// VideoDecoderRunner is an optional hook (registered by native media wiring
// in M10) that attempts native decoding before falling back to FFmpeg.
// Returning handled=false falls through cleanly to the FFmpeg pipeline.
type VideoDecoderRunner func(
	ctx context.Context,
	cs *controllerSession,
	track *webrtc.TrackRemote,
	codec protocol.VideoCodec,
	width, height, outWidth, outHeight int,
	chroma444 bool,
	mode, hardwareDevice string,
	generation uint64,
) (handled bool, err error)

var (
	nativeVideoDecoderMu     sync.RWMutex
	nativeVideoDecoderRunner VideoDecoderRunner
)

// SetNativeVideoDecoderRunner registers or clears the optional native decoder hook.
func SetNativeVideoDecoderRunner(fn VideoDecoderRunner) {
	nativeVideoDecoderMu.Lock()
	nativeVideoDecoderRunner = fn
	nativeVideoDecoderMu.Unlock()
}

func currentNativeVideoDecoderRunner() VideoDecoderRunner {
	nativeVideoDecoderMu.RLock()
	fn := nativeVideoDecoderRunner
	nativeVideoDecoderMu.RUnlock()
	return fn
}

// VideoAccessUnit represents one reordered, depacketized frame ready for
// native VideoDecoder consumption.
type VideoAccessUnit struct {
	Data            []byte
	PTS             time.Duration
	IsKeyframe      bool
	ParamSetMissing bool // keyframe lacks inline SPS/PPS/VPS/seq-hdr; do not evict prior queued param-set frames
	Release         func()
}

func (cs *controllerSession) runVideoDecoder(ctx context.Context, cancel context.CancelFunc, track *webrtc.TrackRemote, codec protocol.VideoCodec, width, height, outWidth, outHeight int, chroma444 bool, hardwareDevice string, generation uint64, done chan struct{}) {
	endTimer := beginVideoHighResTimer()
	defer endTimer()
	endRealtime := mediaexec.BeginRealtimeMedia()
	defer endRealtime()
	runCtx, runCancel := context.WithCancel(ctx)
	unblockCleanup := func() {}
	defer func() {
		unblockCleanup()
		runCancel()
		cancel()
		cs.mu.Lock()
		isActive := cs.videoDecoderGeneration == generation
		if isActive {
			cs.videoDecoderStarted = false
			cs.videoDecoderCodec = ""
			cs.videoDecoderMode = ""
			cs.videoDecoderHardware = ""
			cs.videoDecoderTransport = ""
			cs.videoDecoderWidth = 0
			cs.videoDecoderHeight = 0
			cs.videoDecoderOutWidth = 0
			cs.videoDecoderOutHeight = 0
			cs.videoDecoderChroma444 = false
			cs.videoDecoderCancel = nil
			cs.videoDecoderDone = nil
		}
		shouldClearDeadline := isActive || cs.remoteVideoTrack == track
		cs.mu.Unlock()
		if shouldClearDeadline && !cs.closed.Load() {
			_ = track.SetReadDeadline(time.Time{})
		}
		close(done)
	}()
	if outWidth <= 0 || outHeight <= 0 {
		outWidth, outHeight = width, height
	}
	if runner := currentNativeVideoDecoderRunner(); runner != nil {
		cs.mu.Lock()
		mode := cs.videoDecoderMode
		cs.mu.Unlock()
		handled, nativeErr := runner(runCtx, cs, track, codec, width, height, outWidth, outHeight, chroma444, mode, hardwareDevice, generation)
		if handled {
			if nativeErr != nil && ctx.Err() == nil {
				if codec == protocol.VideoCodecH264 || codec == protocol.VideoCodecHEVC {
					cs.triggerNativeOnlyCodecFallback(generation, codec, nativeErr.Error())
					return
				}
				if hardwareDevice != "" && cs.tryHardwareDecoderFallback(generation, codec, nativeErr.Error()) {
					return
				}
				cs.reportVideoDecoderFailure(generation, nativeErr.Error())
			}
			return
		}
	}
	// Route B patent compliance: H.264 and HEVC MUST execute strictly via
	// internal/media native OS/GPU hardware APIs and NEVER invoke FFmpeg.
	if codec == protocol.VideoCodecH264 || codec == protocol.VideoCodecHEVC {
		detail := fmt.Sprintf(tr("%s native hardware decoding is unavailable on this PC."), strings.ToUpper(string(codec)))
		cs.triggerNativeOnlyCodecFallback(generation, codec, detail)
		return
	}
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		cs.reportVideoDecoderFailure(generation, fmt.Sprintf(tr("%s decoding requires ffmpeg on this PC."), strings.ToUpper(string(codec))))
		return
	}
	opts := videoDecoderOptions{
		Codec:          codec,
		UseLibdav1d:    desktopSupportsLibdav1d(),
		HardwareDevice: hardwareDevice,
		Width:          width,
		Height:         height,
		OutWidth:       outWidth,
		OutHeight:      outHeight,
		Chroma444:      chroma444,
		UseRawVideo:    desktopSupportsRawVideo(),
	}
	args := videoDecoderArgsForOptions(opts)
	if len(args) == 0 {
		cs.reportVideoDecoderFailure(generation, fmt.Sprintf(tr("%s FFmpeg decoding is disabled."), strings.ToUpper(string(codec))))
		return
	}
	outputFormat := videoDecoderOutputFormat(opts)
	cmd := exec.CommandContext(runCtx, ffmpeg, args...)
	mediaexec.ConfigureProcess(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cs.reportVideoDecoderFailure(generation, fmt.Sprintf(tr("Could not start the %s decoder."), strings.ToUpper(string(codec)))+": "+err.Error())
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cs.reportVideoDecoderFailure(generation, fmt.Sprintf(tr("Could not start the %s decoder."), strings.ToUpper(string(codec)))+": "+err.Error())
		return
	}
	stderr := newTailBuffer(16 << 10)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		cs.reportVideoDecoderFailure(generation, fmt.Sprintf(tr("Could not start the %s decoder."), strings.ToUpper(string(codec)))+": "+err.Error())
		return
	}
	// The windowless ffmpeg.exe decoder is always "background" to Windows:
	// keep it off EcoQoS efficiency cores so 90/120 fps decode keeps pace.
	_ = mediaexec.MarkRealtimeChild(cmd)
	var decodedFrames atomic.Int64
	err, feedErr := superviseDecoderPipes(
		runCtx,
		stdin,
		func() {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		},
		func() {
			_ = track.SetReadDeadline(time.Now())
		},
		func() error {
			return cs.feedVideoRTP(runCtx, runCancel, track, stdin, codec, width, height, hardwareDevice != "", &decodedFrames)
		},
		func() error {
			switch outputFormat {
			case videoDecoderOutputRawNV12:
				return cs.readRawNV12FramesScaled(runCtx, stdout, outWidth, outHeight, width, height, &decodedFrames)
			case videoDecoderOutputRawRGBA:
				return cs.readRawRGBAFramesScaled(runCtx, stdout, outWidth, outHeight, width, height, &decodedFrames)
			default:
				return cs.readY4MFramesWithCounter(runCtx, stdout, &decodedFrames)
			}
		},
	)
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return
	}
	if (err == nil || errors.Is(err, io.EOF) || errors.Is(err, context.Canceled)) && feedErr != nil {
		err = feedErr
	}
	if err == nil && waitErr != nil {
		err = waitErr
	}
	if err == nil {
		err = errors.New("video decoder exited unexpectedly")
	}
	detail := strings.TrimSpace(stderr.String())
	if detail == "" {
		detail = err.Error()
	}
	if hardwareDevice != "" && cs.tryHardwareDecoderFallback(generation, codec, detail) {
		return
	}
	cs.reportVideoDecoderFailure(generation, detail)
}

func superviseDecoderPipes(
	ctx context.Context,
	stdin io.Closer,
	killProc func(),
	onCancel func(),
	feedFn func() error,
	readFn func() error,
) (readErr error, feedErr error) {
	var killOnce sync.Once
	killDecoder := func() {
		killOnce.Do(func() {
			if stdin != nil {
				_ = stdin.Close()
			}
			if killProc != nil {
				killProc()
			}
		})
	}
	unblockDone := make(chan struct{})
	stopUnblock := context.AfterFunc(ctx, func() {
		defer close(unblockDone)
		if onCancel != nil {
			onCancel()
		}
		killDecoder()
	})
	var unblockOnce sync.Once
	unblockCleanup := func() {
		unblockOnce.Do(func() {
			if !stopUnblock() {
				<-unblockDone
			}
		})
	}
	defer unblockCleanup()

	feedDone := make(chan error, 1)
	go func() {
		err := feedFn()
		if err != nil {
			// Close stdin and terminate a wedged/silent decoder (e.g. unsupported
			// hwaccel dropping every frame without exiting) so readFn unblocks
			// immediately instead of deadlocking forever.
			killDecoder()
		} else if stdin != nil {
			_ = stdin.Close()
		}
		feedDone <- err
	}()
	readErr = readFn()
	if onCancel != nil {
		onCancel()
	}
	killDecoder()
	feedErr = <-feedDone
	unblockCleanup()
	return readErr, feedErr
}

func (cs *controllerSession) availableRoyaltyFreeFallbackCodecs() []protocol.VideoCodec {
	all := cs.availableVideoCodecs()
	out := make([]protocol.VideoCodec, 0, len(all))
	for _, c := range all {
		if c == protocol.VideoCodecH264 || c == protocol.VideoCodecHEVC {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (cs *controllerSession) triggerNativeOnlyCodecFallback(generation uint64, codec protocol.VideoCodec, detail string) {
	cs.mu.Lock()
	if cs.closed.Load() || cs.videoDecoderGeneration != generation || cs.activeVideoCodec != codec {
		cs.mu.Unlock()
		return
	}
	if cs.hardwareDecodeBlocked == nil {
		cs.hardwareDecodeBlocked = make(map[protocol.VideoCodec]bool)
	}
	cs.hardwareDecodeBlocked[codec] = true
	cs.mu.Unlock()
	cs.markNativeDecodeBlocked(codec)

	if cs.videoFallbackPending.CompareAndSwap(false, true) {
		target := protocol.NextVideoFallback(codec, cs.availableRoyaltyFreeFallbackCodecs())
		if target == protocol.VideoCodecAuto {
			cs.setVideoStatus(fmt.Sprintf(tr("%s decoder failed; video stopped"), strings.ToUpper(string(codec))))
			go cs.sendVideoStop(detail, codec)
			return
		}
		cs.setVideoStatus(fmt.Sprintf(tr("%s decoder failed; switching to %s"), strings.ToUpper(string(codec)), strings.ToUpper(string(target))))
		if cs.app != nil {
			cs.updateSessionUI(func() {
				if normalizePreferredVideoCodec(protocol.VideoCodec(cs.app.accountPrefs.DefaultCodec)) == codec {
					targetName := string(target)
					cs.app.settingsCodecIdx = codecIndex(targetName)
					cs.app.accountPrefs.DefaultCodec = targetName
					cs.app.persistSettingsChange(func(next *client.AccountPreferences) {
						next.DefaultCodec = targetName
					})
				}
			})
		}
		go cs.requestAgentVideoFallback(detail, codec, target)
	}
}

func (cs *controllerSession) tryHardwareDecoderFallback(generation uint64, codec protocol.VideoCodec, detail string) bool {
	cs.mu.Lock()
	active := !cs.closed.Load() && cs.activeVideoCodec == codec && cs.videoDecoderGeneration == generation
	mode := normalizeDesktopDecoderMode(cs.decoderMode)
	if active {
		if cs.hardwareDecodeBlocked == nil {
			cs.hardwareDecodeBlocked = make(map[protocol.VideoCodec]bool)
		}
		cs.hardwareDecodeBlocked[codec] = true
	}
	cs.mu.Unlock()
	if !active {
		return false
	}
	log.Printf("session %s %s hardware decoder failed; falling back to software: %s", cs.id, codec, detail)
	if mode == desktopDecoderModeHardware {
		cs.switchHardwareModeToAuto(fmt.Sprintf(tr("%s hardware decoding failed in this session; using software decoding."), codecDisplayLabel(codec)), true)
		return true
	}
	cs.setVideoStatus(fmt.Sprintf(tr("%s hardware decoder unavailable; using software."), strings.ToUpper(string(codec))))
	time.AfterFunc(150*time.Millisecond, cs.maybeStartVideoDecoder)
	return true
}

var (
	errIVFQueueOverflow     = errors.New("video IVF frame queue overflow")
	errRecoverableFrameDrop = errors.New("recoverable video frame drop")
)

func (cs *controllerSession) feedVideoRTP(ctx context.Context, cancel context.CancelFunc, track *webrtc.TrackRemote, dst io.Writer, codec protocol.VideoCodec, width, height int, hardware bool, decodedFrames *atomic.Int64) error {
	return cs.feedVideoRTPStream(
		ctx,
		cancel,
		cs.wrapRTPReaderWithFEC(track),
		track.SetReadDeadline,
		func() { cs.requestVideoKeyframe(track) },
		dst,
		codec,
		width,
		height,
		hardware,
		decodedFrames,
	)
}

func (cs *controllerSession) feedVideoRTPStream(
	ctx context.Context,
	cancel context.CancelFunc,
	readRTP func() (*rtp.Packet, error),
	setReadDeadline func(time.Time) error,
	requestPLI func(),
	dst io.Writer,
	codec protocol.VideoCodec,
	width, height int,
	hardware bool,
	decodedFrames *atomic.Int64,
) error {
	writer, err := newVideoIVFWriter(dst, codec, width, height)
	if err != nil {
		cs.setVideoStatus(fmt.Sprintf(tr("Could not prepare the %s stream."), strings.ToUpper(string(codec))) + ": " + err.Error())
		return err
	}
	defer func() { _ = writer.Close() }()
	// Clear any expired read deadline left over by a prior background pause / decoder stop.
	if setReadDeadline != nil {
		_ = setReadDeadline(time.Time{})
	}
	if decodedFrames == nil {
		decodedFrames = new(atomic.Int64)
	}

	feedCtx, feedCancel := context.WithCancel(ctx)
	defer feedCancel()

	packets := make(chan *rtp.Packet, 4096)
	readerDone := make(chan error, 1)
	readerExited := make(chan struct{})
	go func() {
		defer close(readerExited)
		for {
			packet, err := readRTP()
			if err != nil {
				readerDone <- err
				return
			}
			select {
			case packets <- packet:
			case <-feedCtx.Done():
				return
			}
		}
	}()
	defer func() {
		feedCancel()
		if setReadDeadline != nil {
			_ = setReadDeadline(time.Now())
		}
		<-readerExited
	}()

	var counters videoFeedCounters
	counters.waitingForKeyframe.Store(true)
	cs.setVideoWaitingKeyframe(true)

	frameQueue := make(chan queuedIVFFrame, videoIVFFrameQueueCap)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		runVideoIVFStdinWriter(feedCtx, writer, frameQueue, func(writeErr error) {
			counters.setErr(writeErr)
			feedCancel()
			if cancel != nil {
				cancel()
			}
		})
	}()

	watchdogDone := make(chan struct{})
	go func() {
		defer close(watchdogDone)
		runVideoDecoderWatchdog(feedCtx, &counters, videoWatchdogConfig{
			hardware:        hardware,
			firstFrameReady: func() bool { return decodedFrames.Load() > 0 },
			decodedCount:    decodedFrames.Load,
			requestPLI:      requestPLI,
			cancel: func() {
				feedCancel()
				if cancel != nil {
					cancel()
				}
			},
		})
	}()

	defer func() {
		feedCancel()
		// Cancel the parent decoder context BEFORE waiting on <-writerDone so
		// superviseDecoderPipes's context.AfterFunc closes stdin and kills
		// FFmpeg immediately, unblocking runVideoIVFStdinWriter if stdin.Write
		// is wedged when feedVideoRTP exits via readerDone or encodeErr.
		if cancel != nil {
			cancel()
		}
		close(frameQueue)
		<-writerDone
		<-watchdogDone
	}()

	reorderer := newRTPReorderer()
	assembler := newRTPFrameAssembler(codec)
	cs.syncVideoWaitingKeyframe(true, assembler.waitEpoch, assembler.lastWaitReason)
	if requestPLI != nil {
		requestPLI()
	}
	var lastGapLog time.Time
	var timer *time.Timer
	var timerC <-chan time.Time
	var timerDeadline time.Time
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			timerC = nil
			timerDeadline = time.Time{}
		}
	}
	reorderTimeout := func() time.Duration {
		coldStart := !cs.firstFrameReady.Load() && !cs.startedAt.IsZero() && time.Since(cs.startedAt) < videoWANColdStartWindow
		rtt := time.Duration(cs.measuredRTTMicros.Load()) * time.Microsecond
		jitter := time.Duration(cs.measuredJitterMicros.Load()) * time.Microsecond
		relay := cs.videoRelayActive.Load()
		timeout := videoReorderTimeoutForPathColdStart(relay, cs.wanDirectActive.Load(), coldStart, rtt, jitter)
		if assembler.waitingForKeyframe() {
			// Already stalled waiting for a keyframe: widen the reorder window so
			// late NACK/FEC-recovered packets can still complete the in-progress
			// keyframe AU instead of the gap flush killing it (0 fps lock).
			timeout = max(timeout, videoReorderTimeoutWhileStalled(relay, rtt, jitter))
		}
		return videoReorderTimeoutForFocus(timeout, !cs.isVideoWindowUnfocused(), relay, rtt, jitter)
	}
	syncTimer := func() {
		timeout := reorderTimeout()
		deadline, ok := reorderer.nextDeadline(timeout)
		if !ok {
			stopTimer()
			return
		}
		if timer != nil && !timerDeadline.IsZero() && absDuration(deadline.Sub(timerDeadline)) <= 2*time.Millisecond {
			return
		}
		wait := time.Until(deadline)
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		timerDeadline = deadline
		if timer == nil {
			timer = time.NewTimer(wait)
			timerC = timer.C
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(wait)
		timerC = timer.C
	}
	var encodeErr error
	queueOverflowed := false
	writeFrame := func(framePackets []*rtp.Packet) error {
		// P0: a whole access unit is complete and about to enter the decoder. This
		// is the start of the arrive -> decode clock; queueVideoFrame closes it.
		cs.videoTimings.markArrive(time.Now())
		encoded, err := writer.EncodeRTPFrame(framePackets)
		if err != nil {
			encodeErr = err
			return err
		}
		if encoded == nil {
			return nil
		}
		counters.noteFrameSubmitted(time.Now())
		isKey := isKeyframeFrameWithSeq(codec, framePackets, true)
		if enqueueIVFFrame(frameQueue, queuedIVFFrame{buf: encoded, isKeyframe: isKey}) {
			// Dropping a non-keyframe breaks the decoder's inter-frame reference
			// chain (videoIVFFrameQueueCap=60 already absorbs ~1s of jitter).
			// Reset the assembler to waitingForKeyframe and ask for one PLI
			// without tearing down the decoder so subsequent P-frames do not
			// decode garbage or freeze on broken references.
			queueOverflowed = true
			return errIVFQueueOverflow
		}
		return nil
	}
	writePackets := func(batch []*rtp.Packet, gap bool) bool {
		wasWaiting := assembler.waitingForKeyframe()
		queueOverflowed = false
		ok := assembler.pushBatch(batch, gap, writeFrame)
		counters.waitingForKeyframe.Store(assembler.waitingForKeyframe())
		cs.syncVideoWaitingKeyframe(assembler.waitingForKeyframe(), assembler.waitEpoch, assembler.lastWaitReason)
		if shouldRequestPLIOnGap(wasWaiting, assembler.waitingForKeyframe(), queueOverflowed) {
			if requestPLI != nil {
				requestPLI()
			}
			if now := time.Now(); now.Sub(lastGapLog) >= 5*time.Second {
				lastGapLog = now
				if queueOverflowed {
					log.Printf("session %s decoder stdin queue full; dropped non-keyframe and waiting for next keyframe", cs.id)
				} else {
					log.Printf("session %s RTP packet gap detected; waiting for next keyframe", cs.id)
				}
			}
		}
		return ok
	}
	var fecRx *videoFECReceiver
	var fecNotify <-chan struct{}
	if cs != nil {
		fecRx = cs.ensureFECReceiver()
		if fecRx != nil {
			fecNotify = fecRx.parityNotify()
		}
	}
	for {
		select {
		case <-feedCtx.Done():
			stopTimer()
			if err := counters.err(); err != nil {
				return err
			}
			return feedCtx.Err()
		case readErr := <-readerDone:
			stopTimer()
			if err := counters.err(); err != nil {
				return err
			}
			if readErr != nil {
				return readErr
			}
			return errors.New("video RTP track ended")
		case <-fecNotify:
			// Drain immediately buffered primary RTP packets first so FEC never
			// synthesizes or injects packets ahead of primaries already queued.
			for drained := 0; drained < 64; drained++ {
				select {
				case packet := <-packets:
					ready, gap := reorderer.push(packet)
					if len(ready) > 0 && !writePackets(ready, gap) {
						stopTimer()
						if err := counters.err(); err != nil {
							return err
						}
						if encodeErr != nil {
							return encodeErr
						}
						return errors.New("video IVF write failed")
					}
				default:
					drained = 64
				}
			}
			if cs != nil && cs.nativeMedia.fecEnabled.Load() && fecRx != nil {
				for _, rec := range fecRx.drainRecoverable() {
					ready, gap := reorderer.push(rec)
					if len(ready) > 0 && !writePackets(ready, gap) {
						stopTimer()
						if err := counters.err(); err != nil {
							return err
						}
						if encodeErr != nil {
							return encodeErr
						}
						return errors.New("video IVF write failed")
					}
				}
			}
			syncTimer()
		case packet := <-packets:
			ready, gap := reorderer.push(packet)
			if len(ready) > 0 && !writePackets(ready, gap) {
				stopTimer()
				if err := counters.err(); err != nil {
					return err
				}
				if encodeErr != nil {
					return encodeErr
				}
				return errors.New("video IVF write failed")
			}
			syncTimer()
		case <-timerC:
			timer = nil
			timerC = nil
			timerDeadline = time.Time{}
			ready, gap := reorderer.flushExpired(time.Now(), reorderTimeout())
			if len(ready) > 0 && !writePackets(ready, gap) {
				if err := counters.err(); err != nil {
					return err
				}
				if encodeErr != nil {
					return encodeErr
				}
				return errors.New("video IVF write failed")
			}
			syncTimer()
		}
	}
}

func shouldRequestPeriodicPLI(waitingForKeyframe, firstFrameReady bool, sinceLastRender time.Duration) bool {
	return waitingForKeyframe || (firstFrameReady && sinceLastRender >= videoRenderStallPLIThreshold)
}

func isDecoderStartupStalled(firstFrameReady bool, framesWritten int, sinceFirstWrite time.Duration, hardware bool) bool {
	if firstFrameReady || framesWritten < videoDecoderStallMinFrames || sinceFirstWrite <= 0 {
		return false
	}
	if hardware {
		return sinceFirstWrite >= videoHardwareStartupStallTimeout
	}
	return sinceFirstWrite >= videoSoftwareStartupStallTimeout
}

func isDecoderOutputStalled(firstFrameReady bool, framesWrittenSinceRender int, sinceLastRender time.Duration) bool {
	return firstFrameReady && framesWrittenSinceRender >= videoDecoderStallMinFrames && sinceLastRender >= videoDecoderStallTimeout
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func videoReorderTimeout(relay bool) time.Duration {
	if relay {
		return 180 * time.Millisecond
	}
	return 50 * time.Millisecond
}

func videoReorderTimeoutForRTT(relay bool, rtt time.Duration) time.Duration {
	return videoReorderTimeoutForNetwork(relay, rtt, 0)
}

const videoWANColdStartWindow = 10 * time.Second

func videoReorderTimeoutForPath(relay, wanDirect bool, rtt, jitter time.Duration) time.Duration {
	return videoReorderTimeoutForPathColdStart(relay, wanDirect, rtt <= 0 && jitter <= 0, rtt, jitter)
}

// videoReorderTimeoutForPathColdStart keeps a 140ms reorder floor on cross-ISP
// WAN P2P (srflx/prflx) while the session is still waiting for its first frame,
// even after RTCP has measured a small RTT/jitter. A 50ms cold-start wait makes
// a slightly reordered Frame 0 keyframe burst time out and leaves the session at
// 0 fps until the next PLI; once the first frame is on screen the normal
// dynamic timeout (which already grows with jitter) takes over.
func videoReorderTimeoutForPathColdStart(relay, wanDirect, coldStart bool, rtt, jitter time.Duration) time.Duration {
	if !relay && wanDirect && coldStart {
		const wanColdStartFloor = 140 * time.Millisecond
		if rtt <= 0 && jitter <= 0 {
			return wanColdStartFloor
		}
		return max(wanColdStartFloor, videoReorderTimeoutForNetwork(relay, rtt, jitter))
	}
	return videoReorderTimeoutForNetwork(relay, rtt, jitter)
}

func videoReorderTimeoutForNetwork(relay bool, rtt, jitter time.Duration) time.Duration {
	base := videoReorderTimeout(relay)
	if rtt < 0 {
		rtt = 0
	}
	if jitter < 0 {
		jitter = 0
	}
	if rtt == 0 && jitter == 0 {
		return base
	}
	if relay {
		headroom := max(50*time.Millisecond, 3*jitter)
		dynamic := 2*rtt + headroom
		capTimeout := 350 * time.Millisecond
		if jitter > 0 {
			capTimeout = min(350*time.Millisecond+2*jitter, 400*time.Millisecond)
		}
		return max(base, min(dynamic, capTimeout))
	}
	headroom := max(40*time.Millisecond, 3*jitter)
	dynamic := 2*rtt + headroom
	capTimeout := 250 * time.Millisecond
	if jitter > 0 {
		capTimeout = min(250*time.Millisecond+2*jitter, 360*time.Millisecond)
	}
	return min(max(dynamic, 50*time.Millisecond), capTimeout)
}

// videoReorderTimeoutWhileStalled is the reorder window used while the frame
// assembler is already stuck waiting for a keyframe. On a congested path the
// NACK retransmits and FEC recovery of a large keyframe queue behind the flood
// and often land later than the healthy-path window; flushing the gap early then
// discards the whole in-progress keyframe AU and locks the session at 0 fps
// until the next keyframe (20s periodic GOP). While stalled, the periodic PLI
// watchdog ticker keeps running independently of this window, so waiting longer
// never delays recovery — it only gives late packets a chance to complete the AU.
// Field evidence 2026-12-11: P2P Direct srflx pair, RTT 36.9ms / jitter 10.34ms,
// reorder window ~114ms, keyframe AU killed by a single late packet -> 0 fps with
// a PLI storm every ~8.75s, while TURN at the same bitrate was smooth.
func videoReorderTimeoutWhileStalled(relay bool, rtt, jitter time.Duration) time.Duration {
	if rtt < 0 {
		rtt = 0
	}
	if jitter < 0 {
		jitter = 0
	}
	headroom := max(150*time.Millisecond, 3*jitter)
	if relay {
		return min(max(2*rtt+headroom, 200*time.Millisecond), 400*time.Millisecond)
	}
	return min(max(3*rtt+headroom, 250*time.Millisecond), 400*time.Millisecond)
}

func videoReorderTimeoutWhileUnfocused(relay bool, rtt, jitter time.Duration) time.Duration {
	if rtt < 0 {
		rtt = 0
	}
	if jitter < 0 {
		jitter = 0
	}
	headroom := max(150*time.Millisecond, 3*jitter)
	if relay {
		return min(max(2*rtt+headroom, 250*time.Millisecond), 400*time.Millisecond)
	}
	return min(max(3*rtt+headroom, 250*time.Millisecond), 400*time.Millisecond)
}

func videoReorderTimeoutForFocus(timeout time.Duration, focused, relay bool, rtt, jitter time.Duration) time.Duration {
	if focused {
		return timeout
	}
	return max(timeout, videoReorderTimeoutWhileUnfocused(relay, rtt, jitter))
}

func (cs *controllerSession) isVideoWindowUnfocused() bool {
	if cs == nil || cs.app == nil || cs.app.sessionWin.Load() == nil {
		return false
	}
	return !cs.sessionWinFocused.Load()
}

func (cs *controllerSession) nudgeVideoOnFocus() {
	cs.nudgeVideoOnFocusWith(func() {
		cs.mu.Lock()
		track := cs.remoteVideoTrack
		cs.mu.Unlock()
		if track != nil {
			cs.requestVideoKeyframe(track)
		}
	})
}

func (cs *controllerSession) nudgeVideoOnFocusWith(requestPLI func()) {
	if cs == nil || cs.closed.Load() || cs.isNonDesktopMode() || !cs.isActiveTab() {
		return
	}
	if cs.hasMoreVideoFramesToDraw() {
		var win *mygo.Window
		if cs.app != nil {
			win = cs.app.sessionWin.Load()
		}
		if win != nil || cs.videoPresent.invalidateFn != nil {
			cs.forceVideoRedraw(win)
		}
	}
	if cs.videoWaitingKeyframe.Load() && requestPLI != nil {
		requestPLI()
	}
}

// shouldRequestPLIOnGap decides whether a gap/queue-overflow observed while
// assembling frames should fire an immediate PLI. While the assembler is
// already waiting for a keyframe, the 2s periodic PLI watchdog already keeps
// the agent recovering, so extra gap-driven PLIs only feed the agent's 3-in-8s
// PLI-storm detector and deepen the restart/step-down loop (field 2026-12-11:
// storm every ~8.75s). PLI is therefore fired on the transition INTO waiting
// (or on decoder-queue overflow, which is a different stall signal), not on
// every repeated gap while already waiting.
func shouldRequestPLIOnGap(wasWaiting, nowWaiting, queueOverflowed bool) bool {
	return queueOverflowed || (!wasWaiting && nowWaiting)
}

func decoderThreads() int {
	return min(max(runtime.NumCPU()/2, 2), 8)
}

const (
	videoDecoderOutputY4M     = "y4m"
	videoDecoderOutputRawNV12 = "raw_nv12"
	videoDecoderOutputRawRGBA = "raw_rgba"
)

type videoDecoderOptions struct {
	Codec          protocol.VideoCodec
	UseLibdav1d    bool
	HardwareDevice string
	Width          int
	Height         int
	OutWidth       int
	OutHeight      int
	Chroma444      bool
	UseRawVideo    bool
}

func videoDecoderOutputFormat(opts videoDecoderOptions) string {
	if opts.HardwareDevice != "" {
		if opts.UseRawVideo {
			return videoDecoderOutputRawNV12
		}
		return videoDecoderOutputY4M
	}
	if opts.UseRawVideo && opts.Width > 0 && opts.Height > 0 {
		if opts.Chroma444 {
			return videoDecoderOutputRawRGBA
		}
		return videoDecoderOutputRawNV12
	}
	return videoDecoderOutputY4M
}

func videoDecoderArgs() []string {
	return videoDecoderArgsForCodec(protocol.VideoCodecAuto, false)
}

func videoDecoderArgsForCodec(codec protocol.VideoCodec, useLibdav1d bool) []string {
	return videoDecoderArgsForCodecWithHardware(codec, useLibdav1d, "", 0, 0)
}

func videoDecoderArgsForCodecWithHardware(codec protocol.VideoCodec, useLibdav1d bool, hardwareDevice string, width, height int) []string {
	return videoDecoderArgsForOptions(videoDecoderOptions{
		Codec:          codec,
		UseLibdav1d:    useLibdav1d,
		HardwareDevice: hardwareDevice,
		Width:          width,
		Height:         height,
		UseRawVideo:    hardwareDevice != "",
	})
}

func shouldUseDecoderFilterThreads(opts videoDecoderOptions) bool {
	outputFormat := videoDecoderOutputFormat(opts)
	if outputFormat == videoDecoderOutputRawRGBA {
		return true
	}
	if outputFormat == videoDecoderOutputRawNV12 &&
		opts.Width > 0 && opts.Height > 0 &&
		opts.OutWidth > 0 && opts.OutHeight > 0 &&
		(opts.OutWidth != opts.Width || opts.OutHeight != opts.Height) {
		return true
	}
	return false
}

func videoDecoderArgsForOptions(opts videoDecoderOptions) []string {
	// Route B patent compliance: never emit FFmpeg decoder args for H.264 or HEVC.
	if opts.Codec == protocol.VideoCodecH264 || opts.Codec == protocol.VideoCodecHEVC {
		return nil
	}
	threads := decoderThreads()
	if opts.HardwareDevice != "" {
		// Multi-threaded frame submission on d3d11va/videotoolbox queues multiple
		// GPU surfaces before emitting frame 1, adding decode latency and surface
		// pool stalls. Submit synchronously with a single host thread instead.
		threads = 1
	}
	args := []string{
		"-hide_banner", "-loglevel", "warning", "-nostats", "-nostdin",
		"-probesize", "32768", "-analyzeduration", "0", "-fpsprobesize", "0", "-max_error_rate", "1", "-flags", "low_delay",
		"-max_pixels", fmt.Sprintf("%d", maxY4MPixels),
		"-threads", strconv.Itoa(threads),
	}
	// CRITICAL Scope Guard: inject -filter_threads ONLY when FFmpeg outputs RGBA
	// or performs cross-resolution Lanczos prescaling. Never pass -filter_threads
	// on 1:1 rawvideo nv12 decode (which regresses AV1 libdav1d NV12 throughput).
	if shouldUseDecoderFilterThreads(opts) {
		args = append(args, "-filter_threads", strconv.Itoa(min(4, decoderThreads())))
	}
	if opts.HardwareDevice != "" {
		args = append(args,
			"-hwaccel", opts.HardwareDevice,
			"-hwaccel_output_format", hardwareOutputFormat(opts.HardwareDevice),
			"-c:v", string(opts.Codec),
		)
	} else {
		if opts.Codec == protocol.VideoCodecVP9 || opts.Codec == protocol.VideoCodecVP8 {
			args = append(args, "-thread_type", "slice")
		}
		if opts.Codec == protocol.VideoCodecAV1 {
			if opts.UseLibdav1d {
				args = append(args, "-c:v", "libdav1d", "-max_frame_delay", "1")
			} else {
				args = append(args, "-thread_type", "slice")
			}
		}
	}
	args = append(args,
		"-f", "ivf", "-i", "pipe:0",
		// Keep 1:1 input-to-output frames; otherwise a 90 kHz IVF timebase with a
		// >32 KB keyframe causes FFmpeg's default CFR output to duplicate frames.
		"-fps_mode", "passthrough",
	)
	switch videoDecoderOutputFormat(opts) {
	case videoDecoderOutputRawNV12:
		outW, outH := opts.Width, opts.Height
		scaleFlags := "fast_bilinear"
		if opts.OutWidth > 0 && opts.OutHeight > 0 && (opts.OutWidth != opts.Width || opts.OutHeight != opts.Height) {
			outW, outH = opts.OutWidth, opts.OutHeight
			scaleFlags = "lanczos"
		}
		var vf string
		if opts.HardwareDevice != "" {
			vf = "hwdownload,format=nv12"
			if outW > 0 && outH > 0 {
				// Guard rawvideo byte-stream alignment against an in-flight old-resolution
				// keyframe racing past ControlVideoStatus; 1:1 dimensions pass through
				// without scaling, while shrink >= 1.95 uses Lanczos in FFmpeg.
				vf = fmt.Sprintf("hwdownload,format=nv12,scale=%d:%d:flags=%s", outW, outH, scaleFlags)
			}
		} else {
			// Direct software 4:2:0 NV12 rawvideo eliminates Y4M framing and Go
			// scalar interleaveChromaNV12 while supporting background Lanczos prescale.
			vf = fmt.Sprintf("scale=%d:%d:flags=%s:in_color_matrix=bt709:out_color_matrix=bt709,format=nv12", outW, outH, scaleFlags)
		}
		// Output -threads 1 is mandatory for -f rawvideo: otherwise FFmpeg's
		// auto-threaded rawvideo encoder holds 1 full decoded frame internally
		// until frame N+1 arrives (+16.7..260ms sticky lag).
		return append(args,
			"-vf", vf,
			"-threads", "1",
			"-flush_packets", "1",
			"-f", "rawvideo", "-pix_fmt", "nv12", "pipe:1",
		)
	case videoDecoderOutputRawRGBA:
		// Let FFmpeg/swscale convert 4:4:4 YUV -> RGBA instead of pure-Go scalar
		// convertYUV444ToRGBA, while guarding rawvideo framing against
		// stale-resolution keyframes via explicit scale dimensions. Use bilinear
		// at native 1:1 (exact white 255,255,255) and Lanczos when pre-scaling
		// down to the physical viewport to prevent MyGo main-thread halveInto().
		outW, outH := opts.Width, opts.Height
		scaleFlags := "bilinear"
		if opts.OutWidth > 0 && opts.OutHeight > 0 && (opts.OutWidth != opts.Width || opts.OutHeight != opts.Height) {
			outW, outH = opts.OutWidth, opts.OutHeight
			scaleFlags = "lanczos"
		}
		vf := fmt.Sprintf("scale=%d:%d:flags=%s:in_color_matrix=bt709,format=rgba", outW, outH, scaleFlags)
		return append(args,
			"-vf", vf,
			"-threads", "1",
			"-flush_packets", "1",
			"-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1",
		)
	default:
		if opts.HardwareDevice != "" {
			return append(args,
				"-vf", "hwdownload,format=nv12,format=yuv420p",
				"-strict", "-1", "-flush_packets", "1", "-f", "yuv4mpegpipe", "pipe:1",
			)
		}
		return append(args, "-strict", "-1", "-flush_packets", "1", "-f", "yuv4mpegpipe", "pipe:1")
	}
}

func hardwareOutputFormat(device string) string {
	switch strings.ToLower(strings.TrimSpace(device)) {
	case "d3d11va":
		return "d3d11"
	case "videotoolbox":
		return "videotoolbox_vld"
	case "vaapi":
		return "vaapi"
	case "cuda":
		return "cuda"
	case "dxva2":
		return "dxva2_vld"
	default:
		return strings.TrimSpace(device)
	}
}

type rtpFrameAssembler struct {
	codec                         protocol.VideoCodec
	dropUntilMarker               bool
	dropUntilKeyframe             bool
	seenInitialKeyframe           bool
	requireAV1SeqHeaderOnRecovery bool
	waitEpoch                     uint64
	lastWaitReason                string
	framePackets                  []*rtp.Packet
}

func newRTPFrameAssembler(codec protocol.VideoCodec) *rtpFrameAssembler {
	return &rtpFrameAssembler{
		codec:             codec,
		dropUntilMarker:   true,
		dropUntilKeyframe: true,
		waitEpoch:         1,
		lastWaitReason:    "init",
	}
}

func (a *rtpFrameAssembler) setRequireAV1SeqHeaderOnRecovery(require bool) {
	if a != nil {
		a.requireAV1SeqHeaderOnRecovery = require
	}
}

func (a *rtpFrameAssembler) waitingForKeyframe() bool {
	return a.dropUntilKeyframe
}

func (a *rtpFrameAssembler) enterKeyframeWait(reason string, forceNewEpoch bool) {
	if !a.dropUntilKeyframe || forceNewEpoch {
		a.waitEpoch++
	}
	a.dropUntilKeyframe = true
	if reason != "" {
		a.lastWaitReason = reason
	}
}

func (a *rtpFrameAssembler) requestKeyframeReset() {
	a.requestKeyframeResetWithReason("decode_reset")
}

func (a *rtpFrameAssembler) requestKeyframeResetWithReason(reason string) {
	a.enterKeyframeWait(reason, true)
	a.dropUntilMarker = false
	a.framePackets = a.framePackets[:0]
}

func (a *rtpFrameAssembler) pushBatch(batch []*rtp.Packet, gap bool, writeFrame func([]*rtp.Packet) error) bool {
	if gap {
		a.dropUntilMarker = true
		a.enterKeyframeWait("rtp_gap", false)
		a.framePackets = a.framePackets[:0]
	}
	var lastSeq uint16
	hasLastSeq := false
	for _, packet := range batch {
		if packet == nil || len(packet.Payload) == 0 {
			continue
		}
		midBatchGap := hasLastSeq && packet.SequenceNumber != uint16(lastSeq+1)
		lastSeq = packet.SequenceNumber
		hasLastSeq = true
		if midBatchGap {
			a.framePackets = a.framePackets[:0]
			a.enterKeyframeWait("mid_batch_gap", false)
			a.dropUntilMarker = true
		}
		if a.dropUntilMarker {
			if isFrameStart(a.codec, packet) {
				// Reorder gap ended right on a fresh frame boundary; evaluate this
				// new frame immediately so we do not discard a keyframe waiting for Marker.
				a.dropUntilMarker = false
			} else {
				if packet.Marker {
					a.dropUntilMarker = false
				}
				continue
			}
		}
		sameTimestampStart := (a.codec == protocol.VideoCodecVP8 || a.codec == protocol.VideoCodecVP9) && isFrameStart(a.codec, packet)
		if len(a.framePackets) > 0 && (packet.Timestamp != a.framePackets[0].Timestamp || sameTimestampStart) {
			// Previous frame was truncated before its Marker (e.g. during encoder
			// restart). Never concatenate it with the next frame; discard and wait
			// for a complete keyframe.
			a.framePackets = a.framePackets[:0]
			a.enterKeyframeWait("truncated_frame", false)
			if !isFrameStart(a.codec, packet) {
				if !packet.Marker {
					a.dropUntilMarker = true
				}
				continue
			}
		}
		a.framePackets = append(a.framePackets, packet)
		if !packet.Marker {
			continue
		}
		if a.dropUntilKeyframe {
			allowAV1FrameHeader := a.seenInitialKeyframe && !(a.codec == protocol.VideoCodecAV1 && a.requireAV1SeqHeaderOnRecovery)
			if !isKeyframeFrameWithSeq(a.codec, a.framePackets, allowAV1FrameHeader) {
				a.framePackets = a.framePackets[:0]
				continue
			}
			a.dropUntilKeyframe = false
			a.seenInitialKeyframe = true
		}
		if err := writeFrame(a.framePackets); err != nil {
			if errors.Is(err, errIVFQueueOverflow) {
				a.requestKeyframeResetWithReason("queue_overflow")
				continue
			}
			if errors.Is(err, errRecoverableFrameDrop) {
				a.requestKeyframeResetWithReason("recoverable_drop")
				continue
			}
			return false
		}
		a.framePackets = a.framePackets[:0]
	}
	return true
}

func isFrameStart(codec protocol.VideoCodec, pkt *rtp.Packet) bool {
	if pkt == nil || len(pkt.Payload) == 0 {
		return false
	}
	switch codec {
	case protocol.VideoCodecVP8:
		parsed := &codecs.VP8Packet{}
		_, err := parsed.Unmarshal(pkt.Payload)
		return err == nil && parsed.S == 1 && parsed.PID == 0
	case protocol.VideoCodecVP9:
		parsed := &codecs.VP9Packet{}
		_, err := parsed.Unmarshal(pkt.Payload)
		return err == nil && parsed.B
	case protocol.VideoCodecAV1:
		parsed := &codecs.AV1Depacketizer{}
		_, err := parsed.Unmarshal(pkt.Payload)
		return err == nil && !parsed.Z
	case protocol.VideoCodecH264:
		naluType := pkt.Payload[0] & 0x1f
		if naluType >= 1 && naluType <= 23 {
			return true
		}
		if naluType == 24 {
			return len(pkt.Payload) >= 3
		}
		if naluType == 28 || naluType == 29 {
			return len(pkt.Payload) >= 2 && (pkt.Payload[1]&0x80) != 0
		}
		return false
	case protocol.VideoCodecHEVC:
		if len(pkt.Payload) < 2 {
			return false
		}
		naluType := (pkt.Payload[0] >> 1) & 0x3f
		if naluType > 50 {
			return false
		}
		return (&codecs.H265Depacketizer{}).IsPartitionHead(pkt.Payload)
	default:
		return false
	}
}

func isKeyframeFrame(codec protocol.VideoCodec, packets []*rtp.Packet) bool {
	return isKeyframeFrameWithSeq(codec, packets, false)
}

func isKeyframeFrameWithSeq(codec protocol.VideoCodec, packets []*rtp.Packet, allowAV1FrameHeader bool) bool {
	if len(packets) == 0 || len(packets[0].Payload) == 0 {
		return false
	}
	switch codec {
	case protocol.VideoCodecVP8:
		packet := &codecs.VP8Packet{}
		payload, err := packet.Unmarshal(packets[0].Payload)
		return err == nil && packet.S == 1 && len(payload) > 0 && payload[0]&0x01 == 0
	case protocol.VideoCodecVP9:
		packet := &codecs.VP9Packet{}
		_, err := packet.Unmarshal(packets[0].Payload)
		return err == nil && packet.B && !packet.P
	case protocol.VideoCodecAV1:
		return isAV1KeyframeStart(packets[0].Payload, allowAV1FrameHeader)
	case protocol.VideoCodecH264:
		return isH264KeyframePackets(packets, !allowAV1FrameHeader)
	case protocol.VideoCodecHEVC:
		return isHEVCKeyframePackets(packets, !allowAV1FrameHeader)
	default:
		return false
	}
}

func isH264KeyframePackets(packets []*rtp.Packet, requireParamSets bool) bool {
	var hasSPS, hasPPS, hasIDR bool
	note := func(t byte) {
		switch t {
		case 7:
			hasSPS = true
		case 8:
			hasPPS = true
		case 5:
			hasIDR = true
		}
	}
	for _, pkt := range packets {
		if pkt == nil || len(pkt.Payload) == 0 {
			continue
		}
		p := pkt.Payload
		naluType := p[0] & 0x1f
		switch {
		case naluType >= 1 && naluType <= 23:
			note(naluType)
		case naluType == 24:
			off := 1
			for off+2 <= len(p) {
				sz := int(binary.BigEndian.Uint16(p[off : off+2]))
				off += 2
				if sz == 0 || off+sz > len(p) {
					break
				}
				note(p[off] & 0x1f)
				off += sz
			}
		case naluType == 28 || naluType == 29:
			if len(p) >= 2 && (p[1]&0x80) != 0 {
				note(p[1] & 0x1f)
			}
		}
		if hasIDR && (!requireParamSets || (hasSPS && hasPPS)) {
			return true
		}
	}
	return false
}

func isHEVCIRAPNALType(t byte) bool {
	return t >= 16 && t <= 21
}

func isHEVCKeyframePackets(packets []*rtp.Packet, requireParamSets bool) bool {
	var hasVPS, hasSPS, hasPPS, hasIRAP bool
	note := func(t byte) {
		switch {
		case t == 32:
			hasVPS = true
		case t == 33:
			hasSPS = true
		case t == 34:
			hasPPS = true
		case isHEVCIRAPNALType(t):
			hasIRAP = true
		}
	}
	for _, pkt := range packets {
		if pkt == nil || len(pkt.Payload) < 2 {
			continue
		}
		p := pkt.Payload
		naluType := (p[0] >> 1) & 0x3f
		switch {
		case naluType < 48:
			note(naluType)
		case naluType == 48:
			off := 2
			for off+2 <= len(p) {
				sz := int(binary.BigEndian.Uint16(p[off : off+2]))
				off += 2
				if sz == 0 || off+sz > len(p) {
					break
				}
				note((p[off] >> 1) & 0x3f)
				off += sz
			}
		case naluType == 49:
			if len(p) >= 3 && (p[2]&0x80) != 0 {
				note(p[2] & 0x3f)
			}
		}
		if hasIRAP && (!requireParamSets || (hasVPS && hasSPS && hasPPS)) {
			return true
		}
	}
	return false
}

func depacketizeAnnexBFrame(codec protocol.VideoCodec, packets []*rtp.Packet) (*[]byte, error) {
	if len(packets) == 0 {
		return nil, nil
	}
	bp := acquireIVFFrameBuf()
	switch codec {
	case protocol.VideoCodecH264:
		var pkt codecs.H264Packet
		inFUA := false
		for _, rtpPkt := range packets {
			if rtpPkt == nil || len(rtpPkt.Payload) == 0 {
				continue
			}
			naluType := rtpPkt.Payload[0] & 0x1f
			if naluType == 28 {
				if len(rtpPkt.Payload) < 2 {
					releaseIVFFrameBuf(bp)
					return nil, errors.New("h264 FU-A packet too short")
				}
				isStart := (rtpPkt.Payload[1] & 0x80) != 0
				isEnd := (rtpPkt.Payload[1] & 0x40) != 0
				if !inFUA && !isStart {
					releaseIVFFrameBuf(bp)
					return nil, errors.New("h264 FU-A fragment missing start bit")
				}
				if isStart {
					pkt = codecs.H264Packet{}
					inFUA = true
				}
				if isEnd {
					inFUA = false
				}
			} else {
				inFUA = false
			}
			out, err := pkt.Unmarshal(rtpPkt.Payload)
			if err != nil {
				releaseIVFFrameBuf(bp)
				return nil, err
			}
			if len(out) > 0 {
				*bp = append(*bp, out...)
			}
		}
		if inFUA {
			releaseIVFFrameBuf(bp)
			return nil, nil
		}
	case protocol.VideoCodecHEVC:
		var depkt codecs.H265Depacketizer
		for _, rtpPkt := range packets {
			if rtpPkt == nil || len(rtpPkt.Payload) == 0 {
				continue
			}
			out, err := depkt.Unmarshal(rtpPkt.Payload)
			if err != nil {
				releaseIVFFrameBuf(bp)
				return nil, err
			}
			if len(out) > 0 {
				*bp = append(*bp, out...)
			}
		}
	default:
		releaseIVFFrameBuf(bp)
		return nil, fmt.Errorf("unsupported Annex-B codec %q", codec)
	}
	if len(*bp) == 0 {
		releaseIVFFrameBuf(bp)
		return nil, nil
	}
	return bp, nil
}

// RunVideoRTPIngest reads RTP packets from track, reorders, assembles frames,
// depacketizes Annex-B / OBU access units, runs the stall/PLI watchdog, and
// invokes onAccessUnit for each complete frame (used by M10 native decoder).
func (cs *controllerSession) RunVideoRTPIngest(
	ctx context.Context,
	cancel context.CancelFunc,
	track *webrtc.TrackRemote,
	codec protocol.VideoCodec,
	hardware bool,
	decodedFrames *atomic.Int64,
	onAccessUnit func(VideoAccessUnit) error,
) error {
	if track == nil {
		return errors.New("video RTP track is nil")
	}
	if onAccessUnit == nil {
		return errors.New("video access unit callback is nil")
	}
	return cs.runVideoRTPIngestStream(
		ctx,
		cancel,
		cs.wrapRTPReaderWithFEC(track),
		track.SetReadDeadline,
		func() { cs.requestVideoKeyframe(track) },
		codec,
		hardware,
		decodedFrames,
		onAccessUnit,
	)
}

func (cs *controllerSession) runVideoRTPIngestStream(
	ctx context.Context,
	cancel context.CancelFunc,
	readRTP func() (*rtp.Packet, error),
	setReadDeadline func(time.Time) error,
	requestPLI func(),
	codec protocol.VideoCodec,
	hardware bool,
	decodedFrames *atomic.Int64,
	onAccessUnit func(VideoAccessUnit) error,
) error {
	if setReadDeadline != nil {
		_ = setReadDeadline(time.Time{})
	}
	if decodedFrames == nil {
		decodedFrames = new(atomic.Int64)
	}
	feedCtx, feedCancel := context.WithCancel(ctx)
	defer feedCancel()

	packets := make(chan *rtp.Packet, 4096)
	readerDone := make(chan error, 1)
	readerExited := make(chan struct{})
	go func() {
		defer close(readerExited)
		for {
			packet, err := readRTP()
			if err != nil {
				readerDone <- err
				return
			}
			select {
			case packets <- packet:
			case <-feedCtx.Done():
				return
			}
		}
	}()
	defer func() {
		feedCancel()
		if setReadDeadline != nil {
			_ = setReadDeadline(time.Now())
		}
		<-readerExited
	}()

	var counters videoFeedCounters
	counters.waitingForKeyframe.Store(true)
	cs.setVideoWaitingKeyframe(true)
	watchdogDone := make(chan struct{})
	go func() {
		defer close(watchdogDone)
		runVideoDecoderWatchdog(feedCtx, &counters, videoWatchdogConfig{
			hardware:        hardware,
			firstFrameReady: func() bool { return decodedFrames.Load() > 0 },
			decodedCount:    decodedFrames.Load,
			requestPLI:      requestPLI,
			cancel: func() {
				feedCancel()
				if cancel != nil {
					cancel()
				}
			},
		})
	}()
	defer func() {
		feedCancel()
		if cancel != nil {
			cancel()
		}
		<-watchdogDone
	}()

	reorderer := newRTPReorderer()
	assembler := newRTPFrameAssembler(codec)
	// Native hardware AV1 decoders (e.g. Windows Media Foundation D3D11VA MFT)
	// require OBU_SEQUENCE_HEADER (N=1) on recovery after a gap/reset; accepting
	// a headerless Packet-2-only OBU_FRAME stalls hardware decode.
	assembler.setRequireAV1SeqHeaderOnRecovery(true)
	cs.syncVideoWaitingKeyframe(true, assembler.waitEpoch, assembler.lastWaitReason)
	if requestPLI != nil {
		requestPLI()
	}
	var hasBaseTS bool
	var lastTS uint32
	var unwrappedPTS uint64
	seenKeyframe := false
	nextPTS := func(ts uint32) time.Duration {
		if !hasBaseTS {
			hasBaseTS = true
			lastTS = ts
			return 0
		}
		delta := uint32(ts - lastTS)
		if delta > 0 && delta < 0x80000000 {
			unwrappedPTS += uint64(delta)
			lastTS = ts
		}
		return time.Duration(unwrappedPTS) * time.Second / 90000
	}

	var timer *time.Timer
	var timerC <-chan time.Time
	var timerDeadline time.Time
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			timerC = nil
			timerDeadline = time.Time{}
		}
	}
	reorderTimeout := func() time.Duration {
		coldStart := !cs.firstFrameReady.Load() && !cs.startedAt.IsZero() && time.Since(cs.startedAt) < videoWANColdStartWindow
		rtt := time.Duration(cs.measuredRTTMicros.Load()) * time.Microsecond
		jitter := time.Duration(cs.measuredJitterMicros.Load()) * time.Microsecond
		relay := cs.videoRelayActive.Load()
		timeout := videoReorderTimeoutForPathColdStart(relay, cs.wanDirectActive.Load(), coldStart, rtt, jitter)
		if assembler.waitingForKeyframe() {
			// Already stalled waiting for a keyframe: widen the reorder window so
			// late NACK/FEC-recovered packets can still complete the in-progress
			// keyframe AU instead of the gap flush killing it (0 fps lock).
			timeout = max(timeout, videoReorderTimeoutWhileStalled(relay, rtt, jitter))
		}
		return videoReorderTimeoutForFocus(timeout, !cs.isVideoWindowUnfocused(), relay, rtt, jitter)
	}
	syncTimer := func() {
		timeout := reorderTimeout()
		deadline, ok := reorderer.nextDeadline(timeout)
		if !ok {
			stopTimer()
			return
		}
		if timer != nil && !timerDeadline.IsZero() && absDuration(deadline.Sub(timerDeadline)) <= 2*time.Millisecond {
			return
		}
		wait := time.Until(deadline)
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		timerDeadline = deadline
		if timer == nil {
			timer = time.NewTimer(wait)
			timerC = timer.C
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(wait)
		timerC = timer.C
	}

	var sinkErr error
	droppedRecoverable := false
	writeFrame := func(framePackets []*rtp.Packet) error {
		if len(framePackets) == 0 {
			return nil
		}
		// P0: a whole access unit is complete and about to enter the decoder.
		cs.videoTimings.markArrive(time.Now())
		isKey := isKeyframeFrameWithSeq(codec, framePackets, codec != protocol.VideoCodecAV1)
		paramSetMissing := isKey && !isKeyframeFrameWithSeq(codec, framePackets, false)
		if !seenKeyframe && !isKey {
			return nil
		}
		bp, recoverable, err := depacketizeNativeFrameForIngest(codec, framePackets)
		if err != nil {
			if recoverable {
				seenKeyframe = false
				droppedRecoverable = true
				return errRecoverableFrameDrop
			}
			sinkErr = err
			return err
		}
		if bp == nil {
			return nil
		}
		seenKeyframe = true
		counters.noteFrameSubmitted(time.Now())
		pts := nextPTS(framePackets[0].Timestamp)
		var releaseOnce sync.Once
		au := VideoAccessUnit{
			Data:            *bp,
			PTS:             pts,
			IsKeyframe:      isKey,
			ParamSetMissing: paramSetMissing,
			Release: func() {
				releaseOnce.Do(func() {
					releaseIVFFrameBuf(bp)
				})
			},
		}
		err = onAccessUnit(au)
		if err != nil {
			au.Release()
			if errors.Is(err, errRecoverableFrameDrop) {
				seenKeyframe = false
				droppedRecoverable = true
				return errRecoverableFrameDrop
			}
			sinkErr = err
			return err
		}
		return nil
	}
	writePackets := func(batch []*rtp.Packet, gap bool) bool {
		wasWaiting := assembler.waitingForKeyframe()
		droppedRecoverable = false
		ok := assembler.pushBatch(batch, gap, writeFrame)
		counters.waitingForKeyframe.Store(assembler.waitingForKeyframe())
		cs.syncVideoWaitingKeyframe(assembler.waitingForKeyframe(), assembler.waitEpoch, assembler.lastWaitReason)
		if requestPLI != nil && shouldRequestPLIOnGap(wasWaiting, assembler.waitingForKeyframe(), droppedRecoverable) {
			requestPLI()
		}
		return ok
	}

	var fecRx *videoFECReceiver
	var fecNotify <-chan struct{}
	if cs != nil {
		fecRx = cs.ensureFECReceiver()
		if fecRx != nil {
			fecNotify = fecRx.parityNotify()
		}
	}
	for {
		select {
		case <-feedCtx.Done():
			stopTimer()
			if err := counters.err(); err != nil {
				return err
			}
			return feedCtx.Err()
		case readErr := <-readerDone:
			stopTimer()
			if err := counters.err(); err != nil {
				return err
			}
			if readErr != nil {
				return readErr
			}
			return errors.New("video RTP track ended")
		case <-fecNotify:
			// Drain immediately buffered primary RTP packets first so FEC never
			// synthesizes or injects packets ahead of primaries already queued.
			for drained := 0; drained < 64; drained++ {
				select {
				case packet := <-packets:
					ready, gap := reorderer.push(packet)
					if len(ready) > 0 && !writePackets(ready, gap) {
						stopTimer()
						if err := counters.err(); err != nil {
							return err
						}
						if sinkErr != nil {
							return sinkErr
						}
						return errors.New("video access unit dispatch failed")
					}
				default:
					drained = 64
				}
			}
			if cs != nil && cs.nativeMedia.fecEnabled.Load() && fecRx != nil {
				for _, rec := range fecRx.drainRecoverable() {
					ready, gap := reorderer.push(rec)
					if len(ready) > 0 && !writePackets(ready, gap) {
						stopTimer()
						if err := counters.err(); err != nil {
							return err
						}
						if sinkErr != nil {
							return sinkErr
						}
						return errors.New("video access unit dispatch failed")
					}
				}
			}
			syncTimer()
		case packet := <-packets:
			ready, gap := reorderer.push(packet)
			if len(ready) > 0 && !writePackets(ready, gap) {
				stopTimer()
				if err := counters.err(); err != nil {
					return err
				}
				if sinkErr != nil {
					return sinkErr
				}
				return errors.New("video access unit dispatch failed")
			}
			syncTimer()
		case <-timerC:
			timer = nil
			timerC = nil
			timerDeadline = time.Time{}
			ready, gap := reorderer.flushExpired(time.Now(), reorderTimeout())
			if len(ready) > 0 && !writePackets(ready, gap) {
				if err := counters.err(); err != nil {
					return err
				}
				if sinkErr != nil {
					return sinkErr
				}
				return errors.New("video access unit dispatch failed")
			}
			syncTimer()
		}
	}
}

func depacketizeNativeFrameForIngest(codec protocol.VideoCodec, framePackets []*rtp.Packet) (*[]byte, bool, error) {
	switch codec {
	case protocol.VideoCodecH264, protocol.VideoCodecHEVC:
		bp, err := depacketizeAnnexBFrame(codec, framePackets)
		if err != nil {
			return nil, true, err
		}
		return bp, false, nil
	case protocol.VideoCodecAV1:
		bp, err := depacketizeAV1Frame(framePackets)
		if err != nil {
			return nil, true, err
		}
		return bp, false, nil
	default:
		return nil, false, fmt.Errorf("native RTP ingest unsupported for codec %q", codec)
	}
}

func depacketizeAV1Frame(packets []*rtp.Packet) (*[]byte, error) {
	if len(packets) == 0 {
		return nil, nil
	}
	bp := acquireIVFFrameBuf()
	var depkt codecs.AV1Depacketizer
	for _, rtpPkt := range packets {
		if rtpPkt == nil || len(rtpPkt.Payload) == 0 {
			continue
		}
		out, err := depkt.Unmarshal(rtpPkt.Payload)
		if err != nil {
			releaseIVFFrameBuf(bp)
			return nil, err
		}
		if len(out) > 0 {
			*bp = append(*bp, out...)
		}
	}
	if len(*bp) == 0 {
		releaseIVFFrameBuf(bp)
		return nil, nil
	}
	return bp, nil
}

func isAV1KeyframeStart(rtpPayload []byte, allowFrameHeader bool) bool {
	if len(rtpPayload) <= 1 {
		return false
	}
	hdr := rtpPayload[0]
	if hdr&0x80 != 0 {
		return false
	}
	if hdr&0x08 != 0 {
		return true
	}
	w := (hdr >> 4) & 0x03
	offset := 1
	for elemIdx := 0; offset < len(rtpPayload); elemIdx++ {
		if w != 0 && elemIdx >= int(w) {
			break
		}
		isLast := w != 0 && elemIdx == int(w)-1
		elemEnd := len(rtpPayload)
		if w == 0 || !isLast {
			obuLen, n, err := obu.ReadLeb128(rtpPayload[offset:])
			if err != nil {
				return false
			}
			offset += int(n)
			if obuLen > uint(len(rtpPayload)-offset) {
				return false
			}
			elemEnd = offset + int(obuLen)
		}
		elem := rtpPayload[offset:elemEnd]
		offset = elemEnd
		if len(elem) == 0 {
			continue
		}
		obuHdr, err := obu.ParseOBUHeader(elem)
		if err != nil {
			return false
		}
		if obuHdr.Type == obu.OBUTemporalDelimiter || obuHdr.Type == obu.OBUPadding {
			continue
		}
		if obuHdr.Type == obu.OBUSequenceHeader {
			return true
		}
		if allowFrameHeader && (obuHdr.Type == obu.OBUFrame || obuHdr.Type == obu.OBUFrameHeader) {
			pOff := obuHdr.Size()
			if obuHdr.HasSizeField {
				if pOff >= len(elem) {
					return false
				}
				_, n, err := obu.ReadLeb128(elem[pOff:])
				if err != nil {
					return false
				}
				pOff += int(n)
			}
			return pOff < len(elem) && (elem[pOff]&0xE0) == 0
		}
		return false
	}
	return false
}

func (cs *controllerSession) requestVideoKeyframe(track *webrtc.TrackRemote) {
	if track == nil {
		return
	}
	now := time.Now().UnixNano()
	last := cs.lastPLI.Load()
	if now-last < int64(300*time.Millisecond) || !cs.lastPLI.CompareAndSwap(last, now) {
		return
	}
	cs.mu.Lock()
	receiver := cs.videoReceiver
	closed := cs.closed.Load()
	cs.mu.Unlock()
	if closed || receiver == nil {
		return
	}
	transport := receiver.Transport()
	if transport == nil {
		return
	}
	go func() {
		_, _ = transport.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(track.SSRC())}})
	}()
}

type decodedVideoFrame struct {
	image         *ui.YUVImage
	rgba          *image.RGBA
	buffer        []byte
	nativeSurface any    // optional media.DecodedSurface for Direct-to-Display (M10)
	onRecycle     func() // optional release callback when frame is dropped or retired
	sourceWidth   int
	sourceHeight  int
	inUse         int           // active presenter/UI pins while videoPresent.mu is released (guarded by videoPresent.mu)
	retired       bool          // marked for recycle once inUse reaches 0 (guarded by videoPresent.mu)
	keepBuffer    bool          // cs.bitmap may still alias rgba/image slices; only invoke onRecycle, never return buffer to videoFree
	presentSeq    atomic.Uint64 // monotonic direct-present order so idle UI repaints never re-present stale frames
}

type videoPresentState struct {
	mu                sync.Mutex
	pending           *decodedVideoFrame
	pendingSince      time.Time // when pending last went nil -> non-nil (guarded by mu)
	presented         *decodedVideoFrame
	pendingStatus     string
	redrawQueued      atomic.Bool
	queuedCount       atomic.Int32
	invalidateFn      func() // optional test hook overriding sessionWin.Invalidate
	frameConsumed     chan struct{}
	frameConsumedOnce sync.Once
	nativePresentHook func(frame *decodedVideoFrame) bool
	stageDrawHook     func(r, dstRect ui.Rect, srcW, srcH int, dpr float64, fitMode int, panX, panY float32) bool
}

func (v *videoPresentState) consumedCh() chan struct{} {
	v.frameConsumedOnce.Do(func() {
		v.frameConsumed = make(chan struct{}, 1)
	})
	return v.frameConsumed
}

func (v *videoPresentState) signalFrameConsumed() {
	select {
	case v.consumedCh() <- struct{}{}:
	default:
	}
}

func (v *videoPresentState) drainFrameConsumed() {
	select {
	case <-v.consumedCh():
	default:
	}
}

func (cs *controllerSession) readRawNV12Frames(ctx context.Context, src io.Reader, width, height int) error {
	return cs.readRawNV12FramesScaled(ctx, src, width, height, width, height, nil)
}

func (cs *controllerSession) readRawNV12FramesScaled(ctx context.Context, src io.Reader, width, height, sourceWidth, sourceHeight int, decodedFrames *atomic.Int64) error {
	if width <= 0 || height <= 0 || width > maxY4MWidth || height > maxY4MHeight || int64(width)*int64(height) > maxY4MPixels {
		return fmt.Errorf("raw NV12 frame size %dx%d exceeds the supported limit", width, height)
	}
	if sourceWidth <= 0 || sourceHeight <= 0 {
		sourceWidth, sourceHeight = width, height
	}
	reader := bufio.NewReaderSize(src, 4<<20)
	chromaWidth, chromaHeight := (width+1)/2, (height+1)/2
	uvStride := 2 * chromaWidth
	ySize := width * height
	frameSize := ySize + uvStride*chromaHeight
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		var frame []byte
		select {
		case frame = <-cs.videoFree:
		default:
		}
		if cap(frame) < frameSize {
			frame = make([]byte, frameSize)
		} else {
			frame = frame[:frameSize]
		}
		if _, err := io.ReadFull(reader, frame); err != nil {
			cs.recycleVideoBuffer(&decodedVideoFrame{buffer: frame})
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if decodedFrames != nil {
			decodedFrames.Add(1)
		}
		// Hardware and software 4:2:0 decode target 8-bit NV12 surfaces in
		// standard BT.709 TV (limited) range.
		img := &ui.YUVImage{
			Format:    ui.NV12,
			Width:     width,
			Height:    height,
			FullRange: false,
			Planes: [3][]byte{
				frame[:ySize],
				frame[ySize:],
				nil,
			},
			Strides: [3]int{width, uvStride, 0},
			Matrix:  ui.BT709,
		}
		cs.queueVideoFrame(&decodedVideoFrame{
			image:        img,
			buffer:       frame,
			sourceWidth:  sourceWidth,
			sourceHeight: sourceHeight,
		})
	}
}

func (cs *controllerSession) readRawRGBAFrames(ctx context.Context, src io.Reader, width, height int) error {
	return cs.readRawRGBAFramesScaled(ctx, src, width, height, width, height, nil)
}

func (cs *controllerSession) readRawRGBAFramesScaled(ctx context.Context, src io.Reader, width, height, sourceWidth, sourceHeight int, decodedFrames *atomic.Int64) error {
	if width <= 0 || height <= 0 || width > maxY4MWidth || height > maxY4MHeight || int64(width)*int64(height) > maxY4MPixels {
		return fmt.Errorf("raw RGBA frame size %dx%d exceeds the supported limit", width, height)
	}
	if sourceWidth <= 0 || sourceHeight <= 0 {
		sourceWidth, sourceHeight = width, height
	}
	reader := bufio.NewReaderSize(src, 4<<20)
	frameSize := width * height * 4
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		var frame []byte
		select {
		case frame = <-cs.videoFree:
		default:
		}
		if cap(frame) < frameSize {
			frame = make([]byte, frameSize)
		} else {
			frame = frame[:frameSize]
		}
		if _, err := io.ReadFull(reader, frame); err != nil {
			cs.recycleVideoBuffer(&decodedVideoFrame{buffer: frame})
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if decodedFrames != nil {
			decodedFrames.Add(1)
		}
		cs.queueVideoFrame(&decodedVideoFrame{
			rgba: &image.RGBA{
				Pix:    frame,
				Stride: width * 4,
				Rect:   image.Rect(0, 0, width, height),
			},
			buffer:       frame,
			sourceWidth:  sourceWidth,
			sourceHeight: sourceHeight,
		})
	}
}

func (cs *controllerSession) readY4MFrames(ctx context.Context, src io.Reader) error {
	return cs.readY4MFramesWithCounter(ctx, src, nil)
}

func (cs *controllerSession) readY4MFramesWithCounter(ctx context.Context, src io.Reader, decodedFrames *atomic.Int64) error {
	reader := bufio.NewReaderSize(src, 4<<20)
	// ReadSlice returns a view into the reader's buffer (no allocation per
	// line); Y4M header lines are far shorter than the 4 MiB buffer, so
	// ErrBufferFull cannot happen here. Round-2 CR: ReadString allocated a
	// string per frame on this hot path.
	header, err := reader.ReadSlice('\n')
	if err != nil {
		return err
	}
	width, height, yuv444, fullRange, err := parseY4MHeaderFormat(string(header))
	if err != nil {
		return err
	}
	var yuvScratch []byte
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		line, err := reader.ReadSlice('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if bytes.HasPrefix(line, y4mMagicPrefix) {
			width, height, yuv444, fullRange, err = parseY4MHeaderFormat(string(line))
			if err != nil {
				return err
			}
			continue
		}
		if !bytes.HasPrefix(line, frameMagicPrefix) {
			return fmt.Errorf("unexpected Y4M frame header %q", line)
		}

		if yuv444 {
			planeSize := width * height
			yuvBytes := 3 * planeSize
			if cap(yuvScratch) < yuvBytes {
				yuvScratch = make([]byte, yuvBytes)
			}
			raw := yuvScratch[:yuvBytes]
			if _, err := io.ReadFull(reader, raw); err != nil {
				return err
			}
			if decodedFrames != nil {
				decodedFrames.Add(1)
			}
			rgbaBytes := planeSize * 4
			var frame []byte
			select {
			case frame = <-cs.videoFree:
			default:
			}
			if cap(frame) < rgbaBytes {
				frame = make([]byte, rgbaBytes)
			} else {
				frame = frame[:rgbaBytes]
			}
			convertYUV444ToRGBA(
				frame,
				raw[:planeSize],
				raw[planeSize:2*planeSize],
				raw[2*planeSize:3*planeSize],
				width, height, fullRange,
			)
			cs.queueVideoFrame(&decodedVideoFrame{
				rgba: &image.RGBA{
					Pix:    frame,
					Stride: width * 4,
					Rect:   image.Rect(0, 0, width, height),
				},
				buffer: frame,
			})
			continue
		}

		chromaWidth, chromaHeight := (width+1)/2, (height+1)/2
		ySize := width * height
		cSize := chromaWidth * chromaHeight
		frameSize := ySize + 2*cSize
		var frame []byte
		select {
		case frame = <-cs.videoFree:
		default:
		}
		if cap(frame) < frameSize {
			frame = make([]byte, frameSize)
		} else {
			frame = frame[:frameSize]
		}
		if _, err := io.ReadFull(reader, frame[:ySize]); err != nil {
			return err
		}
		if cap(yuvScratch) < 2*cSize {
			yuvScratch = make([]byte, 2*cSize)
		}
		uv := yuvScratch[:2*cSize]
		if _, err := io.ReadFull(reader, uv); err != nil {
			return err
		}
		if decodedFrames != nil {
			decodedFrames.Add(1)
		}
		// Convert I420 (planar U/V) to NV12 (interleaved Cb/Cr) here in the background
		// decoder goroutine so UI main thread UpdateYUV uploads without CPU conversion.
		interleaveChromaNV12(frame[ySize:], uv[:cSize], uv[cSize:])
		img := &ui.YUVImage{
			Format:    ui.NV12,
			Width:     width,
			Height:    height,
			FullRange: fullRange,
			Planes: [3][]byte{
				frame[:ySize],
				frame[ySize:],
				nil,
			},
			Strides: [3]int{width, 2 * chromaWidth, 0},
			Matrix:  ui.BT709,
		}
		cs.queueVideoFrame(&decodedVideoFrame{image: img, buffer: frame})
	}
}

func convertYUV444ToRGBA(dst, yPlane, uPlane, vPlane []byte, width, height int, fullRange bool) {
	pixels := width * height
	if pixels <= 0 || len(dst) < pixels*4 || len(yPlane) < pixels || len(uPlane) < pixels || len(vPlane) < pixels {
		return
	}
	workers := 1
	if pixels >= 640*360 && height >= 4 {
		workers = min(max(runtime.GOMAXPROCS(0), 1), 4)
	}
	if workers <= 1 {
		convertYUV444RangeToRGBA(dst, yPlane, uPlane, vPlane, 0, pixels, fullRange)
		return
	}
	rowsPerWorker := (height + workers - 1) / workers
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		startRow := w * rowsPerWorker
		if startRow >= height {
			break
		}
		endRow := min(startRow+rowsPerWorker, height)
		startPx := startRow * width
		endPx := endRow * width
		wg.Add(1)
		go func(start, end int) {
			defer wg.Done()
			convertYUV444RangeToRGBA(dst, yPlane, uPlane, vPlane, start, end, fullRange)
		}(startPx, endPx)
	}
	wg.Wait()
}

func convertYUV444RangeToRGBA(dst, yPlane, uPlane, vPlane []byte, start, end int, fullRange bool) {
	if start >= end {
		return
	}
	_ = dst[end*4-1]
	_ = yPlane[end-1]
	_ = uPlane[end-1]
	_ = vPlane[end-1]
	if fullRange {
		for i := start; i < end; i++ {
			yy := int32(yPlane[i]) << 16
			uu := int32(uPlane[i]) - 128
			vv := int32(vPlane[i]) - 128
			r := clampByte((yy + 103206*vv + 32768) >> 16)
			g := clampByte((yy - 12276*uu - 30679*vv + 32768) >> 16)
			b := clampByte((yy + 121609*uu + 32768) >> 16)
			off := i * 4
			dst[off] = r
			dst[off+1] = g
			dst[off+2] = b
			dst[off+3] = 255
		}
		return
	}
	for i := start; i < end; i++ {
		yy := int32(yPlane[i]) - 16
		if yy < 0 {
			yy = 0
		}
		yScaled := 76309 * yy
		uu := int32(uPlane[i]) - 128
		vv := int32(vPlane[i]) - 128
		r := clampByte((yScaled + 117489*vv + 32768) >> 16)
		g := clampByte((yScaled - 13975*uu - 34925*vv + 32768) >> 16)
		b := clampByte((yScaled + 138438*uu + 32768) >> 16)
		off := i * 4
		dst[off] = r
		dst[off+1] = g
		dst[off+2] = b
		dst[off+3] = 255
	}
}

func interleaveChromaNV12(dst, u, v []byte) {
	n := min(len(u), len(v))
	if len(dst) < 2*n {
		n = len(dst) / 2
	}
	i := 0
	for ; i+4 <= n; i += 4 {
		binary.LittleEndian.PutUint64(dst[2*i:],
			uint64(u[i])|uint64(v[i])<<8|
				uint64(u[i+1])<<16|uint64(v[i+1])<<24|
				uint64(u[i+2])<<32|uint64(v[i+2])<<40|
				uint64(u[i+3])<<48|uint64(v[i+3])<<56)
	}
	for ; i < n; i++ {
		dst[2*i] = u[i]
		dst[2*i+1] = v[i]
	}
}

func parseY4MHeader(header string) (int, int, error) {
	w, h, _, _, err := parseY4MHeaderFormat(header)
	return w, h, err
}

func parseY4MHeaderFormat(header string) (int, int, bool, bool, error) {
	fields := strings.Fields(strings.TrimSpace(header))
	if len(fields) == 0 || fields[0] != "YUV4MPEG2" {
		return 0, 0, false, false, fmt.Errorf("unexpected Y4M header %q", strings.TrimSpace(header))
	}
	width, height := 0, 0
	yuv444 := false
	fullRange := false
	for _, field := range fields[1:] {
		switch {
		case strings.HasPrefix(field, "W"):
			_, _ = fmt.Sscanf(field, "W%d", &width)
		case strings.HasPrefix(field, "H"):
			_, _ = fmt.Sscanf(field, "H%d", &height)
		case field == "C444", strings.HasPrefix(field, "C444"), strings.EqualFold(field, "XYSCSS=444"):
			yuv444 = true
		case strings.EqualFold(field, "XCOLORRANGE=FULL"):
			fullRange = true
		}
	}
	if width <= 0 || height <= 0 {
		return 0, 0, false, false, fmt.Errorf("Y4M header has no frame size: %q", strings.TrimSpace(header))
	}
	if width > maxY4MWidth || height > maxY4MHeight || int64(width)*int64(height) > maxY4MPixels {
		return 0, 0, false, false, fmt.Errorf("Y4M frame size %dx%d exceeds the supported limit", width, height)
	}
	return width, height, yuv444, fullRange, nil
}

func (cs *controllerSession) queueVideoFrame(frame *decodedVideoFrame) {
	// P0: the decoder just handed off a finished frame; record the wait it spent
	// inside the decoder, and start the clock for the queue -> stage hop.
	cs.videoTimings.markDecode(time.Now())
	for {
		select {
		case cs.videoFrames <- frame:
			return
		default:
			select {
			case dropped := <-cs.videoFrames:
				cs.recycleVideoBuffer(dropped)
			default:
			}
		}
	}
}

func (cs *controllerSession) recycleVideoBuffer(frame *decodedVideoFrame) {
	if frame == nil {
		return
	}
	if frame.onRecycle != nil {
		fn := frame.onRecycle
		frame.onRecycle = nil
		fn()
	}
	if len(frame.buffer) == 0 {
		return
	}
	select {
	case cs.videoFree <- frame.buffer:
	default:
	}
}

func frameSourceDimensions(frame *decodedVideoFrame) (int, int) {
	if frame == nil {
		return 0, 0
	}
	if frame.sourceWidth > 0 && frame.sourceHeight > 0 {
		return frame.sourceWidth, frame.sourceHeight
	}
	if frame.rgba != nil {
		b := frame.rgba.Bounds()
		return b.Dx(), b.Dy()
	}
	if frame.image != nil {
		return frame.image.Width, frame.image.Height
	}
	return 0, 0
}

func (cs *controllerSession) hasPendingVideoFrame() bool {
	if cs == nil {
		return false
	}
	// Lock-free hot path (L-112): pendingVideoFrameFlag mirrors
	// videoPresent.pending != nil, written under videoPresent.mu.
	return cs.pendingVideoFrameFlag.Load()
}

func (cs *controllerSession) stageVideoFrame(frame *decodedVideoFrame, nextStatus string, sessionWin *mygo.Window) {
	if cs == nil || frame == nil {
		return
	}
	if !cs.isActiveTab() {
		cs.recycleVideoBuffer(frame)
		return
	}
	// P0: the frame reached the presentation stage; close the decode -> stage hop.
	cs.videoTimings.markStage(time.Now())

	cs.videoPresent.mu.Lock()
	dropped := cs.videoPresent.pending
	if dropped == nil {
		cs.videoPresent.pendingSince = time.Now()
	}
	cs.videoPresent.pending = frame
	cs.pendingVideoFrameFlag.Store(true)
	if nextStatus != "" {
		cs.videoPresent.pendingStatus = nextStatus
	}
	cs.videoPresent.drainFrameConsumed()
	cs.videoPresent.mu.Unlock()
	if dropped != nil {
		cs.recycleVideoBuffer(dropped)
	}
	if nextStatus != "" {
		cs.markUIStateDirty()
	}
	// Request redraw strictly on decoded video frame arrival (coalesced via
	// redrawQueued) so high-refresh displays never spin empty VSync ticks or
	// rebuild the UI tree on PointerMove.
	cs.requestVideoRedraw(sessionWin)
}

func (cs *controllerSession) requestVideoRedraw(sessionWin *mygo.Window) {
	if cs == nil {
		return
	}
	if !cs.videoPresent.redrawQueued.CompareAndSwap(false, true) {
		return
	}
	if fn := cs.videoPresent.invalidateFn; fn != nil {
		fn()
		return
	}
	if sessionWin != nil {
		sessionWin.Invalidate()
		return
	}
	cs.videoPresent.redrawQueued.Store(false)
}

func (cs *controllerSession) requestCursorRedraw() {
	if cs == nil {
		return
	}
	var sessionWin *mygo.Window
	if cs.app != nil {
		sessionWin = cs.app.sessionWin.Load()
	}
	cs.requestVideoRedraw(sessionWin)
}

func (cs *controllerSession) pinPresentedFrame() *decodedVideoFrame {
	if cs == nil {
		return nil
	}
	cs.videoPresent.mu.Lock()
	f := cs.videoPresent.presented
	if f != nil {
		f.inUse++
	}
	cs.videoPresent.mu.Unlock()
	return f
}

func (cs *controllerSession) unpinPresentedFrame(f *decodedVideoFrame) {
	if cs == nil || f == nil {
		return
	}
	cs.videoPresent.mu.Lock()
	if f.inUse > 0 {
		f.inUse--
	}
	shouldRecycle := f.inUse == 0 && f.retired
	keepBuf := f.keepBuffer
	cs.videoPresent.mu.Unlock()
	if !shouldRecycle {
		return
	}
	if keepBuf {
		if f.onRecycle != nil {
			fn := f.onRecycle
			f.onRecycle = nil
			fn()
		}
		return
	}
	if !cs.captureOwnedFramePreview(f) {
		cs.recycleVideoBuffer(f)
	}
}

func (cs *controllerSession) retirePresentedFrameLocked(prev *decodedVideoFrame) *decodedVideoFrame {
	if prev == nil {
		return nil
	}
	if prev.inUse > 0 {
		prev.retired = true
		return nil
	}
	return prev
}

func (cs *controllerSession) clearVideoPresentFrames() {
	if cs == nil {
		return
	}
	cs.videoPresent.mu.Lock()
	pending := cs.videoPresent.pending
	if cs.videoPresent.presented != nil {
		// cs.bitmap may still alias the presented CPU slices after clearing.
		cs.videoPresent.presented.keepBuffer = true
	}
	presented := cs.retirePresentedFrameLocked(cs.videoPresent.presented)
	cs.videoPresent.pending = nil
	cs.pendingVideoFrameFlag.Store(false)
	cs.videoPresent.pendingSince = time.Time{}
	cs.videoPresent.presented = nil
	cs.videoPresent.pendingStatus = ""
	cs.videoPresent.mu.Unlock()
	if pending != nil {
		cs.recycleVideoBuffer(pending)
	}
	if presented != nil && presented.onRecycle != nil {
		fn := presented.onRecycle
		presented.onRecycle = nil
		fn()
	}
	cs.videoPresent.redrawQueued.Store(false)
	cs.videoDrawActive.Store(false)
	cs.videoPresent.signalFrameConsumed()
}

// commitPendingVideoFrame runs on the UI main thread right before drawing the
// session view. It swaps the latest staged decoded frame into cs.bitmap without
// blocking videoDisplayLoop on a per-frame <-done rendezvous, hands off the
// replaced frame buffer to preview capture (zero-copy) or videoFree, signals
// frameConsumed non-blockingly, and updates frame presentation counters.
func (cs *controllerSession) commitPendingVideoFrame() bool {
	if cs == nil {
		return false
	}
	// Reset redrawQueued BEFORE inspecting pending so any producer staging a
	// newer frame concurrently is guaranteed to observe false and schedule a
	// follow-up Invalidate().
	cs.videoPresent.redrawQueued.Store(false)
	cs.videoPresent.mu.Lock()
	frame := cs.videoPresent.pending
	cs.videoPresent.pending = nil
	cs.pendingVideoFrameFlag.Store(false)
	cs.videoPresent.pendingSince = time.Time{}
	nextStatus := cs.videoPresent.pendingStatus
	cs.videoPresent.pendingStatus = ""
	nativePresent := cs.videoPresent.nativePresentHook
	var prev *decodedVideoFrame
	if frame != nil {
		prev = cs.retirePresentedFrameLocked(cs.videoPresent.presented)
		frame.inUse++
		cs.videoPresent.presented = frame
	}
	cs.videoPresent.mu.Unlock()
	if frame != nil {
		defer cs.unpinPresentedFrame(frame)
	}

	// P0: the UI thread is taking this frame; close the stage -> display hop so the
	// drawer can report what the user actually waited through. Record whether the
	// GPU direct-present path was available for this frame: when the drawer itself
	// (or a popover) occludes the stage, the sample describes the slow UI-thread
	// fallback and must be labelled as such.
	cs.videoTimings.setFastPathProbe(cs.nativePresentPathAvailable())
	cs.videoTimings.markDisplay(time.Now())
	if nextStatus != "" && cs.app != nil && cs.app.hasSession(cs) {
		cs.status = nextStatus
	}
	if frame == nil {
		return false
	}
	// Signal frameConsumed as soon as pending is drained so videoDisplayLoop
	// can stage the next queued frame concurrently while we upload/draw the
	// current frame (e.g. 14.75 MB 2K RGBA on macOS), allowing drawVideoStage's
	// trailing hasPendingVideoFrame() check to keep 100/120 Hz VSync cadence
	// without ever spinning AnimationFrame on idle frames (L-073).
	cs.videoPresent.signalFrameConsumed()
	nativePresented := nativePresent != nil && nativePresent(frame)
	if nativePresented {
		srcW, srcH := frameSourceDimensions(frame)
		if srcW > 0 && srcH > 0 {
			cs.remoteVideoWidth.Store(int32(srcW))
			cs.remoteVideoHeight.Store(int32(srcH))
		}
		cs.maybeAutoSnapWindowAspect()
	} else if cs.bitmap != nil {
		if frame.rgba != nil {
			cs.bitmap.Update(frame.rgba)
			cs.bitmapIsYUV.Store(false)
			cs.bitmapFrameGen.Add(1)
			srcW, srcH := frame.sourceWidth, frame.sourceHeight
			if srcW <= 0 || srcH <= 0 {
				b := frame.rgba.Bounds()
				srcW, srcH = b.Dx(), b.Dy()
			}
			if srcW > 0 && srcH > 0 {
				cs.remoteVideoWidth.Store(int32(srcW))
				cs.remoteVideoHeight.Store(int32(srcH))
			}
		} else if frame.image != nil {
			cs.bitmap.UpdateYUV(frame.image)
			cs.bitmapIsYUV.Store(true)
			cs.bitmapFrameGen.Add(1)
			srcW, srcH := frame.sourceWidth, frame.sourceHeight
			if srcW <= 0 || srcH <= 0 {
				srcW, srcH = frame.image.Width, frame.image.Height
			}
			if srcW > 0 && srcH > 0 {
				cs.remoteVideoWidth.Store(int32(srcW))
				cs.remoteVideoHeight.Store(int32(srcH))
			}
		}
		cs.maybeAutoSnapWindowAspect()
	}
	// MyGo reads frame planes until the next Update / UpdateYUV; prev is now
	// detached from the bitmap and safe to hand off to preview encoding or
	// return straight to videoFree without any synchronous full-frame copy.
	if prev != nil && !cs.captureOwnedFramePreview(prev) {
		cs.recycleVideoBuffer(prev)
	}
	cs.renderedFrameCount.Add(1)
	cs.lastRenderedFrameAt.Store(time.Now().UnixNano())
	if cs.hasTransientDesktopWarning.Load() {
		cs.clearTransientDesktopWarningIfActive()
	}
	cs.firstFrameOnce.Do(func() {
		if !cs.firstFrameReady.Swap(true) {
			cs.markUIStateDirty()
			// Schedule one follow-up UI build after firstFrameReady flips during
			// Paint so renderVideoStageImage transitions interactive=false->true
			// and applies ui.CursorNone / synced cursor shapes immediately even
			// when tryPresentNativeFastPath handles all subsequent frames.
			cs.requestCursorRedraw()
		}
		log.Printf("session %s first video frame after %s", cs.id, time.Since(cs.startedAt))
	})
	return true
}

func (cs *controllerSession) videoDisplayLoop() {
	lastReport := time.Now()
	decodedFrames := 0
	prevRendered := cs.renderedFrameCount.Load()
	lastStatus := ""
	var lastReportedCodec protocol.VideoCodec
	frameConsumed := cs.videoPresent.consumedCh()
	var pacer videoPlayoutPacer
	var rearm videoPresentRearm
	var paceTimer *time.Timer
	var paceC <-chan time.Time
	stopPaceTimer := func() {
		if paceTimer != nil {
			if !paceTimer.Stop() {
				select {
				case <-paceTimer.C:
				default:
				}
			}
			paceTimer = nil
			paceC = nil
		}
	}
	defer func() {
		stopPaceTimer()
		rearm.stop()
		pacer.drain(cs.recycleVideoBuffer)
		cs.videoPresent.queuedCount.Store(0)
	}()

	armPaceTimer := func(d time.Duration) {
		if d < 500*time.Microsecond {
			d = 500 * time.Microsecond
		}
		if paceTimer == nil {
			paceTimer = time.NewTimer(d)
			paceC = paceTimer.C
			return
		}
		if !paceTimer.Stop() {
			select {
			case <-paceTimer.C:
			default:
			}
		}
		paceTimer.Reset(d)
		paceC = paceTimer.C
	}

	presentNext := func(now time.Time) {
		frame := pacer.pop(now)
		cs.videoPresent.queuedCount.Store(int32(pacer.len()))
		if frame == nil {
			return
		}
		sessionWin := cs.app.sessionWin.Load()
		if sessionWin == nil && cs.videoPresent.invalidateFn == nil {
			cs.recycleVideoBuffer(frame)
			return
		}
		var formattedStatus string
		fpsChanged := false
		fpsCritical := false
		reportedFPS := -1
		elapsed := now.Sub(lastReport)
		curRendered := cs.renderedFrameCount.Load()
		renderedDelta := int(curRendered - prevRendered)
		if shouldPublishVideoFPSReport(elapsed, cs.hasMeasuredFPS.Load(), cs.renderedFPS.Load(), renderedDelta) {
			decFPS := computeStreamFPS(decodedFrames, elapsed)
			presFPS := computeStreamFPS(renderedDelta, elapsed)
			prevRendered = curRendered
			decodedFrames = 0
			lastReport = now
			cs.decodedFPS.Store(int32(decFPS))
			prevPublishedFPS := cs.renderedFPS.Swap(int32(presFPS))
			prevMeasured := cs.hasMeasuredFPS.Swap(true)
			reportedFPS = presFPS
			if !prevMeasured || prevPublishedFPS != int32(presFPS) {
				fpsChanged = true
				if !prevMeasured || prevPublishedFPS == 0 || presFPS == 0 {
					fpsCritical = true
				}
			}
			cs.expireRemoteWarningIfNeeded()
			width, height := frame.sourceWidth, frame.sourceHeight
			if width <= 0 || height <= 0 {
				if frame.rgba != nil {
					width, height = frame.rgba.Bounds().Dx(), frame.rgba.Bounds().Dy()
				} else if frame.image != nil {
					width, height = frame.image.Width, frame.image.Height
				}
			}
			cs.mu.Lock()
			codec := cs.activeVideoCodec
			cs.mu.Unlock()
			if codec != lastReportedCodec {
				lastReportedCodec = codec
				fpsCritical = true
			}
			formatted := formatVideoStreamStatus(codec, frame.rgba != nil, presFPS, decFPS, width, height)
			// An idle desktop (encoder quiet, not stuck) must not overwrite the
			// last healthy status with "0 fps": keep the previous text until
			// frames flow again or the stream is genuinely stalled.
			if presFPS > 0 || cs.videoDecodeStalled(now) {
				if cs.statusStallOverwritten.Swap(false) {
					// telemetryLoop overwrote cs.status with "0 fps" during a
					// stall; clear lastStatus so recovery forces a UI repaint
					// even when tryPresentNativeFastPath bypasses stageVideoFrame.
					fpsCritical = true
					lastStatus = ""
				}
				if formatted != lastStatus {
					formattedStatus = formatted
				}
			}
		}
		fastStatus := formattedStatus
		fastTriggerUI := fpsChanged
		if cs.directDisplayActive() && (fastStatus != "" || fastTriggerUI || reportedFPS >= 0) {
			if cs.shouldRepaintDirectChrome(now, fpsCritical, reportedFPS, 0) {
				if fastStatus == "" && reportedFPS >= 0 {
					fastTriggerUI = true
				}
			} else {
				fastStatus = ""
				fastTriggerUI = false
			}
		}
		if cs.tryPresentNativeFastPath(frame, fastStatus) {
			if fastStatus != "" {
				lastStatus = fastStatus
			} else if fastTriggerUI {
				cs.markUIStateDirty()
				cs.updateSessionUI(func() {})
			}
			return
		}
		if fpsChanged {
			cs.markUIStateDirty()
		}
		if formattedStatus != "" {
			lastStatus = formattedStatus
		}
		cs.stageVideoFrame(frame, formattedStatus, sessionWin)
		// Watch the staged frame: if the UI draw that should consume it never
		// happens, re-issue the redraw instead of latching redrawQueued forever.
		rearm.ensureArmed()
	}

	schedulePlayout := func() {
		targetFPS := int(cs.targetVideoFPSAtomic.Load())
		now := time.Now()
		ready, wait := pacer.nextActionForMode(now, targetFPS, cs.hasPendingVideoFrame(), cs.directDisplayActive())
		if ready {
			stopPaceTimer()
			presentNext(now)
			if pacer.len() > 0 {
				if nextReady, nextWait := pacer.nextActionForMode(time.Now(), targetFPS, cs.hasPendingVideoFrame(), cs.directDisplayActive()); nextWait > 0 {
					armPaceTimer(nextWait)
				} else if nextReady {
					armPaceTimer(500 * time.Microsecond)
				}
			}
			return
		}
		if wait > 0 {
			armPaceTimer(wait)
		} else {
			stopPaceTimer()
		}
	}

	for {
		select {
		case <-cs.done:
			return
		case frame := <-cs.videoFrames:
			if frame == nil {
				continue
			}
			if !cs.isActiveTab() {
				pacer.drain(cs.recycleVideoBuffer)
				cs.videoPresent.queuedCount.Store(0)
				stopPaceTimer()
				cs.recycleVideoBuffer(frame)
				continue
			}
			sessionWin := cs.app.sessionWin.Load()
			if sessionWin == nil && cs.videoPresent.invalidateFn == nil {
				pacer.drain(cs.recycleVideoBuffer)
				cs.videoPresent.queuedCount.Store(0)
				stopPaceTimer()
				cs.recycleVideoBuffer(frame)
				continue
			}
			if now := time.Now(); cs.noteDecodedFrameArrival(now) {
				// First frame or stall recovery: measure only the time frames
				// actually flow instead of publishing ~0 fps over the gap.
				lastReport = now
				decodedFrames = 0
				prevRendered = cs.renderedFrameCount.Load()
			}
			decodedFrames++
			if dropped := pacer.push(frame); dropped != nil {
				cs.recycleVideoBuffer(dropped)
			}
			cs.videoPresent.queuedCount.Store(int32(pacer.len()))
			schedulePlayout()
		case <-paceC:
			paceTimer = nil
			paceC = nil
			if !cs.isActiveTab() {
				pacer.drain(cs.recycleVideoBuffer)
				cs.videoPresent.queuedCount.Store(0)
				continue
			}
			schedulePlayout()
		case <-rearm.C:
			rearm.onFire(cs, time.Now(), cs.app.sessionWin.Load())
		case <-frameConsumed:
			select {
			case <-cs.done:
				return
			default:
			}
			if !cs.hasPendingVideoFrame() {
				rearm.stop()
			}
			if !cs.isActiveTab() {
				pacer.drain(cs.recycleVideoBuffer)
				cs.videoPresent.queuedCount.Store(0)
				stopPaceTimer()
				continue
			}
			schedulePlayout()
		}
	}
}

func computeStreamFPS(frames int, elapsed time.Duration) int {
	if frames <= 0 || elapsed <= 0 {
		return 0
	}
	return int(math.Round(float64(frames) / elapsed.Seconds()))
}

func (cs *controllerSession) setVideoStatus(message string) {
	cs.updateSessionUI(func() {
		if cs.app != nil && cs.app.hasSession(cs) {
			cs.status = message
		}
	})
}

func (cs *controllerSession) reportVideoDecoderFailure(generation uint64, detail string) {
	if cs.handleVideoDecoderFailure(generation, detail) {
		return
	}
	cs.mu.Lock()
	active := !cs.closed.Load() && cs.activeVideoCodec != protocol.VideoCodecAuto && cs.videoDecoderGeneration == generation
	codec := cs.activeVideoCodec
	cs.mu.Unlock()
	if active {
		cs.setVideoStatus(fmt.Sprintf(tr("%s decoder stopped: "), strings.ToUpper(string(codec))) + detail)
	}
}

func (cs *controllerSession) handleVideoDecoderFailure(generation uint64, detail string) bool {
	cs.mu.Lock()
	if cs.closed.Load() || cs.videoDecoderGeneration != generation || cs.activeVideoCodec == protocol.VideoCodecAuto {
		cs.mu.Unlock()
		return false
	}
	codec := cs.activeVideoCodec
	if cs.videoFallbackPending.Load() {
		cs.mu.Unlock()
		return true
	}
	cs.mu.Unlock()

	now := time.Now()
	if lastFailure := cs.videoLastFailureAt.Swap(now.UnixNano()); lastFailure != 0 && now.Sub(time.Unix(0, lastFailure)) >= 30*time.Second {
		cs.videoDecoderFailures.Store(0)
	}
	failures := cs.videoDecoderFailures.Add(1)
	if failures >= 3 {
		if cs.videoFallbackPending.CompareAndSwap(false, true) {
			target := protocol.NextVideoFallback(codec, cs.availableVideoCodecs())
			if target == protocol.VideoCodecAuto {
				cs.setVideoStatus(fmt.Sprintf(tr("%s decoder failed; video stopped"), strings.ToUpper(string(codec))))
				go cs.sendVideoStop(detail, codec)
				return true
			}
			cs.setVideoStatus(fmt.Sprintf(tr("%s decoder failed; switching to %s"), strings.ToUpper(string(codec)), strings.ToUpper(string(target))))
			go cs.requestAgentVideoFallback(detail, codec, target)
		}
		return true
	}
	time.AfterFunc(500*time.Millisecond, cs.maybeStartVideoDecoder)
	return false
}

func (cs *controllerSession) availableVideoCodecs() []protocol.VideoCodec {
	cs.mu.Lock()
	negotiated := cs.effectiveNegotiatedCodecsLocked()
	cs.mu.Unlock()
	out := make([]protocol.VideoCodec, 0, len(negotiated))
	for _, codec := range negotiated {
		if codec != protocol.VideoCodecAuto && !cs.isNativeDecodeBlocked(codec) {
			out = append(out, codec)
		}
	}
	return out
}

func (cs *controllerSession) sendVideoStop(detail string, codec protocol.VideoCodec) {
	detail = strings.TrimSpace(detail)
	if len(detail) > 1024 {
		detail = detail[:1024]
	}
	cs.mu.Lock()
	closed := cs.closed.Load()
	control := cs.channels.Control
	cs.mu.Unlock()
	if closed || control == nil {
		return
	}
	_ = session.SendControl(control, protocol.ControlMessage{
		Type:    protocol.ControlVideoStop,
		Codec:   codec,
		Message: detail,
	})
}

func (cs *controllerSession) requestAgentVideoFallback(detail string, fromCodec, targetCodec protocol.VideoCodec) {
	detail = strings.TrimSpace(detail)
	if len(detail) > 1024 {
		detail = detail[:1024]
	}
	for {
		cs.mu.Lock()
		if cs.closed.Load() || cs.activeVideoCodec != fromCodec || !cs.videoFallbackPending.Load() {
			cs.mu.Unlock()
			return
		}
		control := cs.channels.Control
		cs.mu.Unlock()
		if control != nil {
			_ = session.SendControl(control, protocol.ControlMessage{
				Type:    protocol.ControlVideoFallback,
				Message: detail,
				Codec:   targetCodec,
			})
		}
		timer := time.NewTimer(500 * time.Millisecond)
		select {
		case <-cs.done:
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
