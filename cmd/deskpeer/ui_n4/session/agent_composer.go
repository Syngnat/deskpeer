package session

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentComposer(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	hasOpt bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	svc := c.Services()
	agentReadyToSend := (!hasOpt || opt.Selectable()) && ag.SelectedAgentID != "" && ag.CurrentCwd != ""
	hasReadyAtt, hasBlockingAtt := pendingAttachmentSendFlags(ag.PendingAttachments)
	draft := ag.Draft
	canSend := (strings.TrimSpace(draft) != "" || hasReadyAtt) && !hasBlockingAtt && agentReadyToSend
	if agentReadyToSend && !ag.DirPickerOpen && !ag.HistoryOpen && !ag.ModelPickerOpen && !ag.EffortPickerOpen && !ag.Cockpit.HostFilePicker.Open {
		c.OnShortcut(ui.Cmd, ui.KeyV, func() {
			_ = uibridge.TryPasteAgentClipboardMedia(svc, aAct.AttachClipboardImage, aAct.AttachLocalFiles)
		})
	}

	var menuSyncedDraft *string
	menuAct := act
	menuAct.Agent.Cockpit.SelectSlashCommand = func(cmd string) {
		trimmed := strings.TrimSpace(cmd)
		if !uibridge.IsDeskPeerSlashShortcut(strings.ToLower(trimmed)) && trimmed != "" {
			if !strings.HasPrefix(trimmed, "/") {
				trimmed = "/" + trimmed
			}
			completed := trimmed + " "
			menuSyncedDraft = &completed
		} else {
			empty := ""
			menuSyncedDraft = &empty
		}
		aAct.Cockpit.SelectSlashCommand(cmd)
	}
	menuAct.Agent.Cockpit.SelectAtFile = func(path string) {
		completed := uibridge.ApplyAtCompletion(draft, path)
		menuSyncedDraft = &completed
		aAct.Cockpit.SelectAtFile(path)
	}

	composerRoot := ui.Column(c).Key("n4-agent-composer-root").WidthPercent(100).AlignItems(ui.Center).Shrink(0)
	composerRoot.Children(func() {
		kit.Card(c, tok, 10, 12, 8, func() {
			if ag.Cockpit.LatestSnapshot != nil {
				ui.Box(c).Key("n4-agent-snap-banner").WidthPercent(100).Children(func() {
					renderAgentSnapshotBanner(c, tok, ag.Cockpit.LatestSnapshot, act, reduceMotion)
				})
			}
			if ag.ExternalInProgress && !ag.Running {
				ui.Box(c).Key("n4-agent-external-live-bar").WidthPercent(100).Children(func() {
					renderAgentExternalLiveBar(c, tok, canSend, act, reduceMotion)
				})
			}
			if ag.Cockpit.SlashMenuOpen && len(ag.Cockpit.SlashCommands) > 0 {
				ui.Box(c).Key("n4-agent-slash-menu").WidthPercent(100).Children(func() {
					renderAgentSlashMenu(c, tok, ag.Cockpit, menuAct, reduceMotion)
				})
			}
			if ag.Cockpit.AtMenuOpen {
				ui.Box(c).Key("n4-agent-at-menu").WidthPercent(100).Children(func() {
					renderAgentAtMenu(c, tok, ag.Cockpit, menuAct, reduceMotion)
				})
			}
			if ag.ModelPickerOpen {
				ui.Box(c).Key("n4-agent-model-picker").WidthPercent(100).Children(func() {
					renderAgentModelPickerPanel(c, tok, ag, opt, hasOpt, act, reduceMotion)
				})
			}
			if ag.EffortPickerOpen {
				ui.Box(c).Key("n4-agent-effort-picker").WidthPercent(100).Children(func() {
					renderAgentEffortPickerPanel(c, tok, ag, opt, hasOpt, act, reduceMotion)
				})
			}
			if ag.CrewPoolOpen {
				ui.Box(c).Key("n4-agent-crew-pool").WidthPercent(100).Children(func() {
					renderAgentCrewPoolPanel(c, tok, ag, act, reduceMotion)
				})
			}
			if len(ag.PendingAttachments) > 0 {
				ui.Box(c).Key("n4-agent-att-strip").WidthPercent(100).Children(func() {
					renderAgentPendingAttachmentsStrip(c, tok, ag.PendingAttachments, act, reduceMotion)
				})
			}
			if len(ag.Cockpit.Upgrade.Queue) > 0 || ag.Cockpit.Upgrade.SteerPending {
				ui.Box(c).Key("n4-agent-queue-strip").WidthPercent(100).Children(func() {
					renderAgentQueueStrip(c, tok, ag.Cockpit.Upgrade, aAct.Cockpit.Upgrade, act.Translate, reduceMotion)
				})
			}

			box := ui.Box(c).Key("n4-agent-composer-box").WidthPercent(100).Padding(8, 12).Radius(styles.RadiusMD).
				ObserveInput(aAct.ObserveComposerInput)
			styles.ApplySurface(box, tok, styles.SurfaceGroove, false, box.FocusWithin()).Children(func() {
				if menuSyncedDraft != nil {
					draft = *menuSyncedDraft
				}
				ta := ui.TextAreaBase(c, &draft).
					Label(act.Translate("Prompt")).
					Placeholder(act.Translate("Ask the remote AI Agent… (/ for commands, @ for files)")).
					Lines(2, 5).
					WidthPercent(100).
					FocusRing(false).
					FontSize(styles.TextBase).
					TextColor(tok.ColorTextPrimary).
					PlaceholderColor(tok.ColorTextMuted).
					OnPaste(func(string) bool {
						if !agentReadyToSend {
							return false
						}
						return uibridge.TryPasteAgentClipboardMedia(svc, aAct.AttachClipboardImage, aAct.AttachLocalFiles)
					}).
					OnTextKey(func(k ui.TextKey) bool {
						return handleAgentComposerTextKey(k, ag, aAct, agentReadyToSend, hasReadyAtt, hasBlockingAtt)
					})
				if ag.ComposerHandle != nil {
					ta.Bind(ag.ComposerHandle)
				}
				if menuSyncedDraft != nil || ag.ComposerSyncPending {
					ta.ReplaceText(0, math.MaxInt, draft)
					ta.Focus(ui.FocusOptions{PreventScroll: true})
					end := utf8.RuneCountInString(draft)
					ta.SetTextSelection(end, end)
				} else if ag.ComposerFocusRequested {
					ta.Focus(ui.FocusOptions{PreventScroll: true})
					end := utf8.RuneCountInString(draft)
					ta.SetTextSelection(end, end)
				} else if ta.Changed() {
					aAct.ChangeDraft(draft)
				}
			})

			renderAgentComposerFooterRow(c, tok, ag, opt, hasOpt, draft, agentReadyToSend, hasReadyAtt, hasBlockingAtt, act, reduceMotion)
		}).Width(840).MaxWidthPercent(100)
	})
}

