package agentcli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	modelsProbeTimeout     = 10 * time.Second
	modelsCacheTTL         = 60 * time.Second
	negativeModelsCacheTTL = 120 * time.Second
	maxModelsCacheEntries  = 64
	maxModelsProbeBytes    = 64 * 1024
	maxCatalogModels       = 24
	maxModelDescRunes      = 72
)

var canonicalEffortOrder = []string{
	"none",
	"minimal",
	"low",
	"medium",
	"high",
	"xhigh",
	"max",
	"ultra",
}

var effortRank = map[string]int{
	"none":    0,
	"minimal": 1,
	"low":     2,
	"medium":  3,
	"high":    4,
	"xhigh":   5,
	"max":     6,
	"ultra":   7,
}

// AgentModelCatalog describes the discovered selectable models, defaults, and
// reasoning effort levels for one Agent CLI on the host.
type AgentModelCatalog struct {
	Models         []protocol.AgentModelOption
	DefaultModel   string
	Efforts        []string
	DefaultEffort  string
	EffortVariants map[string]string // "baseModel|effort" -> exact CLI model slug
}

type agyModelsCacheKey struct {
	binPath string
	size    int64
	modUnix int64
}

type agyModelsCacheEntry struct {
	fetchedAt time.Time
	output    string
	ok        bool
}

var (
	agyModelsMu    sync.Mutex
	agyModelsCache = make(map[agyModelsCacheKey]agyModelsCacheEntry)
	modelsNowFunc  = time.Now
)

// ClearModelsCache clears the in-memory `agy models` probe cache.
func ClearModelsCache() {
	agyModelsMu.Lock()
	clear(agyModelsCache)
	agyModelsMu.Unlock()
}

