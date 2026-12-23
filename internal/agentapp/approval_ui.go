package agentapp

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

type uiApprovalPrompter struct {
	statePath   string
	commandPath string
	fileMu      sync.Mutex
}

func newApprovalPrompter() consent.Prompter {
	if truthy(os.Getenv("DESKPEER_AUTO_APPROVE_ATTENDED")) {
		return consent.New()
	}
	statePath := strings.TrimSpace(os.Getenv("DESKPEER_HOST_APPROVAL_PATH"))
	commandPath := strings.TrimSpace(os.Getenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH"))
	if statePath != "" && commandPath != "" {
		return &uiApprovalPrompter{statePath: statePath, commandPath: commandPath}
	}
	if isHeadlessAgentMode() {
		return nil
	}
	return consent.New()
}

func (p *uiApprovalPrompter) Ask(ctx context.Context, request consent.Request) (consent.Decision, error) {
	if p == nil || p.statePath == "" || p.commandPath == "" {
		return consent.Decision{}, consent.ErrDialogUnavailable
	}
	if err := ctx.Err(); err != nil {
		return consent.Decision{}, err
	}
	p.fileMu.Lock()
	_ = hostsession.ClearApprovalCommand(p.commandPath)
	now := time.Now()
	sessionKind := protocol.NormalizeSessionKind(request.SessionKind)
	reqPerms := request.NormalizedPermissions()
	if sessionKind == protocol.SessionKindShell {
		reqPerms = protocol.ShellOnlyPermissions()
	} else if sessionKind == protocol.SessionKindFiles {
		reqPerms = protocol.FilesOnlyPermissions()
	} else if sessionKind == protocol.SessionKindPortForward {
		reqPerms = protocol.PortForwardOnlyPermissions()
	}
	state := hostsession.ApprovalState{
		SessionID:             strings.TrimSpace(request.SessionID),
		SessionKind:           sessionKind,
		ControllerID:          strings.TrimSpace(request.ControllerID),
		ControllerName:        strings.TrimSpace(request.ControllerName),
		ControllerOS:          strings.TrimSpace(request.ControllerOS),
		ControllerEmail:       strings.TrimSpace(request.ControllerEmail),
		ControllerFingerprint: strings.TrimSpace(request.ControllerFingerprint),
		TransportHint:         strings.TrimSpace(request.TransportHint),
		TargetID:              strings.TrimSpace(request.TargetID),
		Permissions:           reqPerms,
		RequestedAt:           now.Unix(),
		ExpiresAt:             0,
	}
	err := hostsession.SaveApproval(p.statePath, state)
	p.fileMu.Unlock()
	if err != nil {
		return consent.Decision{}, err
	}
	defer func() {
		p.fileMu.Lock()
		_ = hostsession.ClearApprovalIfMatch(p.statePath, state.SessionID)
		p.fileMu.Unlock()
	}()

	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return consent.Decision{}, ctx.Err()
		case <-ticker.C:
			command, err := hostsession.LoadApprovalCommand(p.commandPath)
			if err != nil {
				continue
			}
			_ = hostsession.ClearApprovalCommand(p.commandPath)
			if command.SessionID != state.SessionID {
				continue
			}
			switch command.Action {
			case hostsession.ActionAllow:
				if request.IsAgentCLI() {
					if command.Permissions.Screen && !command.Permissions.AgentCLI {
						return consent.Decision{Allowed: false}, nil
					}
					return consent.Decision{
						Allowed:         true,
						Permissions:     protocol.AgentOnlyPermissions(),
						TrustController: false,
					}, nil
				}
				if sessionKind == protocol.SessionKindShell {
					if command.Permissions.Screen && !command.Permissions.Terminal {
						return consent.Decision{Allowed: false}, nil
					}
					return consent.Decision{
						Allowed:         true,
						Permissions:     protocol.ShellOnlyPermissions(),
						TrustController: false,
					}, nil
				}
				if sessionKind == protocol.SessionKindFiles {
					if command.Permissions.Screen && !command.Permissions.Files {
						return consent.Decision{Allowed: false}, nil
					}
					return consent.Decision{
						Allowed:         true,
						Permissions:     protocol.FilesOnlyPermissions(),
						TrustController: false,
					}, nil
				}
				if sessionKind == protocol.SessionKindPortForward {
					if command.Permissions.Screen && !command.Permissions.PortForward {
						return consent.Decision{Allowed: false}, nil
					}
					return consent.Decision{
						Allowed:         true,
						Permissions:     protocol.PortForwardOnlyPermissions(),
						TrustController: false,
					}, nil
				}
				return consent.Decision{
					Allowed:         true,
					Permissions:     command.Permissions.OrAllWhenEmpty(),
					TrustController: command.TrustController,
				}, nil
			case hostsession.ActionReject:
				return consent.Decision{Allowed: false}, nil
			default:
				return consent.Decision{}, fmt.Errorf("unexpected host approval action %q", command.Action)
			}
		}
	}
}

func truthy(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
