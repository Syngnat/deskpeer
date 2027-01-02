package uibridge

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// FormatAgentModelEffortPillLabel formats the unified AGY-style composer chip
// label ("Model · Effort", or just "Model" when reasoning efforts are absent).
func FormatAgentModelEffortPillLabel(
	opt AgentOption,
	selectedModel, selectedEffort string,
	tr func(string) string,
) string {
	modelLbl := FormatSelectedAgentModelLabel(opt, selectedModel, tr)
	efforts, _ := EffectiveAgentModelEfforts(opt, selectedModel)
	if len(efforts) == 0 {
		return modelLbl
	}
	effLbl := FormatSelectedAgentEffortLabel(opt, selectedModel, selectedEffort, tr)
	if effLbl == "" {
		return modelLbl
	}
	return modelLbl + " · " + effLbl
}

// PopulateAgentModelEffortMenu fills an AGY-style cascading PopoverMenuButton
// where clicking opens the model list and models supporting reasoning efforts
// expand a Thinking effort submenu right next to the model name.
func PopulateAgentModelEffortMenu(
	m *ui.Menu,
	opt AgentOption,
	selectedModel, selectedEffort string,
	tr func(string) string,
	onSelectModel func(string),
	onSelectEffort func(string),
	onOpenCustom func(),
) {
	if m == nil {
		return
	}
	if tr == nil {
		tr = func(s string) string { return s }
	}
	applyPair := func(modelID, effort string) {
		if onSelectModel != nil {
			onSelectModel(modelID)
		}
		if onSelectEffort != nil {
			onSelectEffort(effort)
		}
	}

	models := EffectiveAgentModels(opt)
	isDefaultModel := strings.TrimSpace(selectedModel) == ""

	// AGY-style top section heading ("Model")
	m.Item(tr("Model")).Disabled(true)

	selectedInCatalog := isDefaultModel
	for _, item := range models {
		model := item
		isCur := strings.EqualFold(strings.TrimSpace(selectedModel), strings.TrimSpace(model.ID))
		if isCur {
			selectedInCatalog = true
		}
		title := strings.TrimSpace(model.Label)
		if title == "" {
			title = model.ID
		}
		efforts, modelDefEff := EffectiveAgentModelEfforts(opt, model.ID)
		if len(efforts) > 0 {
			trailing := ""
			if isCur {
				trailing = FormatSelectedAgentEffortLabel(opt, model.ID, selectedEffort, tr)
			} else if modelDefEff != "" {
				trailing = FormatAgentEffortLabel(modelDefEff, tr)
			}
			sub := m.Submenu(title, func(sm *ui.Menu) {
				populateEffortSubmenu(sm, efforts, modelDefEff, isCur, selectedEffort, tr, func(eff string) {
					applyPair(model.ID, eff)
				})
			}).Radio(isCur)
			if trailing != "" {
				sub.Trailing(trailing)
			}
			if desc := strings.TrimSpace(model.Description); desc != "" {
				sub.Tooltip(desc)
			}
		} else {
			it := m.Item(title).Radio(isCur)
			if desc := strings.TrimSpace(model.Description); desc != "" {
				it.Tooltip(desc)
			}
			if it.Chosen() {
				applyPair(model.ID, "")
			}
		}
	}

	if !selectedInCatalog && strings.TrimSpace(selectedModel) != "" {
		cur := strings.TrimSpace(selectedModel)
		efforts, defEff := EffectiveAgentModelEfforts(opt, cur)
		if len(efforts) > 0 {
			sub := m.Submenu(cur, func(sm *ui.Menu) {
				populateEffortSubmenu(sm, efforts, defEff, true, selectedEffort, tr, func(eff string) {
					applyPair(cur, eff)
				})
			}).Radio(true).Trailing(FormatSelectedAgentEffortLabel(opt, cur, selectedEffort, tr))
			_ = sub
		} else if m.Item(cur).Radio(true).Chosen() {
			applyPair(cur, "")
		}
	}

	m.Separator()
	defModelTitle := tr("Agent Default")
	if strings.TrimSpace(opt.DefaultModel) != "" {
		defModelTitle = fmt.Sprintf("%s (%s)", tr("Agent Default"), FormatSelectedAgentModelLabel(opt, opt.DefaultModel, tr))
	}
	defEfforts, defDefaultEff := EffectiveAgentModelEfforts(opt, "")
	if len(defEfforts) > 0 {
		trailing := ""
		if isDefaultModel {
			trailing = FormatSelectedAgentEffortLabel(opt, "", selectedEffort, tr)
		} else if defDefaultEff != "" {
			trailing = FormatAgentEffortLabel(defDefaultEff, tr)
		}
		sub := m.Submenu(defModelTitle, func(sm *ui.Menu) {
			populateEffortSubmenu(sm, defEfforts, defDefaultEff, isDefaultModel, selectedEffort, tr, func(eff string) {
				applyPair("", eff)
			})
		}).Radio(isDefaultModel)
		if trailing != "" {
			sub.Trailing(trailing)
		}
	} else if m.Item(defModelTitle).Radio(isDefaultModel).Chosen() {
		applyPair("", "")
	}

	if onOpenCustom != nil {
		if m.Item(tr("Custom model ID…")).Chosen() {
			onOpenCustom()
		}
	}
}