// NormalizeReasoningEffort lowercases and trims a reasoning effort token.
func NormalizeReasoningEffort(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// ValidateReasoningEffort validates a reasoning effort token against the
// allowlist supported by the given agent kind (empty means CLI default).
func ValidateReasoningEffort(kind, raw string) (string, error) {
	effort := NormalizeReasoningEffort(raw)
	if effort == "" {
		return "", nil
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case KindAgy:
		switch effort {
		case "none", "low", "medium", "high", "xhigh", "max":
			return effort, nil
		}
	case KindClaude:
		switch effort {
		case "low", "medium", "high", "xhigh", "max":
			return effort, nil
		}
	case KindCodex:
		switch effort {
		case "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra":
			return effort, nil
		}
	case KindDeepSeek:
		switch effort {
		case "none", "low", "medium", "high", "max":
			return effort, nil
		}
	case KindGrok:
		switch effort {
		case "none", "low", "medium", "high", "xhigh", "max":
			return effort, nil
		}
	case KindGemini, KindOpenCode, KindCursor, KindCopilot, KindKimi, KindQwen, KindGoose, KindKiro, KindAider, KindCustom:
		// Ignore unsupported effort silently for kinds without an effort flag,
		// while still rejecting any unsafe/malformed token.
		if _, ok := effortRank[effort]; ok {
			return "", nil
		}
	}
	return "", fmt.Errorf("unsupported reasoning effort %q for %s", raw, kind)
}

func sortEffortsCanonical(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		norm := NormalizeReasoningEffort(raw)
		if _, valid := effortRank[norm]; !valid {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	sort.Slice(out, func(i, j int) bool {
		return effortRank[out[i]] < effortRank[out[j]]
	})
	return out
}

// PopulateDetectedAgentModels enriches every available detected agent with its
// host-discovered models, defaults, and reasoning effort levels.
func PopulateDetectedAgentModels(ctx context.Context, agents []DetectedAgent, homeOverride string) {
	if len(agents) == 0 {
		return
	}
	home := strings.TrimSpace(homeOverride)
	if home == "" {
		home = effectiveUserHomeDir()
	}
	var wg sync.WaitGroup
	for i := range agents {
		if !agents[i].Available || !agents[i].Enabled {
			continue
		}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cat := DiscoverAgentModelsForHome(ctx, home, agents[idx], nil)
			applyModelCatalogToAgent(&agents[idx], cat)
		}(i)
	}
	wg.Wait()
}

// EnsureAgentModels populates agy model/effort variant metadata on-demand when
// an agent run specifies a model or effort and the variant table was not loaded.
func EnsureAgentModels(ctx context.Context, agent *DetectedAgent, homeOverride string) {
	if agent == nil || !agent.Available {
		return
	}
	if len(agent.Models) > 0 || len(agent.ModelEffortVariants) > 0 {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(agent.Kind), KindAgy) {
		return
	}
	home := strings.TrimSpace(homeOverride)
	if home == "" {
		home = effectiveUserHomeDir()
	}
	cat := DiscoverAgentModelsForHome(ctx, home, *agent, nil)
	applyModelCatalogToAgent(agent, cat)
}

func applyModelCatalogToAgent(agent *DetectedAgent, cat AgentModelCatalog) {
	if agent == nil {
		return
	}
	policyDefault := strings.TrimSpace(agent.DefaultModel)
	models := cat.Models
	defaultModel := strings.TrimSpace(cat.DefaultModel)
	if policyDefault != "" {
		defaultModel = policyDefault
	}
	if defaultModel != "" {
		found := false
		for _, m := range models {
			if strings.EqualFold(m.ID, defaultModel) {
				found = true
				break
			}
		}
		if !found {
			opt := protocol.AgentModelOption{
				ID:               defaultModel,
				Label:            defaultModel,
				SupportedEfforts: append([]string(nil), cat.Efforts...),
				DefaultEffort:    cat.DefaultEffort,
			}
			models = append([]protocol.AgentModelOption{opt}, models...)
		}
	}
	if len(models) > maxCatalogModels {
		models = models[:maxCatalogModels]
	}
	agent.Models = models
	if defaultModel != "" {
		agent.DefaultModel = defaultModel
	}
	agent.ReasoningEfforts = append([]string(nil), cat.Efforts...)
	if strings.TrimSpace(agent.DefaultEffort) == "" && strings.TrimSpace(cat.DefaultEffort) != "" {
		agent.DefaultEffort = strings.TrimSpace(cat.DefaultEffort)
	}
	if len(cat.EffortVariants) > 0 {
		variants := make(map[string]string, len(cat.EffortVariants))
		for k, v := range cat.EffortVariants {
			variants[k] = v
		}
		agent.ModelEffortVariants = variants
	}
}

// DiscoverAgentModelsForHome resolves host models and reasoning effort options
// for one agent. probeAgyModelsFn may be injected in tests to avoid exec.
func DiscoverAgentModelsForHome(
	ctx context.Context,
	home string,
	agent DetectedAgent,
	probeAgyModelsFn func(ctx context.Context, binPath string) (string, bool),
) AgentModelCatalog {
	kind := strings.ToLower(strings.TrimSpace(agent.Kind))
	if kind == "" {
		kind = strings.ToLower(strings.TrimSpace(agent.ID))
	}
	switch kind {
	case KindAgy:
		return discoverAgyModels(ctx, home, agent, probeAgyModelsFn)
	case KindCodex:
		return discoverCodexModels(home)
	case KindClaude:
		return discoverClaudeModels(home, agent)
	case KindDeepSeek:
		return discoverDeepSeekModels(home)
	case KindGrok:
		return discoverGrokModels(ctx, home, agent, probeAgyModelsFn)
	case KindGemini:
		return discoverGeminiModels(home)
	case KindOpenCode, KindCursor, KindCopilot, KindKimi, KindQwen, KindGoose, KindKiro, KindAider:
		return discoverExtendedModels(kind, home)
	default:
		return AgentModelCatalog{}
	}
}

func discoverAgyModels(
	ctx context.Context,
	home string,
	agent DetectedAgent,
	probeFn func(ctx context.Context, binPath string) (string, bool),
) AgentModelCatalog {
	cat := AgentModelCatalog{
		Efforts: []string{"none", "low", "medium", "high", "xhigh", "max"},
	}
	if agent.Capabilities.Probed && !agent.Capabilities.AgyEffortFlag {
		cat.Efforts = nil
	}
	var raw string
	var ok bool
	if probeFn != nil {
		raw, ok = probeFn(ctx, agent.BinaryPath)
	} else if strings.TrimSpace(agent.BinaryPath) != "" {
		raw, ok = probeAgyModelsCached(ctx, agent.BinaryPath, candidateSearchDirs(), runtime.GOOS)
	}
	if ok && strings.TrimSpace(raw) != "" {
		models, variants := parseAgyModelsOutput(raw)
		cat.Models = models
		cat.EffortVariants = variants
	}
	if len(cat.Models) == 0 {
		fallbackModels, fallbackVariants := defaultAgyModelCatalog()
		cat.Models = fallbackModels
		cat.EffortVariants = fallbackVariants
	}

	// Read ~/.gemini/antigravity-cli/settings.json for configured default model.
	if strings.TrimSpace(home) != "" {
		var settingsModel string
		var settingsEffort string
		_ = withConsoleUserImpersonation(func() error {
			for _, rel := range []string{
				filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"),
				filepath.Join(home, ".antigravity", "settings.json"),
			} {
				rawJSON, err := os.ReadFile(rel)
				if err != nil || len(rawJSON) == 0 {
					continue
				}
				var parsed map[string]any
				if err := json.Unmarshal(rawJSON, &parsed); err != nil {
					continue
				}
				if m, _ := parsed["model"].(string); strings.TrimSpace(m) != "" && settingsModel == "" {
					settingsModel = strings.TrimSpace(m)
				}
				if e, _ := parsed["effort"].(string); strings.TrimSpace(e) != "" && settingsEffort == "" {
					settingsEffort = NormalizeReasoningEffort(e)
				}
			}
			return nil
		})
		if settingsModel != "" {
			matchedModel, matchedEffort := matchAgySettingsModel(settingsModel, cat.Models, cat.EffortVariants)
			if matchedModel != "" {
				cat.DefaultModel = matchedModel
			}
			if matchedEffort != "" {
				cat.DefaultEffort = matchedEffort
			}
		}
		if settingsEffort != "" {
			cat.DefaultEffort = settingsEffort
		}
	}
	return cat
}

func probeAgyModelsCached(ctx context.Context, binPath string, searchDirs []string, goos string) (string, bool) {
	info, err := os.Stat(binPath)
	if err != nil || info.IsDir() {
		return "", false
	}
	key := agyModelsCacheKey{
		binPath: filepath.Clean(binPath),
		size:    info.Size(),
		modUnix: info.ModTime().UnixNano(),
	}
	now := modelsNowFunc()
	agyModelsMu.Lock()
	if entry, exists := agyModelsCache[key]; exists {
		ttl := negativeModelsCacheTTL
		if entry.ok {
			ttl = modelsCacheTTL
		}
		if !now.Before(entry.fetchedAt) && now.Sub(entry.fetchedAt) < ttl {
			agyModelsMu.Unlock()
			return entry.output, entry.ok
		}
	}
	agyModelsMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, modelsProbeTimeout)
	defer cancel()

	out, ok := probeBinaryHelpWithPolicy(
		probeCtx,
		goos,
		binPath,
		[]string{"models"},
		searchDirs,
		winlock.IsRunningAsSystem(),
		func(c context.Context, execBin string, execArgs []string) (string, bool) {
			return probeCommandOutputDirectWithDirs(c, execBin, execArgs, searchDirs, maxModelsProbeBytes)
		},
		func(c context.Context, execBin string, execArgs []string) (string, bool) {
			return probeCommandOutputAsConsoleUser(c, execBin, execArgs, maxModelsProbeBytes)
		},
	)
	storeCached := func(val string, valid bool) {
		agyModelsMu.Lock()
		defer agyModelsMu.Unlock()
		if len(agyModelsCache) >= maxModelsCacheEntries {
			var oldestKey agyModelsCacheKey
			var oldestTime time.Time
			first := true
			for k, v := range agyModelsCache {
				if first || v.fetchedAt.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.fetchedAt
					first = false
				}
			}
			if !first {
				delete(agyModelsCache, oldestKey)
			}
		}
		agyModelsCache[key] = agyModelsCacheEntry{
			fetchedAt: modelsNowFunc(),
			output:    val,
			ok:        valid,
		}
	}
	if !ok || strings.TrimSpace(out) == "" {
		// Memoize negative/timeout probe results (unless the caller's parent ctx
		// itself was cancelled before the probe finished) so CLIs without a
		// `models` subcommand (or hung binaries) do not stall repeated refreshes.
		if ctx.Err() == nil {
			storeCached("", false)
		}
		return "", false
	}
	storeCached(out, true)
	return out, true
}

