package agentapp

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/audio"
	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/crashlog"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/mcpsrv"
	"syngnat.top/deskpeer/internal/mobilebridge"
	"syngnat.top/deskpeer/internal/natmap"
	"syngnat.top/deskpeer/internal/natprobe"
	"syngnat.top/deskpeer/internal/ocr"
	"syngnat.top/deskpeer/internal/permission"
	"syngnat.top/deskpeer/internal/portforward"
	"syngnat.top/deskpeer/internal/privacycurtain"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/screenlock"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/sessionstore"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/uiauto"
	"syngnat.top/deskpeer/internal/unattended"
	"syngnat.top/deskpeer/internal/updatecache"
	"syngnat.top/deskpeer/internal/videostream"
	"syngnat.top/deskpeer/internal/winlock"
	"syngnat.top/deskpeer/internal/wol"
)

const defaultServerURL = "https://43.139.148.5"

const videoSettingsStartFallback = 3 * time.Second

type agent struct {
	client                      *client.Client
	identityMu                  sync.RWMutex
	identity                    *identity.Identity
	ws                          atomic.Pointer[client.SignalConn]
	injector                    input.Injector
	log                         *slog.Logger
	forceRelay                  bool
	gate                        *unattended.Gate
	statePath                   string
	hostStatePath               string
	hostCommandPath             string
	hostPolicyPath              string
	hostPolicyMu                sync.Mutex
	agentPolicyPath             string
	agentHistoryPath            string
	agentNativeHome             string
	agentPolicyMu               sync.Mutex
	agentWorkspacesMu           sync.Mutex
	agentWorkspacesAt           time.Time
	agentWorkspaces             []protocol.AgentDiscoveredWorkspace
	agentTaskMu                 sync.Mutex
	agentTasks                  *agentTaskManager
	crewMu                      sync.Mutex
	crews                       *agentCrewManager
	parkedPtyMu                 sync.Mutex
	parkedPtys                  map[parkedAgentPtyKey]*agentManagedPTY
	orchBinFn                   func() string
	agentBgCtx                  context.Context
	agentBgCancel               context.CancelFunc
	agentDetectFn               func(context.Context, agentcli.Policy) []agentcli.DetectedAgent
	snapshotCaptureFn           func() capture.Backend
	uiListWindowsFn             func(context.Context) ([]protocol.UIWindowInfo, error)
	uiFocusWindowFn             func(context.Context, string, string) (protocol.UIWindowInfo, error)
	uiMoveWindowFn              func(context.Context, string, string, image.Rectangle) (protocol.UIWindowInfo, error)
	uiInspectTreeFn             func(context.Context, uiauto.TreeOptions) ([]protocol.UITreeNode, error)
	uiPerformActionFn           func(context.Context, uiauto.ActionOptions) (protocol.UIActionResult, error)
	uiForegroundWinFn           func(context.Context) (protocol.UIWindowInfo, bool)
	uiCursorPosFn               func() (int, int, bool)
	ocrRecognizeFn              func(context.Context, image.Image, ocr.Options) ([]protocol.OCRTextBlock, error)
	mobileListFn                func(context.Context) ([]protocol.MobileDeviceInfo, error)
	mobileActionFn              func(context.Context, string, mobilebridge.ActionRequest) (mobilebridge.ActionResponse, error)
	mcpGuardrailPath            string
	mcpAuditPath                string
	shellDiscoverFn             func(defaultShellID string) []protocol.ShellProfile
	terminalStartFn             func(cols, rows int, shellPath string, shellArgs []string) (*terminal.Session, error)
	curtainOpMu                 sync.Mutex
	curtainInFlight             sync.WaitGroup
	curtainMu                   sync.Mutex
	curtain                     privacycurtain.Controller
	headlessVDD                 headlessVDDController
	lockScreen                  func() error
	prompter                    consent.Prompter
	ensureAuth                  func(context.Context) error
	refreshAuth                 func(context.Context, bool) error
	offerMu                     sync.Mutex
	approvalMu                  sync.Mutex
	approvalBusy                bool
	approvalSession             string
	approvalCancel              context.CancelFunc
	pending                     map[string]*pendingApproval
	autoUnlockTrusted           map[string]string
	icePrefetchMu               sync.Mutex
	icePrefetch                 map[string]*icePrefetch
	transportMu                 sync.Mutex
	transports                  map[string]string
	turnHosts                   map[string]string
	peerNATs                    map[string]peerNATHint
	peerKeysMu                  sync.RWMutex
	peerKeys                    map[string]string
	peerVideoCaps               map[string]*protocol.VideoCodecCapabilities
	peerRequestedCodec          map[string]protocol.VideoCodec
	trustedMu                   sync.RWMutex
	trustedControllers          map[string]bool
	hostStateMu                 sync.Mutex
	guestCodeMu                 sync.Mutex
	guestCodePath               string
	unattendedSem               chan struct{}
	wolIface                    string
	wolLimiter                  wolRelayRateLimiter
	wolMACMu                    sync.Mutex
	wolMACReported              bool
	wolLastMACCandidates        []client.DeviceMACCandidate
	detectMACFn                 func() string
	detectMACsFn                func() []wol.DetectedMAC
	wakeFn                      func(wol.WakeOptions) (wol.WakeResult, error)
	remoteUpdateBusy            atomic.Bool
	remoteUpdateDirFn           func() (string, bool)
	remoteUpdateStandaloneExeFn func() (string, bool)
	remoteUpdateLuCIPaths       *updatecache.OpenWrtLuCIPaths
	remoteUpdateSourceFn        func() (*updatecache.ResumableSource, string, string)
	remoteUpdateExitFn          func()
	remoteUpdateStatusSink      func(protocol.DeviceUpdateStatusPayload)
	releaseLockFn               func()
	runCtx                      context.Context
	cancelRunFn                 context.CancelFunc
	restartingForUpdate         atomic.Bool

	mu       sync.Mutex
	current  *liveSession
	sessions map[string]*liveSession
}

func (a *agent) signalConn() *client.SignalConn {
	return a.ws.Load()
}

func (a *agent) setSignalConn(ws *client.SignalConn) {
	a.ws.Store(ws)
}

