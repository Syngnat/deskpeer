package main

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentAttachMenuSupportsBothControllerAndHostFilesAcrossThemes(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	presets := []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: "12t"},
		{name: "Minimal", preset: PresetIDMinimal},
	}

	for _, preset := range presets {
		t.Run(preset.name, func(t *testing.T) {
			a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
			a.accountPrefs.ThemePreset = preset.preset
			cs := &controllerSession{
				app:                    a,
				targetName:             "Windows-PC",
				agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
				heldKeys:               make(map[heldKey]bool),
				suppressedShortcutKeys: make(map[uint32]bool),
				done:                   make(chan struct{}),
			}
			cs.mediaConnected.Store(true)
			a.session = cs

			var (
				mu   sync.Mutex
				sent []protocol.AgentMessage
			)
			cs.agent.sendFn = func(msg protocol.AgentMessage) error {
				mu.Lock()
				sent = append(sent, msg)
				mu.Unlock()
				return nil
			}
			var localPickerCalled atomic.Bool
			cs.agent.pickAttachmentsFn = func() ([]string, error) {
				localPickerCalled.Store(true)
				return nil, nil
			}

			catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type: protocol.AgentMsgCatalog,
				Catalog: &protocol.AgentCatalog{
					DefaultAgentID: "codex",
					DefaultCwd:     `D:\Work\deskpeer`,
					AllowedRoots:   []string{`D:\Work\deskpeer`},
					Agents: []protocol.AgentDescriptor{{
						ID:             "codex",
						Name:           "OpenAI Codex CLI",
						Available:      true,
						SupportsStream: true,
						SupportsPty:    true,
						Modes:          []string{"ask", "approve-for-me", "full-access"},
						DefaultMode:    "ask",
					}},
				},
			})
			cs.handleAgentMessage(catWire)
			drain()

			tt := ui.NewTester(a.sessionView, 1280, 820)
			tt.Frame()

			// 1. Clicking Attach opens popover menu with both Controller (Local) & Host (Remote PC) choices.
			if err := tt.Click("Attach"); err != nil {
				t.Fatalf("%s: Attach button not clickable: %v; texts=%v", preset.name, err, tt.Texts())
			}
			tt.Frame()
			if !tt.HasText("Local files (This device)") || !tt.HasText("Remote PC files (Host)") {
				t.Fatalf("%s: expected both Local and Remote attach choices in popover; texts=%v", preset.name, tt.Texts())
			}

			// 2. Choosing Local invokes the local OS file picker.
			if err := tt.ChooseMenuItem("Local files (This device)"); err != nil {
				t.Fatalf("%s: failed choosing Local files option: %v", preset.name, err)
			}
			deadline := time.Now().Add(2 * time.Second)
			for !localPickerCalled.Load() && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if !localPickerCalled.Load() {
				t.Fatalf("%s: expected pickAttachmentsFn to be invoked for local files", preset.name)
			}

			// 3. Re-open Attach menu and choose Remote PC files -> sends AgentMsgHostBrowse and opens modal.
			tt.Frame()
			if err := tt.Click("Attach"); err != nil {
				t.Fatalf("%s: Attach button not clickable on second open: %v", preset.name, err)
			}
			tt.Frame()
			if err := tt.ChooseMenuItem("Remote PC files (Host)"); err != nil {
				t.Fatalf("%s: failed choosing Remote PC files option: %v", preset.name, err)
			}
			drain()
			tt.Frame()

			mu.Lock()
			var browseReq protocol.AgentMessage
			for _, m := range sent {
				if m.Type == protocol.AgentMsgHostBrowse {
					browseReq = m
				}
			}
			sent = nil
			mu.Unlock()
			if browseReq.Type != protocol.AgentMsgHostBrowse || browseReq.RequestID == "" {
				t.Fatalf("%s: expected AgentMsgHostBrowse to be sent", preset.name)
			}

			// 4. Host responds with roots + folder + file entries.
			browseRespWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:       protocol.AgentMsgHostBrowseResult,
				RequestID:  browseReq.RequestID,
				Cwd:        `D:\Work\deskpeer`,
				Path:       `D:\Work\deskpeer`,
				ParentPath: `D:\Work`,
				HostRoots: []protocol.AgentHostRoot{
					{ID: "workspace", Label: "Workspace", Path: `D:\Work\deskpeer`, Kind: "workspace"},
					{ID: "desktop", Label: "Desktop", Path: `C:\Users\me\Desktop`, Kind: "quick"},
					{ID: "all_disks", Label: "All Disks", Path: "", Kind: "all"},
				},
				HostEntries: []protocol.AgentHostEntry{
					{Name: "screenshots", Path: `D:\Work\deskpeer\screenshots`, IsDir: true},
					{Name: "crash.log", Path: `D:\Work\deskpeer\crash.log`, IsDir: false, Size: 4096},
				},
			})
			cs.handleAgentMessage(browseRespWire)
			drain()
			tt.Frame()

			if !tt.HasText("Remote PC Files (Host)") || !tt.HasText("crash.log") || !tt.HasText("Desktop") {
				t.Fatalf("%s: expected host file modal entries and roots; texts=%v", preset.name, tt.Texts())
			}

			// 5. Click remote file -> sends AgentMsgAttachHostFile.
			if err := tt.Click("crash.log"); err != nil {
				t.Fatalf("%s: failed clicking remote file entry crash.log: %v", preset.name, err)
			}
			drain()
			tt.Frame()

			mu.Lock()
			var attachReq protocol.AgentMessage
			for _, m := range sent {
				if m.Type == protocol.AgentMsgAttachHostFile {
					attachReq = m
				}
			}
			mu.Unlock()
			if attachReq.Type != protocol.AgentMsgAttachHostFile || attachReq.Path != `D:\Work\deskpeer\crash.log` || attachReq.UploadID == "" {
				t.Fatalf("%s: expected attach_host_file for crash.log, got %+v", preset.name, attachReq)
			}

			// 6. Host replies with upload_ack -> pending attachment is Ready and modal shows Attached.
			ackWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:     protocol.AgentMsgUploadAck,
				UploadID: attachReq.UploadID,
				Attachment: &protocol.AgentAttachment{
					ID:      attachReq.UploadID,
					Name:    "crash.log",
					Size:    4096,
					RelPath: "crash.log",
				},
			})
			cs.handleAgentMessage(ackWire)
			drain()
			tt.Frame()

			st := cs.agentSnapshot()
			if len(st.PendingAttachments) != 1 || !st.PendingAttachments[0].Ready || st.PendingAttachments[0].Name != "crash.log" {
				t.Fatalf("%s: expected ready pending attachment for crash.log, got %+v", preset.name, st.PendingAttachments)
			}
			if !tt.HasText("Attached") {
				t.Fatalf("%s: expected Attached state in host file modal; texts=%v", preset.name, tt.Texts())
			}

			// 7. Old-host invalid_message error shows friendly upgrade hint inside modal.
			cs.browseAgentHostFiles(`C:\Users\me\Desktop`, false)
			mu.Lock()
			var secondReqID string
			for _, m := range sent {
				if m.Type == protocol.AgentMsgHostBrowse {
					secondReqID = m.RequestID
				}
			}
			mu.Unlock()
			oldHostErrWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:      protocol.AgentMsgError,
				RequestID: secondReqID,
				ErrorCode: "invalid_message",
				Error:     `unknown agent message type "host_browse"`,
			})
			cs.handleAgentMessage(oldHostErrWire)
			drain()
			tt.Frame()

			if !tt.HasText("The remote host needs a newer version of DeskPeer to browse and attach remote files directly.") {
				t.Fatalf("%s: expected friendly old-host upgrade hint; texts=%v", preset.name, tt.Texts())
			}
		})
	}
}
