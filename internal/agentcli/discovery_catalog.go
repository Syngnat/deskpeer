package agentcli

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

type discoveryCacheEntry struct {
	key       string
	fetchedAt time.Time
	agents    []DetectedAgent
}

type detectFlight struct {
	key  string
	gen  uint64
	done chan struct{}
	res  []DetectedAgent
}

var (
	discoveryCacheMu   sync.Mutex
	discoveryCache     discoveryCacheEntry
	discoveryCacheGen  uint64
	discoveryInFlight  map[string]*detectFlight
	detectWithPolicyFn = DetectWithPolicy
)

// ClearDetectionCache invalidates the cached agent detection result.
func ClearDetectionCache() {
	discoveryCacheMu.Lock()
	discoveryCacheGen++
	discoveryCache = discoveryCacheEntry{}
	discoveryInFlight = nil
	discoveryCacheMu.Unlock()
	ClearSearchDirsCache()
	ClearCapabilitiesCache()
	ClearModelsCache()
}

// InvalidateDetectCache invalidates the cached agent detection result so the
// next DetectCached call performs a fresh scan.
func InvalidateDetectCache() {
	ClearDetectionCache()
}

// Detect discovers built-in Agent CLIs using DefaultPolicy.
func Detect(ctx context.Context) []DetectedAgent {
	return DetectWithPolicy(ctx, DefaultPolicy())
}

// DetectCached returns a cached detection result when fresh and matching
// policy, coalesces concurrent in-flight scans for the same policy via
// singleflight, or runs a fresh scan when forceRefresh is true or expired.
func DetectCached(ctx context.Context, policy Policy, forceRefresh bool) []DetectedAgent {
	if ctx == nil {
		ctx = context.Background()
	}
	key := detectionCacheKey(policy)

	discoveryCacheMu.Lock()
	if forceRefresh {
		discoveryCacheGen++
		discoveryCache = discoveryCacheEntry{}
		if discoveryInFlight != nil {
			delete(discoveryInFlight, key)
		}
	} else if discoveryCache.key == key && time.Since(discoveryCache.fetchedAt) < discoveryCacheTTL && discoveryCache.agents != nil {
		out := cloneDetectedAgents(discoveryCache.agents)
		discoveryCacheMu.Unlock()
		return out
	}

	if existing := discoveryInFlight[key]; existing != nil {
		discoveryCacheMu.Unlock()
		select {
		case <-existing.done:
			return cloneDetectedAgents(existing.res)
		case <-ctx.Done():
			return nil
		}
	}
	if ctx.Err() != nil {
		discoveryCacheMu.Unlock()
		return nil
	}

	flight := &detectFlight{
		key:  key,
		gen:  discoveryCacheGen,
		done: make(chan struct{}),
	}
	if discoveryInFlight == nil {
		discoveryInFlight = make(map[string]*detectFlight)
	}
	discoveryInFlight[key] = flight
	scanFn := detectWithPolicyFn
	discoveryCacheMu.Unlock()

	// Run the shared scan with a detached bounded context so cancelling one
	// caller does not abort sibling waiters coalesced onto the same flight.
	scanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	go func() {
		defer cancel()
		agents := scanFn(scanCtx, policy)
		discoveryCacheMu.Lock()
		if discoveryInFlight != nil && discoveryInFlight[key] == flight {
			delete(discoveryInFlight, key)
		}
		flight.res = cloneDetectedAgents(agents)
		skipCache := false
		if winlock.IsRunningAsSystem() {
			if _, homeErr := winlock.ActiveConsoleUserHomeDir(); homeErr != nil {
				skipCache = true
			}
		}
		if !skipCache && discoveryCacheGen == flight.gen {
			discoveryCache = discoveryCacheEntry{
				key:       key,
				fetchedAt: time.Now(),
				agents:    cloneDetectedAgents(agents),
			}
		}
		close(flight.done)
		discoveryCacheMu.Unlock()
	}()

	select {
	case <-flight.done:
		return cloneDetectedAgents(flight.res)
	case <-ctx.Done():
		return nil
	}
}

// EnabledAvailableAgents filters detected agents down to those that are both
// enabled by policy and available on disk.
func EnabledAvailableAgents(detected []DetectedAgent) []DetectedAgent {
	out := make([]DetectedAgent, 0, len(detected))
	for _, a := range detected {
		if a.Enabled && a.Available && strings.TrimSpace(a.BinaryPath) != "" {
			out = append(out, a)
		}
	}
	return out
}

// ResolveEnabledAgent looks up agentID among enabled and available agents.
func ResolveEnabledAgent(detected []DetectedAgent, agentID string) (DetectedAgent, error) {
	needle := strings.ToLower(strings.TrimSpace(agentID))
	if needle == "" {
		return DetectedAgent{}, fmt.Errorf("%w: agent_id is required", ErrAgentNotAllowed)
	}
	for _, a := range detected {
		if strings.ToLower(strings.TrimSpace(a.ID)) == needle {
			if !a.Enabled {
				return DetectedAgent{}, fmt.Errorf("%w: %s is disabled", ErrAgentNotAllowed, a.ID)
			}
			if !a.Available || strings.TrimSpace(a.BinaryPath) == "" {
				return DetectedAgent{}, fmt.Errorf("%w: %s is not installed on this host", ErrAgentNotAllowed, a.ID)
			}
			return a, nil
		}
	}
	return DetectedAgent{}, fmt.Errorf("%w: unknown agent %q", ErrAgentNotAllowed, agentID)
}

