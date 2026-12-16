package agentapp

import (
	"context"
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/guestcode"
)

const (
	guestCodeDefaultMinutes = 8
	guestCodePollInterval   = 1 * time.Second
)

func (a *agent) guestCodePathOrDefault() string {
	if a != nil && strings.TrimSpace(a.guestCodePath) != "" {
		return a.guestCodePath
	}
	return guestcode.Path()
}

func (a *agent) currentGuestPolicy() guestcode.SharePolicy {
	p, err := guestcode.LoadPolicy(guestcode.PolicyPathFor(a.guestCodePathOrDefault()))
	if err != nil {
		return guestcode.DefaultSharePolicy()
	}
	return p
}

func (a *agent) isGuestCodeLocked() bool {
	if a == nil {
		return false
	}
	a.guestCodeMu.Lock()
	defer a.guestCodeMu.Unlock()
	st, err := guestcode.Load(a.guestCodePathOrDefault())
	if err != nil {
		return false
	}
	return st.Locked
}

func (a *agent) markGuestCodeLockedIfNeeded() {
	if a == nil {
		return
	}
	pol := a.currentGuestPolicy()
	if !pol.LockOnJoin && !pol.SingleUse {
		return
	}
	codePath := a.guestCodePathOrDefault()
	a.guestCodeMu.Lock()
	defer a.guestCodeMu.Unlock()
	st, err := guestcode.Load(codePath)
	if err != nil || st.Locked {
		return
	}
	st.Locked = true
	reason := "访客已接入，已开启接入后锁定"
	if pol.SingleUse {
		reason = "访客单次码已使用并锁定"
	}
	guestcode.AppendAuditEvent(&st, "lock", reason)
	if err := guestcode.Save(codePath, st); err != nil && a.log != nil {
		a.log.Warn("save locked guest code state", "err", err)
	}
}

func guestCodeAutoInterval(pol guestcode.SharePolicy) time.Duration {
	mins := pol.AutoRotateMinutes
	if mins < 1 {
		mins = guestCodeDefaultMinutes
	} else if mins > 30 {
		mins = 30
	}
	return time.Duration(mins) * time.Minute
}

func (a *agent) runGuestCodeLoop(ctx context.Context, deviceID string, create func(context.Context) (client.GuestCode, error), triggers ...<-chan struct{}) {
	codePath := a.guestCodePathOrDefault()
	rotatePath := guestcode.RotateRequestPathFor(codePath)
	var auditLog []guestcode.AuditEvent
	initialized := false
	onlineCheck := func() bool {
		return a == nil || a.signalConn() != nil
	}
	refresh := func(reason string) {
		if !onlineCheck() {
			return
		}
		codeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		result, err := create(codeCtx)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				a.log.Warn("create guest code", "err", err)
			}
			return
		}
		targetID := result.Target.ID
		if targetID == "" {
			targetID = a.localDeviceID()
		}
		if targetID == "" {
			targetID = deviceID
		}
		a.guestCodeMu.Lock()
		state := guestcode.State{
			Code:           result.Code,
			DeviceCode:     result.Target.DeviceCode,
			ExpiresAt:      result.ExpiresAt,
			TargetID:       targetID,
			TargetName:     deviceName(),
			TargetPlatform: runtime.GOOS,
			UpdatedAt:      time.Now().UTC().Unix(),
			Locked:         false,
			AuditEvents:    append([]guestcode.AuditEvent(nil), auditLog...),
		}
		if reason == "" {
			reason = "轮转 9 位临时访客码"
		}
		guestcode.AppendAuditEvent(&state, "rotate", reason)
		auditLog = state.AuditEvents
		if err := guestcode.Save(codePath, state); err != nil {
			a.log.Warn("save guest code", "err", err)
		} else {
			initialized = true
		}
		a.guestCodeMu.Unlock()
	}
	var trigger <-chan struct{}
	if len(triggers) > 0 {
		trigger = triggers[0]
	}
	if onlineCheck() {
		refresh("初始化 9 位访客共享码")
	}
	interval := guestCodeAutoInterval(a.currentGuestPolicy())
	rotateTimer := time.NewTimer(interval)
	defer rotateTimer.Stop()
	poll := time.NewTicker(guestCodePollInterval)
	defer poll.Stop()
	resetTimer := func() {
		if !rotateTimer.Stop() {
			select {
			case <-rotateTimer.C:
			default:
			}
		}
		rotateTimer.Reset(guestCodeAutoInterval(a.currentGuestPolicy()))
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-trigger:
			reason := "信令重连刷新访客码"
			if !initialized {
				reason = "初始化 9 位访客共享码"
			}
			refresh(reason)
			resetTimer()
		case <-rotateTimer.C:
			refresh("定时自动轮转新码")
			resetTimer()
		case <-poll.C:
			if guestcode.ConsumeRotateRequest(rotatePath) {
				refresh("手动立即轮转新码")
				resetTimer()
			}
		}
	}
}
