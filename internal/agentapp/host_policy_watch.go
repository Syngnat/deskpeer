package agentapp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/hostsession"
)

func (a *agent) refreshPortForwardPolicy() {
	if a == nil {
		return
	}
	for _, session := range a.allLiveSessionsSnapshot() {
		session.refreshPortForwardPolicy()
	}
}

func (a *agent) watchHostPolicy(ctx context.Context) {
	if a == nil || ctx == nil {
		return
	}
	path := strings.TrimSpace(a.effectiveHostPolicyPath())
	if path == "" {
		return
	}
	var lastFingerprint string
	check := func() {
		policy, err := hostsession.LoadPolicy(path)
		fingerprint := hostPolicyWatchFingerprint(policy, err)
		if fingerprint == lastFingerprint {
			return
		}
		lastFingerprint = fingerprint
		a.refreshPortForwardPolicy()
	}
	check()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}

func hostPolicyWatchFingerprint(policy hostsession.Policy, err error) string {
	if err != nil {
		return "error:" + err.Error()
	}
	return fmt.Sprintf(
		"v=%d;privacy=%t;auto_unlock=%t;auto_lock=%t;shell=%s;pf=%t;pf_loopback=%t",
		policy.Version,
		policy.PrivacyCurtain,
		policy.AutoUnlock,
		policy.AutoLockOnDisconnect,
		policy.DefaultShell,
		policy.EffectivePortForwardEnabled(),
		policy.PortForwardLoopbackOnly,
	)
}