func renderAgentExternalLiveBar(
	c *ui.Context,
	tok styles.Tokens,
	canSend bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	kit.GrooveRow(c, tok, 6, 10, 8, styles.RadiusSM, func() {
		ui.Box(c).Width(7).Height(7).Radius(4).Background(tok.ColorFocusRingSolid).Shrink(0)
		ui.Text(c, act.Translate("External CLI is running — Send queues until current turn finishes")).
			FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary).
			Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		kit.KeycapButton(c, tok, act.Translate("Send Now"), kit.ButtonOpts{
			Key:          "n4-agent-send-now",
			Icon:         icons.ArrowRight,
			Height:       24,
			Disabled:     !canSend,
			ReduceMotion: reduceMotion,
		}, act.Agent.SendPromptNow)
	})
}

func renderAgentComposerFooterRow(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	hasOpt bool,
	draft string,
	agentReadyToSend, hasReadyAtt, hasBlockingAtt bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	attachDisabled := !agentReadyToSend
	ui.Row(c).Key("n4-agent-composer-actions").WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
		renderAgentAttachMenuButton(c, tok, attachDisabled, act, reduceMotion)
		renderAgentComposerCockpitTools(c, tok, ag, agentReadyToSend, act, reduceMotion)
		renderAgentWorktreeToggle(c, tok, ag.Cockpit.Upgrade, aAct.Cockpit.Upgrade, act.Translate, reduceMotion)
		renderAgentCrewComposerChip(c, tok, ag, act, reduceMotion)

		if hasOpt && (ag.SelectedAgentID != "" || len(opt.Modes) > 0) {
			kit.VerticalDivider(c, tok, 16)
			renderAgentModelEffortChips(c, tok, ag, opt, hasOpt, act, reduceMotion, true)
			renderAgentComposerModeMenu(c, tok, ag, opt, act)
		}

		ui.Box(c).Grow(1).MinWidth(4)
		ui.Text(c, act.Translate("Enter to send · Shift+Enter for new line")).
			FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().Shrink(1)
		if ag.Running {
			canQueue := (strings.TrimSpace(draft) != "" || hasReadyAtt) && !hasBlockingAtt
			if canQueue {
				kit.KeycapButton(c, tok, act.Translate("Queue"), kit.ButtonOpts{
					Height:       28,
					ReduceMotion: reduceMotion,
				}, func() { aAct.Cockpit.Upgrade.EnqueuePrompt(draft) })
				kit.PrimaryButton(c, tok, act.Translate("Steer"), kit.ButtonOpts{
					Icon:         icons.ArrowRight,
					Height:       28,
					ReduceMotion: reduceMotion,
				}, func() { aAct.Cockpit.Upgrade.SteerPrompt(draft) })
			}
			kit.DangerButton(c, tok, act.Translate("Stop"), true, kit.ButtonOpts{
				Height:       28,
				ReduceMotion: reduceMotion,
			}, aAct.CancelRun)
		} else {
			canSend := (strings.TrimSpace(draft) != "" || hasReadyAtt) && !hasBlockingAtt && agentReadyToSend
			kit.PrimaryButton(c, tok, act.Translate("Send"), kit.ButtonOpts{
				Icon:         icons.ArrowRight,
				Height:       28,
				Disabled:     !canSend,
				ReduceMotion: reduceMotion,
			}, aAct.SendPrompt)
		}
	})
}