func splitAgyEffortSuffix(slug, label string) (baseSlug, baseLabel, effort string, ok bool) {
	lowerSlug := strings.ToLower(strings.TrimSpace(slug))
	for _, eff := range canonicalEffortOrder {
		suffix := "-" + eff
		if strings.HasSuffix(lowerSlug, suffix) && len(lowerSlug) > len(suffix) {
			baseSlug = strings.TrimSpace(slug)[:len(strings.TrimSpace(slug))-len(suffix)]
			baseLabel = strings.TrimSpace(label)
			if open := strings.LastIndex(baseLabel, "("); open > 0 && strings.HasSuffix(baseLabel, ")") {
				inner := strings.ToLower(strings.TrimSpace(baseLabel[open+1 : len(baseLabel)-1]))
				if inner == eff {
					baseLabel = strings.TrimSpace(baseLabel[:open])
				}
			}
			if baseLabel == "" {
				baseLabel = baseSlug
			}
			return baseSlug, baseLabel, eff, true
		}
	}
	return slug, label, "", false
}

func parseAgyModelsOutput(raw string) ([]protocol.AgentModelOption, map[string]string) {
	type group struct {
		opt protocol.AgentModelOption
	}
	order := make([]string, 0, 12)
	groups := make(map[string]*group, 12)
	variants := make(map[string]string, 24)

	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var slug, label string
		if idx := strings.IndexByte(line, '\t'); idx > 0 {
			slug = strings.TrimSpace(line[:idx])
			label = strings.TrimSpace(line[idx+1:])
		} else if idx := strings.Index(line, "  "); idx > 0 {
			slug = strings.TrimSpace(line[:idx])
			label = strings.TrimSpace(line[idx+2:])
		} else {
			continue
		}
		if slug == "" || strings.ContainsAny(slug, " \t") || strings.HasPrefix(slug, "-") {
			continue
		}
		if label == "" {
			label = slug
		}
		baseSlug, baseLabel, eff, hasEff := splitAgyEffortSuffix(slug, label)
		if !hasEff {
			if _, exists := groups[slug]; !exists {
				order = append(order, slug)
				groups[slug] = &group{
					opt: protocol.AgentModelOption{
						ID:    slug,
						Label: label,
					},
				}
			}
			continue
		}
		g, exists := groups[baseSlug]
		if !exists {
			order = append(order, baseSlug)
			g = &group{
				opt: protocol.AgentModelOption{
					ID:            baseSlug,
					Label:         baseLabel,
					DefaultEffort: eff,
				},
			}
			groups[baseSlug] = g
		}
		g.opt.SupportedEfforts = append(g.opt.SupportedEfforts, eff)
		variants[strings.ToLower(baseSlug)+"|"+eff] = slug
		variants[strings.ToLower(slug)+"|"+eff] = slug
	}

	out := make([]protocol.AgentModelOption, 0, len(order))
	for _, key := range order {
		opt := groups[key].opt
		if len(opt.SupportedEfforts) > 0 {
			opt.SupportedEfforts = sortEffortsCanonical(opt.SupportedEfforts)
			if opt.DefaultEffort == "" {
				opt.DefaultEffort = opt.SupportedEfforts[0]
			}
		}
		out = append(out, opt)
		if len(out) >= maxCatalogModels {
			break
		}
	}
	return out, variants
}

