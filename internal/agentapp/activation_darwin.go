//go:build darwin && cgo

package agentapp

// configureAgentBackgroundPolicy is intentionally a no-op on macOS (L-209).
//
// DeskPeer.app ships as a unified binary whose Info.plist already declares
// LSUIElement=true (preventing Dock tiles or bounce storms for --agent).
// Headless DeskPeer --agent processes MUST NEVER initialize AppKit's
// shared NSApplication singleton or call the Process Manager transform API:
// doing so checks the --agent process into launchservicesd as an un-signalled
// ASN for top.syngnat.deskpeer without an AppKit/AppleEvent run loop. Whenever the GUI
// is closed or restarting after an update, any subsequent LaunchServices open
// (`open /Applications/DeskPeer.app`, Finder, Spotlight, or Dock click) then
// attempts to deliver 'aevt'/'rapp' to --agent, fails with -600 (procNotFound),
// and permanently blocks launching DeskPeer ("The application DeskPeer can no
// longer be opened").
//
// All host-agent macOS capabilities (CoreGraphics, ScreenCaptureKit,
// VideoToolbox, Accessibility, NSPasteboard, NSCursor.currentSystemCursor, and
// CGSCopyRegisteredCursorImages) operate cleanly without initializing
// NSApplication and leave the process completely invisible to LaunchServices.
func configureAgentBackgroundPolicy() {}
