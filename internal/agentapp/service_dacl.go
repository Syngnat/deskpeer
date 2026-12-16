package agentapp

import (
	"log/slog"

	"syngnat.top/deskpeer/internal/winlock"
)

var (
	agentIsRunningAsSystemFn      = winlock.IsRunningAsSystem
	healServiceDataDirForSystemFn = winlock.HealSharedServiceDataDirForCurrentService
)

// healServiceDataDirIfSystem repairs C:\ProgramData\DeskPeer and its shared
// service-agent.json / service-session.json DACLs whenever deskpeer-agent runs
// as NT AUTHORITY\SYSTEM (under DeskPeerService). Running this at startup
// (before share-only mode or instance-lock checks) and after persisting a
// rotated service-session.json guarantees that even if an older in-memory
// deskpeer-service.exe binary has not yet restarted after an in-app update,
// the newly launched deskpeer-agent.exe heals broken owner DACLs immediately so
// the desktop app can write fresh credentials and complete service handoff.
func healServiceDataDirIfSystem(logger *slog.Logger) {
	if !agentIsRunningAsSystemFn() {
		return
	}
	healServiceDataDirForSystemFn(logger)
}
