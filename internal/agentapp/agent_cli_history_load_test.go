package agentapp

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

func TestAgentSessionHistoryLoadOwnerAndGuestIsolation(t *testing.T) {
	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	proj := filepath.Join(allowedRoot, "deskpeer")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatalf("mkdir proj: %v", err)
	}
	policyPath := filepath.Join(home, "agent-cli-policy.json")
	historyPath := filepath.Join(home, "agent-cli-sessions.json")

	policy := agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       []string{allowedRoot},
	}
	if err := agentcli.SavePolicy(policyPath, policy); err != nil {
		t.Fatalf("SavePolicy: %v", err)
	}

	convID := "b659fc32-debe-49d6-8224-c9370d6d9068"
	logFile := filepath.Join(home, ".gemini", "antigravity", "brain", convID, ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(logFile), 0o755); err != nil {
		t.Fatalf("mkdir brain log: %v", err)
	}
	transcript := strings.Join([]string{
		`{"type":"USER_INPUT","source":"USER_EXPLICIT","content":"<USER_REQUEST>\nPull code and install deskpeer\n</USER_REQUEST>"}`,
		`{"type":"PLANNER_RESPONSE","source":"MODEL","model":"gemini-4","content":"DeskPeer has been installed."}`,
	}, "\n") + "\n"
	if err := os.WriteFile(logFile, []byte(transcript), 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}

	mockBin := filepath.Join(home, "mock-agy")
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatalf("write mock bin: %v", err)
	}

	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("identity.Generate: %v", err)
	}
	ag := &agent{
		identity:         id,
		gate:             unattended.NewGate(),
		prompter:         escalatePrompter{},
		pending:          make(map[string]*pendingApproval),
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  home,
		log:              slog.New(slog.NewTextHandler(io.Discard, nil)),
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID:             agentcli.KindAgy,
				Name:           "Antigravity CLI",
				Kind:           agentcli.KindAgy,
				BinaryPath:     mockBin,
				Version:        "1.5.26",
				Available:      true,
				Enabled:        true,
				SupportsStream: true,
				SupportsPTY:    true,
			}}
		},
	}

	t.Run("trusted_owner_loads_restored_messages", func(t *testing.T) {
		_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
		defer cleanup()

		_ = recvAgentWire(t, ch) // initial catalog
		sendAgentWire(t, dc, protocol.AgentMessage{
			Type:           protocol.AgentMsgHistoryLoad,
			RequestID:      "req-load-1",
			AgentID:        agentcli.KindAgy,
			Cwd:            proj,
			ConversationID: convID,
			Limit:          40,
		})
		reply := recvAgentWire(t, ch)
		if reply.Type != protocol.AgentMsgHistoryMessages {
			t.Fatalf("expected history_messages, got %+v", reply)
		}
		if reply.RequestID != "req-load-1" || reply.ConversationID != convID {
			t.Fatalf("unexpected header: %+v", reply)
		}
		if len(reply.Messages) != 2 {
			t.Fatalf("expected 2 restored messages, got %d: %+v", len(reply.Messages), reply.Messages)
		}
		if reply.Messages[0].Role != "user" || reply.Messages[0].Text != "Pull code and install deskpeer" {
			t.Fatalf("unexpected user message: %+v", reply.Messages[0])
		}
		if reply.Messages[1].Role != "assistant" || reply.Messages[1].Text != "DeskPeer has been installed." {
			t.Fatalf("unexpected assistant message: %+v", reply.Messages[1])
		}
	})

	t.Run("external_guest_cannot_read_owner_transcript", func(t *testing.T) {
		_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "guest-1234", false)
		defer cleanup()

		_ = recvAgentWire(t, ch) // initial catalog
		sendAgentWire(t, dc, protocol.AgentMessage{
			Type:           protocol.AgentMsgHistoryLoad,
			RequestID:      "req-guest-load",
			AgentID:        agentcli.KindAgy,
			Cwd:            proj,
			ConversationID: convID,
		})
		reply := recvAgentWire(t, ch)
		if reply.Type != protocol.AgentMsgError || reply.ErrorCode != "conversation_not_allowed" {
			t.Fatalf("expected conversation_not_allowed for external guest, got %+v", reply)
		}
	})

	t.Run("framing_trims_oversized_history_messages_keeping_latest", func(t *testing.T) {
		bigMsgs := make([]protocol.AgentHistoryMessage, 0, 20)
		for i := 0; i < 20; i++ {
			bigMsgs = append(bigMsgs, protocol.AgentHistoryMessage{
				Role: "assistant",
				Text: strings.Repeat("x", 5000),
			})
		}
		frames := splitAgentMessageToFit(protocol.AgentMessage{
			Type:           protocol.AgentMsgHistoryMessages,
			RequestID:      "req-big",
			AgentID:        agentcli.KindAgy,
			ConversationID: convID,
			Messages:       bigMsgs,
			TotalMessages:  len(bigMsgs),
		}, agentSafeFrameBytes)
		if len(frames) != 1 || len(frames[0]) > agentSafeFrameBytes {
			t.Fatalf("expected single bounded frame <= %d, got %d frames", agentSafeFrameBytes, len(frames))
		}
		decoded, err := protocol.UnmarshalAgentMessage(frames[0])
		if err != nil {
			t.Fatalf("unmarshal trimmed frame: %v", err)
		}
		if decoded.Type != protocol.AgentMsgHistoryMessages || !decoded.HasMore || len(decoded.Messages) == 0 || len(decoded.Messages) >= 20 {
			t.Fatalf("unexpected trimmed history_messages: type=%q hasMore=%v len=%d", decoded.Type, decoded.HasMore, len(decoded.Messages))
		}
	})
}