func (a *agent) sendSignal(env protocol.Envelope) error {
	ws := a.signalConn()
	if ws == nil {
		return errors.New("signaling connection is not ready")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return ws.Send(ctx, env)
}

func (a *agent) localDeviceID() string {
	a.identityMu.RLock()
	defer a.identityMu.RUnlock()
	if a.identity == nil {
		return ""
	}
	return a.identity.DeviceID
}

func (a *agent) localIdentity() *identity.Identity {
	if a == nil {
		return nil
	}
	a.identityMu.RLock()
	defer a.identityMu.RUnlock()
	return a.identity
}

func (a *agent) controllerPublicKey(ctx context.Context, deviceID string, forceRefresh bool) (string, bool) {
	if a == nil || deviceID == "" {
		return "", false
	}
	if !forceRefresh {
		a.peerKeysMu.RLock()
		pub := a.peerKeys[deviceID]
		a.peerKeysMu.RUnlock()
		if pub != "" {
			return pub, true
		}
	}
	if a.client == nil || a.ensureAuth == nil {
		return "", false
	}
	if err := a.ensureAuth(ctx); err != nil {
		return "", false
	}
	devices, err := a.client.ListDevices(ctx)
	if err != nil && agentAuthInvalid(err) && a.refreshAuth != nil {
		if refreshErr := a.refreshAuth(ctx, true); refreshErr == nil {
			devices, err = a.client.ListDevices(ctx)
		}
	}
	if err != nil {
		return "", false
	}
	a.peerKeysMu.Lock()
	if a.peerKeys == nil {
		a.peerKeys = make(map[string]string)
	}
	for _, dev := range devices {
		if dev.ID != "" && dev.PublicKey != "" {
			a.peerKeys[dev.ID] = dev.PublicKey
		}
	}
	pub := a.peerKeys[deviceID]
	a.peerKeysMu.Unlock()
	return pub, pub != ""
}

func (a *agent) setLocalDeviceID(id string) {
	a.identityMu.Lock()
	if a.identity != nil {
		a.identity.DeviceID = id
	}
	a.identityMu.Unlock()
}

type audioCaptureHandle struct {
	id     uint64
	cancel context.CancelFunc
}

type icePrefetch struct {
	ready chan struct{}
	creds client.ICECredentials
	err   error
}

type liveSession struct {
	agent                    *agent
	id                       string
	controllerID             string
	controllerName           string
	controllerEmail          string
	controllerOS             string
	controllerFingerprint    string
	peer                     *session.Peer
	channelsMu               sync.RWMutex
	channels                 session.Channels
	permsMu                  sync.RWMutex
	permissions              protocol.Permissions
	paused                   atomic.Bool
	privacyCurtain           atomic.Bool
	deferredAutoCurtain      atomic.Bool
	localPriority            atomic.Bool
	lockOnDisconnectOverride atomic.Int32 // 0=unset (follow host policy), 1=force off, 2=force on
	auditMu                  sync.Mutex
	auditEvents              []hostsession.AuditEvent
	lastReceivedFile         *hostsession.ReceivedFile
	iceMu                    sync.Mutex
	remoteOfferReady         bool
	pendingRemoteICE         []webrtc.ICECandidateInit
	localICEReady            bool
	pendingLocalICE          []webrtc.ICECandidateInit
	addRemoteICEFn           func(webrtc.ICECandidateInit) error

	ctx                  context.Context
	cancel               context.CancelFunc
	videoMu              sync.Mutex
	videoCancel          context.CancelFunc
	videoDone            chan struct{}
	videoCodecMu         sync.Mutex
	videoStopped         atomic.Bool
	videoPaused          atomic.Bool
	videoEverStarted     atomic.Bool
	cancelOnce           sync.Once
	doneOnce             sync.Once
	startOnce            sync.Once
	videoErrorOnce       sync.Once
	hostPresenceOnce     sync.Once
	screenLockSyncOnce   sync.Once
	autoUnlockOnce       sync.Once
	trusted              bool
	externalGrant        bool
	headless             bool
	agentOnly            bool
	shellOnly            bool
	filesOnly            bool
	portForwardOnly      bool
	pfMu                 sync.Mutex
	pfClosed             bool
	pfMux                *portforward.Mux
	fsMu                 sync.Mutex
	fsClosed             bool
	fsRemoteCaps         []string
	fsMutOps             []filetransfer.FSMessage
	fsMutRunning         bool
	fsReadSem            chan struct{}
	fsSendMu             sync.Mutex
	fsResumeBroker       filetransfer.ResumeQueryBroker
	fsDownloadMu         sync.Mutex
	fsDownloadSeq        uint64
	fsDownloadCancels    map[string]fsDownloadHandle
	terminalMu           sync.Mutex
	termSendMu           sync.Mutex
	termClosed           bool
	termLifecycleStarted bool
	termSess             *terminal.Session
	termWriter           *agentPtyWriter
	termGen              uint64
	termOpSeq            uint64
	termOpenCutoffSeq    uint64
	termReqID            string
	termShellID          string
	termOps              []termOp
	termOpRunning        bool
	termShellsPushed     atomic.Bool
	agentMu              sync.Mutex
	agentWG              sync.WaitGroup
	agentClosed          bool
	agentCatalogSeq      atomic.Uint64
	agentCatalogSentSeq  uint64
	agentRunner          *agentcli.Runner
	agentWarmRunner      *agentcli.Runner
	agentWarmRunnerBusy  bool
	agentPtyWriter       *agentPtyWriter
	agentPtyManaged      *agentManagedPTY
	agentPtyOps          []agentPtyOp
	agentPtyRunning      bool
	agentPtySeq          uint64
	agentPtyCutoffEpoch  uint64
	agentPtyActiveEpoch  uint64
	agentPtyReqID        string
	agentPtyAgentID      string
	agentPtyCwd          string
	agentPtyConvID       string
	agentPtyRevoked      bool
	agentRunGen          uint64
	agentActiveRuns      map[string]*activeSessionRun
	agentWarmRunnerRunID string
	agentTaskSubMu       sync.Mutex
	agentFocusSeq        uint64
	agentFocusAgentID    string
	agentFocusConvID     string
	agentFocusRunID      string
	agentCancelledRuns   map[string]struct{}
	agentCancelledOrder  []string
	agentPendingRuns     map[string]context.CancelFunc
	agentTransientRoots  []string
	agentReqSem          chan struct{}
	agentHeavyReqSem     chan struct{}
	agentGuestConvs      map[string]bool
	agentUploads         *agentUploadStore
	agentHistoryWatch    *agentHistoryWatcher
	agentHistoryWatchSeq uint64
	agentPolicyChkAt     atomic.Int64
	agentPolicyChkMu     sync.Mutex
	agentPolicyChkKey    string
	agentSendMu          sync.Mutex
	textFocusProber      textInputFocusProber
	agentSendTestFn      func(protocol.AgentMessage)
	initialCwd           string
	done                 chan struct{}
	hostStartedAt        atomic.Int64

	monitorID                  atomic.Int32
	monitorsMu                 sync.RWMutex
	monitors                   []capture.Monitor
	monitorsAt                 time.Time
	monitorsProviderFn         func() []capture.Monitor
	lastSentMonitorsMu         sync.Mutex
	lastSentMonitors           []protocol.MonitorInfo
	lastSentMonitorID          int
	hasSentMonitors            atomic.Bool
	reexpandVideoOnNextMonitor atomic.Bool
	lastLowResWakeAt           atomic.Int64

	clipboardOnce       sync.Once
	clipboardMu         sync.Mutex
	clipboardHash       [32]byte
	clipChunks          session.ChunkAssembler
	clipboardEnabled    atomic.Bool
	clipboardFileMu     sync.Mutex
	clipboardFileCancel context.CancelFunc
	clipboardFileSeq    uint64
	audioSystemEnabled  atomic.Bool
	audioMicEnabled     atomic.Bool
	audioMu             sync.Mutex
	audioSeq            atomic.Uint64
	audioCancels        map[audio.Source]audioCaptureHandle

	fileMu                   sync.Mutex
	fileClosed               bool
	fileRx                   *filetransfer.Receiver
	incomingFileIDs          map[string]struct{}
	ignoredClipFileIDs       map[string]struct{}
	ignoredClipFileOrder     []string
	incomingFileActive       atomic.Bool
	outgoingFileActive       atomic.Bool
	filesReady               atomic.Bool
	lastFileErrSent          atomic.Int64
	lastFileProgSent         atomic.Int64
	clipboardBatch           filetransfer.ClipboardBatch
	clipPaste                hostClipboardPasteState
	sendFilesMu              sync.Mutex
	relayTransport           atomic.Bool
	wanDirectTransport       atomic.Bool
	relayTransportDetected   atomic.Bool
	relayMaxBitrateKbps      atomic.Int32
	transportState           sessionTransportState
	captureCache             sessionVideoCaptureCache
	iceCreds                 client.ICECredentials
	videoSettings            atomic.Pointer[protocol.VideoSettings]
	videoSettingsMon         atomic.Int32 // monitor ID the stored videoSettings were normalized for
	videoSettingsWasNative   atomic.Bool  // true when stored videoSettings matched monitor's native dimensions
	videoSettingsNativeW     atomic.Int32
	videoSettingsNativeH     atomic.Int32
	videoChanged             chan struct{}
	urgentVideoRestart       atomic.Bool
	videoBitrateScale        atomic.Uint32
	lastBitrateChange        atomic.Int64
	bitrateMu                sync.Mutex
	highLossStreak           int
	lowLossStreak            int
	bitrateCeilingScale      int
	lastCongestionAt         time.Time
	ceilingProbePending      bool
	ceilingProbeFailures     int
	lastLossPct              int
	lastLossRate             float64
	lastLossAt               time.Time
	lastKeyframeRequest      atomic.Int64
	pliMu                    sync.Mutex
	pliWindowStart           time.Time
	pliBurstCount            int
	lastPLIRecovery          time.Time
	pliStormCount            int
	lastPLIStormAt           time.Time
	lastSoftwareKeyframeAt   time.Time
	pliSkippedDuringCooldown bool
	// scaleApplyMu guards scaleApplyTimer/scaleApplyAt, the one-shot trailing
	// reconfigure that applies a PLI-storm scale step-down when the software
	// keyframe restart cooldown expires (see scheduleSoftwareBitrateApply).
	scaleApplyMu    sync.Mutex
	scaleApplyTimer *time.Timer
	scaleApplyAt    time.Time
	// keyframeRescueMu guards keyframeRescueTimer: when the PLI-storm cooldown
	// suppresses a software encoder restart, the controller keeps decoding
	// nothing (0 fps) until the cooldown ends. The rescue fires one restart
	// after a short delay so a keyframe arrives promptly instead.
	keyframeRescueMu    sync.Mutex
	keyframeRescueTimer *time.Timer
	videoEncoderRunGen  atomic.Uint64
	// softwareBitrateGate paces software-encoder FFmpeg restarts caused by
	// ABR scale steps (see rtcpSoftwareBitrateRestartCooldown).
	softwareBitrateGate softwareBitrateRestartGate
	videoRTP            atomic.Bool
	videoFrameSent      atomic.Bool
	// pendingKeyframe records a PLI that arrived while the fresh encoder was
	// still inside its settle window; it is served as soon as the window ends
	// instead of waiting for the controller's next PLI round.
	pendingKeyframe         atomic.Bool
	pendingKeyframeMu       sync.Mutex
	pendingKeyframeTimer    *time.Timer
	videoFramesSent         atomic.Uint64
	videoFrameAt            atomic.Int64
	videoTracks             map[protocol.VideoCodec]*webrtc.TrackLocalStaticRTP
	videoSenders            map[protocol.VideoCodec]*webrtc.RTPSender
	videoPacketizers        map[protocol.VideoCodec]*videostream.Packetizer
	wireSeq                 videoWireSeqTracker
	videoCodec              atomic.Value
	requestedVideoCodec     atomic.Value
	videoCodecs             []protocol.VideoCodec
	videoPolicyMu           sync.Mutex
	activeCaptureBackend    atomic.Value
	curtainGuard            curtainBlackFrameGuard
	disableNativeCapture    atomic.Bool
	nativeCaptureFallbackAt atomic.Int64
	nativeCapturePermanent  atomic.Bool
	nativeCaptureRetryCount atomic.Int32
	disableNativeEncoder    atomic.Bool
	hevc444TrackNegotiated  atomic.Bool
	remoteVideoCaps         *protocol.VideoCodecCapabilities
	localVideoCaps          *protocol.VideoCodecCapabilities
	fecSender               *session.VideoFECSender
	fecFrameID              atomic.Uint32
	videoPacketPool         *videostream.PacketPool
	nativeCtrl              nativeVideoControl
	gamepads                sessionGamepadManager
	videoMidStreamStalls    atomic.Int32
	encoderSpeedDowngrades  atomic.Int32
	disabledEncoderMu       sync.Mutex
	disabledEncoders        map[string]bool
	ffmpegPath              string
	lastInputError          atomic.Int64
	lastPointerSeq          atomic.Uint64
	localPreemptUntil       atomic.Int64
	lastRemoteMouseAt       atomic.Int64
	lastCursorTrackAt       atomic.Int64
	cursorTrackStale        atomic.Bool
	cursorPosFn             func() (float64, float64, bool)
	screenshotInFlight      atomic.Bool
	lastMCPInputAuditNs     atomic.Int64
	lastShotMu              sync.Mutex
	lastShotMonitorID       int
	lastShotRGBA            *image.RGBA
	guardrailMu             sync.Mutex
	guardrailAt             time.Time
	guardrailPolicy         hostsession.MCPGuardrailPolicy
	fgWinAt                 time.Time
	fgWinCached             protocol.UIWindowInfo
	fgWinCachedOK           bool
	lastGuardrailBlock      atomic.Int64
	controlSendMu           sync.Mutex
	cursorTrackMu           sync.Mutex
	lastCursorX             float64
	lastCursorY             float64
	hasLastCursor           bool
	// inputGateOpen tracks the input gate's last state so closing it (pause,
	// local preempt, permission change) releases held keys/buttons exactly once
	// instead of leaving modifiers stuck down (L-131).
	inputGateOpen  atomic.Bool
	inputQueueOnce sync.Once
	inputQueue     *inputQueue
}

// Main runs the DeskPeer host agent using os.Args[1:].
func Main() {
	Run(os.Args[1:])
}

// Run executes the DeskPeer host agent CLI/daemon with the given argument slice
// (excluding argv[0] and any leading "--agent" wrapper flag).
func Run(rawArgs []string) {
	if len(rawArgs) > 0 {
		switch strings.TrimSpace(rawArgs[0]) {
		case "orch", "--orch":
			os.Exit(agentcli.RunOrchSubcommand(rawArgs[1:], os.Environ(), os.Stdout, os.Stderr))
		}
	}
	enablePerMonitorDPIAwareness()
	args, configPath, err := parseAgentArgs(rawArgs)
	if err != nil {
		fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
		os.Exit(2)
	}
	var cliWoLRelay bool
	var cliWoLIface string
	args, cliWoLRelay, cliWoLIface, err = extractWoLFlags(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
		os.Exit(2)
	}
	if len(args) > 0 && (args[0] == "orch" || args[0] == "--orch") {
		os.Exit(agentcli.RunOrchSubcommand(args[1:], os.Environ(), os.Stdout, os.Stderr))
	}
	if cliWoLRelay {
		_ = os.Setenv("DESKPEER_WOL_RELAY", "1")
	}
	if cliWoLIface != "" {
		_ = os.Setenv("DESKPEER_WOL_IFACE", cliWoLIface)
	}
	if len(args) > 0 && args[0] == "lock-screen" {
		if err := screenlock.LockCurrentUser(); err != nil {
			fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
			os.Exit(1)
		}
		return
	}
	if configPath == "" {
		configPath = strings.TrimSpace(os.Getenv("DESKPEER_CONFIG"))
	}
	if configPath != "" {
		allowMissing := (len(args) > 0 && args[0] == "login") || isWoLRelayMode()
		if applyErr := applyAgentConfigPath(configPath, allowMissing); applyErr != nil {
			fmt.Fprintln(os.Stderr, "deskpeer-agent:", applyErr)
			os.Exit(1)
		}
	}
	if len(args) > 0 && args[0] == "login" {
		if err := runLoginCommand(args[1:], configPath, os.Stdin, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 && args[0] == "status" {
		if err := runStatusCommand(args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 && args[0] == "unattended" {
		if err := runUnattendedCommand(args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 && args[0] == "agents" {
		if err := runAgentsCommand(args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 && args[0] == "autostart" {
		if err := runAutostart(args[1:], configPath); err != nil {
			fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 && args[0] == "doctor" {
		if err := runDoctor(args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 && args[0] == "rpcd" {
		if err := runRPCDCommand(args[1:], os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 {
		switch args[0] {
		case "mcp", "--mcp", "mcp-login", "--mcp-login", "mcp-install", "--mcp-install", "mcp-uninstall", "--mcp-uninstall", "mcp-status", "--mcp-status", "mcp-path-sync", "--mcp-path-sync", "mcp-path-remove", "--mcp-path-remove":
			if err := mcpsrv.RunCLI(args[0], args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
				fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
				os.Exit(1)
			}
			return
		}
	}
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "deskpeer-agent: unknown command %q\n", args[0])
		os.Exit(2)
	}
	if err := run(); err != nil {
		code := agentProcessExitCode(err, runtime.GOOS, os.Getenv)
		if shouldWriteAgentExitError(err, code) {
			writeAgentExitError(err)
		} else {
			fmt.Fprintln(os.Stdout, "deskpeer-agent:", err)
		}
		if code != 0 {
			os.Exit(code)
		}
		return
	}
}

func writeAgentExitError(err error) {
	fmt.Fprintln(os.Stderr, "deskpeer-agent:", err)
	path := resolvedAgentLogPath()
	if path == "" {
		return
	}
	file, openErr := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if openErr != nil {
		return
	}
	defer file.Close()
	finalizeServiceAgentLogFile(path)
	fmt.Fprintf(file, "time=%s level=ERROR msg=\"agent exited\" err=%q\n", time.Now().Format(time.RFC3339), err)
}

func run() error {
	healServiceDataDirIfSystem(nil)
	baseURL := resolveAgentServerURL(os.Getenv("DESKPEER_URL"))
	if envFlag("DESKPEER_SHARE_ONLY") {
		return runShareOnly(baseURL)
	}
	lockMode := strings.ToLower(strings.TrimSpace(os.Getenv("DESKPEER_REPLACE_LOCK_MODE")))
	if err := probeInstanceLock(instanceLockPath(identityPath()), lockMode, currentExecutableMeta()); err != nil {
		if errors.Is(err, errAgentAlreadyRunning) {
			return errAgentAlreadyRunning
		}
		return err
	}
	cleanAgentUpdateLeftoversAsync()
	email, password, credentialErr := loadCredentials()
	var savedSession sessionstore.Session
	if credentialErr != nil {
		var sessionErr error
		savedSession, sessionErr = sessionstore.LoadSession(sessionstore.DefaultPath())
		if sessionErr != nil {
			return credentialErr
		}
	}

	logger, closeLog, err := newAgentLogger()
	if err != nil {
		return fmt.Errorf("open agent log: %w", err)
	}
	defer closeLog()
	if cleanupCrashLog, crashErr := crashlog.Install(crashlog.DefaultPath("DESKPEER_AGENT_CRASH_LOG_PATH", "agent-crash.log")); crashErr == nil {
		defer cleanupCrashLog()
	} else {
		logger.Warn("install agent crash log", "err", crashErr)
	}
	startParentWatch(logger)
	sessionPath := sessionstore.DefaultPath()
	var sessionIndependent atomic.Bool
	sessionIndependent.Store(savedSession.Independent)
	authGuard := newAgentAuthFailureGuard(agentMaxConsecutiveAuthFailures)

	c := client.New(baseURL)
	persistSession := func() {
		access, refresh, expiresAt := c.Session()
		if refresh == "" {
			return
		}
		saved := sessionstore.Session{
			RefreshToken: refresh,
			Independent:  sessionIndependent.Load(),
		}
		if access != "" && expiresAt.After(time.Now().Add(30*time.Second)) {
			saved.AccessToken = access
			saved.AccessExpiresAt = expiresAt.UTC()
		}
		if err := sessionstore.SaveSession(sessionPath, saved); err != nil {
			logger.Warn("save agent session", "err", err)
		} else {
			healServiceDataDirIfSystem(logger)
		}
	}
	var refreshMu sync.Mutex
	refreshAuth := func(ctx context.Context, force bool) error {
		return refreshAgentSessionWithHooks(
			ctx,
			c,
			&refreshMu,
			sessionPath,
			force,
			email,
			password,
			persistSession,
			agentRefreshRetryDelay,
			func(loaded sessionstore.Session) {
				sessionIndependent.Store(loaded.Independent)
			},
			func() {
				authGuard.RecordSuccess()
				clearServiceAuthExpiredIfSystem()
			},
		)
	}
	ensureAuth := func(ctx context.Context) error {
		return refreshAuth(ctx, false)
	}
	loginCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	var user client.User
	if savedSession.RefreshToken != "" {
		c.SetSession(savedSession.AccessToken, savedSession.RefreshToken, savedSession.AccessExpiresAt)
		if err = ensureAuth(loginCtx); err == nil {
			user, err = c.Me(loginCtx)
			if err != nil && agentAuthInvalid(err) {
				if refErr := refreshAuth(loginCtx, true); refErr == nil {
					user, err = c.Me(loginCtx)
				} else {
					err = refErr
				}
			}
		}
		if err != nil {
			cancel()
			logger.Error("restore session failed", "err", err)
			if isAgentPermanentAuthError(err) {
				writeAgentRuntimeAuthExpired("", err)
				recordServiceAuthExpiredIfSystem(logger, sessionPath, err)
				return fmt.Errorf("%w: restore agent session: %w", errAgentAuthExit, err)
			}
			return fmt.Errorf("restore agent session: %w", err)
		}
	} else {
		user, err = c.Login(loginCtx, email, password)
		if err == nil {
			persistSession()
			clearServiceAuthExpiredIfSystem()
		}
	}
	cancel()
	if err != nil {
		logger.Error("authentication failed", "err", err)
		if isAgentPermanentAuthError(err) {
			writeAgentRuntimeAuthExpired("", err)
			recordServiceAuthExpiredIfSystem(logger, sessionPath, err)
			return fmt.Errorf("%w: authenticate: %w", errAgentAuthExit, err)
		}
		return fmt.Errorf("authenticate: %w", err)
	}
	clearServiceAuthExpiredIfSystem()
	logger.Info("signed in", "user", user.Email)

	releaseLock, err := acquireInstanceLockWithLogger(identityPath(), logger)
	if err != nil {
		if errors.Is(err, errAgentAlreadyRunning) {
			logger.Warn("agent already running for identity; exiting", "identity_path", identityPath())
			return errAgentAlreadyRunning
		}
		return err
	}
	var releaseLockOnce sync.Once
	releaseOnce := func() {
		releaseLockOnce.Do(releaseLock)
	}
	defer releaseOnce()
	wolOnly := isWoLRelayMode()
	logger.Info("starting agent", "url", baseURL, "session", savedSession.RefreshToken != "", "wol_relay", wolOnly, "wol_iface", agentWoLInterface(), "is_system", winlock.IsRunningAsSystem(), "host_policy", hostsession.PolicyPath(), "unlock_cred", winlock.CredentialPath())
	if !wolOnly {
		configureAgentBackgroundPolicyFn()
		go natmap.Default().WarmUp(context.Background())
		go warmVideoCodecSupport(logger)
		writeStartupPermissionReport(logger)
	}

	id, recovered, err := identity.LoadOrRecover(identityPath())
	if err != nil {
		return fmt.Errorf("load identity: %w", err)
	}
	if recovered {
		logger.Warn("agent identity was incomplete or corrupted; regenerated", "path", identityPath())
	}
	a := &agent{
		client: c, identity: id, injector: input.New(), log: logger, forceRelay: envFlag("DESKPEER_FORCE_TURN"),
		gate: unattended.NewGate(), statePath: unattendedPath(),
		hostStatePath: hostsession.StatePath(), hostCommandPath: hostsession.CommandPath(), hostPolicyPath: hostsession.PolicyPath(),
		curtain:  privacycurtain.New(),
		prompter: newApprovalPrompter(), pending: make(map[string]*pendingApproval),
		ensureAuth: ensureAuth, refreshAuth: refreshAuth,
		releaseLockFn: releaseOnce,
		unattendedSem: make(chan struct{}, 2),
	}
	defer a.closePrivacyCurtain()
	defer a.shutdownAgentTaskManager()
	stopSignals := a.installShutdownCleanup()
	defer stopSignals()
	logger.Info("turn settings", "force_turn", a.forceRelay, "turn_ip", os.Getenv("DESKPEER_TURN_IP"))
	deviceID, err := a.ensureDevice(context.Background())
	if err != nil && agentAuthInvalid(err) {
		forceCtx, forceCancel := context.WithTimeout(context.Background(), 20*time.Second)
		refErr := refreshAuth(forceCtx, true)
		forceCancel()
		if refErr == nil {
			deviceID, err = a.ensureDevice(context.Background())
		} else {
			err = refErr
		}
	}
	if err != nil {
		if isAgentPermanentAuthError(err) {
			writeAgentRuntimeAuthExpired(deviceID, err)
			recordServiceAuthExpiredIfSystem(logger, sessionPath, err)
			return fmt.Errorf("%w: %w", errAgentAuthExit, err)
		}
		return err
	}
	logger.Info("device ready", "device_id", deviceID, "name", deviceName(), "role", a.desiredDeviceRole())
	if !wolOnly {
		a.warmUpNATProbeAsync()
	}

	wsCtx, wsCancel := context.WithCancel(context.Background())
	defer wsCancel()
	a.runCtx = wsCtx
	a.cancelRunFn = wsCancel
	go a.watchHostPolicy(wsCtx)
	guestCtx, guestCancel := context.WithCancel(context.Background())
	defer guestCancel()
	var yielding atomic.Bool
	var authExpired atomic.Bool
	triggerAuthExpiredShutdown := func() {
		if authExpired.CompareAndSwap(false, true) {
			guestCancel()
			wsCancel()
			a.endSession("")
			if sc := a.signalConn(); sc != nil {
				_ = sc.Close()
			}
		}
	}
	guestRefresh := make(chan struct{}, 1)
	if !wolOnly {
		go a.runGuestCodeLoop(guestCtx, deviceID, func(ctx context.Context) (client.GuestCode, error) {
			if err := ensureAuth(ctx); err != nil {
				if exitNow, count := authGuard.RecordFailure(err, sessionPath); exitNow {
					logger.Error("guest code refresh permanently unauthorized; releasing lock and exiting",
						"consecutive_401", count, "exit_code", agentExitAuthExpired, "err", err)
					recordServiceAuthExpiredIfSystem(logger, sessionPath, err)
					triggerAuthExpiredShutdown()
				}
				return client.GuestCode{}, err
			}
			return a.client.CreateGuestCode(ctx, deviceID)
		}, guestRefresh)
	} else {
		go a.runWoLRelayAuthKeepalive(wsCtx, deviceID, refreshAuth, authGuard, sessionPath, func(authErr error) {
			writeAgentRuntimeAuthExpired(deviceID, authErr)
			triggerAuthExpiredShutdown()
		})
	}

	if shouldWatchInstanceLockYield(winlock.IsRunningAsSystem()) {
		lockPath := instanceLockPath(identityPath())
		go func() {
			ticker := time.NewTicker(150 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-wsCtx.Done():
					return
				case <-ticker.C:
					if shouldYieldInstanceLock(lockPath, os.Getpid()) && yielding.CompareAndSwap(false, true) {
						logger.Info("yielding agent lock to replacement process", "pid", os.Getpid())
						guestCancel()
						wsCancel()
						a.endSession("")
						if sc := a.signalConn(); sc != nil {
							_ = sc.Close()
						}
						return
					}
				}
			}
		}()
	}
	yieldExitErr := func() error {
		if yielding.Load() {
			return errAgentAlreadyRunning
		}
		if authExpired.Load() {
			return errAgentAuthExit
		}
		return wsCtx.Err()
	}
	if !wolOnly {
		go a.watchHostCommands(wsCtx)
	}
	loopErr := runAccountSignalLoop(accountSignalLoopConfig{
		ctx:         wsCtx,
		sessionPath: sessionPath,
		ensureAuth:  ensureAuth,
		refreshAuth: refreshAuth,
		dialSignal:  c.DialSignal,
		sendHello: func(ctx context.Context, ws *client.SignalConn) error {
			a.setSignalConn(ws)
			helloCaps := a.helloCapabilitiesForRun()
			hello, err := protocol.NewEnvelope(protocol.TypeClientHello, "", deviceID, "", protocol.ClientHelloPayload{
				Platform: runtime.GOOS, DeviceName: deviceName(), AppVersion: buildinfo.AppVersion(), Capabilities: helloCaps,
			})
			if err != nil {
				return err
			}
			return ws.Send(ctx, hello)
		},
		listen: func(ctx context.Context, ws *client.SignalConn) error {
			return a.listen(ctx, ws)
		},
		onConnected: func(ctx context.Context, ws *client.SignalConn) (context.Context, context.CancelFunc) {
			writeAgentRuntimeStatus(true, deviceID)
			logger.Info("agent online", "device_id", deviceID)
			select {
			case guestRefresh <- struct{}{}:
			default:
			}
			connCtx, connCancel := context.WithCancel(ctx)
			if !wolOnly {
				a.warmUpNATProbeAsync()
				go a.keepNATProbeWarm(connCtx)
				go a.refreshAutoReportMAC(connCtx, deviceID)
			}
			go a.keepSignalAlive(connCtx, connCancel, ws)
			return connCtx, connCancel
		},
		onDisconnected: func(ws *client.SignalConn, connCancel context.CancelFunc) {
			if !authExpired.Load() {
				writeAgentRuntimeStatus(false, deviceID)
			}
			a.setSignalConn(nil)
			if connCancel != nil {
				connCancel()
			}
			if ws != nil {
				_ = ws.Close()
			}
		},
		authGuard: authGuard,
		onAuthExpired: func(authErr error) {
			writeAgentRuntimeAuthExpired(deviceID, authErr)
			triggerAuthExpiredShutdown()
		},
		yieldExitErr: yieldExitErr,
		logger:       logger,
	})
	if a.restartingForUpdate.Load() {
		// Allow the updater goroutine to finish releasing the instance lock and
		// exec-restarting the upgraded binary before main exits.
		time.Sleep(2 * time.Second)
		return nil
	}
	return loopErr
}

func (a *agent) keepSignalAlive(ctx context.Context, connCancel context.CancelFunc, ws *client.SignalConn) {
	runSignalKeepalive(
		ctx,
		signalPingInterval,
		signalPingTimeout,
		signalPingRetryDelay,
		signalPingMaxFailures,
		ws.Ping,
		func(consecutive int, err error) {
			if a.log != nil {
				a.log.Warn("signal heartbeat failed", "consecutive", consecutive, "err", err)
			}
		},
		func(error) {
			if connCancel != nil {
				connCancel()
			}
			_ = ws.CloseNow()
		},
	)
}
func (a *agent) dispatchRequest(env protocol.Envelope) {
	if a.unattendedSem == nil {
		if err := a.handleRequest(env); err != nil && a.log != nil {
			a.log.Warn("session request rejected", "session_id", env.SessionID, "err", err)
		}
		return
	}
	select {
	case a.unattendedSem <- struct{}{}:
	default:
		a.sendReject(env, "Too many attempts. Try again later.")
		if a.log != nil {
			a.log.Warn("session request rejected: verifier busy", "session_id", env.SessionID)
		}
		return
	}
	go func() {
		defer func() { <-a.unattendedSem }()
		if err := a.handleRequest(env); err != nil && a.log != nil {
			a.log.Warn("session request rejected", "session_id", env.SessionID, "err", err)
		}
	}()
}

func (a *agent) listen(ctx context.Context, ws *client.SignalConn) error {
	controlQueue := make(chan protocol.Envelope, 32)
	stopWorker := make(chan struct{})
	defer close(stopWorker)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-stopWorker:
				return
			case env := <-controlQueue:
				switch env.Type {
				case protocol.TypeSignalOffer:
					if err := a.handleOffer(env); err != nil {
						a.log.Error("handle offer", "err", err)
					}
				case protocol.TypeSessionEnd:
					var endPayload protocol.SessionEndPayload
					_ = env.DecodePayload(&endPayload)
					a.endSessionFromSignaling(env.SessionID, strings.TrimSpace(endPayload.Reason))
				}
			}
		}
	}()

	for {
		env, err := ws.Receive(ctx)
		if err != nil {
			return err
		}
		switch env.Type {
		case protocol.TypeSessionRequest:
			a.dispatchRequest(env)
		case protocol.TypeSignalOffer, protocol.TypeSessionEnd:
			select {
			case controlQueue <- env:
			case <-ctx.Done():
				return ctx.Err()
			}
		case protocol.TypeSignalICE:
			if err := a.handleICE(env); err != nil {
				a.log.Debug("handle ICE", "err", err)
			}
		case protocol.TypeWoLRequest:
			go a.handleWoLRequest(env)
		case protocol.TypeDeviceUpdateRequest:
			updateParentCtx := ctx
			if a.runCtx != nil {
				updateParentCtx = a.runCtx
			}
			go a.handleRemoteUpdateRequest(updateParentCtx, env)
		case protocol.TypeGrantRequest:
			go a.handleGrantRequest(env)
		}
	}
}

func loadCredentials() (string, string, error) {
	email := strings.TrimSpace(os.Getenv("DESKPEER_EMAIL"))
	password := os.Getenv("DESKPEER_PASSWORD")
	if path := strings.TrimSpace(os.Getenv("DESKPEER_CREDENTIALS_FILE")); path != "" {
		fileEmail, filePassword, err := readCredentialFile(path)
		if err != nil {
			return "", "", err
		}
		if email == "" {
			email = fileEmail
		}
		if password == "" {
			password = filePassword
		}
	}
	if email == "" || password == "" {
		return "", "", errAgentMissingCredentials
	}
	return email, password, nil
}

func readCredentialFile(path string) (string, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", "", fmt.Errorf("open credentials file: %w", err)
	}
	defer file.Close()
	var email, password string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "email":
			email = strings.TrimSpace(value)
		case "password":
			password = strings.TrimSpace(value)
		}
	}
	if err := scanner.Err(); err != nil {
		return "", "", fmt.Errorf("read credentials file: %w", err)
	}
	return email, password, nil
}

func (a *agent) ensureDevice(ctx context.Context) (string, error) {
	publicKey, err := a.identity.PublicBundle()
	if err != nil {
		return "", err
	}
	devices, err := a.client.ListDevices(ctx)
	if err != nil {
		return "", fmt.Errorf("list devices: %w", err)
	}
	wantRole := a.desiredDeviceRole()
	roleMatches := func(role string) bool {
		r := strings.ToLower(strings.TrimSpace(role))
		if wantRole == "target" {
			return r == "" || r == "target"
		}
		return r == wantRole
	}
	syncDeviceName := func(dev client.Device) {
		explicitName := strings.TrimSpace(os.Getenv("DESKPEER_DEVICE_NAME"))
		if explicitName != "" && explicitName != dev.Name {
			if _, uerr := a.client.UpdateDevice(ctx, dev.ID, client.DevicePatch{Name: &explicitName}); uerr != nil && a.log != nil {
				a.log.Warn("sync device name failed", "device_id", dev.ID, "name", explicitName, "err", uerr)
			}
		}
	}
	if a.identity.DeviceID != "" {
		for _, device := range devices {
			if device.ID == a.identity.DeviceID && roleMatches(device.Role) {
				syncDeviceName(device)
				a.maybeAutoReportMAC(ctx, device)
				return device.ID, nil
			}
		}
	}
	for _, device := range devices {
		if roleMatches(device.Role) && device.PublicKey == publicKey && publicKey != "" {
			a.identity.DeviceID = device.ID
			if saveErr := a.identity.Save(identityPath()); saveErr != nil {
				return "", saveErr
			}
			syncDeviceName(device)
			a.maybeAutoReportMAC(ctx, device)
			return device.ID, nil
		}
	}
	device, err := a.client.CreateDevice(ctx, deviceName(), runtime.GOOS, publicKey, wantRole)
	if err != nil {
		return "", fmt.Errorf("create device: %w", err)
	}
	a.identity.DeviceID = device.ID
	if err := a.identity.Save(identityPath()); err != nil {
		return "", err
	}
	a.maybeAutoReportMAC(ctx, device)
	return device.ID, nil
}

func (a *agent) warmUpNATProbeAsync() {
	if a == nil || a.forceRelay || a.client == nil {
		return
	}
	if natprobe.Default().Cached().Type != natprobe.TypeUnknown {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if creds, err := a.iceCredentials(ctx); err == nil {
			creds = client.OverrideTurnIP(creds, os.Getenv("DESKPEER_TURN_IP"))
			creds = client.RepairFakeTurnDNS(creds)
			res := natprobe.Default().WarmUp(ctx, creds.URLs)
			if a.log != nil {
				a.log.Info("nat probe ready", "type", res.Type, "step", res.PortStep)
			}
		}
	}()
}

func (a *agent) keepNATProbeWarm(ctx context.Context) {
	if a == nil || a.forceRelay || a.client == nil {
		return
	}
	ticker := time.NewTicker(45 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.warmUpNATProbeAsync()
		}
	}
}

func (a *agent) handleRequest(env protocol.Envelope) error {
	if isWoLRelayMode() {
		a.sendReject(env, "This device is configured as a Wake-on-LAN relay only.")
		return errors.New("wol relay mode rejects remote control sessions")
	}
	var payload protocol.SessionRequestPayload
	if err := env.DecodePayload(&payload); err != nil {
		a.sendReject(env, "invalid session request")
		return err
	}
	if a.isSelfControlRequest(env.DeviceID) {
		if a.log != nil {
			a.log.Warn("rejecting self-control session request", "session_id", env.SessionID, "controller_device_id", env.DeviceID)
		}
		a.sendReject(env, errSelfControlRejected)
		return errors.New(errSelfControlRejected)
	}
	a.warmUpNATProbeAsync()
	transport := protocol.NormalizeSessionTransport(payload.Transport)
	turnHost := protocol.NormalizeTURNHost(payload.TURNHost)
	a.setSessionTransport(env.SessionID, transport)
	a.setSessionTURNHost(env.SessionID, turnHost)
	a.setSessionPeerNAT(env.SessionID, payload.NATType, payload.NATPortStep)
	a.setSessionPeerVideoCaps(env.SessionID, payload.VideoCaps)
	a.setSessionPeerRequestedCodec(env.SessionID, payload.VideoCodec)
	a.log.Info("session transport requested", "session_id", env.SessionID, "transport", transport, "turn_host", turnHost, "peer_nat", payload.NATType, "peer_step", payload.NATPortStep)
	mode := payload.Mode
	if mode == "" {
		mode = protocol.SessionModeAttended
	}
	switch mode {
	case protocol.SessionModeAttended:
		return a.startAttendedApprovalWithPayload(env, payload)
	case protocol.SessionModeTrusted:
		if strings.HasPrefix(env.DeviceID, "guest-") {
			a.sendReject(env, "External guests cannot use trusted mode.")
			return errors.New("guest cannot use trusted mode")
		}
		if payload.ExternalGrant {
			if strings.TrimSpace(payload.ControllerUserID) == "" || !a.isLocallyTrustedExternalUser(payload.ControllerUserID) {
				a.sendReject(env, "Permanent trusted access is not enabled for this controller on this host.")
				return errors.New("external controller lacks local trusted grant")
			}
		}
		return a.acceptTrustedRequestWithPayload(env, mode, payload)
	case protocol.SessionModeUnattended:
		return a.handleUnattendedRequest(env, payload, transport)
	default:
		a.sendReject(env, "unsupported session mode")
		return errors.New("unsupported session mode")
	}
}
func (a *agent) sendReject(env protocol.Envelope, reason string) {
	a.discardICEPrefetch(env.SessionID)
	a.clearSessionTransport(env.SessionID)
	a.clearSessionAutoUnlockTrusted(env.SessionID)
	if a.signalConn() == nil {
		return
	}
	reply, err := protocol.NewEnvelope(protocol.TypeSessionReject, env.SessionID, a.localDeviceID(), env.DeviceID, protocol.SessionAcceptPayload{Accepted: false, Reason: reason})
	if err != nil {
		return
	}
	_ = a.sendSignal(reply)
}

const agentRefreshRetryDelay = 200 * time.Millisecond

func refreshAgentSession(
	ctx context.Context,
	c *client.Client,
	mu *sync.Mutex,
	sessionPath string,
	force bool,
	email string,
	password string,
	persistSession func(),
	retryDelay time.Duration,
) error {
	return refreshAgentSessionWithHooks(ctx, c, mu, sessionPath, force, email, password, persistSession, retryDelay, nil, nil)
}

func tryAdoptAgentDiskSession(ctx context.Context, c *client.Client, latest sessionstore.Session, skipAccess string) (bool, error) {
	if latest.AccessToken == "" || latest.AccessToken == skipAccess {
		return false, nil
	}
	if !latest.AccessExpiresAt.After(time.Now().Add(30 * time.Second)) {
		return false, nil
	}
	c.SetSession(latest.AccessToken, latest.RefreshToken, latest.AccessExpiresAt)
	if _, err := c.Me(ctx); err != nil {
		if agentAuthInvalid(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (a *agent) handleOffer(env protocol.Envelope) error {
	a.offerMu.Lock()
	defer a.offerMu.Unlock()
	return a.handleOfferLocked(env)
}

func (a *agent) iceCredentials(ctx context.Context) (client.ICECredentials, error) {
	if a.ensureAuth != nil {
		if err := a.ensureAuth(ctx); err != nil {
			return client.ICECredentials{}, fmt.Errorf("refresh auth before ICE: %w", err)
		}
	}
	creds, err := a.client.ICE(ctx)
	if err == nil || !agentAuthInvalid(err) || a.refreshAuth == nil {
		return creds, err
	}
	if refreshErr := a.refreshAuth(ctx, true); refreshErr != nil {
		return client.ICECredentials{}, fmt.Errorf("refresh rejected ICE token: %w", refreshErr)
	}
	return a.client.ICE(ctx)
}

func (a *agent) startICEPrefetch(sessionID string) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	if a.client == nil {
		return
	}
	prefetch := &icePrefetch{ready: make(chan struct{})}
	a.icePrefetchMu.Lock()
	if a.icePrefetch == nil {
		a.icePrefetch = make(map[string]*icePrefetch)
	}
	if _, exists := a.icePrefetch[sessionID]; exists {
		a.icePrefetchMu.Unlock()
		return
	}
	a.icePrefetch[sessionID] = prefetch
	a.icePrefetchMu.Unlock()

	go func() {
		started := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		prefetch.creds, prefetch.err = a.iceCredentials(ctx)
		if prefetch.err == nil {
			prefetch.creds = client.OverrideTurnIP(prefetch.creds, os.Getenv("DESKPEER_TURN_IP"))
			prefetch.creds = client.RepairFakeTurnDNS(prefetch.creds)
			if !a.forceRelay {
				go natprobe.Default().WarmUp(context.Background(), prefetch.creds.URLs)
			}
			if a.log != nil {
				a.log.Info("ice credentials prefetched", "session_id", sessionID, "duration", time.Since(started), "urls", len(prefetch.creds.URLs))
			}
		} else if a.log != nil {
			a.log.Warn("ice credentials prefetch failed", "session_id", sessionID, "err", prefetch.err)
		}
		close(prefetch.ready)
	}()

	time.AfterFunc(45*time.Second, func() {
		a.icePrefetchMu.Lock()
		if a.icePrefetch[sessionID] == prefetch {
			delete(a.icePrefetch, sessionID)
		}
		a.icePrefetchMu.Unlock()
	})
}

func (a *agent) takeICEPrefetch(ctx context.Context, sessionID string) (client.ICECredentials, error, bool) {
	a.icePrefetchMu.Lock()
	prefetch := a.icePrefetch[sessionID]
	delete(a.icePrefetch, sessionID)
	a.icePrefetchMu.Unlock()
	if prefetch == nil {
		return client.ICECredentials{}, nil, false
	}
	select {
	case <-prefetch.ready:
		return prefetch.creds, prefetch.err, true
	case <-ctx.Done():
		return client.ICECredentials{}, ctx.Err(), true
	}
}

func (a *agent) discardICEPrefetch(sessionID string) {
	a.icePrefetchMu.Lock()
	delete(a.icePrefetch, sessionID)
	a.icePrefetchMu.Unlock()
}

func agentAuthInvalid(err error) bool {
	var httpErr *client.HTTPError
	return errors.As(err, &httpErr) && (httpErr.Status == http.StatusUnauthorized ||
		(httpErr.Status == http.StatusBadRequest && httpErr.Code == "invalid_refresh_token"))
}

func offerFailureReason(err error) string {
	if err == nil {
		if errors.Is(err, errTooManyHostSessions) {
			return "Remote device reached its maximum concurrent session limit."
		}
		return "Remote device could not initialize the WebRTC media session."
	}
	if strings.Contains(err.Error(), "DTLS fingerprint") {
		return "Session security verification failed (DTLS fingerprint mismatch)."
	}
	if agentAuthInvalid(err) || strings.Contains(err.Error(), "agent session expired") {
		return "Remote device authentication expired. Sign in again on the target PC."
	}
	if strings.Contains(err.Error(), "ICE credentials") {
		return "Remote device could not obtain ICE credentials."
	}
	if errors.Is(err, errTooManyHostSessions) {
		return "Remote device reached its maximum concurrent session limit."
	}
	return "Remote device could not initialize the WebRTC media session."
}

func (a *agent) handleOfferLocked(env protocol.Envelope) error {
	if a.hasSessionID(env.SessionID) {
		return nil
	}
	if err := a.gate.Consume(env.SessionID, env.DeviceID); err != nil {
		if a.holdOfferForApproval(env) {
			return nil
		}
		a.sendReject(env, "session request was not approved")
		return err
	}
	failOffer := func(ls *liveSession, err error) error {
		if ls != nil {
			ls.close()
			a.unregisterLiveSession(ls)
		}
		a.sendReject(env, offerFailureReason(err))
		return err
	}
	var payload protocol.SignalPayload
	if err := env.DecodePayload(&payload); err != nil {
		return failOffer(nil, err)
	}
	if payload.SDP == "" {
		return failOffer(nil, errors.New("empty offer SDP"))
	}
	verifyCtx, verifyCancel := context.WithTimeout(context.Background(), 10*time.Second)
	pubKey, hasPubKey := a.controllerPublicKey(verifyCtx, env.DeviceID, false)
	verifyCancel()
	requireSignedOffer := a.client != nil && a.ensureAuth != nil && !strings.HasPrefix(env.DeviceID, "guest-")
	if requireSignedOffer && (!hasPubKey || !securemsg.HasEd25519PublicKey(pubKey)) {
		refreshCtx, refreshCancel := context.WithTimeout(context.Background(), 10*time.Second)
		pubKey, hasPubKey = a.controllerPublicKey(refreshCtx, env.DeviceID, true)
		refreshCancel()
		if !hasPubKey || !securemsg.HasEd25519PublicKey(pubKey) {
			return failOffer(nil, errors.New("verify controller DTLS fingerprint: missing signing key"))
		}
	}
	if hasPubKey && securemsg.HasEd25519PublicKey(pubKey) {
		if err := securemsg.VerifySDPFingerprint(pubKey, env.SessionID, env.DeviceID, a.localDeviceID(), "offer", payload.SDP, payload.FingerprintSignature); err != nil {
			refreshCtx, refreshCancel := context.WithTimeout(context.Background(), 10*time.Second)
			refreshedKey, hasRefreshed := a.controllerPublicKey(refreshCtx, env.DeviceID, true)
			refreshCancel()
			if !hasRefreshed || !securemsg.HasEd25519PublicKey(refreshedKey) {
				return failOffer(nil, fmt.Errorf("verify controller DTLS fingerprint: %w", err))
			}
			if retryErr := securemsg.VerifySDPFingerprint(refreshedKey, env.SessionID, env.DeviceID, a.localDeviceID(), "offer", payload.SDP, payload.FingerprintSignature); retryErr != nil {
				return failOffer(nil, fmt.Errorf("verify controller DTLS fingerprint: %w", retryErr))
			}
		}
	}
	sessionKind, permissions, hasPending := a.peekPendingForOffer(env.SessionID, env.DeviceID)
	if !hasPending {
		return failOffer(nil, errors.New("session approval metadata is missing"))
	}
	transport := a.takeSessionTransport(env.SessionID)
	turnHost := a.takeSessionTURNHost(env.SessionID)
	turnRequested, forceRelay, p2pOnly := agentSessionICEPolicy(transport, a.forceRelay)
	iceCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	creds, err, prefetched := a.takeICEPrefetch(iceCtx, env.SessionID)
	if !prefetched || err != nil {
		creds, err = a.iceCredentials(iceCtx)
	}
	if err == nil {
		creds = client.OverrideTurnIP(creds, os.Getenv("DESKPEER_TURN_IP"))
		creds = client.RepairFakeTurnDNS(creds)
		if turnRequested && turnHost != "" {
			creds = client.PrioritizeTURNCredentials(creds, turnHost)
		}
		if !turnRequested {
			go natprobe.Default().WarmUp(context.Background(), creds.URLs)
		}
		a.log.Info("ice credentials", "urls", len(creds.URLs), "force_turn", forceRelay, "turn_requested", turnRequested, "turn_host", turnHost, "transport", transport, "prefetched", prefetched)
		a.log.Info("ice urls", "urls", creds.URLs)
	}
	cancel()
	if err != nil {
		return failOffer(nil, fmt.Errorf("get ICE credentials: %w", err))
	}
	localNAT := natprobe.Result{Type: natprobe.TypeUnknown}
	if !turnRequested {
		natCtx, natCancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		localNAT = natprobe.Default().WaitOrCached(natCtx, creds.URLs, 1000*time.Millisecond)
		natCancel()
	}
	peerNATType, peerNATStep := a.takeSessionPeerNAT(env.SessionID)
	a.log.Info("session nat hints", "session_id", env.SessionID, "local_nat", localNAT.Type, "local_step", localNAT.PortStep, "peer_nat", peerNATType, "peer_step", peerNATStep)
	peer, err := session.NewWithOptions(creds, session.Options{
		ForceRelay:      forceRelay,
		P2POnly:         p2pOnly,
		DisableNATMap:   turnRequested,
		DisableNATPunch: turnRequested,
		Logger:          a.log,
		LocalNATType:    localNAT.Type,
		PeerNATType:     peerNATType,
		PeerNATPortStep: peerNATStep,
	})
	if err != nil {
		return failOffer(nil, err)
	}
	cName, cOS, cEmail, cFP := a.peekPendingMeta(env.SessionID, env.DeviceID)
	monitorIdx := a.peekPendingMonitor(env.SessionID, env.DeviceID)
	initialCwd := a.peekPendingInitialCwd(env.SessionID, env.DeviceID)
	agentOnly := sessionKind == protocol.SessionKindAgent
	shellOnly := sessionKind == protocol.SessionKindShell
	filesOnly := sessionKind == protocol.SessionKindFiles
	portForwardOnly := sessionKind == protocol.SessionKindPortForward
	externalGrant := a.peekPendingExternalGrant(env.SessionID, env.DeviceID)
	trusted := a.takeSessionAutoUnlockTrusted(env.SessionID, env.DeviceID)
	lsCtx, lsCancel := context.WithCancel(context.Background())
	headless := isHeadlessAgentMode()
	if agentOnly {
		headless = true
		permissions = protocol.AgentOnlyPermissions()
	} else if shellOnly {
		headless = true
		permissions = protocol.ShellOnlyPermissions()
	} else if filesOnly {
		headless = true
		permissions = protocol.FilesOnlyPermissions()
	} else if portForwardOnly {
		headless = true
		permissions = protocol.PortForwardOnlyPermissions()
	} else if headless {
		permissions = intersectHeadlessPermissions(permissions)
	} else {
		permissions = sanitizeClipboardFilesPermission(permissions)
	}
	ls := &liveSession{
		agent:                 a,
		id:                    env.SessionID,
		controllerID:          env.DeviceID,
		controllerName:        cName,
		controllerOS:          cOS,
		controllerEmail:       cEmail,
		controllerFingerprint: cFP,
		trusted:               trusted,
		externalGrant:         externalGrant,
		headless:              headless,
		agentOnly:             agentOnly,
		shellOnly:             shellOnly,
		filesOnly:             filesOnly,
		portForwardOnly:       portForwardOnly,
		initialCwd:            initialCwd,
		peer:                  peer,
		iceCreds:              creds,
		permissions:           permissions,
		ctx:                   lsCtx,
		cancel:                lsCancel,
		done:                  make(chan struct{}),
		videoChanged:          make(chan struct{}, 1),
		audioCancels:          make(map[audio.Source]audioCaptureHandle),
	}
	if agentOnly {
		ls.addHostAudit("session", "已建立端到端加密远程 AI Agent 会话（无画面/无自由 Shell）")
	} else if shellOnly {
		ls.addHostAudit("session", "已建立端到端加密远程 Shell 终端会话（无画面）")
	} else if filesOnly {
		ls.addHostAudit("session", "已建立端到端加密文件传输会话（无画面）")
	} else if portForwardOnly {
		ls.addHostAudit("session", "已建立端到端加密端口转发隧道（无画面）")
	} else {
		ls.addHostAudit("session", "已建立端到端加密远程控制会话")
	}
	ls.clipboardEnabled.Store(permissions.Clipboard)
	ls.audioSystemEnabled.Store(permissions.AudioSystem)
	ls.audioMicEnabled.Store(permissions.AudioMic)
	ls.monitorID.Store(int32(monitorIdx))
	ls.videoBitrateScale.Store(100)
	ls.relayTransport.Store(turnRequested)
	if nodeCap := client.TURNNodeMaxKbps(creds, turnHost); nodeCap > 0 {
		ls.relayMaxBitrateKbps.Store(int32(nodeCap))
	}
	ls.syncPeerVideoWireRateCap()

	peer.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		a.log.Info("peer state", "state", state.String())
		if state == webrtc.PeerConnectionStateConnected {
			go ls.detectRelayTransport(peer)
			go ls.startHostPresence()
		}
		if state == webrtc.PeerConnectionStateFailed || state == webrtc.PeerConnectionStateClosed {
			go ls.close()
		}
	})
	peer.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		a.log.Info("ice state", "state", state.String())
		if state == webrtc.ICEConnectionStateConnected || state == webrtc.ICEConnectionStateCompleted {
			go ls.tryApplySelectedCandidatePair(peer)
		}
	})
	sendICEInit := func(init webrtc.ICECandidateInit) {
		init = session.PrioritizeICECandidateInit(init)
		payload := protocol.ICEPayload{Candidate: init.Candidate}
		if init.SDPMid != nil {
			payload.SDPMid = *init.SDPMid
		}
		if init.SDPMLineIndex != nil {
			payload.SDPMLineIndex = *init.SDPMLineIndex
		}
		ice, err := protocol.NewEnvelope(protocol.TypeSignalICE, env.SessionID, a.localDeviceID(), env.DeviceID, payload)
		if err == nil {
			_ = a.sendSignal(ice)
		}
	}
	peer.OnICECandidate(func(candidate *webrtc.ICECandidate) {
		if candidate == nil {
			return
		}
		a.log.Info("ice candidate", "type", candidate.Typ.String(), "protocol", candidate.Protocol.String(), "addr", candidate.Address, "port", candidate.Port)
		ls.enqueueLocalICE(candidate.ToJSON(), sendICEInit)
	})
	peer.OnExtraICECandidate(func(init webrtc.ICECandidateInit) {
		typ, proto, addr := session.SummarizeICECandidate(init.Candidate)
		a.log.Info("extra ice candidate", "type", typ, "protocol", proto, "addr", addr)
		ls.enqueueLocalICE(init, sendICEInit)
	})
	peer.OnDataChannel(ls.attachDataChannel)
	if err := peer.SetRemoteOffer(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: payload.SDP}); err != nil {
		return failOffer(ls, err)
	}
	if !ls.headless && !ls.agentOnly && !ls.shellOnly && (runtime.GOOS == "windows" || runtime.GOOS == "darwin" || runtime.GOOS == "linux") && strings.Contains(payload.SDP, "m=video") {
		ls.setupOfferVideoTracks(a, env.SessionID, payload.SDP)
	}
	answerCtx, answerCancel := context.WithTimeout(context.Background(), 20*time.Second)
	answer, err := peer.CreateAnswer(answerCtx)
	answerCancel()
	if err != nil {
		return failOffer(ls, err)
	}
	answerPayload := protocol.SignalPayload{Type: "answer", SDP: answer.SDP}
	if id := a.localIdentity(); id != nil {
		sig, sigErr := securemsg.SignSDPFingerprint(id, env.SessionID, a.localDeviceID(), env.DeviceID, "answer", answer.SDP)
		if sigErr != nil {
			return failOffer(ls, fmt.Errorf("sign agent DTLS fingerprint: %w", sigErr))
		}
		answerPayload.FingerprintSignature = sig
	}
	reply, err := protocol.NewEnvelope(protocol.TypeSignalAnswer, env.SessionID, a.localDeviceID(), env.DeviceID, answerPayload)
	if err != nil {
		return failOffer(ls, err)
	}
	replaced, regErr := a.registerLiveSession(ls)
	if regErr != nil {
		return failOffer(ls, regErr)
	}
	if replaced != nil {
		replaced.close()
	}
	pendingICE, _ := a.takePendingForOffer(env.SessionID, env.DeviceID)
	ls.markRemoteOfferReady(pendingICE)
	if err := a.sendSignal(reply); err != nil {
		return failOffer(ls, err)
	}
	ls.markLocalICEReady(sendICEInit)
	a.log.Info("session accepted", "session_id", env.SessionID)
	return nil
}

func (a *agent) handleICE(env protocol.Envelope) error {
	var payload protocol.ICEPayload
	if err := env.DecodePayload(&payload); err != nil {
		return err
	}
	target := a.sessionByID(env.SessionID)
	if target == nil || target.peer == nil {
		a.holdICEForApproval(env)
		return nil
	}
	return target.addRemoteICE(decodeICECandidate(payload))
}

func (a *agent) endSession(sessionID string) {
	a.cancelApproval(sessionID)
	a.discardICEPrefetch(sessionID)
	a.clearSessionTransport(sessionID)
	if sessionID != "" && a.gate != nil {
		a.gate.Revoke(sessionID)
	}
	targets := a.takeSessionsToEnd(sessionID)
	for _, s := range targets {
		s.close()
	}
}

func (s *liveSession) controlChannel() *webrtc.DataChannel {
	s.channelsMu.RLock()
	defer s.channelsMu.RUnlock()
	return s.channels.Control
}

func (s *liveSession) clipboardChannel() *webrtc.DataChannel {
	s.channelsMu.RLock()
	defer s.channelsMu.RUnlock()
	return s.channels.Clipboard
}

func (s *liveSession) filesChannel() *webrtc.DataChannel {
	s.channelsMu.RLock()
	defer s.channelsMu.RUnlock()
	return s.channels.Files
}

func (s *liveSession) audioChannel(source audio.Source) *webrtc.DataChannel {
	s.channelsMu.RLock()
	defer s.channelsMu.RUnlock()
	if source == audio.SourceMicrophone {
		return s.channels.AudioMic
	}
	return s.channels.AudioSystem
}

func (s *liveSession) attachDataChannel(dc *webrtc.DataChannel) {
	switch dc.Label() {
	case protocol.DataChannelControl:
		s.channelsMu.Lock()
		s.channels.Control = dc
		s.channelsMu.Unlock()
		dc.OnOpen(func() {
			s.sendPermissions()
			if s.agentOnly {
				s.sendAgentMode()
				return
			}
			if s.filesOnly {
				s.sendFilesMode()
				return
			}
			if s.portForwardOnly {
				s.sendPortForwardMode()
				return
			}
			if s.headless {
				s.sendTerminalMode()
				return
			}
			s.sendMonitors()
			s.startScreenLockSync()
			time.AfterFunc(videoSettingsStartFallback, func() {
				select {
				case <-s.done:
					return
				default:
					s.startOnce.Do(s.startVideo)
				}
			})
		})
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleControl(msg.Data)
		})
		dc.OnClose(func() {
			// Ensure abrupt controller disconnect immediately tears down the
			// host session (disabling privacy curtain and running auto-lock)
			// even if the WebSocket session.end frame was lost or raced.
			go s.close()
		})
	case protocol.DataChannelInput:
		if s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
			return
		}
		s.channelsMu.Lock()
		s.channels.Input = dc
		s.channelsMu.Unlock()
		perms := s.currentPermissions()
		s.agent.log.Info("input channel attached", "mouse", perms.Mouse, "keyboard", perms.Keyboard)
		s.ensureInputQueue()
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if s.isMCPInputBlockedByGuardrail(msg.Data) {
				return
			}
			s.maybeRecordMCPInputAudit(msg.Data)
			s.handleInputChannelMessage(msg.Data)
		})
	case protocol.DataChannelPointer:
		if s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
			return
		}
		s.channelsMu.Lock()
		s.channels.Pointer = dc
		s.channelsMu.Unlock()
		s.ensureInputQueue()
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			var event input.Event
			if err := json.Unmarshal(msg.Data, &event); err != nil {
				return
			}
			isRelMove := event.Relative && (event.Kind == input.KindMouseMove || (event.Type == "mouse" && event.Action == "move"))
			if !isRelMove && (event.Type != "mouse" || event.Action != "move") {
				return
			}
			if !s.inputPermitted("mouse") {
				return
			}
			if err := event.Validate(); err != nil {
				return
			}
			if event.Seq > 0 && !s.acceptPointerSeq(event.Seq) {
				return
			}
			s.ensureInputQueue().push(event)
		})
	case protocol.DataChannelClipboard:
		if s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
			return
		}
		s.channelsMu.Lock()
		s.channels.Clipboard = dc
		s.channelsMu.Unlock()
		dc.OnOpen(func() {
			perms := s.currentPermissions()
			if perms.Clipboard {
				s.clipboardOnce.Do(s.startClipboard)
			}
		})
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleClipboard(msg.Data)
		})
	case protocol.DataChannelFiles:
		if s.agentOnly || s.shellOnly || s.portForwardOnly {
			return
		}
		s.channelsMu.Lock()
		s.channels.Files = dc
		s.channelsMu.Unlock()
		dc.OnOpen(func() { s.filesReady.Store(true) })
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleFile(msg.Data)
		})
		dc.OnClose(func() {
			s.filesReady.Store(false)
			s.cancelFSDownload("")
			go s.flushFileReceiverOnDisconnect()
		})
	case protocol.DataChannelFS:
		s.attachFSChannel(dc)
	case protocol.DataChannelAudioSystem:
		if s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
			return
		}
		s.channelsMu.Lock()
		s.channels.AudioSystem = dc
		s.channelsMu.Unlock()
		dc.OnOpen(func() {
			if s.currentPermissions().AudioSystem {
				s.startAudio(audio.SourceSystem)
			}
		})
	case protocol.DataChannelAudioMic:
		if s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
			return
		}
		s.channelsMu.Lock()
		s.channels.AudioMic = dc
		s.channelsMu.Unlock()
		dc.OnOpen(func() {
			if s.currentPermissions().AudioMic {
				s.startAudio(audio.SourceMicrophone)
			}
		})
	case protocol.DataChannelTerminal:
		if s.agentOnly || s.filesOnly || s.portForwardOnly {
			s.attachRejectedAgentOnlyTerminalChannel(dc)
			return
		}
		s.attachTerminalChannel(dc)
	case protocol.DataChannelAgent:
		if s.filesOnly || s.portForwardOnly {
			return
		}
		s.attachAgentChannel(dc)
	case protocol.DataChannelPortForward:
		s.attachPortForwardChannel(dc)
	}
}

