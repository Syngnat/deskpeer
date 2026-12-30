package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

type sessionFileTransferState struct {
	mu               sync.Mutex
	visible          bool
	active           bool
	direction        string
	fileID           string
	name             string
	detail           string
	sent             int64
	total            int64
	tone             badgeTone
	actionLabel      string
	onAction         func()
	seq              uint64
	completedIDs     map[string]bool
	lastProgressUIAt time.Time
}

type fileTransferSnapshot struct {
	visible     bool
	active      bool
	direction   string
	fileID      string
	name        string
	detail      string
	sent        int64
	total       int64
	tone        badgeTone
	actionLabel string
	hasAction   bool
	seq         uint64
}

func (cs *controllerSession) updateFileTransfer(direction, fileID, name, detail string, sent, total int64, active bool, tone badgeTone, autoHide time.Duration) uint64 {
	return cs.updateFileTransferWithAction(direction, fileID, name, detail, sent, total, active, tone, autoHide, "", nil)
}

func (cs *controllerSession) updateFileTransferWithAction(direction, fileID, name, detail string, sent, total int64, active bool, tone badgeTone, autoHide time.Duration, actionLabel string, onAction func()) uint64 {
	if cs == nil {
		return 0
	}
	cs.fileTransfer.mu.Lock()
	cs.fileTransfer.seq++
	seq := cs.fileTransfer.seq
	cs.fileTransfer.visible = true
	cs.fileTransferVisible.Store(true)
	cs.fileTransfer.active = active
	cs.fileTransfer.direction = direction
	if fileID != "" {
		cs.fileTransfer.fileID = fileID
	}
	if name != "" {
		cs.fileTransfer.name = name
	}
	cs.fileTransfer.detail = detail
	cs.fileTransfer.sent = sent
	cs.fileTransfer.total = total
	cs.fileTransfer.tone = tone
	cs.fileTransfer.actionLabel = actionLabel
	cs.fileTransfer.onAction = onAction
	cs.fileTransfer.mu.Unlock()

	if autoHide > 0 {
		time.AfterFunc(autoHide, func() {
			cs.fileTransfer.mu.Lock()
			match := cs.fileTransfer.visible && cs.fileTransfer.seq == seq
			if match {
				cs.fileTransfer.visible = false
			}
			cs.fileTransfer.mu.Unlock()
			if match {
				cs.fileTransferVisible.Store(false)
			}
			if match && !cs.closed.Load() {
				cs.updateSessionUI(func() {})
			}
		})
	}
	cs.updateSessionUI(func() {})
	return seq
}

func (cs *controllerSession) shouldEmitFileTransferProgressUI(sent, total int64, isStart bool) bool {
	if cs == nil {
		return false
	}
	now := time.Now()
	cs.fileTransfer.mu.Lock()
	defer cs.fileTransfer.mu.Unlock()
	if isStart || (total >= 0 && sent >= total) || cs.fileTransfer.lastProgressUIAt.IsZero() || now.Sub(cs.fileTransfer.lastProgressUIAt) >= 80*time.Millisecond {
		cs.fileTransfer.lastProgressUIAt = now
		return true
	}
	return false
}

func (cs *controllerSession) markFileTransferCompleted(direction, fileID, name, savedPath string, size int64) {
	if cs == nil {
		return
	}
	cs.fileTransfer.mu.Lock()
	if fileID != "" {
		if cs.fileTransfer.completedIDs == nil {
			cs.fileTransfer.completedIDs = make(map[string]bool)
		}
		cs.fileTransfer.completedIDs[fileID] = true
	}
	if name == "" {
		name = cs.fileTransfer.name
	}
	if size <= 0 && cs.fileTransfer.total > 0 {
		size = cs.fileTransfer.total
	}
	cs.fileTransfer.mu.Unlock()

	var detail string
	switch direction {
	case "send":
		if savedPath != "" {
			detail = fmt.Sprintf(tr("Saved on remote device: %s"), savedPath)
		} else {
			detail = tr("Saved on remote device")
		}
	case "receive":
		if savedPath != "" {
			detail = fmt.Sprintf(tr("Saved locally: %s"), savedPath)
		} else {
			detail = tr("Saved locally")
		}
	}
	cs.updateFileTransfer(direction, fileID, name, detail, size, size, false, badgeSuccess, 8*time.Second)
}