func defaultAgyModelCatalog() ([]protocol.AgentModelOption, map[string]string) {
	const builtin = "" +
		"gemini-4-neon-high\tGemini 4 Neon (High)\n" +
		"gemini-4-neon-xhigh\tGemini 4 Neon (XHigh)\n" +
		"gemini-4-neon-medium\tGemini 4 Neon (Medium)\n" +
		"gemini-4-neon-low\tGemini 4 Neon (Low)\n" +
		"gemini-4-carbon-medium\tGemini 4 Carbon (Medium)\n" +
		"gemini-4-carbon-high\tGemini 4 Carbon (High)\n" +
		"gemini-4-carbon-low\tGemini 4 Carbon (Low)\n" +
		"gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\n" +
		"gemini-4-hydrogen-xhigh\tGemini 4 Hydrogen (XHigh)\n" +
		"gemini-4-hydrogen-medium\tGemini 4 Hydrogen (Medium)\n" +
		"gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n" +
		"gemini-pro-orchestrator-neon\tOrchestrator (Neon)\n" +
		"claude-opus-5-5-medium\tClaude Opus 5.5 (Medium)\n" +
		"claude-opus-5-5-low\tClaude Opus 5.5 (Low)\n" +
		"claude-opus-5-5-high\tClaude Opus 5.5 (High)\n" +
		"claude-sonnet-5-5-medium\tClaude Sonnet 5.5 (Medium)\n" +
		"claude-sonnet-5-5-low\tClaude Sonnet 5.5 (Low)\n" +
		"claude-sonnet-5-5-high\tClaude Sonnet 5.5 (High)\n"
	return parseAgyModelsOutput(builtin)
}

