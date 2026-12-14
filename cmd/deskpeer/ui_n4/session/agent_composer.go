package session

import (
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
	agentReadyToSend := (!hasOpt || opt.Selectable()) && ag.SelectedAgentID != "" && ag.CurrentCwd != ""
	hasReadyAtt, hasUploadingAtt := hasReadyOrUploadingAttachments(ag.PendingAttachments)
	draft := ag.Draft

	ui.Column(c).Key("n4-agent-composer-root").WidthPercent(100).AlignItems(ui.Center).Shrink(0).Children(func() {
		kit.Card(c, tok, 10, 12, 8, func() {
			if ag.Cockpit.LatestSnapshot != nil {
				ui.Box(c).Key("n4-agent-snap-banner").WidthPercent(100).Children(func() {
					renderAgentSnapshotBanner(c, tok, ag.Cockpit.LatestSnapshot, act, reduceMotion)
				})
			}
			if ag.Cockpit.SlashMenuOpen && len(ag.Cockpit.SlashCommands) > 0 {
				ui.Box(c).Key("n4-agent-slash-menu").WidthPercent(100).Children(func() {
					renderAgentSlashMenu(c, tok, ag.Cockpit, act, reduceMotion)
				})
			}
			if ag.Cockpit.AtMenuOpen {
				ui.Box(c).Key("n4-agent-at-menu").WidthPercent(100).Children(func() {
					renderAgentAtMenu(c, tok, ag.Cockpit, act, reduceMotion)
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
			if len(ag.PendingAttachments) > 0 {
				ui.Box(c).Key("n4-agent-att-strip").WidthPercent(100).Children(func() {
					renderAgentPendingAttachmentsStrip(c, tok, ag.PendingAttachments, act, reduceMotion)
				})
			}

			// Explicit key on the wrapper guarantees TextAreaBase keeps a stable
			// element ID even when slash/@ menus or attachment strips toggle above it.
			box := ui.Box(c).Key("n4-agent-composer-box").WidthPercent(100).Padding(8, 12).Radius(styles.RadiusMD)
			styles.ApplySurface(box, tok, styles.SurfaceGroove, false, box.FocusWithin()).Children(func() {
				ta := ui.TextAreaBase(c, &draft).
					Label(act.Translate("Prompt")).
					Placeholder(act.Translate("Ask the remote Agent CLI… (/ for commands, @ for files)")).
					Lines(2, 5).
					WidthPercent(100).
					FocusRing(false).
					FontSize(styles.TextBase).
					TextColor(tok.ColorTextPrimary).
					PlaceholderColor(tok.ColorTextMuted).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && (ag.Cockpit.SlashMenuOpen || ag.Cockpit.AtMenuOpen || ag.ModelPickerOpen || ag.EffortPickerOpen) {
							aAct.DismissComposerMenus()
							return true
						}
						if k.Key == ui.KeyTab && k.Mods == 0 && ag.Cockpit.SlashMenuOpen && len(ag.Cockpit.SlashCommands) > 0 {
							top := ag.Cockpit.SlashCommands[0]
							if uibridge.IsDeskPeerSlashShortcut(top.Command) {
								aAct.Cockpit.SelectSlashCommand(top.Command)
								k.SetText("")
							} else {
								k.SetText(top.Command + " ")
								aAct.Cockpit.SelectSlashCommand(top.Command)
							}
							return true
						}
						if k.Key != ui.KeyEnter {
							return false
						}
						if k.Mods != 0 && k.Mods != ui.Ctrl && k.Mods != ui.Super {
							return false
						}
						if ag.Running || !agentReadyToSend || hasUploadingAtt || (strings.TrimSpace(k.Text()) == "" && !hasReadyAtt) {
							return true
						}
						if aAct.SubmitDraft(k.Text()) {
							k.SetText("")
						}
						return true
					})
				if ag.ComposerHandle != nil {
					ta.Bind(ag.ComposerHandle)
				}
				if ag.ComposerFocusRequested {
					ta.Focus(ui.FocusOptions{PreventScroll: true})
					end := utf8.RuneCountInString(draft)
					ta.SetTextSelection(end, end)
				}
				if ta.Changed() {
					aAct.ChangeDraft(draft)
				}
			})

			renderAgentComposerFooterRow(c, tok, ag, opt, hasOpt, draft, agentReadyToSend, hasReadyAtt, hasUploadingAtt, act, reduceMotion)
		}).Width(840).MaxWidthPercent(100)
	})
}

func renderAgentComposerFooterRow(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	hasOpt bool,
	draft string,
	agentReadyToSend, hasReadyAtt, hasUploadingAtt bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	attachDisabled := !agentReadyToSend || ag.Running
	ui.Row(c).Key("n4-agent-composer-actions").WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
		renderAgentComposerIconAction(c, tok, "agent-attach-btn", icons.FileUpload, act.Translate("Attach"), attachDisabled, reduceMotion, aAct.PickAttachments)
		renderAgentComposerIconAction(c, tok, "agent-paste-btn", icons.Clipboard, act.Translate("Paste image"), attachDisabled, reduceMotion, aAct.PasteClipboardImage)
		renderAgentComposerCockpitTools(c, tok, ag, agentReadyToSend, act, reduceMotion)

		if hasOpt && (ag.SelectedAgentID != "" || len(opt.Modes) > 0) {
			kit.VerticalDivider(c, tok, 16)
			renderAgentModelEffortChips(c, tok, ag, opt, hasOpt, act, reduceMotion, true)
			if len(opt.Modes) > 0 {
				renderAgentComposerModeMenu(c, tok, ag, opt, act)
			}
		}

		ui.Box(c).Grow(1).MinWidth(4)
		if ag.Running {
			kit.DangerButton(c, tok, act.Translate("Stop"), true, kit.ButtonOpts{
				Height:       28,
				ReduceMotion: reduceMotion,
			}, aAct.CancelRun)
		} else {
			canSend := (strings.TrimSpace(draft) != "" || hasReadyAtt) && !hasUploadingAtt && agentReadyToSend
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
	btn := kit.IconKeycap(c, tok, ic, label, 26, true, false, reduceMotion, func() {
		if !disabled && onClick != nil {
			onClick()
		}
	}).Key(key).Tooltip(label)
	if disabled {
		btn.Disabled(true).Opacity(0.45)
	}
}

func renderAgentComposerModeMenu(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	act uibridge.SessionActions,
) {
	activeMode := ag.SelectedMode
	if activeMode == "" && len(opt.Modes) > 0 {
		activeMode = opt.Modes[0]
	}
	modeLabel := uibridge.FormatAgentModeLabel(activeMode, act.Translate)
	btn := ui.ButtonBase(c).
		Key("agent-mode-menu").
		Label(act.Translate("Agent mode")+": "+modeLabel).
		Tooltip(act.Translate("Agent mode")).
		Height(26).
		Padding(0, 9).
		Gap(4).
		Radius(styles.RadiusPill).
		AlignItems(ui.Center).
		Shrink(0)
	styles.ApplySurface(btn, tok, styles.SurfaceKeycap, btn.Hovered(), btn.Focused()).Children(func() {
		ui.Text(c, modeLabel).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
		ui.Icon(c, icons.SVG(icons.ChevronDown)).Size(12, 12).TextColor(tok.ColorTextMuted).Shrink(0)
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		for _, mv := range opt.Modes {
			modeVal := mv
			lbl := uibridge.FormatAgentModeLabel(modeVal, act.Translate)
			if m.Item(lbl).Radio(ag.SelectedMode == modeVal).Chosen() {
				act.Agent.SelectMode(modeVal)
			}
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorTopStart, Self: ui.AnchorBottomStart})
}
