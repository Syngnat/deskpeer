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
	svc := c.Services()
	agentReadyToSend := (!hasOpt || opt.Selectable()) && ag.SelectedAgentID != "" && ag.CurrentCwd != ""
	hasReadyAtt, hasUploadingAtt := hasReadyOrUploadingAttachments(ag.PendingAttachments)
	draft := ag.Draft
	if agentReadyToSend && !ag.DirPickerOpen && !ag.HistoryOpen && !ag.ModelPickerOpen && !ag.EffortPickerOpen && !ag.Cockpit.HostFilePicker.Open {
		c.OnShortcut(ui.Cmd, ui.KeyV, func() {
			_ = uibridge.TryPasteAgentClipboardMedia(svc, aAct.AttachClipboardImage, aAct.AttachLocalFiles)
		})
	}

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
			if len(ag.Cockpit.Upgrade.Queue) > 0 || ag.Cockpit.Upgrade.SteerPending {
				ui.Box(c).Key("n4-agent-queue-strip").WidthPercent(100).Children(func() {
					renderAgentQueueStrip(c, tok, ag.Cockpit.Upgrade, aAct.Cockpit.Upgrade, act.Translate, reduceMotion)
				})
			}

			// Explicit key on the wrapper guarantees TextAreaBase keeps a stable
			// element ID even when slash/@ menus or attachment strips toggle above it.
			box := ui.Box(c).Key("n4-agent-composer-box").WidthPercent(100).Padding(8, 12).Radius(styles.RadiusMD)
			styles.ApplySurface(box, tok, styles.SurfaceGroove, false, box.FocusWithin()).Children(func() {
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
	attachDisabled := !agentReadyToSend
	ui.Row(c).Key("n4-agent-composer-actions").WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
		renderAgentAttachMenuButton(c, tok, attachDisabled, act, reduceMotion)
		renderAgentComposerCockpitTools(c, tok, ag, agentReadyToSend, act, reduceMotion)
		renderAgentWorktreeToggle(c, tok, ag.Cockpit.Upgrade, aAct.Cockpit.Upgrade, act.Translate, reduceMotion)

		if hasOpt && (ag.SelectedAgentID != "" || len(opt.Modes) > 0) {
			kit.VerticalDivider(c, tok, 16)
			renderAgentModelEffortChips(c, tok, ag, opt, hasOpt, act, reduceMotion, true)
			renderAgentComposerModeMenu(c, tok, ag, opt, act)
		}

		ui.Box(c).Grow(1).MinWidth(4)
		if ag.Running {
			hasDraft := strings.TrimSpace(draft) != ""
			if hasDraft {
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

func renderAgentAttachMenuButton(
	c *ui.Context,
	tok styles.Tokens,
	disabled bool,
	act uibridge.SessionActions,
	_ bool,
) {
	label := act.Translate("Attach")
	btn := ui.ButtonBase(c).
		Key("agent-attach-btn").
		Label(label).
		Tooltip(label).
		Size(26, 26).
		Radius(styles.RadiusPill).
		Center().
		Shrink(0).
		Disabled(disabled)
	if disabled {
		btn.Opacity(0.45)
	}
	styles.ApplySurface(btn, tok, styles.SurfaceKeycap, btn.Hovered(), btn.Focused()).Children(func() {
		ui.Icon(c, icons.SVG(icons.FileUpload)).Size(14, 14).TextColor(tok.ColorTextSecondary)
	})
	localTitle := act.Translate("Local files (This device)")
	localDesc := act.Translate("Choose images or files from this computer to upload")
	remoteTitle := act.Translate("Remote PC files (Host)")
	remoteDesc := act.Translate("Browse and attach files already on the remote computer")
	btn.PopoverMenuButton(func(m *ui.Menu) {
		renderAttachMenuItem := func(ic icons.Name, title, desc string) bool {
			return m.Item(title).Subtitle(desc).Content(func(x ui.MenuItemContent) {
				ui.Row(x.Context).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Icon(x.Context, icons.SVG(ic)).Size(15, 15).TextColor(x.Text).Shrink(0)
					ui.Column(x.Context).Grow(1).Gap(2).Children(func() {
						ui.Text(x.Context, title).FontSize(styles.TextSM).FontWeight(500).TextColor(x.Text)
						ui.Text(x.Context, desc).FontSize(styles.TextXS).TextColor(x.Muted)
					})
				})
			}).Chosen()
		}
		if renderAttachMenuItem(icons.Laptop, localTitle, localDesc) && !disabled {
			act.Agent.PickAttachments()
		}
		if renderAttachMenuItem(icons.Monitor, remoteTitle, remoteDesc) && !disabled {
			act.Agent.Cockpit.OpenHostFilePicker()
		}
	}, ui.PopoverMenuButtonOptions{
		At:   ui.AnchorTopStart,
		Self: ui.AnchorBottomStart,
		Panel: func(panel ui.Element) {
			panel.Padding(6, 6).Radius(styles.RadiusMD).MinWidth(300)
		},
		Item: func(item ui.Element) {
			item.Padding(8, 12).Radius(styles.RadiusSM)
		},
	})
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
	activeTier := uibridge.NormalizeAgentModeTier(activeMode)
	modeLabel := uibridge.FormatAgentModeLabel(activeTier, act.Translate)
	disabled := !opt.Selectable() || ag.Running
	tip := act.Translate("Agent mode")
	if ag.Running {
		tip = act.Translate("Available after current turn finishes")
	}
	btn := ui.ButtonBase(c).
		Key("agent-mode-menu").
		Label(act.Translate("Agent mode")+": "+modeLabel).
		Tooltip(tip).
		Height(26).
		Padding(0, 9).
		Gap(4).
		Radius(styles.RadiusPill).
		AlignItems(ui.Center).
		Shrink(0).
		Disabled(disabled)
	if disabled {
		btn.Opacity(0.45)
	}
	labelColor := tok.ColorTextPrimary
	chevColor := tok.ColorTextMuted
	if activeTier == uibridge.AgentModeFullAccess {
		labelColor = tok.ColorWarning
		chevColor = tok.ColorWarning
	}
	styles.ApplySurface(btn, tok, styles.SurfaceKeycap, btn.Hovered(), btn.Focused()).Children(func() {
		ui.Text(c, modeLabel).FontSize(styles.TextXS).FontWeight(600).TextColor(labelColor).SingleLine()
		ui.Icon(c, icons.SVG(icons.ChevronDown)).Size(12, 12).TextColor(chevColor).Shrink(0)
	})
	options := uibridge.AgentPermissionModeOptions(act.Translate)
	btn.PopoverMenuButton(func(m *ui.Menu) {
		for _, item := range options {
			entry := item
			selected := activeTier == entry.ID
			wireVal := uibridge.ResolveAgentModeWireValue(entry.ID, opt.Modes)
			mi := m.Item(entry.Title).Subtitle(entry.Description).Content(func(x ui.MenuItemContent) {
				titleColor := x.Text
				descColor := x.Muted
				checkColor := x.Text
				if entry.Dangerous && !x.Highlighted {
					titleColor = tok.ColorWarning
					descColor = tok.ColorWarning
					checkColor = tok.ColorWarning
				}
				ui.Row(x.Context).WidthPercent(100).AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Column(x.Context).Grow(1).Gap(2).Children(func() {
						ui.Text(x.Context, entry.Title).FontSize(styles.TextSM).FontWeight(500).TextColor(titleColor)
						ui.Text(x.Context, entry.Description).FontSize(styles.TextXS).TextColor(descColor)
					})
					if selected {
						ui.Icon(x.Context, icons.SVG(icons.Check)).Size(14, 14).TextColor(checkColor).Shrink(0)
					}
				})
			})
			if mi.Chosen() {
				act.Agent.SelectMode(wireVal)
			}
		}
	}, ui.PopoverMenuButtonOptions{
		At:   ui.AnchorTopStart,
		Self: ui.AnchorBottomStart,
		Panel: func(panel ui.Element) {
			panel.Padding(6, 6).Radius(styles.RadiusMD).MinWidth(320)
		},
		Item: func(item ui.Element) {
			item.Padding(8, 12).Radius(styles.RadiusSM)
		},
	})
}
