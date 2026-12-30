package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/lanshare"
)

type lanShareUIState struct {
	mu            sync.Mutex
	srv           *lanshare.Server
	open          bool
	dir           string
	allowUpload   bool
	allowDownload bool
	prefsInit     bool
	selectedIP    string
	listenAddr    string // optional override for tests (defaults to ":0")
	urlCopied     string
	errText       string
	cachedQRURL   string
	cachedQRGrid  [][]bool
	tickerStop    chan struct{}
}

func (a *app) ensureLANShareInit() *lanshare.Server {
	a.lanShare.mu.Lock()
	defer a.lanShare.mu.Unlock()
	if !a.lanShare.prefsInit {
		a.lanShare.prefsInit = true
		a.lanShare.allowUpload = true
		a.lanShare.allowDownload = true
	}
	if strings.TrimSpace(a.lanShare.dir) == "" {
		a.lanShare.dir = defaultLANShareDir()
	}
	if a.lanShare.srv == nil {
		a.lanShare.srv = lanshare.NewServer()
	}
	return a.lanShare.srv
}

func (a *app) isLANShareRunning() bool {
	a.lanShare.mu.Lock()
	srv := a.lanShare.srv
	a.lanShare.mu.Unlock()
	return srv != nil && srv.Snapshot().Running
}

func defaultLANShareDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return filepath.Join(os.TempDir(), "DeskPeer LAN Share")
	}
	return filepath.Join(home, "Downloads", "DeskPeer LAN Share")
}

func (a *app) openLANShareModal() {
	srv := a.ensureLANShareInit()
	a.lanShare.mu.Lock()
	a.lanShare.open = true
	a.lanShare.errText = ""
	a.lanShare.mu.Unlock()
	if srv.Snapshot().Running {
		a.startLANShareCountdownTicker()
	}
}

func (a *app) closeLANShareModal() {
	a.lanShare.mu.Lock()
	a.lanShare.open = false
	a.lanShare.mu.Unlock()
	a.stopLANShareCountdownTicker()
}