func (s *liveSession) sendMonitors() {
	control := s.controlChannel()
	if control == nil {
		return
	}
	monitors := s.monitorList()
	activeID := 0
	activeMon, hasActive := s.resolveMonitorLocked(monitors)
	if hasActive {
		activeID = activeMon.ID
	}
	out := monitorInfosFromCapture(monitors)
	s.recordPublishedMonitors(out, activeID)
	if len(monitors) > 0 && hasActive && s.reexpandVideoOnNextMonitor.Swap(false) {
		s.reexpandVideoSettingsForMonitor(activeMon, true)
	}
	s.sendMonitorSnapshot(out, activeID)
	s.maybeWakeSimulatedMonitor(monitors)
}

func (s *liveSession) acceptPointerSeq(seq uint64) bool {
	for {
		prev := s.lastPointerSeq.Load()
		if seq <= prev {
			return false
		}
		if s.lastPointerSeq.CompareAndSwap(prev, seq) {
			return true
		}
	}
}

func (s *liveSession) advancePointerSeq(seq uint64) {
	for {
		prev := s.lastPointerSeq.Load()
		if seq <= prev {
			return
		}
		if s.lastPointerSeq.CompareAndSwap(prev, seq) {
			return
		}
	}
}

func (s *liveSession) currentPermissions() protocol.Permissions {
	s.permsMu.RLock()
	defer s.permsMu.RUnlock()
	return s.permissions
}

