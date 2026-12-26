package agentcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

func discoverExtendedModels(kind, home string) AgentModelCatalog {
	switch kind {
	case KindOpenCode:
		cat := AgentModelCatalog{
			Models: []protocol.AgentModelOption{
				{ID: "anthropic/claude-sonnet-4-5", Label: "Claude Sonnet 4.5"},
				{ID: "openai/gpt-5", Label: "GPT-5"},
				{ID: "google/gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
			},
		}
		if m := readJSONStringField(filepath.Join(home, ".config", "opencode", "opencode.json"), "model"); m != "" {
			cat.DefaultModel = m
		}
		return cat
	case KindCursor:
		return AgentModelCatalog{
			Models: []protocol.AgentModelOption{
				{ID: "auto", Label: "Auto"},
				{ID: "sonnet-4.5", Label: "Claude Sonnet 4.5"},
				{ID: "gpt-5", Label: "GPT-5"},
				{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
			},
			DefaultModel: "auto",
		}
	case KindCopilot:
		return AgentModelCatalog{
			Models: []protocol.AgentModelOption{
				{ID: "claude-sonnet-4.5", Label: "Claude Sonnet 4.5"},
				{ID: "gpt-5", Label: "GPT-5"},
				{ID: "gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
			},
		}
	case KindKimi:
		return AgentModelCatalog{
			Models: []protocol.AgentModelOption{
				{ID: "kimi-k2-thinking", Label: "Kimi K2 Thinking"},
				{ID: "kimi-k2", Label: "Kimi K2"},
			},
		}
	case KindQwen:
		return AgentModelCatalog{
			Models: []protocol.AgentModelOption{
				{ID: "qwen3-coder-plus", Label: "Qwen3 Coder Plus"},
				{ID: "qwen3-coder-flash", Label: "Qwen3 Coder Flash"},
			},
		}
	case KindGoose:
		return AgentModelCatalog{
			Models: []protocol.AgentModelOption{
				{ID: "claude-sonnet-4-5", Label: "Claude Sonnet 4.5"},
				{ID: "gpt-5", Label: "GPT-5"},
			},
		}
	case KindKiro:
		return AgentModelCatalog{
			Models: []protocol.AgentModelOption{
				{ID: "claude-sonnet-4.5", Label: "Claude Sonnet 4.5"},
				{ID: "claude-sonnet-4", Label: "Claude Sonnet 4"},
			},
		}
	case KindAider:
		return AgentModelCatalog{
			Models: []protocol.AgentModelOption{
				{ID: "sonnet", Label: "Claude Sonnet"},
				{ID: "gpt-5", Label: "GPT-5"},
				{ID: "deepseek", Label: "DeepSeek"},
				{ID: "gemini/gemini-2.5-pro", Label: "Gemini 2.5 Pro"},
			},
		}
	default:
		return AgentModelCatalog{}
	}
}

func readJSONStringField(path, key string) string {
	var out string
	_ = withConsoleUserImpersonation(func() error {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		var obj map[string]any
		if json.Unmarshal(data, &obj) == nil {
			if v, ok := obj[key].(string); ok {
				out = strings.TrimSpace(v)
			}
		}
		return nil
	})
	return out
}