func (a *app) startLANShareCountdownTicker() {
	a.lanShare.mu.Lock()
	if a.lanShare.tickerStop != nil || !a.lanShare.open || a.quitting.Load() {
		a.lanShare.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	a.lanShare.tickerStop = stopCh
	a.lanShare.mu.Unlock()

	go func(ch chan struct{}) {
		tk := time.NewTicker(time.Second)
		defer tk.Stop()
		for {
			select {
			case <-ch:
				return
			case <-tk.C:
				if a.quitting.Load() {
					a.stopLANShareCountdownTickerIf(ch)
					return
				}
				if !a.isUIVisible() {
					continue
				}
				a.lanShare.mu.Lock()
				open := a.lanShare.open
				srv := a.lanShare.srv
				a.lanShare.mu.Unlock()
				if !open || srv == nil || !srv.Snapshot().Running {
					a.stopLANShareCountdownTickerIf(ch)
					return
				}
				a.update(func() {})
			}
		}
	}(stopCh)
}

func (a *app) stopLANShareCountdownTicker() {
	a.lanShare.mu.Lock()
	stopCh := a.lanShare.tickerStop
	a.lanShare.tickerStop = nil
	a.lanShare.mu.Unlock()
	if stopCh != nil {
		close(stopCh)
	}
}

func (a *app) stopLANShareCountdownTickerIf(expected chan struct{}) {
	a.lanShare.mu.Lock()
	if a.lanShare.tickerStop != expected {
		a.lanShare.mu.Unlock()
		return
	}
	a.lanShare.tickerStop = nil
	a.lanShare.mu.Unlock()
	close(expected)
}

func (a *app) startLANShare() {
	srv := a.ensureLANShareInit()
	a.lanShare.mu.Lock()
	dir := a.lanShare.dir
	allowUp := a.lanShare.allowUpload
	allowDown := a.lanShare.allowDownload
	selectedIP := a.lanShare.selectedIP
	listenAddr := a.lanShare.listenAddr
	a.lanShare.errText = ""
	a.lanShare.urlCopied = ""
	a.lanShare.mu.Unlock()

	snap, err := srv.Start(lanshare.Config{
		Dir:           dir,
		DeviceName:    localHostName(),
		ListenAddr:    listenAddr,
		TTL:           lanshare.DefaultTTL,
		AllowUpload:   allowUp,
		AllowDownload: allowDown,
		SelectedIP:    selectedIP,
		OnChange: func(_ lanshare.Snapshot) {
			a.update(func() {})
		},
	})
	if err != nil {
		a.lanShare.mu.Lock()
		a.lanShare.errText = err.Error()
		a.lanShare.mu.Unlock()
		a.showToast(readableError(err), badgeDanger)
		return
	}
	a.lanShare.mu.Lock()
	a.lanShare.selectedIP = snap.SelectedIP
	a.lanShare.errText = ""
	a.lanShare.mu.Unlock()
	a.startLANShareCountdownTicker()
	a.showToast(tr("LAN Quick Share started"), badgeSuccess)
}

func (a *app) stopLANShare() {
	a.stopLANShareCountdownTicker()
	a.lanShare.mu.Lock()
	srv := a.lanShare.srv
	a.lanShare.urlCopied = ""
	a.lanShare.errText = ""
	a.lanShare.cachedQRURL = ""
	a.lanShare.cachedQRGrid = nil
	a.lanShare.mu.Unlock()
	if srv == nil {
		return
	}
	_ = srv.Stop()
	if !a.quitting.Load() {
		a.showToast(tr("LAN Quick Share stopped"), badgeAccent)
	}
}

func (a *app) rotateLANShareToken() {
	srv := a.ensureLANShareInit()
	if _, err := srv.RotateToken(); err != nil {
		a.lanShare.mu.Lock()
		a.lanShare.errText = err.Error()
		a.lanShare.mu.Unlock()
		return
	}
	a.lanShare.mu.Lock()
	a.lanShare.urlCopied = ""
	a.lanShare.errText = ""
	a.lanShare.mu.Unlock()
	a.showToast(tr("LAN share link rotated"), badgeSuccess)
}

func (a *app) extendLANShareTTL() {
	srv := a.ensureLANShareInit()
	if _, err := srv.ExtendTTL(lanshare.DefaultTTL); err != nil {
		a.lanShare.mu.Lock()
		a.lanShare.errText = err.Error()
		a.lanShare.mu.Unlock()
		return
	}
	a.lanShare.mu.Lock()
	a.lanShare.errText = ""
	a.lanShare.mu.Unlock()
	a.showToast(tr("Extended LAN share by 30 minutes"), badgeSuccess)
}

func (a *app) setLANShareAllowUpload(on bool) {
	srv := a.ensureLANShareInit()
	a.lanShare.mu.Lock()
	a.lanShare.allowUpload = on
	allowDown := a.lanShare.allowDownload
	a.lanShare.mu.Unlock()
	srv.SetPermissions(on, allowDown)
}

func (a *app) setLANShareAllowDownload(on bool) {
	srv := a.ensureLANShareInit()
	a.lanShare.mu.Lock()
	a.lanShare.allowDownload = on
	allowUp := a.lanShare.allowUpload
	a.lanShare.mu.Unlock()
	srv.SetPermissions(allowUp, on)
}

func (a *app) selectLANShareIP(ip string) {
	srv := a.ensureLANShareInit()
	snap := srv.SelectIP(ip)
	a.lanShare.mu.Lock()
	if snap.SelectedIP != "" {
		a.lanShare.selectedIP = snap.SelectedIP
	}
	a.lanShare.urlCopied = ""
	a.lanShare.mu.Unlock()
}

func (a *app) copyLANShareURL() {
	srv := a.ensureLANShareInit()
	snap := srv.Snapshot()
	if snap.URL == "" {
		return
	}
	if err := clipboard.New().Write(clipboard.KindText, []byte(snap.URL)); err != nil {
		a.showToast(readableError(err), badgeDanger)
		return
	}
	a.lanShare.mu.Lock()
	a.lanShare.urlCopied = snap.URL
	a.lanShare.mu.Unlock()
	a.showToast(tr("LAN share link copied"), badgeSuccess)
}

func (a *app) openLANShareDir() {
	a.ensureLANShareInit()
	a.lanShare.mu.Lock()
	dir := a.lanShare.dir
	a.lanShare.mu.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.showToast(readableError(err), badgeDanger)
		return
	}
	if err := openFolderInOS(dir); err != nil {
		a.showToast(readableError(err), badgeDanger)
	}
}