func (s *liveSession) addHostAudit(kind, summary string) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	ev := hostsession.AuditEvent{
		Timestamp: time.Now().UTC().Unix(),
		Kind:      kind,
		Summary:   summary,
	}
	s.auditEvents = append([]hostsession.AuditEvent{ev}, s.auditEvents...)
	if len(s.auditEvents) > 20 {
		s.auditEvents = s.auditEvents[:20]
	}
}

func (s *liveSession) currentCursorPosition() (float64, float64, bool) {
	if s != nil && s.cursorPosFn != nil {
		return s.cursorPosFn()
	}
	return input.CurrentCursorPosition()
}

func (s *liveSession) localPreemptActive() bool {
	if !s.localPriority.Load() {
		return false
	}
	nowMs := time.Now().UnixMilli()
	if nowMs < s.localPreemptUntil.Load() {
		return true
	}
	// If local OS cursor moved independently while no remote mouse injection was active recently,
	// yield control to the local operator for 1500ms.
	if nowMs-s.lastRemoteMouseAt.Load() > 150 {
		if cx, cy, ok := s.currentCursorPosition(); ok {
			stale := s.cursorTrackStale.Swap(false)
			s.cursorTrackMu.Lock()
			moved := !stale && s.hasLastCursor && (math.Abs(cx-s.lastCursorX) > 12 || math.Abs(cy-s.lastCursorY) > 12)
			s.lastCursorX = cx
			s.lastCursorY = cy
			s.hasLastCursor = true
			s.cursorTrackMu.Unlock()
			if moved {
				s.localPreemptUntil.Store(nowMs + 1500)
				return true
			}
		}
	}
	return false
}

