//go:build linux

package agentapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
)

var (
	waylandTokenSeq     atomic.Uint64
	waylandRestoreMu    sync.Mutex
	waylandRestoreToken string
)

func isWaylandSessionEnv() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE")), "wayland") ||
		strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != ""
}

func shouldUseWaylandPipeWire() bool {
	if !isWaylandSessionEnv() {
		return false
	}
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("DESKPEER_CAPTURE_BACKEND")), "x11grab")
}

func waylandGstLaunchArgs(nodeID uint32, width, height, fps int) []string {
	return waylandGstLaunchArgsWithChroma(nodeID, width, height, fps, false)
}

func waylandGstLaunchArgsWithChroma(nodeID uint32, width, height, fps int, chroma444 bool) []string {
	_ = fps
	w := (max(width, 2) + 1) &^ 1
	h := (max(height, 2) + 1) &^ 1
	gstFmt := "I420"
	if chroma444 {
		gstFmt = "Y444"
	}
	return []string{
		"-q",
		"pipewiresrc",
		"fd=3",
		"path=" + strconv.FormatUint(uint64(nodeID), 10),
		"do-timestamp=true",
		"keepalive-time=500",
		"!",
		"videoscale",
		"method=lanczos",
		"!",
		"videoconvert",
		"!",
		fmt.Sprintf("video/x-raw,format=%s,width=%d,height=%d,colorimetry=bt709", gstFmt, w, h),
		"!",
		"y4menc",
		"!",
		"fdsink",
		"fd=1",
	}
}

func startVideoCapture(
	ctx context.Context,
	logger *slog.Logger,
	ffmpegPath string,
	codec protocol.VideoCodec,
	encoder, speed string,
	monitor capture.Monitor,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps int,
	chroma444, hideCursor, allowNativeCapture bool,
	stderr io.Writer,
) (captureProcess, string, error) {
	return startVideoCaptureWithRelayCap(ctx, logger, ffmpegPath, codec, encoder, speed, monitor, width, height, fps, relay, fileActive, scale, maxBitrateKbps, 0, chroma444, hideCursor, allowNativeCapture, stderr)
}

func startVideoCaptureWithRelayCap(
	ctx context.Context,
	logger *slog.Logger,
	ffmpegPath string,
	codec protocol.VideoCodec,
	encoder, speed string,
	monitor capture.Monitor,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps, relayNodeMaxKbps int,
	chroma444, hideCursor, allowNativeCapture bool,
	stderr io.Writer,
) (captureProcess, string, error) {
	if allowNativeCapture && shouldUseWaylandPipeWire() {
		proc, err := startWaylandPipeWireCapture(ctx, ffmpegPath, codec, encoder, speed, monitor.ID, width, height, fps, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps, chroma444, hideCursor, stderr)
		if err == nil {
			return proc, "wayland-pipewire", nil
		}
		if logger != nil {
			logger.Warn("Wayland PipeWire capture unavailable; falling back to x11grab", "err", err)
		}
	}

	args := applyEncoderSpeed(videoCaptureArgsWithRelayCap(codec, encoder, monitor, width, height, fps, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps, chroma444, hideCursor), encoder, speed)
	proc, err := startCaptureProcess(ctx, ffmpegPath, args, stderr)
	if err != nil {
		return nil, "", err
	}
	return proc, "x11grab", nil
}

type waylandPortalStream struct {
	mu          sync.Mutex
	conn        *dbus.Conn
	sessionPath dbus.ObjectPath
	nodeID      uint32
	pwFD        *os.File
}

func (p *waylandPortalStream) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pwFD != nil {
		_ = p.pwFD.Close()
		p.pwFD = nil
	}
	if p.conn != nil {
		if p.sessionPath != "" {
			closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = p.conn.Object("org.freedesktop.portal.Desktop", p.sessionPath).
				CallWithContext(closeCtx, "org.freedesktop.portal.Session.Close", 0).Err
			cancel()
		}
		_ = p.conn.Close()
		p.conn = nil
		p.sessionPath = ""
	}
}

