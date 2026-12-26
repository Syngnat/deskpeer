package mcpsrv

import _ "embed"

//go:embed skill_deskpeer.md
var embeddedSkillMarkdown string

// OfficialSkillMarkdown returns the canonical DeskPeer Agent Skill markdown
// (embedded in the binary so one-click Skill installation works standalone).
func OfficialSkillMarkdown() string {
	return embeddedSkillMarkdown
}