// inputPermitted performs fast, syscall-free permission checks suitable for
// Pion DataChannel receive callbacks (deferring localPreemptActive OS cursor
// polling to the single inputQueue worker).
func (s *liveSession) inputPermitted(eventType string) bool {
	if s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly || s.paused.Load() {
		return false
	}
	perms := s.currentPermissions()
	switch eventType {
	case "mouse", input.KindMouseMove:
		return perms.Mouse
	case "key", "text":
		return perms.Keyboard
	case "gamepad":
		return perms.Mouse || perms.Keyboard
	default:
		return false
	}
}

func (s *liveSession) inputAllowed(eventType string) bool {
	if !s.inputPermitted(eventType) || s.localPreemptActive() {
		return false
	}
	return true
}

func (s *liveSession) sendPermissions() {
	control := s.controlChannel()
	if control == nil {
		return
	}
	permissions := s.currentPermissions()
	var sysActions []string
	if !s.agentOnly && !s.shellOnly && !s.filesOnly && !s.portForwardOnly {
		sysActions = protocol.SupportedSystemActions()
	}
	_ = session.SendControl(control, protocol.ControlMessage{
		Type:          protocol.ControlPermissions,
		Permissions:   &permissions,
		SystemActions: sysActions,
	})
}

func (s *liveSession) sendVideoPolicy() {
	if s.headless || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
		return
	}
	control := s.controlChannel()
	if control == nil {
		return
	}
	codecs := s.snapshotVideoCodecs()
	s.videoPolicyMu.Lock()
	defer s.videoPolicyMu.Unlock()
	if !s.videoRTP.Load() {
		s.reportVideoFailure(errors.New("no RTP video track is available"))
		return
	}
	settings := s.currentVideoSettings()
	relay := s.relayTransport.Load()
	relayCapKbps := int(s.relayMaxBitrateKbps.Load())
	codec := s.currentVideoCodec()
	encoder, _ := s.selectVideoEncoder(codec)
	chroma444 := s.effectiveSessionChroma444(settings, codec, encoder, relay, relayCapKbps)
	chroma := ""
	if chroma444 {
		chroma = protocol.ChromaSubsampling444
	}
	width, height := videoFrameSizeForCodecWithRelayCap(settings, relay, codec, relayCapKbps)
	transport := protocol.VideoTransport(codec)
	fps := effectiveVideoFPSWithRelayCap(codec, settings.FPS, width, height, relay, s.currentRefreshRate(), relayCapKbps)
	if s.fileTransferActive() {
		fps = min(fps, 15)
	}
	activeSpeed := wireEncoderSpeedActive(s.activeEncoderSpeedWithChroma(encoder, settings, width, height, fps, chroma444))
	_ = session.SendControl(control, protocol.ControlMessage{
		Type: protocol.ControlVideoStatus, Transport: transport, Relay: relay, Codec: codec, Codecs: codecs,
		VideoCaps: s.effectiveLocalVideoCaps(),
		Video: &protocol.VideoSettings{
			FPS:                fps,
			Width:              width,
			Height:             height,
			Codec:              codec,
			ChromaSubsampling:  chroma,
			HideRemoteCursor:   s.effectiveHideRemoteCursor(settings),
			EncoderSpeed:       settings.EncoderSpeed,
			EncoderSpeedActive: activeSpeed,
		},
	})
}