func matchAgySettingsModel(setting string, models []protocol.AgentModelOption, variants map[string]string) (string, string) {
	trimmed := strings.TrimSpace(setting)
	if trimmed == "" {
		return "", ""
	}
	lower := strings.ToLower(trimmed)
	// Case 1: exact model ID or base slug with effort suffix (e.g. "gemini-4-neon-xhigh").
	if base, _, eff, ok := splitAgyEffortSuffix(trimmed, trimmed); ok {
		for _, m := range models {
			if strings.EqualFold(m.ID, base) {
				return m.ID, eff
			}
		}
	}
	// Case 2: display label with effort in parentheses (e.g. "Gemini 4 Neon (XHigh)").
	var labelPart, effPart string
	if open := strings.LastIndex(trimmed, "("); open > 0 && strings.HasSuffix(trimmed, ")") {
		candEff := NormalizeReasoningEffort(trimmed[open+1 : len(trimmed)-1])
		if _, ok := effortRank[candEff]; ok {
			labelPart = strings.TrimSpace(trimmed[:open])
			effPart = candEff
		}
	}
	for _, m := range models {
		if strings.EqualFold(m.ID, trimmed) || strings.EqualFold(m.Label, trimmed) {
			return m.ID, m.DefaultEffort
		}
		if labelPart != "" && strings.EqualFold(m.Label, labelPart) {
			return m.ID, effPart
		}
	}
	// Case 3: exact variant slug lookup.
	for k, slug := range variants {
		if strings.ToLower(slug) == lower {
			if idx := strings.LastIndex(k, "|"); idx > 0 {
				return k[:idx], k[idx+1:]
			}
		}
	}
	return "", ""
}

// ResolveAgyModelAndEffort resolves a grouped Agy model ID + effort into the
// exact `agy models` variant slug when available so `--model` and `--effort`
// always agree.
func ResolveAgyModelAndEffort(agent DetectedAgent, model, effort string) (string, string) {
	m := strings.TrimSpace(model)
	e := NormalizeReasoningEffort(effort)
	if m == "" || len(agent.ModelEffortVariants) == 0 {
		return m, e
	}
	base, _, embeddedEff, hasEmbedded := splitAgyEffortSuffix(m, m)
	lookupBase := strings.ToLower(m)
	if hasEmbedded {
		lookupBase = strings.ToLower(base)
		if e == "" {
			e = embeddedEff
		}
	}
	if e != "" {
		if exact, ok := agent.ModelEffortVariants[lookupBase+"|"+e]; ok {
			return exact, e
		}
	}
	// If user selected a grouped base ID (e.g. "gemini-4-neon") without an
	// explicit effort, pick that model's default effort variant so `--model`
	// always receives a valid slug from `agy models`.
	for _, opt := range agent.Models {
		if !strings.EqualFold(opt.ID, m) {
			continue
		}
		candEff := e
		if candEff == "" {
			candEff = NormalizeReasoningEffort(opt.DefaultEffort)
		}
		if candEff == "" && len(opt.SupportedEfforts) > 0 {
			candEff = opt.SupportedEfforts[0]
		}
		if candEff != "" {
			if exact, ok := agent.ModelEffortVariants[strings.ToLower(opt.ID)+"|"+candEff]; ok {
				return exact, e
			}
		}
	}
	return m, e
}

