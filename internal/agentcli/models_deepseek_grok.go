package agentcli

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

func discoverDeepSeekModels(home string) AgentModelCatalog {
	efforts := []string{"none", "low", "medium", "high", "max"}
	models := []protocol.AgentModelOption{
		{
			ID:               "deepseek-reasoner",
			Label:            "DeepSeek Reasoner",
			Description:      "DeepSeek thinking & reasoning model",
			SupportedEfforts: efforts,
			DefaultEffort:    "high",
		},
		{
			ID:               "deepseek-chat",
			Label:            "DeepSeek Chat",
			Description:      "Fast general-purpose coding model",
			SupportedEfforts: []string{"none", "low", "medium", "high"},
			DefaultEffort:    "medium",
		},
		{
			ID:               "deepseek-v4",
			Label:            "DeepSeek V4",
			Description:      "Next-generation DeepSeek flagship model",
			SupportedEfforts: efforts,
			DefaultEffort:    "high",
		},
	}
	cat := AgentModelCatalog{
		Models:        models,
		DefaultModel:  "deepseek-reasoner",
		Efforts:       efforts,
		DefaultEffort: "high",
	}

	dshHome := deepSeekHomeDir(home)
	if dshHome == "" {
		return cat
	}
	_ = withConsoleUserImpersonation(func() error {
		for _, rel := range []string{
			filepath.Join(dshHome, "profiles", "headless", "config.yml"),
			filepath.Join(dshHome, "profiles", "headless", "config.yaml"),
			filepath.Join(dshHome, "config.yml"),
			filepath.Join(dshHome, "config.yaml"),
		} {
			raw, err := readBoundedHead(rel, 64*1024)
			if err != nil || len(raw) == 0 {
				continue
			}
			for _, line := range strings.Split(string(raw), "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "#") {
					continue
				}
				if strings.HasPrefix(trimmed, "model:") {
					val := strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "model:")), `"'`)
					if val != "" && !strings.ContainsAny(val, " \t") {
						cat.DefaultModel = val
						return nil
					}
				}
			}
		}
		return nil
	})
	return cat
}

func defaultGrokModels() []protocol.AgentModelOption {
	return []protocol.AgentModelOption{
		{
			ID:          "grok-4.7",
			Label:       "Grok 4.7",
			Description: "Flagship reasoning & coding model",
		},
		{
			ID:          "grok-4.6",
			Label:       "Grok 4.6",
			Description: "High-performance coding model",
		},
		{
			ID:          "grok-4.5",
			Label:       "Grok 4.5",
			Description: "Balanced general coding model",
		},
		{
			ID:          "grok-4.20-reasoning",
			Label:       "Grok 4.20 Reasoning",
			Description: "Extended reasoning specialist",
		},
		{
			ID:          "grok-code-fast-1",
			Label:       "Grok Code Fast",
			Description: "Low-latency fast edits & queries",
		},
	}
}

func discoverGrokModels(
	ctx context.Context,
	home string,
	agent DetectedAgent,
	probeFn func(ctx context.Context, binPath string) (string, bool),
) AgentModelCatalog {
	cat := AgentModelCatalog{}
	var raw string
	var ok bool
	if probeFn != nil {
		raw, ok = probeFn(ctx, agent.BinaryPath)
	} else if strings.TrimSpace(agent.BinaryPath) != "" {
		raw, ok = probeAgyModelsCached(ctx, agent.BinaryPath, candidateSearchDirs(), runtime.GOOS)
	}
	if ok && strings.TrimSpace(raw) != "" {
		cat.Models = parseGrokModelsOutput(raw)
	}
	if len(cat.Models) == 0 {
		cat.Models = defaultGrokModels()
	}

	if strings.TrimSpace(home) != "" {
		_ = withConsoleUserImpersonation(func() error {
			cfgPath := filepath.Join(home, ".grok", "config.toml")
			data, err := readBoundedHead(cfgPath, 64*1024)
			if err != nil || len(data) == 0 {
				return nil
			}
			for _, line := range strings.Split(string(data), "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "[") {
					continue
				}
				if strings.HasPrefix(trimmed, "model") && strings.Contains(trimmed, "=") {
					parts := strings.SplitN(trimmed, "=", 2)
					if strings.TrimSpace(parts[0]) == "model" {
						val := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
						if val != "" && !strings.ContainsAny(val, " \t") {
							cat.DefaultModel = val
							break
						}
					}
				}
			}
			return nil
		})
	}
	if cat.DefaultModel == "" && len(cat.Models) > 0 {
		cat.DefaultModel = cat.Models[0].ID
	}
	return cat
}

func parseGrokModelsOutput(raw string) []protocol.AgentModelOption {
	clean := stripANSIEscapes(raw)
	var out []protocol.AgentModelOption
	seen := make(map[string]struct{})
	for _, line := range strings.Split(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "=") {
			continue
		}
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "available models") || strings.HasPrefix(lower, "model ") || lower == "models:" {
			continue
		}
		trimmed = strings.TrimLeft(trimmed, "*•-> ")
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		slug := strings.Trim(fields[0], "`'\",:")
		if slug == "" || strings.HasPrefix(slug, "-") || len(slug) > 128 {
			continue
		}
		// Skip prose headers (must contain a hyphen, dot, or digit like grok-4.7).
		if !strings.ContainsAny(slug, "-.0123456789") {
			continue
		}
		key := strings.ToLower(slug)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		desc := ""
		if len(fields) > 1 {
			desc = truncateRunes(strings.Join(fields[1:], " "), maxModelDescRunes)
		}
		out = append(out, protocol.AgentModelOption{
			ID:          slug,
			Label:       formatGrokModelLabel(slug),
			Description: desc,
		})
		if len(out) >= maxCatalogModels {
			break
		}
	}
	return out
}

func formatGrokModelLabel(slug string) string {
	switch strings.ToLower(strings.TrimSpace(slug)) {
	case "grok-4.7":
		return "Grok 4.7"
	case "grok-4.6":
		return "Grok 4.6"
	case "grok-4.5":
		return "Grok 4.5"
	case "grok-4.20-reasoning":
		return "Grok 4.20 Reasoning"
	case "grok-code-fast-1":
		return "Grok Code Fast"
	default:
		return slug
	}
}

func stripANSIEscapes(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			i += 2
			for i < len(s) && !((s[i] >= 'A' && s[i] <= 'Z') || (s[i] >= 'a' && s[i] <= 'z')) {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