func (s *liveSession) handleControl(data []byte) {
	// A panic while applying a control message used to kill the Control
	// channel's read loop: every later codec/resolution switch and clipboard
	// update silently vanished while video kept flowing (2026-12-12 field
	// report). Recover so the channel stays usable.
	defer func() {
		if r := recover(); r != nil {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Error("recovered panic while handling control message", "panic", r)
			}
		}
	}()
	message, err := session.DecodeControl(data)
	if err != nil {
		return
	}
	if message.Type == protocol.ControlPing {
		if control := s.controlChannel(); control != nil {
			_ = session.SendControl(control, protocol.ControlMessage{Type: protocol.ControlPong, Message: message.Message})
		}
		return
	}
	if s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
		if message.Type == protocol.ControlError && s.agent != nil && s.agent.log != nil {
			s.agent.log.Warn("controller reported error", "message", message.Message)
		}
		return
	}
	switch message.Type {
	case protocol.ControlSelectMonitor:
		monitors := s.refreshMonitorList()
		if _, err := capture.SelectMonitor(monitors, message.MonitorID); err == nil {
			prevID := s.monitorID.Swap(int32(message.MonitorID))
			if prevID != int32(message.MonitorID) {
				s.resetNativeCaptureFallbackState()
				s.releaseCachedVideoCapture()
			}
			var preserved *protocol.VideoSettings
			if prev := s.videoSettings.Load(); prev != nil {
				preserved = &protocol.VideoSettings{
					FPS:                   prev.FPS,
					Codec:                 prev.Codec,
					MaxBitrateKbps:        prev.MaxBitrateKbps,
					ChromaSubsampling:     prev.ChromaSubsampling,
					HideRemoteCursor:      prev.HideRemoteCursor,
					ForceHideRemoteCursor: prev.ForceHideRemoteCursor,
					EncoderSpeed:          prev.EncoderSpeed,
				}
			} else if codec := s.currentVideoCodec(); codec != "" && codec != protocol.VideoCodecAuto {
				preserved = &protocol.VideoSettings{Codec: codec}
			}
			s.applyVideoSettings(preserved)
			s.sendMonitors()
		}
	case protocol.ControlVideo:
		if message.Video != nil {
			// A dropped settings change must be user-visible: without an
			// enumerable display the controller would otherwise keep showing a
			// codec/resolution that never applied (2026-12-12 field report).
			// Only explicit requests report here; internal startup paths stay quiet.
			if _, ok := s.currentMonitor(); !ok {
				s.sendControlError(protocol.ErrorCodeDesktopUnavailable, "no active display is available to apply video settings")
				return
			}
			s.applyVideoSettings(message.Video)
			s.startOnce.Do(s.startVideo)
		}
	case protocol.ControlClipboardState:
		if message.Enabled != nil {
			if s.currentPermissions().Clipboard {
				s.clipboardEnabled.Store(*message.Enabled)
			}
			if !*message.Enabled {
				s.cancelClipboardFiles()
				s.cancelIncomingClipboardPaste()
			}
		}
	case protocol.ControlClipboardFilesPrepare:
		go s.handleControlClipboardFilesPrepare(message)
	case protocol.ControlClipboardFilesPull:
		s.handleControlClipboardFilesPull(message)
	case protocol.ControlAudioSystem:
		if message.Enabled != nil {
			enabled := *message.Enabled && s.currentPermissions().AudioSystem
			s.audioSystemEnabled.Store(enabled)
			if enabled {
				s.startAudio(audio.SourceSystem)
			} else {
				s.stopAudio(audio.SourceSystem)
			}
		}
	case protocol.ControlAudioMic:
		if message.Enabled != nil {
			enabled := *message.Enabled && s.currentPermissions().AudioMic
			s.audioMicEnabled.Store(enabled)
			if enabled {
				s.startAudio(audio.SourceMicrophone)
			} else {
				s.stopAudio(audio.SourceMicrophone)
			}
		}
	case protocol.ControlVideoFallback:
		s.fallbackVideo(message.Message, message.Codec)
	case protocol.ControlVideoStop:
		if s.agent != nil {
			s.agent.log.Info("controller stopped video stream", "reason", message.Message)
		}
		s.stopVideo()
	case protocol.ControlVideoPause:
		if message.Enabled != nil {
			s.setVideoPaused(*message.Enabled)
		}
	case protocol.ControlFileProgress:
		s.agent.log.Debug("controller file status", "file_id", message.FileID, "name", message.FileName, "sent", message.Sent, "total", message.Total)
	case protocol.ControlSystemAction:
		s.handleSystemAction(message.Action)
	case protocol.ControlScreenshotRequest:
		go s.handleControlScreenshotRequest(message)
	case protocol.ControlUIWindowsRequest:
		go s.handleControlUIWindowsRequest(message)
	case protocol.ControlUIFocusWindow:
		go s.handleControlUIFocusWindow(message)
	case protocol.ControlUIMoveWindow:
		go s.handleControlUIMoveWindow(message)
	case protocol.ControlUITreeRequest:
		go s.handleControlUITreeRequest(message)
	case protocol.ControlUIActionRequest:
		go s.handleControlUIActionRequest(message)
	case protocol.ControlOCRRequest:
		go s.handleControlOCRRequest(message)
	case protocol.ControlMobileListRequest:
		go s.handleControlMobileListRequest(message)
	case protocol.ControlMobileActionRequest:
		go s.handleControlMobileActionRequest(message)
	case protocol.ControlPrivacyCurtain:
		go s.handleControlPrivacyCurtain(message)
	case protocol.ControlVirtualDisplay:
		go s.handleControlVirtualDisplay(message)
	case protocol.ControlLockOnDisconnect:
		if message.Enabled != nil && s.currentPermissions().Keyboard {
			if *message.Enabled {
				s.lockOnDisconnectOverride.Store(2)
			} else {
				s.lockOnDisconnectOverride.Store(1)
			}
		}
	case protocol.ControlError:
		s.agent.log.Warn("controller reported error", "message", message.Message)
	}
}

func (s *liveSession) startAudio(source audio.Source) {
	if s.agentOnly || s.shellOnly {
		return
	}
	perms := s.currentPermissions()
	if (source == audio.SourceSystem && (!perms.AudioSystem || !s.audioSystemEnabled.Load())) || (source == audio.SourceMicrophone && (!perms.AudioMic || !s.audioMicEnabled.Load())) {
		return
	}
	s.audioMu.Lock()
	if (s.ctx != nil && s.ctx.Err() != nil) || s.audioCancels[source].cancel != nil {
		s.audioMu.Unlock()
		return
	}
	parent := s.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	if s.audioCancels == nil {
		s.audioCancels = make(map[audio.Source]audioCaptureHandle)
	}
	handleID := s.audioSeq.Add(1)
	s.audioCancels[source] = audioCaptureHandle{id: handleID, cancel: cancel}
	s.audioMu.Unlock()
	go func() {
		err := audio.NewCapture().Run(ctx.Done(), source, func(pcm audio.PCM) error {
			enabled := s.audioSystemEnabled.Load()
			if source == audio.SourceMicrophone {
				enabled = s.audioMicEnabled.Load()
			}
			channel := s.audioChannel(source)
			if !enabled || channel == nil || channel.BufferedAmount() > 64<<10 {
				return nil
			}
			return channel.Send(audio.EncodePacket(pcm))
		})
		s.audioMu.Lock()
		if cur, ok := s.audioCancels[source]; ok && cur.id == handleID {
			delete(s.audioCancels, source)
		}
		s.audioMu.Unlock()
		if err != nil && ctx.Err() == nil {
			s.agent.log.Warn("audio capture stopped", "source", source, "err", err)
			s.sendControlError(protocol.ErrorCodeAudioCapture, "Audio capture unavailable: "+err.Error())
		}
	}()
}

func (s *liveSession) stopAudio(source audio.Source) {
	s.audioMu.Lock()
	handle := s.audioCancels[source]
	delete(s.audioCancels, source)
	s.audioMu.Unlock()
	if handle.cancel != nil {
		handle.cancel()
	}
}

func (s *liveSession) getOrCreateFileReceiver() (*filetransfer.Receiver, error) {
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	if s.fileClosed {
		return nil, errors.New("file session is closed")
	}
	if s.fileRx == nil {
		dir := downloadDir()
		var receiver *filetransfer.Receiver
		err := winlock.WithActiveConsoleUserFS(func() error {
			var rerr error
			receiver, rerr = filetransfer.NewReceiver(dir)
			return rerr
		})
		if err != nil {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Error("file receiver", "dir", dir, "err", err)
			}
			return nil, err
		}
		receiver.SetDestResolver(s.resolveAgentUploadDestDir)
		s.fileRx = receiver
	}
	return s.fileRx, nil
}

func (s *liveSession) sendFileError(isManifest bool, msg string) {
	now := time.Now().Unix()
	prev := s.lastFileErrSent.Load()
	if !isManifest && now-prev < 3 {
		return
	}
	s.lastFileErrSent.Store(now)
	s.sendControlError(protocol.ErrorCodeFileTransfer, msg)
}

func (s *liveSession) trackIncomingFileStart(fileID string) {
	if fileID == "" {
		return
	}
	s.fileMu.Lock()
	if s.incomingFileIDs == nil {
		s.incomingFileIDs = make(map[string]struct{})
	}
	wasEmpty := len(s.incomingFileIDs) == 0
	s.incomingFileIDs[fileID] = struct{}{}
	s.fileMu.Unlock()
	if wasEmpty {
		s.setIncomingFileActive(true)
	}
}

func (s *liveSession) trackIncomingFileDone(fileID string) {
	if fileID == "" {
		return
	}
	s.fileMu.Lock()
	if len(s.incomingFileIDs) == 0 {
		s.fileMu.Unlock()
		return
	}
	delete(s.incomingFileIDs, fileID)
	nowEmpty := len(s.incomingFileIDs) == 0
	s.fileMu.Unlock()
	if nowEmpty {
		s.setIncomingFileActive(false)
	}
}

func (s *liveSession) cancelIncomingFiles() {
	s.fileMu.Lock()
	rx := s.fileRx
	clear(s.incomingFileIDs)
	s.fileMu.Unlock()
	s.setIncomingFileActive(false)
	if rx != nil {
		_ = winlock.WithActiveConsoleUserFS(func() error {
			rx.CancelAll()
			return nil
		})
	}
}

