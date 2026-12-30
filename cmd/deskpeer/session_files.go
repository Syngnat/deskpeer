package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
)

type filePaneModel struct {
	currentPath   string
	parentPath    string
	separator     string
	platform      string
	deviceName    string
	homeDir       string
	downloadDir   string
	roots         []filetransfer.FSRoot
	entries       []filetransfer.FSEntry
	selected      map[string]bool
	filter        string
	loading       bool
	errText       string
	pendingReqID  string
	lastClickPath string
	lastClickAt   time.Time
}

type fileTransferTask struct {
	id                 string
	direction          string // "upload" | "download"
	name               string
	targetDir          string
	localPath          string
	status             string // "queued" | "active" | "done" | "failed" | "canceled"
	detail             string
	sentBytes          int64
	totalBytes         int64
	fileCount          int
	filesDone          int
	resumeBaseFiles    int
	ackReceived        bool
	baseSent           int64 // cumulative completed bytes across prior files in batch
	resumeBaseBytes    int64 // snapshot of baseSent at the start of the current resume run
	curFileID          string
	curSent            int64
	tone               badgeTone
	resumable          bool
	runGen             uint64
	disconnectCanceled atomic.Bool
	cancelCh           chan struct{}
	cancelOnce         sync.Once
	items              []filetransfer.TransferItem
	completedRelPaths  map[string]bool
	remotePaths        []string
	emptyDirs          []string
	destDir            string
}

func (t *fileTransferTask) cancel() {
	if t == nil || t.cancelCh == nil {
		return
	}
	t.cancelOnce.Do(func() { close(t.cancelCh) })
}

type fileManagerModal struct {
	kind        string // "" | "mkdir" | "rename" | "delete"
	side        string // "local" | "remote"
	title       string
	message     string
	inputValue  string
	targetPaths []string
	busy        bool
	errText     string
	pendingReq  string
}

type uploadQueueItem struct {
	taskID string
	gen    uint64
}

type sessionFileManager struct {
	mu                   sync.Mutex
	standalone           atomic.Bool
	open                 atomic.Bool
	ready                atomic.Bool
	fsSupported          atomic.Bool
	fsReady              atomic.Bool
	initialCwd           string
	local                filePaneModel
	remote               filePaneModel
	localInited          bool
	localNavSeq          uint64
	listAssembler        filetransfer.FSListAssembler
	queueExpanded        bool
	tasks                []*fileTransferTask
	tasksByID            map[string]*fileTransferTask
	approvedDownloadDirs map[string]string
	internalMkdirReqs    map[string]struct{}
	remoteCaps           []string
	resumeBroker         filetransfer.ResumeQueryBroker
	resumeQuerySem       chan struct{}
	lastDownloadUIAt     atomic.Int64
	uploadQueue          chan uploadQueueItem
	uploadWorkerOnce     sync.Once
	modal                fileManagerModal
	fsSendMu             sync.Mutex
}

func newSessionFileManager(standalone bool) *sessionFileManager {
	fm := &sessionFileManager{
		local: filePaneModel{
			separator: string(filepath.Separator),
			platform:  runtime.GOOS,
			selected:  make(map[string]bool),
		},
		remote: filePaneModel{
			separator: "/",
			selected:  make(map[string]bool),
		},
		tasksByID:            make(map[string]*fileTransferTask),
		approvedDownloadDirs: make(map[string]string),
		internalMkdirReqs:    make(map[string]struct{}),
		resumeQuerySem:       make(chan struct{}, 4),
		uploadQueue:          make(chan uploadQueueItem, 64),
	}
	if standalone {
		fm.standalone.Store(true)
		fm.open.Store(true)
	}
	return fm
}

func (cs *controllerSession) ensureFileManager() *sessionFileManager {
	if cs == nil {
		return nil
	}
	cs.mu.Lock()
	if cs.fileMgr == nil {
		cs.fileMgr = newSessionFileManager(false)
	}
	fm := cs.fileMgr
	cs.mu.Unlock()
	// Mirror the pointer into an atomic so isFileManagerOpen/isFilesMode can run
	// on the per-frame video hot path without taking cs.mu.
	cs.fileMgrPtr.Store(fm)
	return fm
}

func (cs *controllerSession) fileManager() *sessionFileManager {
	if cs == nil {
		return nil
	}
	// Hot path: the atomic mirror set at both creation sites (session_start
	// literal + ensureFileManager). The locked fallback only serves tests that
	// build the struct literal directly with fileMgr set.
	if fm := cs.fileMgrPtr.Load(); fm != nil {
		return fm
	}
	cs.mu.Lock()
	fm := cs.fileMgr
	cs.mu.Unlock()
	if fm != nil {
		cs.fileMgrPtr.Store(fm)
	}
	return fm
}