func renderAgentComposerIconAction(
	c *ui.Context,
	tok styles.Tokens,
	key string,
	ic icons.Name,
	label string,
	disabled bool,
	reduceMotion bool,
	onClick func(),
) {
	c.Key(key)
	btn := kit.IconKeycap(c, tok, ic, label, 26, true, false, reduceMotion, func() {
		if !disabled && onClick != nil {
			onClick()
		}
	}).Tooltip(label)
	if disabled {
		btn.Disabled(true).Opacity(0.45)
	}
}

func handleAgentComposerTextKey(
	k ui.TextKey,
	ag uibridge.AgentSessionState,
	aAct uibridge.AgentSessionActions,
	agentReadyToSend, hasReadyAtt, hasBlockingAtt bool,
) bool {
	if ag.IMEComposing || aAct.IsIMEComposing() {
		switch k.Key {
		case ui.KeyEnter, ui.KeyUp, ui.KeyDown, ui.KeyTab, ui.KeyEscape:
			return false
		}
	}
	if k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0 {
		return false
	}
	ck := ag.Cockpit
	slashActive := ck.SlashMenuOpen && len(ck.SlashCommands) > 0
	atActive := ck.AtMenuOpen && len(ck.AtMatches) > 0

	if k.Key == ui.KeyEscape && (ck.SlashMenuOpen || ck.AtMenuOpen || ag.ModelPickerOpen || ag.EffortPickerOpen || ag.CrewPoolOpen) {
		aAct.DismissComposerMenus()
		return true
	}
	if k.Mods == 0 && (slashActive || atActive) {
		switch k.Key {
		case ui.KeyUp:
			aAct.Cockpit.StepComposerMenu(-1)
			return true
		case ui.KeyDown:
			aAct.Cockpit.StepComposerMenu(1)
			return true
		case ui.KeyTab:
			if slashActive {
				idx := clampMenuIdx(ck.ActiveMenuIndex, len(ck.SlashCommands))
				sel := ck.SlashCommands[idx]
				if uibridge.IsDeskPeerSlashShortcut(sel.Command) {
					aAct.Cockpit.SelectSlashCommand(sel.Command)
					k.SetText("")
				} else {
					k.SetText(sel.Command + " ")
					aAct.Cockpit.SelectSlashCommand(sel.Command)
				}
				return true
			}
			if atActive {
				idx := clampMenuIdx(ck.ActiveMenuIndex, len(ck.AtMatches))
				sel := ck.AtMatches[idx]
				k.SetText(uibridge.ApplyAtCompletion(k.Text(), sel.Path))
				aAct.Cockpit.SelectAtFile(sel.Path)
				return true
			}
		case ui.KeyEnter:
			if atActive {
				idx := clampMenuIdx(ck.ActiveMenuIndex, len(ck.AtMatches))
				sel := ck.AtMatches[idx]
				k.SetText(uibridge.ApplyAtCompletion(k.Text(), sel.Path))
				aAct.Cockpit.SelectAtFile(sel.Path)
				return true
			}
			if slashActive {
				idx := clampMenuIdx(ck.ActiveMenuIndex, len(ck.SlashCommands))
				sel := ck.SlashCommands[idx]
				if uibridge.IsDeskPeerSlashShortcut(sel.Command) {
					aAct.Cockpit.SelectSlashCommand(sel.Command)
					k.SetText("")
					return true
				}
				if idx > 0 || !strings.EqualFold(strings.TrimSpace(k.Text()), sel.Command) {
					k.SetText(sel.Command + " ")
					aAct.Cockpit.SelectSlashCommand(sel.Command)
					return true
				}
			}
		}
	}
	if k.Key != ui.KeyEnter {
		return false
	}
	if k.Mods != 0 && k.Mods != ui.Ctrl && k.Mods != ui.Super {
		return false
	}
	if !agentReadyToSend || hasBlockingAtt || (strings.TrimSpace(k.Text()) == "" && !hasReadyAtt) {
		return true
	}
	if ag.Running {
		if aAct.EnqueuePrompt(k.Text()) {
			k.SetText("")
		}
		return true
	}
	if aAct.SubmitDraft(k.Text()) {
		k.SetText("")
	}
	return true
}

func clampMenuIdx(idx, n int) int {
	if n <= 0 || idx < 0 || idx >= n {
		return 0
	}
	return idx
}