func (s *liveSession) handleFile(data []byte) {
	if s.agentOnly || s.shellOnly {
		return
	}
	if s.matchIgnoredClipboardFileFrame(data) {
		return
	}
	isManifest := len(data) > 0 && data[0] == 1
	isChunk := len(data) > 0 && data[0] == 2
	if !s.currentPermissions().Files {
		if clipID, ok := isClipboardFileManifest(data); ok {
			s.recordIgnoredClipboardFileID(clipID)
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Debug("clipboard file receive ignored: files permission disabled", "file_id", clipID)
			}
			return
		}
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Warn("file receive rejected: files permission disabled")
		}
		s.sendFileError(isManifest, "File transfer is disabled on the remote device.")
		return
	}
	receiver, err := s.getOrCreateFileReceiver()
	if err != nil {
		s.sendFileError(isManifest, "File transfer: "+err.Error())
		return
	}
	var event filetransfer.Event
	if isChunk {
		// Chunk frames write to an already-opened temp file handle; avoid
		// locking an OS thread + Windows impersonation on every 16 KiB packet.
		event, err = receiver.Handle(data)
	} else {
		err = winlock.WithActiveConsoleUserFS(func() error {
			var herr error
			event, herr = receiver.Handle(data)
			return herr
		})
	}
	if err != nil {
		if errors.Is(err, filetransfer.ErrFileRejectedOrCanceled) {
			return
		}
		if errors.Is(err, filetransfer.ErrClipboardFilesDisabled) {
			if clipID, ok := isClipboardFileManifest(data); ok {
				s.recordIgnoredClipboardFileID(clipID)
			}
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Debug("clipboard file receive ignored: clipboard files disabled")
			}
			return
		}
		if event.Manifest.ID != "" && event.Manifest.Purpose != filetransfer.PurposeClipboard && event.Manifest.Purpose != filetransfer.PurposeClipboardPaste {
			s.trackIncomingFileDone(event.Manifest.ID)
		}
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Warn("file receive failed", "err", err)
		}
		s.sendControlError(protocol.ErrorCodeFileTransfer, "File transfer: "+err.Error())
		return
	}
	isClipboardFile := event.Manifest.Purpose == filetransfer.PurposeClipboard || event.Manifest.Purpose == filetransfer.PurposeClipboardPaste
	switch event.Type {
	case "start":
		if !isClipboardFile {
			s.trackIncomingFileStart(event.Manifest.ID)
		}
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Info("file receiving", "name", event.Manifest.Name, "size", event.Total, "dest", event.Path)
		}
		if !isClipboardFile {
			if control := s.controlChannel(); control != nil {
				_ = session.SendControl(control, protocol.ControlMessage{
					Type: protocol.ControlFileProgress, FileID: event.Manifest.ID, FileName: event.Manifest.Name, Sent: event.Sent, Total: event.Total,
				})
			}
		}
	case "cancel":
		if !isClipboardFile {
			s.trackIncomingFileDone(event.Manifest.ID)
		}
	case "progress", "complete":
		if event.Type == "progress" {
			if !isClipboardFile {
				nowMs := time.Now().UnixMilli()
				prevMs := s.lastFileProgSent.Load()
				if nowMs-prevMs >= 150 && s.lastFileProgSent.CompareAndSwap(prevMs, nowMs) {
					if control := s.controlChannel(); control != nil {
						_ = session.SendControl(control, protocol.ControlMessage{
							Type: protocol.ControlFileProgress, FileID: event.Manifest.ID, FileName: event.Manifest.Name, Sent: event.Sent, Total: event.Total,
						})
					}
				}
			}
			return
		}
		if !isClipboardFile {
			s.trackIncomingFileDone(event.Manifest.ID)
		}
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Info("file received", "name", event.Manifest.Name, "path", event.Path, "size", event.Total)
		}
		if !isClipboardFile {
			if control := s.controlChannel(); control != nil {
				_ = session.SendControl(control, protocol.ControlMessage{
					Type: protocol.ControlFileProgress, FileID: event.Manifest.ID, FileName: event.Manifest.Name, FilePath: event.Path, FileDone: true, Sent: event.Sent, Total: event.Total,
				})
			}
		}
		if event.Manifest.Purpose == filetransfer.PurposeClipboardPaste {
			s.handleCompletedClipboardPasteEvent(receiver, event)
			return
		}
		if isClipboardFile {
			perms := s.currentPermissions()
			if perms.ClipboardFiles && perms.Files {
				if paths, ready := s.clipboardBatch.Add(event); ready {
					s.setClipboardFiles(paths)
				}
			}
			return
		}
		rf := &hostsession.ReceivedFile{
			ID:         event.Manifest.ID,
			Name:       event.Manifest.Name,
			Path:       event.Path,
			Size:       event.Total,
			ReceivedAt: time.Now().UTC().Unix(),
		}
		s.auditMu.Lock()
		s.lastReceivedFile = rf
		s.auditMu.Unlock()
		s.addHostAudit("file", fmt.Sprintf("已接收文件 %s → %s", event.Manifest.Name, event.Path))
		s.publishHostPresence()
	}
}

func downloadDir() string {
	return resolveDownloadDir(
		os.Getenv("DESKPEER_DOWNLOAD_DIR"),
		runtime.GOOS,
		winlock.IsRunningAsSystem(),
		winlock.ActiveConsoleUserHomeDir,
		os.UserHomeDir,
		os.Getenv("PUBLIC"),
	)
}

func resolveDownloadDir(envDir, goos string, isSystem bool, activeUserHome func() (string, error), userHome func() (string, error), publicDir string) string {
	if dir := strings.TrimSpace(envDir); dir != "" {
		return dir
	}
	var home string
	var err error
	if userHome != nil {
		home, err = userHome()
	}
	if goos == "windows" && (isSystem || err != nil || winlock.IsSystemProfileDir(home)) {
		if activeUserHome != nil {
			if activeHome, activeErr := activeUserHome(); activeErr == nil && strings.TrimSpace(activeHome) != "" && !winlock.IsSystemProfileDir(activeHome) {
				return filepath.Join(strings.TrimSpace(activeHome), "Downloads", "DeskPeer")
			}
		}
		if pub := strings.TrimSpace(publicDir); pub != "" {
			return filepath.Join(pub, "Downloads", "DeskPeer")
		}
	}
	if err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(strings.TrimSpace(home), "Downloads", "DeskPeer")
	}
	return filepath.Join(".", "DeskPeer")
}
func (s *liveSession) startClipboardFiles(paths []string) {
	ctx, cancel := context.WithCancel(context.Background())
	s.clipboardFileMu.Lock()
	previous := s.clipboardFileCancel
	seq := s.clipboardFileSeq + 1
	s.clipboardFileSeq = seq
	s.clipboardFileCancel = cancel
	s.clipboardFileMu.Unlock()
	if previous != nil {
		previous()
	}
	go func() {
		select {
		case <-s.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	go func() {
		defer func() {
			s.clipboardFileMu.Lock()
			if s.clipboardFileSeq == seq {
				s.clipboardFileCancel = nil
			}
			s.clipboardFileMu.Unlock()
			cancel()
		}()
		s.sendClipboardFiles(ctx, paths)
	}()
}

func (s *liveSession) cancelClipboardFiles() {
	s.clipboardFileMu.Lock()
	cancel := s.clipboardFileCancel
	s.clipboardFileCancel = nil
	s.clipboardFileSeq++
	s.clipboardFileMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *liveSession) openUserFileSafe(path string) (*os.File, error) {
	cleaned, err := filetransfer.ValidateAbsoluteHostPath(path)
	if err != nil {
		return nil, err
	}
	var opened *os.File
	err = winlock.WithActiveConsoleUserFS(func() error {
		if winlock.IsRunningAsSystem() {
			if rerr := winlock.RejectReparsePointPath(cleaned); rerr != nil {
				return rerr
			}
		}
		f, oerr := os.Open(cleaned)
		if oerr != nil {
			return oerr
		}
		opened = f
		return nil
	})
	if err != nil {
		return nil, err
	}
	return opened, nil
}

func (s *liveSession) sendClipboardFiles(ctx context.Context, paths []string) {
	s.sendFilesMu.Lock()
	defer s.sendFilesMu.Unlock()
	filesCh := s.filesChannel()
	perms := s.currentPermissions()
	if ctx.Err() != nil || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly || !perms.Clipboard || !s.clipboardEnabled.Load() || !perms.ClipboardFiles || !perms.Files || !s.filesReady.Load() || filesCh == nil {
		return
	}
	s.setOutgoingFileActive(true)
	defer s.setOutgoingFileActive(false)
	err := filetransfer.SendClipboardBatchWithOpener(ctx.Done(), paths, s.openUserFileSafe, filesCh.Send, filesCh.BufferedAmount, func(event filetransfer.Event) {
		s.agent.log.Debug("clipboard file progress", "name", event.Manifest.Name, "sent", event.Sent, "total", event.Total)
	})
	if err != nil && ctx.Err() == nil {
		s.agent.log.Warn("clipboard file transfer failed", "err", err)
	}
}

func (s *liveSession) sendFileToController(path string) {
	filesCh := s.filesChannel()
	if !s.currentPermissions().Files || !s.filesReady.Load() || filesCh == nil {
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Warn("file send skipped: channel unavailable or permission disabled", "path", path)
		}
		s.addHostAudit("file", fmt.Sprintf("无法发送文件 %s：文件通道未就绪或权限未开启", filepath.Base(path)))
		s.publishHostPresence()
		return
	}
	s.sendFilesMu.Lock()
	defer s.sendFilesMu.Unlock()
	s.setOutgoingFileActive(true)
	defer s.setOutgoingFileActive(false)
	opened, err := s.openUserFileSafe(path)
	var manifest filetransfer.Manifest
	if err == nil {
		sendOpts := filetransfer.SendOptions{}
		if !s.peerHasFSCap(filetransfer.FSCapLargeFiles) {
			sendOpts.MaxFileSize = filetransfer.LegacyMaxFileSize
		}
		manifest, err = filetransfer.SendOpenedFileWithOptions(s.done, opened, filepath.Base(path), filesCh.Send, filesCh.BufferedAmount, func(event filetransfer.Event) {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Debug("file send progress", "name", event.Manifest.Name, "sent", event.Sent, "total", event.Total)
			}
		}, sendOpts)
		_ = opened.Close()
	}
	if err != nil {
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Warn("file send failed", "name", manifest.Name, "err", err)
		}
		s.addHostAudit("file", fmt.Sprintf("发送文件失败 %s：%v", filepath.Base(path), err))
		s.publishHostPresence()
		return
	}
	if s.agent != nil && s.agent.log != nil {
		s.agent.log.Info("file frames sent to controller; awaiting receiver", "name", manifest.Name, "size", manifest.Size)
	}
	s.addHostAudit("file", fmt.Sprintf("已向控制端发送文件 %s", manifest.Name))
	s.publishHostPresence()
}

func (s *liveSession) setClipboardFiles(paths []string) {
	data, err := clipboard.EncodeFiles(paths)
	if err != nil {
		s.agent.log.Warn("encode clipboard files", "err", err)
		return
	}
	sum, err := clipboard.FilesHash(paths)
	if err != nil {
		s.agent.log.Warn("hash clipboard files", "err", err)
		return
	}
	s.clipboardMu.Lock()
	s.clipboardHash = sum
	s.clipboardMu.Unlock()
	if err := clipboard.New().Write(clipboard.KindFiles, data); err != nil {
		s.agent.log.Warn("write clipboard files", "err", err)
	}
}

func (s *liveSession) startClipboard() {
	go s.clipboardLoop()
}

func (s *liveSession) clipboardLoop() {
	s.clipboardLoopWithBackend(clipboard.New(), 500*time.Millisecond)
}

func (s *liveSession) handleClipboard(data []byte) {
	s.handleClipboardWithBackend(data, clipboard.New())
}

func clipboardHash(kind clipboard.Kind, data []byte) [32]byte {
	hash := sha256.New()
	hash.Write([]byte{byte(kind)})
	hash.Write(data)
	var out [32]byte
	copy(out[:], hash.Sum(nil))
	return out
}
func (s *liveSession) startVideo() {
	if s.headless || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
		return
	}
	s.videoEverStarted.Store(true)
	if len(s.videoTracks) == 0 || !s.videoRTP.Load() {
		s.reportVideoFailure(errors.New("no RTP video track is available"))
		return
	}
	for {
		s.videoMu.Lock()
		if (s.ctx != nil && s.ctx.Err() != nil) || s.videoStopped.Load() || s.videoPaused.Load() || s.videoCancel != nil {
			s.videoMu.Unlock()
			return
		}
		prevDone := s.videoDone
		if prevDone == nil {
			parent := s.ctx
			if parent == nil {
				parent = context.Background()
			}
			ctx, cancel := context.WithCancel(parent)
			done := make(chan struct{})
			s.videoCancel = cancel
			s.videoDone = done
			s.videoMu.Unlock()
			go func() {
				defer func() {
					s.videoMu.Lock()
					if s.videoDone == done {
						s.videoDone = nil
						s.videoCancel = nil
					}
					s.videoMu.Unlock()
					close(done)
				}()
				s.videoLoop(ctx)
			}()
			return
		}
		s.videoMu.Unlock()
		// Wait for any previous videoLoop teardown to finish so two encoders/packetizers never overlap.
		select {
		case <-prevDone:
		case <-time.After(2 * time.Second):
			return
		}
	}
}

func (s *liveSession) stopVideo() {
	s.videoStopped.Store(true)
	s.videoMu.Lock()
	cancel := s.videoCancel
	s.videoCancel = nil
	s.videoMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *liveSession) resolveMonitorLocked(monitors []capture.Monitor) (capture.Monitor, bool) {
	if len(monitors) == 0 {
		return capture.Monitor{}, false
	}
	monitorID := int(s.monitorID.Load())
	if monitorID >= 0 {
		if monitor, err := capture.SelectMonitor(monitors, monitorID); err == nil {
			return monitor, true
		}
	}
	monitor, ok := capture.DefaultMonitor(monitors)
	if !ok {
		return capture.Monitor{}, false
	}
	s.monitorID.Store(int32(monitor.ID))
	return monitor, true
}

func (s *liveSession) currentMonitor() (capture.Monitor, bool) {
	return s.resolveMonitorLocked(s.monitorList())
}

func (s *liveSession) applyVideoSettings(settings *protocol.VideoSettings) protocol.VideoSettings {
	monitor, ok := s.currentMonitor()
	if !ok {
		return protocol.VideoSettings{}
	}
	previous := s.videoSettings.Load()
	relay := s.relayTransport.Load()
	relayCapKbps := int(s.relayMaxBitrateKbps.Load())
	av1Encoder, _ := s.selectVideoEncoder(protocol.VideoCodecAV1)
	s.videoCodecMu.Lock()
	prevCodec := s.currentVideoCodec()
	normalized := protocol.NormalizeVideoSettings(settings, monitor.CaptureWidth(), monitor.CaptureHeight(), monitor.RefreshRate)
	if len(s.videoCodecs) > 0 {
		active := prevCodec
		requested := normalized.Codec
		s.requestedVideoCodec.Store(requested)
		effW, effH := videoFrameSizeForCodecWithRelayCap(normalized, relay, protocol.VideoCodecAV1, relayCapKbps)
		effFPS := effectiveVideoFPSWithRelayCap(protocol.VideoCodecAV1, normalized.FPS, effW, effH, relay, monitor.RefreshRate, relayCapKbps)
		if requested == protocol.VideoCodecAuto &&
			normalized.ChromaSubsampling == protocol.ChromaSubsampling444 &&
			(!relay || effectiveRelayCapBps(relayCapKbps) >= 12_000_000) {
			requested = resolveAutoChroma444Codec(s.videoCodecs, s.hevc444Negotiated(), effW, effH, effFPS)
		}
		if resolved := resolveRequestedVideoCodec(requested, s.videoCodecs, av1Encoder, effW, effH, effFPS, runtime.NumCPU(), runtime.GOARCH); resolved != requested {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Info("software AV1 cannot sustain the requested stream; using a hardware encoder for this session",
					"requested", requested, "active", resolved, "width", effW, "height", effH, "fps", effFPS)
			}
			requested = resolved
		}
		autoCodec := autoVideoCodecForHost(s.videoCodecs, av1Encoder, effW, effH, effFPS, runtime.NumCPU(), runtime.GOARCH)
		switch {
		case requested == protocol.VideoCodecAuto:
			active = autoCodec
		case protocol.VideoCodecSupported(requested, s.videoCodecs):
			active = requested
		case !protocol.VideoCodecSupported(active, s.videoCodecs):
			active = autoCodec
		}
		if active != prevCodec {
			s.setVideoCodec(active)
			s.resetNativeCaptureFallbackState()
			s.resetVideoCodecStreamState()
		}
		normalized.Codec = active
	}
	sameCodec := prevCodec == s.currentVideoCodec()
	s.videoCodecMu.Unlock()
	// VideoSettings carries no monitor identity: switching between two
	// monitors with the same mode used to normalize to identical settings and
	// return early, so the encoder kept capturing the old monitor while input
	// was already mapped to the new one.
	nativeW, nativeH := monitor.CaptureWidth(), monitor.CaptureHeight()
	wasNative := normalized.Width == nativeW && normalized.Height == nativeH
	sameMonitor := s.videoSettingsMon.Load() == int32(monitor.ID)
	if previous != nil && *previous == normalized && sameCodec && sameMonitor {
		s.videoSettingsWasNative.Store(wasNative)
		s.videoSettingsNativeW.Store(int32(nativeW))
		s.videoSettingsNativeH.Store(int32(nativeH))
		return normalized
	}
	s.videoSettingsMon.Store(int32(monitor.ID))
	s.videoSettingsWasNative.Store(wasNative)
	s.videoSettingsNativeW.Store(int32(nativeW))
	s.videoSettingsNativeH.Store(int32(nativeH))
	s.videoSettings.Store(&normalized)
	if previous == nil || !sameCodec || !sameMonitor ||
		previous.Width != normalized.Width || previous.Height != normalized.Height ||
		previous.FPS != normalized.FPS || previous.EncoderSpeed != normalized.EncoderSpeed {
		s.encoderSpeedDowngrades.Store(0)
	}
	if previous == nil || !sameCodec || !sameMonitor ||
		previous.MaxBitrateKbps != normalized.MaxBitrateKbps ||
		previous.Width != normalized.Width || previous.Height != normalized.Height ||
		previous.FPS != normalized.FPS {
		s.resetAdaptiveBitrateCeiling()
		if previous != nil {
			s.videoBitrateScale.Store(100)
		}
	}
	if s.videoChanged != nil {
		select {
		case s.videoChanged <- struct{}{}:
		default:
		}
	}
	s.agent.log.Info("video settings", "fps", normalized.FPS, "width", normalized.Width, "height", normalized.Height, "codec", normalized.Codec, "encoder_speed", normalized.EncoderSpeed, "max_bitrate_kbps", normalized.MaxBitrateKbps, "monitor", monitor.ID, "refresh_hz", monitor.RefreshRate)
	return normalized
}