func (a *app) buildBridgeLANShareState() uibridge.LANShareState {
	a.lanShare.mu.Lock()
	open := a.lanShare.open
	srv := a.lanShare.srv
	dir := a.lanShare.dir
	allowUp := a.lanShare.allowUpload
	allowDown := a.lanShare.allowDownload
	urlCopiedRaw := a.lanShare.urlCopied
	errText := a.lanShare.errText
	cachedURL := a.lanShare.cachedQRURL
	cachedGrid := a.lanShare.cachedQRGrid
	a.lanShare.mu.Unlock()

	// Fast path on closed modal: zero allocations and no lazy initialization at 60 FPS.
	if !open {
		if srv == nil {
			return uibridge.LANShareState{}
		}
		return uibridge.LANShareState{Running: srv.Snapshot().Running}
	}
	if srv == nil {
		srv = a.ensureLANShareInit()
		a.lanShare.mu.Lock()
		dir = a.lanShare.dir
		allowUp = a.lanShare.allowUpload
		allowDown = a.lanShare.allowDownload
		a.lanShare.mu.Unlock()
	}

	snap := srv.Snapshot()
	urlCopied := urlCopiedRaw != "" && urlCopiedRaw == snap.URL
	if snap.Running {
		dir = snap.Dir
		allowUp = snap.AllowUpload
		allowDown = snap.AllowDownload
	}

	var qrGrid [][]bool
	if snap.Running && snap.URL != "" {
		if cachedURL == snap.URL && len(cachedGrid) > 0 {
			qrGrid = cachedGrid
		} else {
			qrGrid = encodeQRMatrix(snap.URL).BoolGrid()
			if len(qrGrid) > 0 {
				a.lanShare.mu.Lock()
				a.lanShare.cachedQRURL = snap.URL
				a.lanShare.cachedQRGrid = qrGrid
				a.lanShare.mu.Unlock()
			}
		}
	}

	remText := ""
	if snap.Running && !snap.ExpiresAt.IsZero() {
		rem := time.Until(snap.ExpiresAt)
		if rem < 0 {
			rem = 0
		}
		sec := int(rem.Seconds())
		remText = fmt.Sprintf("%02d:%02d", sec/60, sec%60)
	}

	addrs := make([]uibridge.LANShareAddressItem, 0, len(snap.Addresses))
	for _, item := range snap.Addresses {
		addrs = append(addrs, uibridge.LANShareAddressItem{
			IP:            item.IP,
			InterfaceName: item.InterfaceName,
			Virtual:       item.Virtual,
			Selected:      item.IP == snap.SelectedIP,
		})
	}

	events := make([]uibridge.LANShareEventItem, 0, len(snap.RecentEvents))
	for _, ev := range snap.RecentEvents {
		events = append(events, uibridge.LANShareEventItem{
			Direction: ev.Direction,
			FileName:  ev.FileName,
			SizeText:  formatTransferBytes(ev.Size),
			ClientIP:  ev.ClientIP,
			TimeText:  ev.Timestamp.Local().Format("15:04:05"),
		})
	}

	return uibridge.LANShareState{
		Open:          open,
		Running:       snap.Running,
		Dir:           dir,
		URL:           snap.URL,
		SelectedIP:    snap.SelectedIP,
		Addresses:     addrs,
		AllowUpload:   allowUp,
		AllowDownload: allowDown,
		RemainingText: remText,
		URLCopied:     urlCopied,
		ErrorText:     errText,
		QRMatrix:      qrGrid,
		RecentEvents:  events,
	}
}

func (a *app) buildBridgeLANShareActions() uibridge.LANShareActions {
	return uibridge.LANShareActions{
		Open:             a.openLANShareModal,
		Close:            a.closeLANShareModal,
		Start:            a.startLANShare,
		Stop:             a.stopLANShare,
		RotateToken:      a.rotateLANShareToken,
		ExtendTTL:        a.extendLANShareTTL,
		CopyURL:          a.copyLANShareURL,
		OpenDir:          a.openLANShareDir,
		SetAllowUpload:   a.setLANShareAllowUpload,
		SetAllowDownload: a.setLANShareAllowDownload,
		SelectIP:         a.selectLANShareIP,
	}
}