func (cs *controllerSession) isFilesMode() bool {
	if cs == nil {
		return false
	}
	fm := cs.fileManager()
	return fm != nil && fm.standalone.Load()
}

func (cs *controllerSession) isFilesReady() bool {
	if cs == nil {
		return false
	}
	cs.mu.Lock()
	fm := cs.fileMgr
	cs.mu.Unlock()
	return fm != nil && fm.standalone.Load() && fm.ready.Load()
}

func (cs *controllerSession) isFileManagerOpen() bool {
	if cs == nil {
		return false
	}
	fm := cs.fileManager()
	return fm != nil && (fm.standalone.Load() || fm.open.Load())
}

func (cs *controllerSession) enableFilesMode() {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.standalone.Store(true)
	fm.open.Store(true)
	cs.hideNativePresenter()
	cs.permissionsMu.Lock()
	cs.permissions = protocol.FilesOnlyPermissions()
	cs.permissionsMu.Unlock()
	cs.audioSystemOn.Store(false)
	cs.audioMicOn.Store(false)
	cs.clipboardSyncEnabled.Store(false)
	cs.initLocalFilePaneIfNeeded()
}

func (cs *controllerSession) toggleFileManager() {
	if cs == nil || cs.isAgentMode() || cs.isShellMode() {
		return
	}
	if !cs.permissionSnapshot().Files {
		cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
		return
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	if fm.standalone.Load() {
		return
	}
	next := !fm.open.Load()
	fm.open.Store(next)
	if next {
		cs.handleOccludedPresenterBeforeHide()
		cs.closeAllSessionPopovers()
		cs.initLocalFilePaneIfNeeded()
		if fm.fsSupported.Load() {
			fm.mu.Lock()
			needRemote := len(fm.remote.entries) == 0 && !fm.remote.loading
			remotePath := fm.remote.currentPath
			fm.mu.Unlock()
			if needRemote {
				cs.navigateFilePane("remote", remotePath)
			}
		} else if fm.fsReady.Load() {
			_ = cs.sendFSMessage(filetransfer.FSMessage{
				Type:         filetransfer.FSMsgHello,
				RequestID:    protocol.NewID(),
				Capabilities: filetransfer.DefaultFSCapabilities(),
			})
		}
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) closeFileManager() {
	fm := cs.ensureFileManager()
	if fm == nil || fm.standalone.Load() {
		return
	}
	fm.open.Store(false)
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) bindFSChannel() {
	cs.bindPortForwardChannel()
	if cs == nil || cs.channels.FS == nil {
		return
	}
	fm := cs.ensureFileManager()
	cs.channels.FS.OnOpen(func() {
		if cs.isAgentMode() || cs.isShellMode() {
			return
		}
		fm.fsReady.Store(true)
		cs.initLocalFilePaneIfNeeded()
		_ = cs.sendFSMessage(filetransfer.FSMessage{
			Type:         filetransfer.FSMsgHello,
			RequestID:    protocol.NewID(),
			Capabilities: filetransfer.DefaultFSCapabilities(),
		})
	})
	cs.channels.FS.OnMessage(func(msg webrtc.DataChannelMessage) {
		cs.handleFSMessage(msg.Data)
	})
	cs.channels.FS.OnClose(func() {
		fm.fsReady.Store(false)
		cs.flushReceivingTransfersPreservePartials()
		fm.failAllResumeWaiters()
		fm.mu.Lock()
		fm.remote.loading = false
		fm.remote.pendingReqID = ""
		if fm.modal.busy && fm.modal.side == "remote" {
			fm.modal.busy = false
			fm.modal.pendingReq = ""
			fm.modal.errText = tr("File transfer channel disconnected")
		}
		clear(fm.internalMkdirReqs)
		for _, t := range fm.tasks {
			if t.direction == "download" && (t.status == "active" || t.status == "queued") {
				t.runGen++
				t.status = "failed"
				t.tone = badgeDanger
				t.detail = tr("File transfer channel disconnected")
				t.resumable = len(t.remotePaths) > 0 && strings.TrimSpace(t.destDir) != ""
				t.markDisconnectCancel()
				delete(fm.approvedDownloadDirs, t.id)
			}
		}
		fm.mu.Unlock()
		cs.updateSessionUI(func() {})
	})
}

func (cs *controllerSession) sendFSMessage(msg filetransfer.FSMessage) error {
	if cs == nil || cs.channels.FS == nil {
		return fmt.Errorf("fs channel unavailable")
	}
	fm := cs.ensureFileManager()
	payload, err := filetransfer.EncodeFSMessage(msg)
	if err != nil {
		return err
	}
	fm.fsSendMu.Lock()
	defer fm.fsSendMu.Unlock()
	return cs.channels.FS.Send(payload)
}

func (cs *controllerSession) initLocalFilePaneIfNeeded() {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	if fm.localInited {
		fm.mu.Unlock()
		return
	}
	fm.localInited = true
	fm.local.loading = true
	fm.localNavSeq++
	seq := fm.localNavSeq
	fm.mu.Unlock()

	go func() {
		homeDir, _ := os.UserHomeDir()
		dlDir := sessionDownloadDir()
		roots := filetransfer.ListRoots(homeDir, dlDir)
		initial := pickInitialRootPath(roots, homeDir)
		resolved, parent, entries, err := filetransfer.ListDir(initial, homeDir, dlDir)

		fm.mu.Lock()
		if fm.localNavSeq != seq {
			fm.mu.Unlock()
			return
		}
		fm.local.homeDir = homeDir
		fm.local.downloadDir = dlDir
		fm.local.roots = roots
		fm.local.currentPath = resolved
		fm.local.parentPath = parent
		fm.local.entries = entries
		fm.local.loading = false
		if err != nil {
			fm.local.errText = err.Error()
		} else {
			fm.local.errText = ""
		}
		fm.mu.Unlock()
		cs.updateSessionUI(func() {})
	}()
}

func pickInitialRootPath(roots []filetransfer.FSRoot, homeDir string) string {
	for _, wantID := range []string{"desktop", "downloads", "home"} {
		for _, r := range roots {
			if r.ID == wantID && r.Path != "" {
				return r.Path
			}
		}
	}
	if strings.TrimSpace(homeDir) != "" {
		return homeDir
	}
	return ""
}

func (cs *controllerSession) handleFSMessage(data []byte) {
	msg, err := filetransfer.DecodeFSMessage(data)
	if err != nil {
		return
	}
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}

	switch msg.Type {
	case filetransfer.FSMsgHello, filetransfer.FSMsgRoots:
		if !msg.OK {
			fm.ready.Store(true)
			fm.mu.Lock()
			fm.remote.loading = false
			fm.remote.errText = msg.Error
			fm.mu.Unlock()
			cs.updateSessionUI(func() {})
			return
		}
		fm.fsSupported.Store(true)
		fm.ready.Store(true)
		fm.mu.Lock()
		if msg.Platform != "" {
			fm.remote.platform = msg.Platform
		}
		if msg.DeviceName != "" {
			fm.remote.deviceName = msg.DeviceName
		}
		if msg.Separator != "" {
			fm.remote.separator = msg.Separator
		}
		fm.remote.homeDir = msg.HomeDir
		fm.remote.downloadDir = msg.DownloadDir
		fm.remote.roots = msg.Roots
		if msg.Type == filetransfer.FSMsgHello {
			fm.remoteCaps = append([]string(nil), msg.Capabilities...)
		}
		initialPath := fm.remote.currentPath
		needInitialList := len(fm.remote.entries) == 0 && !fm.remote.loading
		if needInitialList && initialPath == "" {
			if strings.TrimSpace(msg.Path) != "" {
				initialPath = strings.TrimSpace(msg.Path)
			} else if strings.TrimSpace(fm.initialCwd) != "" {
				initialPath = strings.TrimSpace(fm.initialCwd)
			} else {
				initialPath = pickInitialRootPath(msg.Roots, msg.HomeDir)
			}
		}
		fm.mu.Unlock()
		if needInitialList {
			cs.navigateFilePane("remote", initialPath)
		} else {
			cs.updateSessionUI(func() {})
		}

	case filetransfer.FSMsgList:
		if !msg.OK {
			fm.mu.Lock()
			if fm.remote.pendingReqID == "" || fm.remote.pendingReqID == msg.RequestID {
				fm.remote.loading = false
				fm.remote.errText = msg.Error
				fm.remote.pendingReqID = ""
			}
			fm.mu.Unlock()
			cs.updateSessionUI(func() {})
			return
		}
		entries, complete := fm.listAssembler.Add(msg)
		if !complete {
			return
		}
		fm.mu.Lock()
		if fm.remote.pendingReqID != "" && msg.RequestID != "" && fm.remote.pendingReqID != msg.RequestID {
			fm.mu.Unlock()
			return
		}
		fm.remote.currentPath = msg.Path
		fm.remote.parentPath = msg.Parent
		fm.remote.entries = entries
		fm.remote.selected = make(map[string]bool)
		fm.remote.loading = false
		fm.remote.errText = ""
		fm.remote.pendingReqID = ""
		fm.mu.Unlock()
		fm.ready.Store(true)
		cs.updateSessionUI(func() {})

	case filetransfer.FSMsgMkdir, filetransfer.FSMsgRename, filetransfer.FSMsgDelete:
		fm.mu.Lock()
		isInternalMkdir := false
		if msg.Type == filetransfer.FSMsgMkdir && msg.RequestID != "" && fm.internalMkdirReqs != nil {
			if _, ok := fm.internalMkdirReqs[msg.RequestID]; ok {
				delete(fm.internalMkdirReqs, msg.RequestID)
				isInternalMkdir = true
			}
		}
		matchesModal := fm.modal.pendingReq != "" && fm.modal.pendingReq == msg.RequestID
		remotePath := fm.remote.currentPath
		if matchesModal {
			fm.modal.busy = false
			fm.modal.pendingReq = ""
			if msg.OK {
				fm.modal = fileManagerModal{}
			} else {
				fm.modal.errText = msg.Error
			}
		}
		fm.mu.Unlock()
		if isInternalMkdir {
			return
		}
		if msg.OK {
			cs.navigateFilePane("remote", remotePath)
		} else {
			if !matchesModal && msg.Error != "" {
				cs.showSessionToast(msg.Error, badgeDanger)
			}
			cs.updateSessionUI(func() {})
		}

	case filetransfer.FSMsgDownloadAck:
		cs.handleFSDownloadAck(msg)
	case filetransfer.FSMsgResumeQuery:
		if !fm.tryAcquireResumeQuerySlot() {
			_ = cs.sendFSMessage(filetransfer.FSMessage{
				Type:       filetransfer.FSMsgResumeAck,
				RequestID:  msg.RequestID,
				TransferID: msg.TransferID,
				OK:         false,
				Error:      "too many concurrent file requests",
				ErrorCode:  "too_many_requests",
			})
			return
		}
		go func() {
			defer fm.releaseResumeQuerySlot()
			cs.handleFSResumeQuery(msg)
		}()
	case filetransfer.FSMsgResumeAck:
		cs.handleFSResumeAck(msg)
	}
}

func (cs *controllerSession) navigateFilePane(side, path string) {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	if side == "local" {
		fm.mu.Lock()
		fm.localInited = true
		fm.localNavSeq++
		seq := fm.localNavSeq
		fm.local.loading = true
		fm.local.errText = ""
		homeDir := fm.local.homeDir
		dlDir := fm.local.downloadDir
		fm.mu.Unlock()
		cs.updateSessionUI(func() {})

		go func() {
			if homeDir == "" {
				homeDir, _ = os.UserHomeDir()
			}
			if dlDir == "" {
				dlDir = sessionDownloadDir()
			}
			roots := filetransfer.ListRoots(homeDir, dlDir)
			resolved, parent, entries, err := filetransfer.ListDir(path, homeDir, dlDir)
			fm.mu.Lock()
			if fm.localNavSeq != seq {
				fm.mu.Unlock()
				return
			}
			fm.local.homeDir = homeDir
			fm.local.downloadDir = dlDir
			fm.local.roots = roots
			fm.local.currentPath = resolved
			fm.local.parentPath = parent
			fm.local.entries = entries
			fm.local.selected = make(map[string]bool)
			fm.local.loading = false
			if err != nil {
				fm.local.errText = err.Error()
			} else {
				fm.local.errText = ""
			}
			fm.mu.Unlock()
			cs.updateSessionUI(func() {})
		}()
		return
	}

	// Remote pane
	if !fm.fsReady.Load() || cs.channels.FS == nil {
		fm.mu.Lock()
		fm.remote.loading = false
		fm.remote.errText = tr("Remote file browser channel is not ready yet.")
		fm.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	reqID := protocol.NewID()
	fm.mu.Lock()
	fm.remote.loading = true
	fm.remote.errText = ""
	fm.remote.pendingReqID = reqID
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})

	if err := cs.sendFSMessage(filetransfer.FSMessage{
		Type:      filetransfer.FSMsgList,
		RequestID: reqID,
		Path:      path,
	}); err != nil {
		fm.mu.Lock()
		if fm.remote.pendingReqID == reqID {
			fm.remote.loading = false
			fm.remote.errText = err.Error()
			fm.remote.pendingReqID = ""
		}
		fm.mu.Unlock()
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) goUpFilePane(side string) {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	pane := fm.paneLocked(side)
	if pane.currentPath == "" {
		fm.mu.Unlock()
		return
	}
	parent := pane.parentPath
	fm.mu.Unlock()
	cs.navigateFilePane(side, parent)
}

func (cs *controllerSession) refreshFilePane(side string) {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	cur := fm.paneLocked(side).currentPath
	fm.mu.Unlock()
	if side == "remote" && fm.fsReady.Load() {
		_ = cs.sendFSMessage(filetransfer.FSMessage{Type: filetransfer.FSMsgRoots, RequestID: protocol.NewID()})
	}
	cs.navigateFilePane(side, cur)
}

func (cs *controllerSession) setFilePaneFilter(side, query string) {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	pane := fm.paneLocked(side)
	pane.filter = query
	if len(pane.selected) > 0 {
		visible := filterFSEntries(pane.entries, pane.filter)
		visibleSet := make(map[string]struct{}, len(visible))
		for _, e := range visible {
			visibleSet[e.Path] = struct{}{}
		}
		for p := range pane.selected {
			if _, ok := visibleSet[p]; !ok {
				delete(pane.selected, p)
			}
		}
	}
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleFilePaneSelect(side, path string) {
	fm := cs.ensureFileManager()
	if fm == nil || path == "" {
		return
	}
	fm.mu.Lock()
	pane := fm.paneLocked(side)
	if pane.selected == nil {
		pane.selected = make(map[string]bool)
	}
	if pane.selected[path] {
		delete(pane.selected, path)
	} else {
		pane.selected[path] = true
	}
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleFilePaneSelectAll(side string) {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	pane := fm.paneLocked(side)
	visible := filterFSEntries(pane.entries, pane.filter)
	if pane.selected == nil {
		pane.selected = make(map[string]bool)
	}
	allSelected := len(visible) > 0
	for _, e := range visible {
		if !pane.selected[e.Path] {
			allSelected = false
			break
		}
	}
	if allSelected {
		for _, e := range visible {
			delete(pane.selected, e.Path)
		}
	} else {
		for _, e := range visible {
			pane.selected[e.Path] = true
		}
	}
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) clickFilePaneRow(side, path string, isDir bool) {
	fm := cs.ensureFileManager()
	if fm == nil || path == "" {
		return
	}
	now := time.Now()
	openDir := false
	fm.mu.Lock()
	pane := fm.paneLocked(side)
	if isDir && pane.lastClickPath == path && now.Sub(pane.lastClickAt) <= 450*time.Millisecond {
		openDir = true
		pane.lastClickPath = ""
		pane.lastClickAt = time.Time{}
	} else {
		pane.lastClickPath = path
		pane.lastClickAt = now
		if pane.selected == nil {
			pane.selected = make(map[string]bool)
		}
		// Clicking row toggles selection cleanly while double-click enters folder.
		if pane.selected[path] {
			delete(pane.selected, path)
		} else {
			pane.selected[path] = true
		}
	}
	fm.mu.Unlock()
	if openDir {
		cs.navigateFilePane(side, path)
		return
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) openFileManagerModal(kind, side string) {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	pane := fm.paneLocked(side)
	selected := selectedEntriesInOrder(pane)
	switch kind {
	case "mkdir":
		if pane.currentPath == "" {
			fm.mu.Unlock()
			cs.showSessionToast(tr("Enter a directory before creating a folder"), badgeAccent)
			return
		}
		fm.modal = fileManagerModal{
			kind:    "mkdir",
			side:    side,
			title:   tr("New folder"),
			message: pane.currentPath,
		}
	case "rename":
		if len(selected) != 1 {
			fm.mu.Unlock()
			cs.showSessionToast(tr("Select exactly one item to rename"), badgeAccent)
			return
		}
		fm.modal = fileManagerModal{
			kind:        "rename",
			side:        side,
			title:       tr("Rename"),
			message:     selected[0].Name,
			inputValue:  selected[0].Name,
			targetPaths: []string{selected[0].Path},
		}
	case "delete":
		if len(selected) == 0 {
			fm.mu.Unlock()
			return
		}
		paths := make([]string, len(selected))
		for i, e := range selected {
			paths[i] = e.Path
		}
		scope := tr("local")
		if side == "remote" {
			scope = tr("remote")
		}
		msg := fmt.Sprintf(tr("Permanently delete %d %s item(s)? This cannot be undone."), len(selected), scope)
		if len(selected) == 1 {
			msg = fmt.Sprintf(tr("Permanently delete %q (%s)? This cannot be undone."), selected[0].Name, scope)
		}
		fm.modal = fileManagerModal{
			kind:        "delete",
			side:        side,
			title:       tr("Confirm delete"),
			message:     msg,
			targetPaths: paths,
		}
	}
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) setFileManagerModalInput(v string) {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	fm.modal.inputValue = v
	fm.modal.errText = ""
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) closeFileManagerModal() {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	if fm.modal.busy {
		fm.mu.Unlock()
		return
	}
	fm.modal = fileManagerModal{}
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) submitFileManagerModal() {
	fm := cs.ensureFileManager()
	if fm == nil {
		return
	}
	fm.mu.Lock()
	m := fm.modal
	if m.kind == "" || m.busy {
		fm.mu.Unlock()
		return
	}
	curPath := fm.paneLocked(m.side).currentPath
	homeDir := fm.paneLocked(m.side).homeDir
	name := strings.TrimSpace(m.inputValue)
	if (m.kind == "mkdir" || m.kind == "rename") && name == "" {
		fm.modal.errText = tr("Name cannot be empty")
		fm.mu.Unlock()
		cs.updateSessionUI(func() {})
		return
	}
	fm.modal.busy = true
	fm.modal.errText = ""
	if m.side == "remote" {
		reqID := protocol.NewID()
		fm.modal.pendingReq = reqID
		fm.mu.Unlock()
		cs.updateSessionUI(func() {})
		var msg filetransfer.FSMessage
		switch m.kind {
		case "mkdir":
			msg = filetransfer.FSMessage{Type: filetransfer.FSMsgMkdir, RequestID: reqID, Path: curPath, Name: name}
		case "rename":
			msg = filetransfer.FSMessage{Type: filetransfer.FSMsgRename, RequestID: reqID, Path: m.targetPaths[0], Name: name}
		case "delete":
			msg = filetransfer.FSMessage{Type: filetransfer.FSMsgDelete, RequestID: reqID, Paths: m.targetPaths}
		}
		if err := cs.sendFSMessage(msg); err != nil {
			fm.mu.Lock()
			fm.modal.busy = false
			fm.modal.pendingReq = ""
			fm.modal.errText = err.Error()
			fm.mu.Unlock()
			cs.updateSessionUI(func() {})
		}
		return
	}
	fm.mu.Unlock()
	cs.updateSessionUI(func() {})

	go func() {
		var opErr error
		switch m.kind {
		case "mkdir":
			_, opErr = filetransfer.MakeDir(curPath, name)
		case "rename":
			_, opErr = filetransfer.RenamePathProtected(m.targetPaths[0], name, homeDir)
		case "delete":
			opErr = filetransfer.DeletePaths(m.targetPaths, homeDir)
		}
		fm.mu.Lock()
		if opErr != nil {
			fm.modal.busy = false
			fm.modal.errText = opErr.Error()
			fm.mu.Unlock()
			cs.updateSessionUI(func() {})
			return
		}
		fm.modal = fileManagerModal{}
		fm.mu.Unlock()
		cs.navigateFilePane("local", curPath)
	}()
}

func (fm *sessionFileManager) paneLocked(side string) *filePaneModel {
	if side == "remote" {
		return &fm.remote
	}
	return &fm.local
}

func selectedEntriesInOrder(pane *filePaneModel) []filetransfer.FSEntry {
	var out []filetransfer.FSEntry
	for _, e := range filterFSEntries(pane.entries, pane.filter) {
		if pane.selected[e.Path] {
			out = append(out, e)
		}
	}
	return out
}

func normalizePanePathForCompare(p, sep string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	if sep == `\` {
		norm := strings.ReplaceAll(trimmed, "/", `\`)
		for strings.Contains(norm, `\\`) {
			norm = strings.ReplaceAll(norm, `\\`, `\`)
		}
		if len(norm) == 2 && norm[1] == ':' {
			return strings.ToLower(norm + `\`)
		}
		if len(norm) > 3 && strings.HasSuffix(norm, `\`) {
			norm = strings.TrimRight(norm, `\`)
		}
		return strings.ToLower(norm)
	}
	norm := strings.ReplaceAll(trimmed, `\`, "/")
	for strings.Contains(norm, "//") {
		norm = strings.ReplaceAll(norm, "//", "/")
	}
	if len(norm) > 1 && strings.HasSuffix(norm, "/") {
		norm = strings.TrimRight(norm, "/")
	}
	return norm
}

func filterFSEntries(entries []filetransfer.FSEntry, query string) []filetransfer.FSEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return entries
	}
	out := make([]filetransfer.FSEntry, 0, len(entries))
	for _, e := range entries {
		if strings.Contains(strings.ToLower(e.Name), q) {
			out = append(out, e)
		}
	}
	return out
}

func localizedRootLabel(r filetransfer.FSRoot) string {
	switch r.ID {
	case "all_disks":
		return tr("All Disks")
	case "desktop":
		return tr("Desktop")
	case "downloads":
		return tr("Downloads")
	case "documents":
		return tr("Documents")
	case "pictures":
		return tr("Pictures")
	case "home":
		return tr("Home")
	default:
		return r.Label
	}
}

func displayOSBadge(platform string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	case "android":
		return "Android"
	case "ios":
		return "iOS"
	default:
		return tr("Remote")
	}
}

func (cs *controllerSession) fileManagerSnapshot() uibridge.FileManagerState {
	if cs == nil {
		return uibridge.FileManagerState{}
	}
	cs.mu.Lock()
	fm := cs.fileMgr
	targetName := strings.TrimSpace(cs.targetName)
	targetPlatform := strings.TrimSpace(cs.targetPlatform)
	cs.mu.Unlock()
	if fm == nil {
		return uibridge.FileManagerState{
			Disabled: !cs.permissionSnapshot().Files || cs.isAgentMode() || cs.isShellMode(),
		}
	}

	access := cs.permissionSnapshot()
	fm.mu.Lock()
	defer fm.mu.Unlock()

	buildPane := func(side string, pane *filePaneModel, title, badge string, actionReady bool) uibridge.FilePaneState {
		roots := make([]uibridge.FilePaneRoot, 0, len(pane.roots))
		curNorm := normalizePanePathForCompare(pane.currentPath, pane.separator)
		for _, r := range pane.roots {
			active := curNorm != "" && normalizePanePathForCompare(r.Path, pane.separator) == curNorm
			if r.Path == "" {
				active = pane.currentPath == ""
			}
			roots = append(roots, uibridge.FilePaneRoot{
				ID:     r.ID,
				Label:  localizedRootLabel(r),
				Path:   r.Path,
				Kind:   r.Kind,
				Active: active,
			})
		}
		rawCrumbs := filetransfer.BuildBreadcrumbs(pane.currentPath, pane.separator)
		crumbs := make([]uibridge.FilePaneBreadcrumb, 0, len(rawCrumbs))
		for i, c := range rawCrumbs {
			lbl := c.Label
			if i == 0 {
				lbl = tr("All")
			}
			crumbs = append(crumbs, uibridge.FilePaneBreadcrumb{Label: lbl, Path: c.Path})
		}
		filtered := filterFSEntries(pane.entries, pane.filter)
		entries := make([]uibridge.FilePaneEntry, 0, len(filtered))
		selectedVisible := 0
		var selectedBytes int64
		for _, e := range filtered {
			sel := pane.selected[e.Path]
			if sel {
				selectedVisible++
				if !e.IsDir && e.Size > 0 {
					selectedBytes += e.Size
				}
			}
			entries = append(entries, uibridge.FilePaneEntry{
				Name:        e.Name,
				Path:        e.Path,
				IsDir:       e.IsDir,
				SizeLabel:   filetransfer.FormatFSSize(e.Size, e.IsDir),
				ModTimeText: filetransfer.FormatFSModTime(e.ModTime),
				Selected:    sel,
			})
		}
		selectedSizeLabel := ""
		if selectedBytes > 0 {
			selectedSizeLabel = filetransfer.FormatFSSize(selectedBytes, false)
		}
		emptyHint := tr("This folder is empty")
		if strings.TrimSpace(pane.filter) != "" {
			emptyHint = tr("No matching files")
		}
		return uibridge.FilePaneState{
			Side:              side,
			Title:             title,
			Badge:             badge,
			CurrentPath:       pane.currentPath,
			ParentPath:        pane.parentPath,
			CanGoUp:           pane.currentPath != "",
			Roots:             roots,
			Breadcrumbs:       crumbs,
			Filter:            pane.filter,
			Entries:           entries,
			SelectedCount:     selectedVisible,
			SelectedSizeLabel: selectedSizeLabel,
			TotalCount:        len(entries),
			AllSelected:       len(entries) > 0 && selectedVisible == len(entries),
			Loading:           pane.loading,
			ErrorText:         pane.errText,
			EmptyHint:         emptyHint,
			ActionEnabled:     actionReady,
		}
	}

	remoteTitle := fm.remote.deviceName
	if remoteTitle == "" {
		remoteTitle = targetName
	}
	if remoteTitle == "" {
		remoteTitle = tr("Remote device")
	}
	remotePlat := fm.remote.platform
	if remotePlat == "" {
		remotePlat = targetPlatform
	}

	filesReady := cs.filesAvailable() && access.Files
	fsReady := fm.fsSupported.Load() && filesReady

	tasks := make([]uibridge.FileTransferTaskState, 0, len(fm.tasks))
	activeCnt, queuedCnt, doneCnt, resumableCnt, canResumeCnt := 0, 0, 0, 0, 0
	fsChannelOpen := fm.fsReady.Load()
	for i := len(fm.tasks) - 1; i >= 0; i-- {
		t := fm.tasks[i]
		switch t.status {
		case "active":
			activeCnt++
		case "queued":
			queuedCnt++
		case "done":
			doneCnt++
		}
		isResumable := t.status == "failed" && t.resumable
		if isResumable {
			resumableCnt++
		}
		canResumeRow := isResumable && filesReady && (t.direction == "upload" || fsChannelOpen)
		if canResumeRow {
			canResumeCnt++
		}
		progress := 0.0
		if t.totalBytes > 0 {
			progress = float64(min(t.sentBytes, t.totalBytes)) / float64(t.totalBytes)
		} else if t.status == "done" {
			progress = 1.0
		}
		tasks = append(tasks, uibridge.FileTransferTaskState{
			ID:         t.id,
			Direction:  t.direction,
			Name:       t.name,
			TargetDir:  t.targetDir,
			LocalPath:  t.localPath,
			Status:     t.status,
			Detail:     t.detail,
			Progress:   progress,
			SentBytes:  t.sentBytes,
			TotalBytes: t.totalBytes,
			Tone:       mapBadgeTone(t.tone),
			CanCancel:  t.status == "active" || t.status == "queued",
			CanResume:  canResumeRow,
			CanOpenDir: t.direction == "download" && t.status == "done" && t.localPath != "",
		})
	}
	summary := tr("No tasks")
	if activeCnt > 0 || queuedCnt > 0 {
		summary = fmt.Sprintf(tr("%d active · %d queued · %d done"), activeCnt, queuedCnt, doneCnt)
	} else if len(tasks) > 0 {
		summary = fmt.Sprintf(tr("%d completed"), doneCnt)
		if resumableCnt > 0 {
			summary = fmt.Sprintf(tr("%d done · %d paused"), doneCnt, resumableCnt)
		} else if failed := len(tasks) - doneCnt; failed > 0 {
			summary = fmt.Sprintf(tr("%d done · %d stopped"), doneCnt, failed)
		}
	}

	return uibridge.FileManagerState{
		Open:             fm.standalone.Load() || fm.open.Load(),
		Standalone:       fm.standalone.Load(),
		Ready:            fm.ready.Load(),
		FSSupported:      fm.fsSupported.Load(),
		Disabled:         !access.Files || cs.isAgentMode() || cs.isShellMode(),
		Local:            buildPane("local", &fm.local, tr("Local"), displayOSBadge(runtime.GOOS), fsReady),
		Remote:           buildPane("remote", &fm.remote, remoteTitle, displayOSBadge(remotePlat), fsReady),
		QueueExpanded:    fm.queueExpanded,
		ActiveTaskCount:  activeCnt,
		QueuedTaskCount:  queuedCnt,
		DoneTaskCount:    doneCnt,
		ResumableCount:   resumableCnt,
		CanResumeAll:     canResumeCnt > 0,
		QueueSummaryText: summary,
		Tasks:            tasks,
		Modal: uibridge.FileManagerModalState{
			Kind:       fm.modal.kind,
			Side:       fm.modal.side,
			Title:      fm.modal.title,
			Message:    fm.modal.message,
			InputValue: fm.modal.inputValue,
			Busy:       fm.modal.busy,
			ErrorText:  fm.modal.errText,
		},
	}
}

func (fm *sessionFileManager) activeTaskCount() int {
	if fm == nil {
		return 0
	}
	fm.mu.Lock()
	defer fm.mu.Unlock()
	cnt := 0
	for _, t := range fm.tasks {
		if t.status == "active" {
			cnt++
		}
	}
	return cnt
}