func (s *liveSession) currentVideoSettings() protocol.VideoSettings {
	if settings := s.videoSettings.Load(); settings != nil {
		return *settings
	}
	if req, ok := s.requestedVideoCodec.Load().(protocol.VideoCodec); ok && req != "" && req != protocol.VideoCodecAuto {
		return s.applyVideoSettings(&protocol.VideoSettings{Codec: req})
	}
	return s.applyVideoSettings(nil)
}

func videoFrameSize(settings protocol.VideoSettings, _ bool) (int, int) {
	width, height := settings.Width, settings.Height
	// YUV 4:2:0 needs whole chroma pairs.
	if width > 1 {
		width &^= 1
	}
	if height > 1 {
		height &^= 1
	}
	return width, height
}

func videoFrameSizeForCodec(settings protocol.VideoSettings, relay bool, codec protocol.VideoCodec) (int, int) {
	return videoFrameSizeForCodecWithRelayCap(settings, relay, codec, 0)
}

func videoFrameSizeForCodecWithRelayCap(settings protocol.VideoSettings, relay bool, codec protocol.VideoCodec, relayNodeMaxKbps int) (int, int) {
	width, height := videoFrameSize(settings, relay)
	if codec == protocol.VideoCodecAuto {
		return width, height
	}
	maxWidth, maxHeight := 4096, 2400
	// Narrow TURN relays (<= 4 Mbps, e.g. 3M/4M official nodes) cannot sustain
	// crisp 1440p/4K at 60 fps (~0.01 bpp); cap them to 1080p. Medium TURN
	// (< 20 Mbps) caps at 1440p, while P2P and high-bandwidth TURN (>= 20 Mbps)
	// stream full 4K (3840x2160 / 3840x2400) unscaled.
	if relay {
		capBps := effectiveRelayCapBps(relayNodeMaxKbps)
		switch {
		case capBps <= 4_000_000:
			maxWidth, maxHeight = 1920, 1080
		case capBps < 20_000_000:
			maxWidth, maxHeight = 2560, 1440
		}
	}
	if width > maxWidth {
		height = max(2, height*maxWidth/width)
		width = maxWidth
	}
	if height > maxHeight {
		width = max(2, width*maxHeight/height)
		height = maxHeight
	}
	if width > 1 {
		width &^= 1
	}
	if height > 1 {
		height &^= 1
	}
	return width, height
}

func (s *liveSession) sendControlError(code protocol.ErrorCode, message string) {
	control := s.controlChannel()
	if control == nil {
		return
	}
	_ = session.SendControl(control, protocol.ControlMessage{Type: protocol.ControlError, Code: code, Message: message})
}

func isNonPermissionVideoError(errText string) bool {
	lower := strings.ToLower(errText)
	for _, needle := range []string{
		"error parsing options",
		"unrecognized option",
		"cannot be applied",
		"unknown encoder",
		"encoder is unavailable",
		"ffmpeg is not configured",
		"no rtp video track",
		"no monitor is available",
		"invalid argument",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func classifyVideoFailure(goos string, screenStatus permission.Status, err error) (protocol.ErrorCode, string) {
	errText := "unknown video error"
	if err != nil {
		errText = err.Error()
	}
	if goos == "darwin" && screenStatus != permission.StatusGranted && !isNonPermissionVideoError(errText) {
		return protocol.ErrorCodeScreenPermission, "Screen Recording access for DeskPeer is unavailable. In System Settings > Privacy & Security > Screen Recording, enable DeskPeer (or DeskPeer Agent if macOS lists it), then click Check again in DeskPeer."
	}
	return protocol.ErrorCodeVideo, "RTP screen video failed: " + errText
}

func (s *liveSession) reportVideoFailure(err error) {
	screenStatus := permission.StatusUnknown
	if runtime.GOOS == "darwin" {
		screenStatus = permission.Check().ScreenRecording
	}
	code, message := classifyVideoFailure(runtime.GOOS, screenStatus, err)
	s.videoErrorOnce.Do(func() {
		if s.agent != nil {
			s.agent.log.Warn("RTP screen video failed", "code", code, "err", err)
		}
		s.sendControlError(code, message)
	})
}

func classifyInputError(goos string, accessibilityStatus permission.Status, err error) (protocol.ErrorCode, string) {
	if errors.Is(err, input.ErrSecureInput) {
		return protocol.ErrorCodeInputSecureInput, "The remote Mac is in secure keyboard entry (a password field, Terminal secure entry or 1Password has focus), so macOS drops synthetic keys. Click a normal text field on the remote Mac to continue."
	}
	if errors.Is(err, input.ErrSASRequiresService) {
		return protocol.ErrorCodeInputSASService, "Ctrl+Alt+Del was not sent because the DeskPeer background service is not running on the remote Windows PC. Restart DeskPeer on the remote PC to restore it."
	}
	if errors.Is(err, input.ErrSecureDesktopBlocked) {
		return protocol.ErrorCodeInputSecureDesktop, "Remote PC is on the Windows lock screen or UAC prompt, and its DeskPeer background service is not running. Restart DeskPeer on the remote PC to restore lock screen and UAC control."
	}
	if errors.Is(err, input.ErrPrivilegeBlocked) {
		return protocol.ErrorCodeInputPrivilege, "Remote input is blocked by Windows UIPI because an administrator window is active. Run DeskPeer as administrator on the remote PC, or switch to a standard window."
	}
	if goos == "darwin" && accessibilityStatus != permission.StatusGranted {
		return protocol.ErrorCodeAccessibilityPermission, "Accessibility access for DeskPeer is unavailable. In System Settings > Privacy & Security > Accessibility, enable DeskPeer (or DeskPeer Agent if macOS lists it), then click Check again in DeskPeer."
	}
	return protocol.ErrorCodeInput, "Input injection failed: " + err.Error()
}

func (s *liveSession) reportInputError(err error) {
	now := time.Now().Unix()
	sasBlocked := errors.Is(err, input.ErrSASRequiresService)
	// Ctrl+Alt+Del is an explicit user action; never swallow its explanation
	// behind the generic 5 s input-error rate limit.
	if !sasBlocked && now-s.lastInputError.Load() < 5 {
		return
	}
	s.lastInputError.Store(now)
	accessibilityStatus := permission.StatusUnknown
	if runtime.GOOS == "darwin" {
		accessibilityStatus = permission.Check().Accessibility
	}
	code, message := classifyInputError(runtime.GOOS, accessibilityStatus, err)
	s.agent.log.Warn("input rejected", "code", code, "err", err)
	s.sendControlError(code, message)
}

func (s *liveSession) close() {
	s.cancelClipboardFiles()
	s.stopFS()
	s.closePortForward()
	s.fileMu.Lock()
	s.fileClosed = true
	clear(s.incomingFileIDs)
	fileRx := s.fileRx
	s.fileRx = nil
	s.fileMu.Unlock()
	s.setIncomingFileActive(false)
	if fileRx != nil {
		_ = winlock.WithActiveConsoleUserFS(func() error {
			return fileRx.Close()
		})
	}
	s.doneOnce.Do(func() { close(s.done) })
	s.cancelOnce.Do(func() {
		s.stopAgentCLI()
		s.stopTerminal()
		s.stopAudio(audio.SourceSystem)
		s.stopAudio(audio.SourceMicrophone)
		s.stopVideo()
		s.stopScaleApplyTimer()      // PR #114 trailing PLI-storm apply timer
		s.stopKeyframeRescueTimer()  // PLI-storm keyframe rescue restart timer
		s.stopPendingKeyframeTimer() // settle-window deferred PLI flush timer
		s.softwareBitrateGate.stop() // coalesced software bitrate restart timer
		s.closeGamepads()
		if s.cancel != nil {
			s.cancel()
		}
		if s.peer != nil {
			_ = s.peer.Close()
		}
		if s.agent != nil {
			s.agent.sessionClosed(s)
		}
	})
}

func resolvedAgentLogPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_LOG_FILE")); path != "" {
		return path
	}
	return defaultServiceAgentLogPath()
}

const maxAgentLogBytes = 512 << 10

type boundedLogWriter struct {
	mu      sync.Mutex
	path    string
	file    *os.File
	written int64
	limit   int64
}

func newBoundedLogWriter(path string, limit int64) (*boundedLogWriter, error) {
	w := &boundedLogWriter{path: path, limit: limit}
	if err := w.openOrRotateLocked(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *boundedLogWriter) openOrRotateLocked() error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	if info, err := os.Stat(w.path); err == nil && info.Size() >= w.limit {
		_ = os.Truncate(w.path, 0)
	}
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	var size int64
	if info, err := f.Stat(); err == nil {
		size = info.Size()
	}
	w.file = f
	w.written = size
	return nil
}

func (w *boundedLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.written+int64(len(p)) > w.limit {
		_ = w.openOrRotateLocked()
	}
	if w.file == nil {
		return len(p), nil
	}
	n, err := w.file.Write(p)
	w.written += int64(n)
	return n, err
}

func (w *boundedLogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		err := w.file.Close()
		w.file = nil
		return err
	}
	return nil
}

func newAgentLogger() (*slog.Logger, func(), error) {
	path := resolvedAgentLogPath()
	if path == "" {
		return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})), func() {}, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, nil, err
	}
	writer, err := newBoundedLogWriter(path, maxAgentLogBytes)
	if err != nil {
		return nil, nil, err
	}
	finalizeServiceAgentLogFile(path)
	return slog.New(slog.NewTextHandler(writer, &slog.HandlerOptions{Level: slog.LevelInfo})), func() { _ = writer.Close() }, nil
}

func envFlag(name string) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return value == "1" || value == "true" || value == "yes" || value == "on"
}
func deviceName() string {
	if name := strings.TrimSpace(os.Getenv("DESKPEER_DEVICE_NAME")); name != "" {
		return name
	}
	hostname, err := os.Hostname()
	if err == nil && hostname != "" {
		return hostname
	}
	return "DeskPeer Agent"
}

func resolveDefaultAgentIdentityPath(configDir string) string {
	dir := filepath.Join(configDir, "DeskPeer")
	standalone := filepath.Join(dir, "agent-identity.json")
	if _, err := os.Stat(standalone); err == nil {
		return standalone
	}
	managed := filepath.Join(dir, "managed-agent-identity.json")
	if _, err := os.Stat(managed); err == nil {
		return managed
	}
	return standalone
}

func identityPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_IDENTITY_PATH")); path != "" {
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return resolveDefaultAgentIdentityPath(dir)
}

func unattendedPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_UNATTENDED_PATH")); path != "" {
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "unattended.json")
}

const monitorCacheTTL = 5 * time.Second

func (s *liveSession) fetchMonitors() []capture.Monitor {
	if s != nil && s.monitorsProviderFn != nil {
		return s.monitorsProviderFn()
	}
	return capture.EnsureMonitors(s.ctx, capture.New(), 2*time.Second)
}

func (s *liveSession) monitorList() []capture.Monitor {
	s.monitorsMu.Lock()
	if len(s.monitors) > 0 && time.Since(s.monitorsAt) < monitorCacheTTL {
		cached := append([]capture.Monitor(nil), s.monitors...)
		s.monitorsMu.Unlock()
		return cached
	}
	s.monitorsMu.Unlock()

	monitors := s.fetchMonitors()

	s.monitorsMu.Lock()
	s.monitors = monitors
	s.monitorsAt = time.Now()
	out := append([]capture.Monitor(nil), s.monitors...)
	s.monitorsMu.Unlock()
	return out
}

func (s *liveSession) refreshMonitorList() []capture.Monitor {
	monitors := s.fetchMonitors()

	s.monitorsMu.Lock()
	s.monitors = monitors
	s.monitorsAt = time.Now()
	out := append([]capture.Monitor(nil), s.monitors...)
	s.monitorsMu.Unlock()
	return out
}

func (s *liveSession) ensureInputQueue() *inputQueue {
	s.inputQueueOnce.Do(func() {
		q := newInputQueue(s.done)
		s.inputQueue = q
		go q.runWithSystemAction(s.dispatchQueuedInput, s.dispatchQueuedSystemAction, func() {
			if s.agent != nil {
				if resetter, ok := s.agent.injector.(input.Resetter); ok {
					resetter.Reset()
				}
			}
		})
	})
	return s.inputQueue
}

func (s *liveSession) mapInput(event input.Event) (input.Event, error) {
	if (event.Type != "mouse" && event.Kind != input.KindMouseMove) || event.Relative {
		return event, nil
	}
	s.monitorsMu.RLock()
	if len(s.monitors) == 0 {
		s.monitorsMu.RUnlock()
		var fetched []capture.Monitor
		if s.monitorsProviderFn != nil {
			fetched = s.monitorsProviderFn()
		} else {
			fetched = capture.New().Monitors()
		}
		s.monitorsMu.Lock()
		if len(s.monitors) == 0 {
			s.monitors = fetched
		}
		s.monitorsMu.Unlock()
		s.monitorsMu.RLock()
	}
	monitor, ok := s.resolveMonitorLocked(s.monitors)
	monitorID := int(s.monitorID.Load())
	if ok {
		monitorID = monitor.ID
	}
	x, y, err := capture.MapMonitorPoint(s.monitors, monitorID, event.X, event.Y)
	s.monitorsMu.RUnlock()
	if err != nil {
		return event, err
	}
	event.X = x
	event.Y = y
	return event, nil
}