func (cs *controllerSession) isFileTransferCompleted(fileID string) bool {
	if cs == nil || fileID == "" {
		return false
	}
	cs.fileTransfer.mu.Lock()
	defer cs.fileTransfer.mu.Unlock()
	return cs.fileTransfer.completedIDs[fileID]
}

func (cs *controllerSession) failActiveFileTransfer(detail string) {
	if cs == nil {
		return
	}
	cs.fileTransfer.mu.Lock()
	dir := cs.fileTransfer.direction
	fileID := cs.fileTransfer.fileID
	name := cs.fileTransfer.name
	if dir == "" {
		dir = "send"
	}
	if name == "" {
		name = tr("File transfer")
	}
	cs.fileTransfer.mu.Unlock()
	cs.updateFileTransfer(dir, fileID, name, detail, 0, 0, false, badgeDanger, 0)
}

func (cs *controllerSession) dismissFileTransferCard() {
	if cs == nil {
		return
	}
	cs.fileTransfer.mu.Lock()
	cs.fileTransfer.seq++
	cs.fileTransfer.visible = false
	cs.fileTransfer.actionLabel = ""
	cs.fileTransfer.onAction = nil
	cs.fileTransfer.mu.Unlock()
	cs.fileTransferVisible.Store(false)
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) triggerFileTransferCardAction() {
	if cs == nil {
		return
	}
	cs.fileTransfer.mu.Lock()
	fn := cs.fileTransfer.onAction
	cs.fileTransfer.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (cs *controllerSession) fileTransferSeq() uint64 {
	if cs == nil {
		return 0
	}
	cs.fileTransfer.mu.Lock()
	seq := cs.fileTransfer.seq
	cs.fileTransfer.mu.Unlock()
	return seq
}

func (cs *controllerSession) fileTransferSnapshot() fileTransferSnapshot {
	if cs == nil {
		return fileTransferSnapshot{}
	}
	cs.fileTransfer.mu.Lock()
	defer cs.fileTransfer.mu.Unlock()
	return fileTransferSnapshot{
		visible:     cs.fileTransfer.visible,
		active:      cs.fileTransfer.active,
		direction:   cs.fileTransfer.direction,
		fileID:      cs.fileTransfer.fileID,
		name:        cs.fileTransfer.name,
		detail:      cs.fileTransfer.detail,
		sent:        cs.fileTransfer.sent,
		total:       cs.fileTransfer.total,
		tone:        cs.fileTransfer.tone,
		actionLabel: cs.fileTransfer.actionLabel,
		hasAction:   cs.fileTransfer.onAction != nil && strings.TrimSpace(cs.fileTransfer.actionLabel) != "",
		seq:         cs.fileTransfer.seq,
	}
}

func formatTransferBytes(n int64) string {
	if n < 0 {
		return "0 B"
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func formatTransferProgress(sent, total int64) string {
	if total < 0 {
		return tr("Preparing file…")
	}
	if total == 0 {
		return "0 B / 0 B · 100%"
	}
	clamped := sent
	if clamped < 0 {
		clamped = 0
	}
	if clamped > total {
		clamped = total
	}
	pct := int(float64(clamped) * 100 / float64(total))
	return fmt.Sprintf("%s / %s · %d%%", formatTransferBytes(clamped), formatTransferBytes(total), pct)
}

func localizeFileTransferError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, filetransfer.ErrInsufficientDiskSpace) {
		return tr("Insufficient disk space for file transfer.")
	}
	if errors.Is(err, filetransfer.ErrResumeConflict) {
		return tr("Another transfer for this file is already active.")
	}
	msg := strings.TrimSpace(err.Error())
	switch msg {
	case "only regular files can be sent":
		return tr("Only regular files can be sent (folders and macOS app packages are not supported yet).")
	case "file exceeds 2 GiB":
		return tr("File exceeds the 2 GiB transfer limit.")
	case "file transfer canceled":
		return tr("File transfer canceled.")
	default:
		if strings.HasPrefix(msg, "file exceeds ") && strings.HasSuffix(msg, " limit") {
			limitStr := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(msg, "file exceeds "), " limit"))
			if limitStr != "" {
				return fmt.Sprintf(tr("File exceeds the %s transfer limit."), limitStr)
			}
		}
		return msg
	}
}