func discoverCodexModels(home string) AgentModelCatalog {
	cat := AgentModelCatalog{
		Efforts: []string{"low", "medium", "high", "xhigh"},
	}
	if strings.TrimSpace(home) == "" {
		return cat
	}
	var configModel, configEffort, catalogPath string
	var models []protocol.AgentModelOption
	seen := make(map[string]struct{}, 16)
	allEfforts := make([]string, 0, 8)

	type codexModelEntry struct {
		Slug                    string `json:"slug"`
		DisplayName             string `json:"display_name"`
		Description             string `json:"description"`
		DefaultReasoningLevel   string `json:"default_reasoning_level"`
		SupportedReasoningLevel []struct {
			Effort string `json:"effort"`
		} `json:"supported_reasoning_levels"`
	}
	type codexModelFile struct {
		Models []codexModelEntry `json:"models"`
	}

	ingestJSON := func(path string) {
		raw, err := readSafeRegularFileBounded(path, 2<<20)
		if err != nil || len(raw) == 0 {
			return
		}
		var doc codexModelFile
		if err := json.Unmarshal(raw, &doc); err != nil {
			return
		}
		for _, entry := range doc.Models {
			slug := strings.TrimSpace(entry.Slug)
			if slug == "" || strings.HasPrefix(slug, "-") || strings.ContainsAny(slug, " \t\r\n") {
				continue
			}
			key := strings.ToLower(slug)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			label := strings.TrimSpace(entry.DisplayName)
			if label == "" {
				label = slug
			}
			var effs []string
			for _, lvl := range entry.SupportedReasoningLevel {
				if norm := NormalizeReasoningEffort(lvl.Effort); norm != "" {
					effs = append(effs, norm)
					allEfforts = append(allEfforts, norm)
				}
			}
			effs = sortEffortsCanonical(effs)
			models = append(models, protocol.AgentModelOption{
				ID:               slug,
				Label:            label,
				Description:      truncateRunes(strings.TrimSpace(entry.Description), maxModelDescRunes),
				SupportedEfforts: effs,
				DefaultEffort:    NormalizeReasoningEffort(entry.DefaultReasoningLevel),
			})
			if len(models) >= maxCatalogModels {
				return
			}
		}
	}

	_ = withConsoleUserImpersonation(func() error {
		cfgPath := filepath.Join(home, ".codex", "config.toml")
		if raw, err := readSafeRegularFileBounded(cfgPath, 2<<20); err == nil {
			configModel, configEffort, catalogPath = parseCodexConfigTOML(string(raw))
		}
		if catalogPath != "" && !isWindowsUNCPath(catalogPath) {
			if !filepath.IsAbs(catalogPath) {
				catalogPath = filepath.Join(home, ".codex", catalogPath)
			}
			if !isWindowsUNCPath(catalogPath) {
				ingestJSON(catalogPath)
			}
		}
		ingestJSON(filepath.Join(home, ".codex", "models_cache.json"))
		return nil
	})

	cat.Models = models
	cat.DefaultModel = configModel
	cat.DefaultEffort = NormalizeReasoningEffort(configEffort)
	if len(allEfforts) > 0 {
		if cat.DefaultEffort != "" {
			allEfforts = append(allEfforts, cat.DefaultEffort)
		}
		cat.Efforts = sortEffortsCanonical(allEfforts)
	} else if cat.DefaultEffort != "" {
		cat.Efforts = sortEffortsCanonical(append(cat.Efforts, cat.DefaultEffort))
	}
	return cat
}