func (p *waylandPortalStream) openPipeWireRemote(ctx context.Context) (*os.File, error) {
	if p == nil {
		return nil, errors.New("wayland portal session is not open")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn == nil || p.sessionPath == "" {
		return nil, errors.New("wayland portal session is not open")
	}
	portalObj := p.conn.Object("org.freedesktop.portal.Desktop", dbus.ObjectPath("/org/freedesktop/portal/desktop"))
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var unixFD dbus.UnixFD
	if err := portalObj.CallWithContext(callCtx, "org.freedesktop.portal.ScreenCast.OpenPipeWireRemote", 0, p.sessionPath, map[string]dbus.Variant{}).Store(&unixFD); err != nil {
		return nil, fmt.Errorf("ScreenCast.OpenPipeWireRemote: %w", err)
	}
	fd := os.NewFile(uintptr(unixFD), "pipewire-remote")
	if fd == nil {
		return nil, errors.New("ScreenCast.OpenPipeWireRemote returned invalid file descriptor")
	}
	return fd, nil
}

// sessionVideoCaptureCache owns the cached Wayland portal session per
// liveSession so ending one concurrent session cannot tear down another
// session's active portal.
type sessionVideoCaptureCache struct {
	mu         sync.Mutex
	portal     *waylandPortalStream
	monitorID  int
	hideCursor bool
}

func (c *sessionVideoCaptureCache) acquire(ctx context.Context, monitorID int, hideCursor bool) (*waylandPortalStream, uint32, *os.File, error) {
	if c == nil {
		portal, err := openWaylandScreenCastPortal(ctx, hideCursor)
		if err != nil {
			return nil, 0, nil, err
		}
		fd := portal.pwFD
		portal.pwFD = nil
		return portal, portal.nodeID, fd, nil
	}
	c.mu.Lock()
	cached := c.portal
	sameConfig := cached != nil && c.monitorID == monitorID && c.hideCursor == hideCursor
	if !sameConfig && cached != nil {
		c.portal = nil
	}
	c.mu.Unlock()

	if !sameConfig && cached != nil {
		cached.Close()
		cached = nil
	}
	if cached != nil {
		fd, err := cached.openPipeWireRemote(ctx)
		if err == nil {
			return cached, cached.nodeID, fd, nil
		}
		c.invalidate(cached)
	}

	portal, err := openWaylandScreenCastPortal(ctx, hideCursor)
	if err != nil {
		return nil, 0, nil, err
	}
	fd := portal.pwFD
	portal.pwFD = nil

	c.mu.Lock()
	prev := c.portal
	c.portal = portal
	c.monitorID = monitorID
	c.hideCursor = hideCursor
	c.mu.Unlock()
	if prev != nil && prev != portal {
		prev.Close()
	}
	return portal, portal.nodeID, fd, nil
}

func (c *sessionVideoCaptureCache) invalidate(target *waylandPortalStream) {
	if c == nil {
		return
	}
	c.mu.Lock()
	var toClose *waylandPortalStream
	if c.portal != nil && (target == nil || c.portal == target) {
		toClose = c.portal
		c.portal = nil
	}
	c.mu.Unlock()
	if toClose != nil {
		toClose.Close()
	}
}

func (c *sessionVideoCaptureCache) Release() {
	c.invalidate(nil)
}

func startWaylandPipeWireCapture(
	ctx context.Context,
	ffmpegPath string,
	codec protocol.VideoCodec,
	encoder, speed string,
	monitorID, width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps, relayNodeMaxKbps int,
	chroma444, hideCursor bool,
	stderr io.Writer,
) (captureProcess, error) {
	gstPath, err := exec.LookPath("gst-launch-1.0")
	if err != nil {
		return nil, fmt.Errorf("gst-launch-1.0 unavailable: %w", err)
	}
	cache := videoCaptureCacheFromContext(ctx)
	portal, nodeID, pwFD, err := cache.acquire(ctx, monitorID, hideCursor)
	if err != nil {
		return nil, err
	}
	cleanupPortal := func() {
		if cache != nil {
			cache.invalidate(portal)
		} else if portal != nil {
			portal.Close()
		}
	}

	w := (max(width, 2) + 1) &^ 1
	h := (max(height, 2) + 1) &^ 1
	ffArgs := applyEncoderSpeed(videoY4MStdinArgsWithRelayCap(codec, encoder, width, height, fps, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps, chroma444), encoder, speed)

	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		_ = pwFD.Close()
		if cache == nil && portal != nil {
			portal.Close()
		}
		return nil, err
	}

	gstCmd := exec.CommandContext(ctx, gstPath, waylandGstLaunchArgsWithChroma(nodeID, w, h, fps, chroma444)...)
	gstCmd.ExtraFiles = []*os.File{pwFD}
	gstCmd.Stdout = pipeW
	gstCmd.Stderr = stderr

	ffCmd := exec.CommandContext(ctx, ffmpegPath, ffArgs...)
	mediaexec.ConfigureProcess(ffCmd)
	ffCmd.Stdin = pipeR
	ffCmd.Stderr = stderr
	stdout, err := ffCmd.StdoutPipe()
	if err != nil {
		_ = pipeR.Close()
		_ = pipeW.Close()
		_ = pwFD.Close()
		if cache == nil && portal != nil {
			portal.Close()
		}
		return nil, fmt.Errorf("open ffmpeg stdout: %w", err)
	}

	if err := gstCmd.Start(); err != nil {
		_ = pipeR.Close()
		_ = pipeW.Close()
		_ = pwFD.Close()
		cleanupPortal()
		return nil, fmt.Errorf("start gst-launch-1.0: %w", err)
	}
	_ = pipeW.Close()
	_ = pwFD.Close()

	if err := ffCmd.Start(); err != nil {
		_ = pipeR.Close()
		if gstCmd.Process != nil {
			_ = gstCmd.Process.Kill()
		}
		_ = gstCmd.Wait()
		if cache == nil && portal != nil {
			portal.Close()
		}
		return nil, fmt.Errorf("start ffmpeg: %w", err)
	}
	_ = pipeR.Close()

	gstDone := make(chan struct{})
	proc := &waylandCaptureProcess{
		ctx:     ctx,
		cache:   cache,
		portal:  portal,
		ffCmd:   ffCmd,
		gstCmd:  gstCmd,
		gstDone: gstDone,
		stdout:  stdout,
	}
	go func() {
		defer close(gstDone)
		proc.gstErr = gstCmd.Wait()
	}()

	return proc, nil
}

