package main

import "strings"

const (
	PresetID12T     = "12t"
	PresetIDN4      = "n4"
	PresetIDMinimal = "minimal"
)

// ThemePreset describes an account-synced UI theme, layout, and interaction preset.
type ThemePreset struct {
	ID                string
	NameZH            string
	NameEN            string
	DescriptionZH     string
	DescriptionEN     string
	DefaultAppearance string
}

var registeredThemePresets = []ThemePreset{
	{
		ID:                PresetID12T,
		NameZH:            "12T 光学跳线台",
		NameEN:            "12T Optical Workbench",
		DescriptionZH:     "Obsidian Plum 暗夜梅紫与玫金光线跳线交互设计（当前默认，并随账号同步至移动端）",
		DescriptionEN:     "Obsidian Plum & Rose-Gold optical workbench layout (active default, synced across devices)",
		DefaultAppearance: "system",
	},
	{
		ID:                PresetIDN4,
		NameZH:            "N4 柔光陶瓷",
		NameEN:            "N4 Ceramic Neumorphism",
		DescriptionZH:     "单色柔光陶瓷新拟态与 145° 重点灰金属倒角界面（支持与 12T 随时无缝切换）",
		DescriptionEN:     "Soft monochrome ceramic neumorphism with 145° weighted-gray chamfer edges (switchable with 12T anytime)",
		DefaultAppearance: "light",
	},
	{
		ID:                PresetIDMinimal,
		NameZH:            "极简",
		NameEN:            "Minimal",
		DescriptionZH:     "极简风格：亮白卡片、天蓝高亮与浅灰画布的清爽远程工作台（随账号同步至 Android / iOS）",
		DescriptionEN:     "Minimal-style workbench with white cards, sky-blue accents and a soft grey canvas (synced to Android / iOS)",
		DefaultAppearance: "light",
	},
}

// RegisteredThemePresets returns a copy of all locally available theme presets.
func RegisteredThemePresets() []ThemePreset {
	out := make([]ThemePreset, len(registeredThemePresets))
	copy(out, registeredThemePresets)
	return out
}

// ResolveThemePreset normalizes empty, retired ("classic"), or unknown preset IDs to 12T.
func ResolveThemePreset(id string) ThemePreset {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, p := range registeredThemePresets {
		if p.ID == norm {
			return p
		}
	}
	return registeredThemePresets[0]
}

func (p ThemePreset) DisplayName(locale string) string {
	if strings.HasPrefix(strings.ToLower(locale), "zh") {
		return p.NameZH
	}
	return p.NameEN
}

func (p ThemePreset) DisplayDescription(locale string) string {
	if strings.HasPrefix(strings.ToLower(locale), "zh") {
		return p.DescriptionZH
	}
	return p.DescriptionEN
}

func appearanceModeToString(mode int) string {
	switch mode {
	case appearanceLight:
		return "light"
	case appearanceDark:
		return "dark"
	default:
		return "system"
	}
}

func appearanceStringToMode(val string) int {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "light":
		return appearanceLight
	case "dark":
		return appearanceDark
	default:
		return appearanceSystem
	}
}

func languageIdxToString(idx int) string {
	switch idx {
	case 1:
		return "zh-Hans"
	case 2:
		return "en"
	default:
		return "system"
	}
}

func languageStringToIdx(val string) int {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "zh-hans", "zh", "zh-cn":
		return 1
	case "en", "en-us":
		return 2
	default:
		return 0
	}
}
