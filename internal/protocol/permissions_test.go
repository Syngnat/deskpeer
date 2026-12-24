package protocol

import (
	"encoding/json"
	"testing"
)

func TestPermissionsDefaultsAndNormalization(t *testing.T) {
	all := AllPermissions()
	if !all.Screen || !all.Mouse || !all.Keyboard || !all.Clipboard || all.ClipboardFiles || !all.Files || !all.AudioSystem || !all.AudioMic || !all.Terminal || !all.PortForward {
		t.Fatalf("unexpected AllPermissions defaults (ClipboardFiles must be false by default): %#v", all)
	}

	attended := DefaultAttendedPermissions()
	if !attended.Screen || !attended.Mouse || !attended.Keyboard || !attended.Clipboard || attended.ClipboardFiles || !attended.Files || !attended.AudioSystem || attended.AudioMic || !attended.Terminal || attended.PortForward {
		t.Fatalf("unexpected attended defaults (ClipboardFiles and PortForward must be false by default): %#v", attended)
	}

	viewOnly := Permissions{Mouse: false, Keyboard: false}.Normalized()
	if !viewOnly.Screen || viewOnly.Mouse || viewOnly.Keyboard {
		t.Fatalf("unexpected normalized permissions: %#v", viewOnly)
	}

	if got := (Permissions{}).OrAllWhenEmpty(); got != AllPermissions() {
		t.Fatalf("empty permissions = %#v, want all", got)
	}

	// Explicit opt-in ClipboardFiles must still round-trip on the wire (L-012 compatibility).
	explicit := Permissions{Screen: true, Clipboard: true, ClipboardFiles: true, Files: true}
	raw, err := json.Marshal(explicit)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Permissions
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.ClipboardFiles {
		t.Fatalf("explicit ClipboardFiles=true did not survive JSON round-trip: %s", raw)
	}

	shellPerms := ShellOnlyPermissions()
	if !shellPerms.Clipboard || !shellPerms.Terminal {
		t.Fatalf("ShellOnlyPermissions must enable Clipboard and Terminal: %#v", shellPerms)
	}
	if shellPerms.Screen || shellPerms.Mouse || shellPerms.Keyboard || shellPerms.ClipboardFiles || shellPerms.Files || shellPerms.AudioSystem || shellPerms.AudioMic || shellPerms.AgentCLI {
		t.Fatalf("ShellOnlyPermissions leaked extra capabilities: %#v", shellPerms)
	}

	filesPerms := FilesOnlyPermissions()
	if !filesPerms.Files {
		t.Fatalf("FilesOnlyPermissions must enable Files: %#v", filesPerms)
	}
	if filesPerms.Screen || filesPerms.Mouse || filesPerms.Keyboard || filesPerms.Clipboard || filesPerms.ClipboardFiles || filesPerms.AudioSystem || filesPerms.AudioMic || filesPerms.Terminal || filesPerms.AgentCLI {
		t.Fatalf("FilesOnlyPermissions leaked extra capabilities: %#v", filesPerms)
	}
	if NormalizeSessionKind(" FILES ") != SessionKindFiles {
		t.Fatalf("NormalizeSessionKind(FILES) = %q, want %q", NormalizeSessionKind(" FILES "), SessionKindFiles)
	}

	pfPerms := PortForwardOnlyPermissions()
	if !pfPerms.PortForward {
		t.Fatalf("PortForwardOnlyPermissions must enable PortForward: %#v", pfPerms)
	}
	if pfPerms.Screen || pfPerms.Mouse || pfPerms.Keyboard || pfPerms.Clipboard || pfPerms.ClipboardFiles || pfPerms.Files || pfPerms.AudioSystem || pfPerms.AudioMic || pfPerms.Terminal || pfPerms.AgentCLI {
		t.Fatalf("PortForwardOnlyPermissions leaked extra capabilities: %#v", pfPerms)
	}
	if NormalizeSessionKind(" PORT_FORWARD ") != SessionKindPortForward {
		t.Fatalf("NormalizeSessionKind(PORT_FORWARD) = %q, want %q", NormalizeSessionKind(" PORT_FORWARD "), SessionKindPortForward)
	}
}
