package uibridge

import "strings"

// FormatAgentEffortLabel returns a concise human-readable label for a reasoning effort level.
func FormatAgentEffortLabel(effort string, translate func(string) string) string {
	tr := translate
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "":
		return tr("Default")
	case "none":
		return tr("Off")
	case "minimal":
		return tr("Minimal")
	case "low":
		return tr("Low")
	case "medium":
		return tr("Medium")
	case "high":
		return tr("High")
	case "xhigh":
		return tr("Extra High")
	case "max":
		return tr("Max")
	case "ultra":
		return tr("Ultra")
	default:
		return strings.TrimSpace(effort)
	}
}

// EffectiveAgentModels returns host-discovered models for opt, falling back to
// a built-in catalog for known CLI kinds when an older host omits Models.
func EffectiveAgentModels(opt AgentOption) []AgentModelOption {
	if len(opt.Models) > 0 {
		return opt.Models
	}
	kind := strings.ToLower(strings.TrimSpace(opt.Kind))
	if kind == "" {
		kind = strings.ToLower(strings.TrimSpace(opt.ID))
	}
	switch kind {
	case "agy", "antigravity":
		return []AgentModelOption{
			{ID: "gemini-4-neon", Label: "Gemini 4 Neon", SupportedEfforts: []string{"low", "medium", "high", "xhigh"}, DefaultEffort: "high"},
			{ID: "gemini-4-carbon", Label: "Gemini 4 Carbon", SupportedEfforts: []string{"low", "medium", "high"}, DefaultEffort: "medium"},
			{ID: "gemini-4-hydrogen", Label: "Gemini 4 Hydrogen", SupportedEfforts: []string{"low", "medium", "high", "xhigh"}, DefaultEffort: "high"},
			{ID: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)"},
			{ID: "claude-opus-5-5", Label: "Claude Opus 5.5", SupportedEfforts: []string{"low", "medium", "high"}, DefaultEffort: "medium"},
			{ID: "claude-sonnet-5-5", Label: "Claude Sonnet 5.5", SupportedEfforts: []string{"low", "medium", "high"}, DefaultEffort: "medium"},
		}
	case "codex":
		return []AgentModelOption{
			{ID: "gpt-5.4", Label: "GPT-5.4", SupportedEfforts: []string{"low", "medium", "high", "xhigh"}, DefaultEffort: "medium"},
			{ID: "gpt-5.3-codex", Label: "GPT-5.3 Codex", SupportedEfforts: []string{"low", "medium", "high", "xhigh"}, DefaultEffort: "medium"},
			{ID: "gpt-5.2-codex", Label: "GPT-5.2 Codex", SupportedEfforts: []string{"low", "medium", "high", "xhigh"}, DefaultEffort: "medium"},
		}
	case "claude":
		return []AgentModelOption{
			{ID: "sonnet", Label: "Claude Sonnet", SupportedEfforts: []string{"low", "medium", "high", "max"}, DefaultEffort: "medium"},
			{ID: "opus", Label: "Claude Opus", SupportedEfforts: []string{"low", "medium", "high", "max"}, DefaultEffort: "high"},
			{ID: "haiku", Label: "Claude Haiku", SupportedEfforts: []string{"low", "medium", "high"}, DefaultEffort: "medium"},
		}
	case "deepseek", "dsh":
		return []AgentModelOption{
			{ID: "deepseek-reasoner", Label: "DeepSeek Reasoner", SupportedEfforts: []string{"none", "low", "medium", "high", "max"}, DefaultEffort: "high"},
			{ID: "deepseek-chat", Label: "DeepSeek Chat", SupportedEfforts: []string{"none", "low", "medium", "high"}, DefaultEffort: "medium"},
			{ID: "deepseek-v4", Label: "DeepSeek V4", SupportedEfforts: []string{"none", "low", "medium", "high", "max"}, DefaultEffort: "high"},
		}
	case "grok":
		return []AgentModelOption{
			{ID: "grok-4.7", Label: "Grok 4.7"},
			{ID: "grok-4.6", Label: "Grok 4.6"},
			{ID: "grok-4.5", Label: "Grok 4.5"},
			{ID: "grok-4.20-reasoning", Label: "Grok 4.20 Reasoning"},
			{ID: "grok-code-fast-1", Label: "Grok Code Fast"},
		}
	case "gemini":
		return []AgentModelOption{
			{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
			{ID: "gemini-2.5-flash", Label: "Gemini 2.5 Flash"},
		}
	default:
		return nil
	}
}

// EffectiveAgentModelEfforts returns the selectable reasoning effort levels and
// default effort for opt under the currently selected model (or opt.DefaultModel).
func EffectiveAgentModelEfforts(opt AgentOption, selectedModel string) ([]string, string) {
	models := EffectiveAgentModels(opt)
	targetModel := strings.TrimSpace(selectedModel)
	if targetModel == "" {
		targetModel = strings.TrimSpace(opt.DefaultModel)
	}
	efforts := opt.ReasoningEfforts
	if len(efforts) == 0 && len(opt.Models) == 0 && len(models) > 0 {
		for _, m := range models {
			if len(m.SupportedEfforts) > 0 {
				efforts = m.SupportedEfforts
				break
			}
		}
	}
	defEffort := strings.TrimSpace(opt.DefaultEffort)
	if targetModel != "" {
		for _, m := range models {
			if strings.EqualFold(strings.TrimSpace(m.ID), targetModel) {
				if len(m.SupportedEfforts) > 0 {
					efforts = m.SupportedEfforts
				} else if len(opt.Models) == 0 {
					efforts = nil
				}
				if strings.TrimSpace(m.DefaultEffort) != "" {
					defEffort = strings.TrimSpace(m.DefaultEffort)
				}
				break
			}
		}
	}
	return efforts, defEffort
}

// FormatSelectedAgentModelLabel returns the concise display label for the active
// model chip (showing the chosen model or host CLI default model when known).
func FormatSelectedAgentModelLabel(opt AgentOption, selectedModel string, translate func(string) string) string {
	tr := translate
	if tr == nil {
		tr = func(s string) string { return s }
	}
	models := EffectiveAgentModels(opt)
	lookup := func(id string) string {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			return ""
		}
		for _, m := range models {
			if strings.EqualFold(strings.TrimSpace(m.ID), trimmed) {
				if lbl := strings.TrimSpace(m.Label); lbl != "" {
					return lbl
				}
				return m.ID
			}
		}
		return trimmed
	}
	if lbl := lookup(selectedModel); lbl != "" {
		return lbl
	}
	if lbl := lookup(opt.DefaultModel); lbl != "" {
		return lbl
	}
	return tr("Default model")
}

// FormatSelectedAgentEffortLabel returns the concise display label for the active
// reasoning effort chip (showing the chosen level or default level when known).
func FormatSelectedAgentEffortLabel(opt AgentOption, selectedModel, selectedEffort string, translate func(string) string) string {
	if trimmed := strings.TrimSpace(selectedEffort); trimmed != "" {
		return FormatAgentEffortLabel(trimmed, translate)
	}
	_, defEffort := EffectiveAgentModelEfforts(opt, selectedModel)
	if defEffort != "" {
		return FormatAgentEffortLabel(defEffort, translate)
	}
	return FormatAgentEffortLabel("", translate)
}