type waylandCaptureProcess struct {
	ctx      context.Context
	cache    *sessionVideoCaptureCache
	portal   *waylandPortalStream
	ffCmd    *exec.Cmd
	gstCmd   *exec.Cmd
	gstDone  chan struct{}
	gstErr   error
	stdout   io.ReadCloser
	waitOnce sync.Once
	waitErr  error
}

func (p *waylandCaptureProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *waylandCaptureProcess) Desktop() string       { return "" }

func (p *waylandCaptureProcess) Wait() error {
	p.waitOnce.Do(func() {
		ffErr := p.ffCmd.Wait()
		if p.gstDone != nil {
			timer := time.NewTimer(250 * time.Millisecond)
			select {
			case <-p.gstDone:
				timer.Stop()
			case <-timer.C:
				if p.gstCmd != nil && p.gstCmd.Process != nil {
					_ = p.gstCmd.Process.Kill()
				}
				<-p.gstDone
			}
		}
		// Keep the D-Bus ScreenCast portal session warm across normal FFmpeg
		// reconfigures (p.ctx canceled); only invalidate it if gst-launch
		// failed unexpectedly while the stream was still active.
		if p.cache == nil {
			if p.portal != nil {
				p.portal.Close()
			}
		} else if p.gstErr != nil && (p.ctx == nil || p.ctx.Err() == nil) {
			p.cache.invalidate(p.portal)
		}
		if ffErr != nil && p.gstErr != nil {
			p.waitErr = fmt.Errorf("%w (gst-launch-1.0: %w)", ffErr, p.gstErr)
		} else if ffErr == nil && p.gstErr != nil {
			p.waitErr = fmt.Errorf("gst-launch-1.0: %w", p.gstErr)
		} else {
			p.waitErr = ffErr
		}
	})
	return p.waitErr
}