func fileTransferTitle(snap fileTransferSnapshot) string {
	name := strings.TrimSpace(snap.name)
	if name == "" {
		name = tr("File transfer")
	} else {
		name = filepath.Base(name)
	}
	switch {
	case snap.tone == badgeDanger:
		return fmt.Sprintf(tr("Transfer failed · %s"), name)
	case snap.direction == "receive" && snap.active:
		return fmt.Sprintf(tr("Receiving · %s"), name)
	case snap.direction == "receive":
		return fmt.Sprintf(tr("Received · %s"), name)
	case snap.active:
		return fmt.Sprintf(tr("Sending · %s"), name)
	default:
		return fmt.Sprintf(tr("Sent · %s"), name)
	}
}

// renderFileTransferCard displays non-focus-stealing file transfer progress, completion paths,
// and persistent errors inside the remote desktop session window.
func (cs *controllerSession) renderFileTransferCard(c *ui.Context, p palette) {
	snap := cs.fileTransferSnapshot()
	if !snap.visible {
		return
	}
	_, fg, border := badgeColors(p, snap.tone)
	cardBorder := border
	if snap.tone == badgeNeutral {
		cardBorder = p.Border
	}
	bottomOffset := float32(18)
	if strings.TrimSpace(cs.sessionToastText) != "" {
		bottomOffset = 62
	}
	title := fileTransferTitle(snap)
	detailColor := p.TextMuted
	if snap.tone == badgeDanger {
		detailColor = fg
	}

	card := ui.Column(c).
		Absolute().
		Bottom(bottomOffset).
		Right(18).
		Width(360).
		MaxWidthPercent(92).
		Background(p.CardBG).
		Border(1, cardBorder).
		Radius(12).
		Padding(12, 14).
		Gap(8).
		Shadow(0, 10, 28, 0, ui.RGBA(0, 0, 0, 0.45))
	motion.ApplyModalTransition(card, "12t-file-transfer-card", reduceMotion12T(c)).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(8).Height(8).Radius(4).Background(fg).Shrink(0)
				ui.Text(c, title).FontSize(12.5).FontWeight(650).TextColor(p.Text).Grow(1).Shrink(1).MinWidth(0).SingleLine().TruncateMiddle()
				sessionToolButton(c, p, "Dismiss", false, false, false, cs.dismissFileTransferCard).Height(22)
			})
			if snap.active {
				frac := -1.0
				if snap.total > 0 {
					frac = float64(snap.sent) / float64(snap.total)
					if frac < 0 {
						frac = 0
					} else if frac > 1 {
						frac = 1
					}
				}
				ui.Progress(c, frac).WidthPercent(100).Height(5).Label(title)
			}
			if strings.TrimSpace(snap.detail) != "" {
				ui.Text(c, snap.detail).FontSize(12).LineHeight(1.35).TextColor(detailColor)
			}
			if snap.hasAction {
				ui.Row(c).WidthPercent(100).Justify(ui.End).Children(func() {
					sessionToolButton(c, p, snap.actionLabel, true, false, false, cs.triggerFileTransferCardAction).Height(26)
				})
			}
		})
}