// BuildCatalog builds the wire AgentCatalog payload containing all detected
// agents (enabled+available first, then disabled-installed, then unavailable
// with StatusReason populated), valid allowed roots, defaults (pointing ONLY to
// an enabled+available agent), and filtered recent local sessions.
func BuildCatalog(policy Policy, detected []DetectedAgent, history []protocol.AgentHistoryItem) protocol.AgentCatalog {
	var selectable []protocol.AgentDescriptor
	var disabledInstalled []protocol.AgentDescriptor
	var unavailable []protocol.AgentDescriptor
	for _, a := range detected {
		desc := a.ToDescriptor()
		switch {
		case a.Enabled && a.Available && strings.TrimSpace(a.BinaryPath) != "":
			selectable = append(selectable, desc)
		case a.Available && !a.Enabled:
			disabledInstalled = append(disabledInstalled, desc)
		default:
			unavailable = append(unavailable, desc)
		}
	}
	descriptors := make([]protocol.AgentDescriptor, 0, len(detected))
	descriptors = append(descriptors, selectable...)
	descriptors = append(descriptors, disabledInstalled...)
	descriptors = append(descriptors, unavailable...)

	validRoots := make([]string, 0, len(policy.AllowedRoots))
	seenRoot := make(map[string]struct{}, len(policy.AllowedRoots))
	for _, root := range policy.AllowedRoots {
		realRoot, err := ValidateWorkspaceDir(root, policy.AllowedRoots)
		if err != nil {
			continue
		}
		key := pathDedupKey(realRoot)
		if _, dup := seenRoot[key]; dup {
			continue
		}
		seenRoot[key] = struct{}{}
		validRoots = append(validRoots, realRoot)
	}
	defaultAgent := ""
	if len(selectable) > 0 {
		defaultAgent = selectable[0].ID
	}
	defaultCwd := ""
	if len(validRoots) > 0 {
		defaultCwd = validRoots[0]
	}
	return protocol.AgentCatalog{
		Agents:         descriptors,
		AllowedRoots:   validRoots,
		DefaultAgentID: defaultAgent,
		DefaultCwd:     defaultCwd,
		RecentSessions: FilterHistoryForRoots(history, validRoots),
	}
}

// FilterDiscoveredWorkspaces filters discovered workspaces for catalog export.
// When includeUnallowed is false (external guests or untrusted sessions),
// unallowed host directories are strictly stripped so host paths never leak.
func FilterDiscoveredWorkspaces(workspaces []protocol.AgentDiscoveredWorkspace, includeUnallowed bool) []protocol.AgentDiscoveredWorkspace {
	if len(workspaces) == 0 {
		return nil
	}
	out := make([]protocol.AgentDiscoveredWorkspace, 0, len(workspaces))
	for _, ws := range workspaces {
		if !includeUnallowed && !ws.Allowed {
			continue
		}
		cp := ws
		cp.AgentIDs = append([]string(nil), ws.AgentIDs...)
		out = append(out, cp)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// BuildCatalogWithWorkspaces builds an AgentCatalog and populates
// DiscoveredWorkspaces (strictly hiding unallowed paths when includeUnallowed
// is false) and CanManageRoots.
func BuildCatalogWithWorkspaces(
	policy Policy,
	detected []DetectedAgent,
	history []protocol.AgentHistoryItem,
	discovered []protocol.AgentDiscoveredWorkspace,
	includeUnallowed bool,
	canManageRoots bool,
) protocol.AgentCatalog {
	cat := BuildCatalog(policy, detected, history)
	cat.DiscoveredWorkspaces = FilterDiscoveredWorkspaces(discovered, includeUnallowed)
	cat.CanManageRoots = canManageRoots && includeUnallowed
	return cat
}

func detectionCacheKey(p Policy) string {
	var b strings.Builder
	fmt.Fprintf(&b, "v=%d|u=%d|", p.Version, p.UpdatedAt)
	for _, a := range p.Agents {
		fmt.Fprintf(&b, "%s:%s:%s:%t:%s:%s:%s:%s:%q:%q:%q;",
			a.ID, a.Name, a.Kind, a.Enabled, a.BinaryPath, a.CustomMode,
			a.DefaultMode, a.DefaultModel, a.PromptArgs, a.PTYArgs, a.ExtraArgs,
		)
	}
	return b.String()
}

func cloneDetectedAgents(in []DetectedAgent) []DetectedAgent {
	out := make([]DetectedAgent, len(in))
	for i, a := range in {
		a.Modes = append([]string(nil), a.Modes...)
		if len(a.Models) > 0 {
			modelsCopy := make([]protocol.AgentModelOption, len(a.Models))
			for j, m := range a.Models {
				m.SupportedEfforts = append([]string(nil), m.SupportedEfforts...)
				modelsCopy[j] = m
			}
			a.Models = modelsCopy
		}
		a.ReasoningEfforts = append([]string(nil), a.ReasoningEfforts...)
		if len(a.ModelEffortVariants) > 0 {
			variantsCopy := make(map[string]string, len(a.ModelEffortVariants))
			for k, v := range a.ModelEffortVariants {
				variantsCopy[k] = v
			}
			a.ModelEffortVariants = variantsCopy
		}
		a.PromptArgs = append([]string(nil), a.PromptArgs...)
		a.PTYArgs = append([]string(nil), a.PTYArgs...)
		a.ExtraArgs = append([]string(nil), a.ExtraArgs...)
		out[i] = a
	}
	return out
}