func populateEffortSubmenu(
	sm *ui.Menu,
	efforts []string,
	defEff string,
	isActiveModel bool,
	selectedEffort string,
	tr func(string) string,
	onPick func(string),
) {
	sm.Item(tr("Thinking effort")).Disabled(true)
	for _, eff := range efforts {
		e := eff
		active := isActiveModel && (strings.EqualFold(strings.TrimSpace(selectedEffort), strings.TrimSpace(e)) ||
			(strings.TrimSpace(selectedEffort) == "" && strings.EqualFold(strings.TrimSpace(defEff), strings.TrimSpace(e))))
		if sm.Item(FormatAgentEffortLabel(e, tr)).Radio(active).Chosen() {
			onPick(e)
		}
	}
	sm.Separator()
	defLbl := tr("Agent Default")
	if strings.TrimSpace(defEff) != "" {
		defLbl = fmt.Sprintf("%s (%s)", tr("Default"), FormatAgentEffortLabel(defEff, tr))
	}
	if sm.Item(defLbl).Radio(isActiveModel && strings.TrimSpace(selectedEffort) == "").Chosen() {
		onPick("")
	}
}

// AgentTimelineTurn represents one user turn marker along the AGY-style
// vertical conversation timeline rail.
type AgentTimelineTurn struct {
	Index      int
	Total      int
	MsgID      string
	Snippet    string
	ImageCount int
}

// ExtractAgentTimelineTurns collects user turns (or assistant fallbacks when a
// restored transcript contains only assistant replies) for the vertical dot
// timeline rail.
func ExtractAgentTimelineTurns(messages []AgentChatMessageState) []AgentTimelineTurn {
	var turns []AgentTimelineTurn
	for _, m := range messages {
		if m.Role != "user" {
			continue
		}
		turns = append(turns, makeTimelineTurn(m))
	}
	if len(turns) == 0 {
		for _, m := range messages {
			if strings.TrimSpace(m.Text) == "" && len(m.Tools) == 0 {
				continue
			}
			turns = append(turns, makeTimelineTurn(m))
		}
	}
	total := len(turns)
	for i := range turns {
		turns[i].Index = i + 1
		turns[i].Total = total
	}
	return turns
}

func makeTimelineTurn(m AgentChatMessageState) AgentTimelineTurn {
	imgCount := 0
	for _, att := range m.Attachments {
		if att.IsImage {
			imgCount++
		}
	}
	snippet := strings.TrimSpace(strings.ReplaceAll(m.Text, "\n", " "))
	for strings.Contains(snippet, "  ") {
		snippet = strings.ReplaceAll(snippet, "  ", " ")
	}
	runes := []rune(snippet)
	if len(runes) > 64 {
		snippet = string(runes[:64]) + "…"
	}
	if snippet == "" && imgCount > 0 {
		snippet = fmt.Sprintf("(%d images)", imgCount)
	} else if snippet != "" && imgCount > 0 {
		snippet = fmt.Sprintf("%s (%d images)", snippet, imgCount)
	}
	if snippet == "" {
		snippet = m.ID
	}
	return AgentTimelineTurn{
		MsgID:      m.ID,
		Snippet:    snippet,
		ImageCount: imgCount,
	}
}

// CollectAgentArtifacts gathers unique artifacts across the active conversation
// messages (most recent first) for the AGY-style right Overview panel.
func CollectAgentArtifacts(messages []AgentChatMessageState) []AgentArtifactState {
	seen := make(map[string]struct{})
	var out []AgentArtifactState
	for i := len(messages) - 1; i >= 0; i-- {
		for j := len(messages[i].Artifacts) - 1; j >= 0; j-- {
			art := messages[i].Artifacts[j]
			key := strings.TrimSpace(art.ID)
			if key == "" {
				key = strings.TrimSpace(art.RelPath)
			}
			if key == "" {
				continue
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, art)
		}
	}
	return out
}

// Section keys for AGY-style inline collapsible Overview panel sections.
const (
	OverviewSectionReview       = "review"
	OverviewSectionReviewAll    = "review_all"
	OverviewSectionCollab       = "collab"
	OverviewSectionCrossReview  = "cross_review"
	OverviewSectionHandoff      = "handoff"
	OverviewSectionTasks        = "tasks"
	OverviewSectionTasksAll     = "tasks_all"
	OverviewSectionArtifacts    = "artifacts"
	OverviewSectionArtifactsAll = "artifacts_all"
	OverviewSectionCrew         = "crew"
)

// IsOverviewSectionExpanded reports whether a right-hand Overview accordion section
// (or per-item inline detail / See-all toggle) is currently expanded.
func IsOverviewSectionExpanded(expanded map[string]bool, key string) bool {
	if expanded != nil {
		if v, ok := expanded[key]; ok {
			return v
		}
	}
	switch key {
	case OverviewSectionCollab, OverviewSectionTasks, OverviewSectionArtifacts, OverviewSectionCrew:
		return true
	default:
		return false
	}
}
