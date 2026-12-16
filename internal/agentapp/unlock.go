package agentapp

import (
	"strings"

	"syngnat.top/deskpeer/internal/hostsession"
)

func shouldAttemptAutoUnlock(policy hostsession.Policy, trusted bool, controllerID string) bool {
	return policy.AutoUnlock && trusted && strings.TrimSpace(controllerID) != "" && !strings.HasPrefix(controllerID, "guest-")
}