func openWaylandScreenCastPortal(ctx context.Context, hideCursor bool) (*waylandPortalStream, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("connect session dbus: %w", err)
	}
	cleanup := true
	stream := &waylandPortalStream{conn: conn}
	defer func() {
		if cleanup {
			stream.Close()
		}
	}()

	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.portal.Request"),
		dbus.WithMatchMember("Response"),
	); err != nil {
		return nil, fmt.Errorf("subscribe portal response: %w", err)
	}
	sigCh := make(chan *dbus.Signal, 16)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)

	portalObj := conn.Object("org.freedesktop.portal.Desktop", dbus.ObjectPath("/org/freedesktop/portal/desktop"))
	portalCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	sessionToken := fmt.Sprintf("deskpeer_sess_%d", waylandTokenSeq.Add(1))
	createOpts := map[string]dbus.Variant{
		"handle_token":         dbus.MakeVariant(nextPortalHandleToken()),
		"session_handle_token": dbus.MakeVariant(sessionToken),
	}
	_, results, err := callPortalRequest(portalCtx, sigCh, func() (dbus.ObjectPath, error) {
		var reqPath dbus.ObjectPath
		call := portalObj.CallWithContext(portalCtx, "org.freedesktop.portal.ScreenCast.CreateSession", 0, createOpts)
		return reqPath, call.Store(&reqPath)
	})
	if err != nil {
		return nil, fmt.Errorf("ScreenCast.CreateSession: %w", err)
	}
	sessStr, _ := results["session_handle"].Value().(string)
	if sessStr == "" {
		return nil, errors.New("ScreenCast.CreateSession returned empty session_handle")
	}
	stream.sessionPath = dbus.ObjectPath(sessStr)

	cursorMode := uint32(2) // Embedded cursor
	if hideCursor {
		cursorMode = 1 // Hidden
	}
	selectOpts := map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(nextPortalHandleToken()),
		"types":        dbus.MakeVariant(uint32(1)), // Monitor
		"multiple":     dbus.MakeVariant(false),
		"cursor_mode":  dbus.MakeVariant(cursorMode),
		"persist_mode": dbus.MakeVariant(uint32(2)),
	}
	waylandRestoreMu.Lock()
	restoreToken := waylandRestoreToken
	waylandRestoreMu.Unlock()
	if restoreToken != "" {
		selectOpts["restore_token"] = dbus.MakeVariant(restoreToken)
	}
	if _, _, err := callPortalRequest(portalCtx, sigCh, func() (dbus.ObjectPath, error) {
		var reqPath dbus.ObjectPath
		call := portalObj.CallWithContext(portalCtx, "org.freedesktop.portal.ScreenCast.SelectSources", 0, stream.sessionPath, selectOpts)
		return reqPath, call.Store(&reqPath)
	}); err != nil {
		if restoreToken != "" {
			waylandRestoreMu.Lock()
			if waylandRestoreToken == restoreToken {
				waylandRestoreToken = ""
			}
			waylandRestoreMu.Unlock()
		}
		return nil, fmt.Errorf("ScreenCast.SelectSources: %w", err)
	}

	startOpts := map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(nextPortalHandleToken()),
	}
	_, startResults, err := callPortalRequest(portalCtx, sigCh, func() (dbus.ObjectPath, error) {
		var reqPath dbus.ObjectPath
		call := portalObj.CallWithContext(portalCtx, "org.freedesktop.portal.ScreenCast.Start", 0, stream.sessionPath, "", startOpts)
		return reqPath, call.Store(&reqPath)
	})
	if err != nil {
		if restoreToken != "" {
			waylandRestoreMu.Lock()
			if waylandRestoreToken == restoreToken {
				waylandRestoreToken = ""
			}
			waylandRestoreMu.Unlock()
		}
		return nil, fmt.Errorf("ScreenCast.Start: %w", err)
	}
	if newToken, ok := startResults["restore_token"].Value().(string); ok && newToken != "" {
		waylandRestoreMu.Lock()
		waylandRestoreToken = newToken
		waylandRestoreMu.Unlock()
	}
	nodeID, ok := extractPortalNodeID(startResults["streams"])
	if !ok || nodeID == 0 {
		return nil, errors.New("ScreenCast.Start returned no PipeWire stream node")
	}
	stream.nodeID = nodeID

	var unixFD dbus.UnixFD
	if err := portalObj.CallWithContext(portalCtx, "org.freedesktop.portal.ScreenCast.OpenPipeWireRemote", 0, stream.sessionPath, map[string]dbus.Variant{}).Store(&unixFD); err != nil {
		return nil, fmt.Errorf("ScreenCast.OpenPipeWireRemote: %w", err)
	}
	stream.pwFD = os.NewFile(uintptr(unixFD), "pipewire-remote")
	if stream.pwFD == nil {
		return nil, errors.New("ScreenCast.OpenPipeWireRemote returned invalid file descriptor")
	}

	cleanup = false
	return stream, nil
}

func nextPortalHandleToken() string {
	return fmt.Sprintf("deskpeer_req_%d", waylandTokenSeq.Add(1))
}

func callPortalRequest(
	ctx context.Context,
	sigCh <-chan *dbus.Signal,
	invoke func() (dbus.ObjectPath, error),
) (uint32, map[string]dbus.Variant, error) {
	reqPath, err := invoke()
	if err != nil {
		return 0, nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case sig := <-sigCh:
			if sig == nil || sig.Path != reqPath || len(sig.Body) < 2 {
				continue
			}
			code, _ := sig.Body[0].(uint32)
			results, _ := sig.Body[1].(map[string]dbus.Variant)
			if code != 0 {
				return code, results, fmt.Errorf("portal request rejected (code=%d)", code)
			}
			return code, results, nil
		}
	}
}

func extractPortalNodeID(v dbus.Variant) (uint32, bool) {
	raw := v.Value()
	switch entries := raw.(type) {
	case [][]interface{}:
		for _, entry := range entries {
			if len(entry) == 0 {
				continue
			}
			if id, ok := entry[0].(uint32); ok && id != 0 {
				return id, true
			}
		}
	case []interface{}:
		for _, item := range entries {
			if tuple, ok := item.([]interface{}); ok && len(tuple) > 0 {
				if id, ok := tuple[0].(uint32); ok && id != 0 {
					return id, true
				}
			}
		}
	}
	return 0, false
}
