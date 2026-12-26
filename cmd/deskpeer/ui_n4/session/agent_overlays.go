package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentOverlays(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	if !st.Agent.Active {
		return
	}
	if st.Agent.DirPickerOpen {
		renderAgentDirPickerModal(c, tok, st.Agent, act, reduceMotion)
	}
	if st.Agent.HistoryOpen {
		renderAgentHistoryDrawer(c, tok, st.Agent, act, reduceMotion)
	}
	if st.Agent.Cockpit.Diff.Open {
		renderAgentDiffDrawer(c, tok, st.Agent, act, reduceMotion)
	}
	if st.Agent.Cockpit.TasksOpen {
		renderAgentTasksDrawer(c, tok, st.Agent, act, reduceMotion)
	}
	if st.Agent.Cockpit.FilePreview.Open {
		renderAgentFilePreviewModal(c, tok, st.Agent.Cockpit.FilePreview, act, reduceMotion)
	}
	if st.Agent.Cockpit.PreviewArtifact != nil {
		renderAgentArtifactPreviewModal(c, tok, st.Agent.Cockpit.PreviewArtifact, act, reduceMotion)
	}
	if st.Agent.Cockpit.HandoffOpen {
		renderAgentHandoffModal(c, tok, st.Agent, act, reduceMotion)
	}
	if st.Agent.Cockpit.Review.Open {
		renderAgentCrossReviewModal(c, tok, st.Agent, act, reduceMotion)
	}
	if st.Agent.Cockpit.HostFilePicker.Open {
		renderAgentHostFileModal(c, tok, st.Agent.Cockpit.HostFilePicker, act, reduceMotion)
	}
	renderAgentUpgradeOverlays(c, tok, st.Agent, act, reduceMotion)
}
