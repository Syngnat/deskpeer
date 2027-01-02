package uibridge

import "github.com/egoist/mygo/ui"

func (a AgentSessionActions) Safe() AgentSessionActions {
	out := a
	if out.SelectAgent == nil {
		out.SelectAgent = func(string) {}
	}
	if out.SelectMode == nil {
		out.SelectMode = func(string) {}
	}
	if out.SelectModel == nil {
		out.SelectModel = func(string) {}
	}
	if out.SelectEffort == nil {
		out.SelectEffort = func(string) {}
	}
	if out.ToggleModelPicker == nil {
		out.ToggleModelPicker = func() {}
	}
	if out.ChangeModelQuery == nil {
		out.ChangeModelQuery = func(string) {}
	}
	if out.ToggleEffortPicker == nil {
		out.ToggleEffortPicker = func() {}
	}
	if out.SwitchViewMode == nil {
		out.SwitchViewMode = func(int) {}
	}
	if out.RefreshCatalog == nil {
		out.RefreshCatalog = func() {}
	}
	if out.ToggleDirPicker == nil {
		out.ToggleDirPicker = func() {}
	}
	if out.ChangeWorkspaceQuery == nil {
		out.ChangeWorkspaceQuery = func(string) {}
	}
	if out.ToggleSidebar == nil {
		out.ToggleSidebar = func() {}
	}
	if out.ResizeSidebar == nil {
		out.ResizeSidebar = func(float32) {}
	}
	if out.ToggleOverview == nil {
		out.ToggleOverview = func() {}
	}
	if out.ToggleOverviewSection == nil {
		out.ToggleOverviewSection = func(string) {}
	}
	if out.ScrollToMessage == nil {
		out.ScrollToMessage = func(string) {}
	}
	if out.ScrollToBottom == nil {
		out.ScrollToBottom = func() {}
	}
	if out.ToggleSidebarGroup == nil {
		out.ToggleSidebarGroup = func(string) {}
	}
	if out.ToggleSidebarShowAll == nil {
		out.ToggleSidebarShowAll = func(string) {}
	}
	if out.SetSidebarShowEmpty == nil {
		out.SetSidebarShowEmpty = func(bool) {}
	}
	if out.ToggleSidebarAddRoot == nil {
		out.ToggleSidebarAddRoot = func() {}
	}
	if out.ChangeSidebarQuery == nil {
		out.ChangeSidebarQuery = func(string) {}
	}
	if out.NewChatInWorkspace == nil {
		out.NewChatInWorkspace = func(string) {}
	}
	if out.SelectCwd == nil {
		out.SelectCwd = func(string) {}
	}
	if out.BrowseSubdir == nil {
		out.BrowseSubdir = func(string) {}
	}
	if out.AuthorizeRoot == nil {
		out.AuthorizeRoot = func(string) {}
	}
	if out.ChangeRemoteRoot == nil {
		out.ChangeRemoteRoot = func(string) {}
	}
	if out.ToggleHistory == nil {
		out.ToggleHistory = func() {}
	}
	if out.SetHistoryScope == nil {
		out.SetHistoryScope = func(int) {}
	}
	if out.SetHistoryOrigin == nil {
		out.SetHistoryOrigin = func(string) {}
	}
	if out.SetArchiveFilter == nil {
		out.SetArchiveFilter = func(string) {}
	}
	if out.ChangeHistoryQuery == nil {
		out.ChangeHistoryQuery = func(string) {}
	}
	if out.SelectHistory == nil {
		out.SelectHistory = func(string, string) {}
	}
	if out.NewChat == nil {
		out.NewChat = func() {}
	}
	if out.ChangeDraft == nil {
		out.ChangeDraft = func(string) {}
	}
	if out.DismissComposerMenus == nil {
		out.DismissComposerMenus = func() {}
	}
	if out.SendPrompt == nil {
		out.SendPrompt = func() {}
	}
	if out.SendPromptNow == nil {
		out.SendPromptNow = out.SendPrompt
	}
	if out.EnqueuePrompt == nil {
		out.EnqueuePrompt = func(text string) bool {
			if out.Cockpit.Upgrade.EnqueuePrompt != nil {
				out.Cockpit.Upgrade.EnqueuePrompt(text)
				return true
			}
			return false
		}
	}
	if out.SubmitDraft == nil {
		out.SubmitDraft = func(text string) bool {
			out.ChangeDraft(text)
			out.SendPrompt()
			return true
		}
	}
	if out.ObserveComposerInput == nil {
		out.ObserveComposerInput = func(ui.InputEvent) {}
	}
	if out.IsIMEComposing == nil {
		out.IsIMEComposing = func() bool { return false }
	}
	return out.safeInteractionAndPty()
}

func (a AgentSessionActions) safeInteractionAndPty() AgentSessionActions {
	out := a
	if out.CancelRun == nil {
		out.CancelRun = func() {}
	}
	if out.ToggleToolCard == nil {
		out.ToggleToolCard = func(string, string) {}
	}
	if out.ToggleToolFullOutput == nil {
		out.ToggleToolFullOutput = func(string, string) {}
	}
	if out.ToggleTimelineGroup == nil {
		out.ToggleTimelineGroup = func(string, string) {}
	}
	if out.ToggleApprovalsGroup == nil {
		out.ToggleApprovalsGroup = func(string, string) {}
	}
	if out.ToggleThinking == nil {
		out.ToggleThinking = func(string) {}
	}
	if out.CopyText == nil {
		out.CopyText = func(string) {}
	}
	if out.PickAttachments == nil {
		out.PickAttachments = func() {}
	}
	if out.PasteClipboardImage == nil {
		out.PasteClipboardImage = func() {}
	}
	if out.AttachClipboardImage == nil {
		out.AttachClipboardImage = func([]byte) {}
	}
	if out.AttachLocalFiles == nil {
		out.AttachLocalFiles = func([]string) {}
	}
	if out.RetryAttachment == nil {
		out.RetryAttachment = func(string) {}
	}
	if out.RemoveAttachment == nil {
		out.RemoveAttachment = func(string) {}
	}
	if out.RetryMessage == nil {
		out.RetryMessage = func(string) {}
	}
	if out.DismissError == nil {
		out.DismissError = func() {}
	}
	if out.ChangePtyDraft == nil {
		out.ChangePtyDraft = func(string) {}
	}
	if out.SubmitPtyDraft == nil {
		out.SubmitPtyDraft = func() {}
	}
	if out.SendPtyKey == nil {
		out.SendPtyKey = func(string) {}
	}
	if out.HandlePtyInput == nil {
		out.HandlePtyInput = func(ui.InputEvent) bool { return false }
	}
	if out.HandlePtyPointer == nil {
		out.HandlePtyPointer = func(ui.InputEvent, float32, float32, float32, float32) bool { return false }
	}
	if out.ResizePty == nil {
		out.ResizePty = func(int, int) {}
	}
	if out.PastePty == nil {
		out.PastePty = func() {}
	}
	if out.CopyPtyOutput == nil {
		out.CopyPtyOutput = func() {}
	}
	if out.SelectAllPty == nil {
		out.SelectAllPty = func() {}
	}
	if out.ClearPty == nil {
		out.ClearPty = func() {}
	}
	if out.RestartPty == nil {
		out.RestartPty = func() {}
	}
	if out.ExitPty == nil {
		out.ExitPty = func() {}
	}
	out.Cockpit = out.Cockpit.Safe()
	out.fillCrewActionDefaults()
	return out
}