func parseCodexConfigTOML(raw string) (model, effort, catalogJSON string) {
	inSection := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			inSection = true
			continue
		}
		if inSection {
			// Only read top-level keys before [profiles.*] / [mcp_servers.*].
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if idx := strings.Index(val, " #"); idx >= 0 {
			val = strings.TrimSpace(val[:idx])
		}
		val = strings.Trim(val, `"'`)
		switch key {
		case "model":
			model = strings.TrimSpace(val)
		case "model_reasoning_effort":
			effort = strings.TrimSpace(val)
		case "model_catalog_json":
			catalogJSON = strings.TrimSpace(val)
		}
	}
	return model, effort, catalogJSON
}

func discoverClaudeModels(home string, agent DetectedAgent) AgentModelCatalog {
	efforts := []string{"low", "medium", "high", "xhigh", "max"}
	if agent.Capabilities.Probed && !agent.Capabilities.ClaudeEffortFlag {
		efforts = nil
	}
	cat := AgentModelCatalog{
		Efforts: efforts,
	}

	var defaultModel, defaultEffort string
	var models []protocol.AgentModelOption
	seen := make(map[string]struct{}, 16)

	if strings.TrimSpace(home) != "" {
		_ = withConsoleUserImpersonation(func() error {
			raw, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
			if err != nil || len(raw) == 0 {
				return nil
			}
			var doc struct {
				Model       string `json:"model"`
				EffortLevel string `json:"effortLevel"`
				ModelPicker struct {
					Options []struct {
						Model       string `json:"model"`
						Label       string `json:"label"`
						Description string `json:"description"`
					} `json:"options"`
				} `json:"modelPicker"`
				ModelSettings map[string]struct {
					EffortLevel string `json:"effortLevel"`
				} `json:"modelSettings"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				return nil
			}
			defaultModel = strings.TrimSpace(doc.Model)
			defaultEffort = NormalizeReasoningEffort(doc.EffortLevel)
			for _, item := range doc.ModelPicker.Options {
				id := strings.TrimSpace(item.Model)
				if id == "" || strings.HasPrefix(id, "-") || strings.ContainsAny(id, " \t\r\n") {
					continue
				}
				key := strings.ToLower(id)
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = struct{}{}
				lbl := strings.TrimSpace(item.Label)
				if lbl == "" {
					lbl = id
				}
				defEff := defaultEffort
				if ms, ok := doc.ModelSettings[id]; ok && strings.TrimSpace(ms.EffortLevel) != "" {
					defEff = NormalizeReasoningEffort(ms.EffortLevel)
				}
				models = append(models, protocol.AgentModelOption{
					ID:               id,
					Label:            lbl,
					Description:      truncateRunes(strings.TrimSpace(item.Description), maxModelDescRunes),
					SupportedEfforts: append([]string(nil), efforts...),
					DefaultEffort:    defEff,
				})
				if len(models) >= maxCatalogModels {
					break
				}
			}
			return nil
		})
	}

	if len(models) == 0 {
		for _, preset := range []struct{ id, label string }{
			{"sonnet", "Claude Sonnet (alias)"},
			{"opus", "Claude Opus (alias)"},
			{"haiku", "Claude Haiku (alias)"},
		} {
			models = append(models, protocol.AgentModelOption{
				ID:               preset.id,
				Label:            preset.label,
				SupportedEfforts: append([]string(nil), efforts...),
				DefaultEffort:    defaultEffort,
			})
		}
	}
	cat.Models = models
	cat.DefaultModel = defaultModel
	cat.DefaultEffort = defaultEffort
	return cat
}

func discoverGeminiModels(home string) AgentModelCatalog {
	var defaultModel string
	if strings.TrimSpace(home) != "" {
		_ = withConsoleUserImpersonation(func() error {
			raw, err := os.ReadFile(filepath.Join(home, ".gemini", "settings.json"))
			if err != nil || len(raw) == 0 {
				return nil
			}
			var doc struct {
				Model struct {
					Name string `json:"name"`
				} `json:"model"`
			}
			if err := json.Unmarshal(raw, &doc); err == nil {
				defaultModel = strings.TrimSpace(doc.Model.Name)
			}
			return nil
		})
	}
	models := []protocol.AgentModelOption{
		{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
		{ID: "gemini-2.5-flash", Label: "Gemini 2.5 Flash"},
	}
	return AgentModelCatalog{
		Models:       models,
		DefaultModel: defaultModel,
	}
}
