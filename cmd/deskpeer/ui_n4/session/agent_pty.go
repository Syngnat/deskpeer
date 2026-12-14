package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentPTYStage(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	ag := st.Agent
	aAct := act.Agent
	opt, hasOpt := activeAgentOption(ag)
	ptyInputDisabled := ag.PtyExited || !ag.PtyReady

	ui.Column(c).Fill().Padding(14).Gap(8).Background(tok.ColorStageBG).Children(func() {
		renderAgentPTYHeaderBar(c, tok, ag, opt, hasOpt, act, aAct, reduceMotion)
		renderAgentPTYKeysBar(c, tok, ag, opt, hasOpt, ptyInputDisabled, act, aAct, reduceMotion)
		if ag.ModelPickerOpen {
			ui.Box(c).Key("n4-agent-pty-model-picker").WidthPercent(100).Shrink(0).Children(func() {
				renderAgentModelPickerPanel(c, tok, ag, opt, hasOpt, act, reduceMotion)
			})
		}
		if ag.EffortPickerOpen {
			ui.Box(c).Key("n4-agent-pty-effort-picker").WidthPercent(100).Shrink(0).Children(func() {
				renderAgentEffortPickerPanel(c, tok, ag, opt, hasOpt, act, reduceMotion)
			})
		}
		renderAgentPTYBanners(c, tok, ag, act, aAct, reduceMotion)

		uibridge.ApplyAutoScroll(ag.PtyScroll, ag.PtyScrollFollow, false)
		caretRect := uibridge.ComputeTerminalCaretRect(ag.PtyCurRow, ag.PtyCurCol, ag.PtyScroll, 12, 12, styles.TextSM, 1.45)
		ptyCursor := ui.CursorText
		if ag.PtyMouseTracking {
			ptyCursor = ui.CursorPointer
		}
		ptyScroll := ui.Scroll(c).Key("n4-agent-pty-scroll").WidthPercent(100).Grow(1).MinHeight(0).Padding(12).Radius(styles.RadiusMD).
			Background(tok.ColorStageSurface).Border(1, tok.ColorStageBorder).
			KeepScrollbars(true).
			ScrollbarStyle(styles.ScrollbarStyle(tok, true)).
			Cursor(ptyCursor).
			Focusable().
			TextCaret(caretRect).
			ContextMenu(func(m *ui.Menu) {
				if m.Item(act.Translate("Copy")).Chosen() {
					aAct.CopyPtyOutput()
				}
				if m.Item(act.Translate("Paste")).Disabled(ptyInputDisabled).Chosen() {
					aAct.PastePty()
				}
				m.Separator()
				if m.Item(act.Translate("Select all")).Chosen() {
					aAct.SelectAllPty()
				}
				if m.Item(act.Translate("Clear")).Chosen() {
					aAct.ClearPty()
				}
			}).
			HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputPointerMove || ev.Kind == ui.InputPointerUp || ev.Kind == ui.InputScroll {
					if ev.Kind == ui.InputPointerDown && ag.PtyHandle != nil {
						ag.PtyHandle.Focus(c)
					}
					return aAct.HandlePtyPointer(ev, 12, 12, styles.TextSM, 1.45)
				}
				return aAct.HandlePtyInput(ev)
			})
		if ag.PtyHandle != nil {
			ptyScroll.Bind(ag.PtyHandle)
		}
		if ag.PtyFocusRequested {
			ptyScroll.Focus(ui.FocusOptions{PreventScroll: true})
		}
		if ag.PtyScroll != nil {
			ptyScroll.TrackScroll(ag.PtyScroll)
		}
		if cols, rows, ok := uibridge.EstimateAgentPtySize(ptyScroll.Bounds(), 12, 12, styles.TextSM, 1.45); ok {
			aAct.ResizePty(cols, rows)
		}
		ptyScroll.Children(func() {
			spans := uibridge.BuildTerminalRichSpans(ag.PtyStyledLines, ag.PtyLines, ag.PtyCurRow, ag.PtyCurCol, ag.PtyReady && !ag.PtyExited, ag.PtySelection, true, tok.ColorStageText, tok.ColorStageSurface)
			if len(spans) == 0 {
				ui.Text(c, act.Translate("Waiting for Agent CLI terminal…")).Font(styles.TerminalFontFamily).FontSize(styles.TextSM).LineHeight(1.45).TextColor(tok.ColorStageMuted)
			} else {
				ui.RichText(c, spans...).Font(styles.TerminalFontFamily).FontSize(styles.TextSM).LineHeight(1.45).TextColor(tok.ColorStageText)
			}
		})

		ui.Row(c).Key("n4-agent-pty-input-row").WidthPercent(100).Gap(8).AlignItems(ui.End).Shrink(0).Children(func() {
			ui.Box(c).Key("n4-agent-pty-input-box").Grow(1).MinWidth(0).Children(func() {
				kit.CommandTextArea(c, tok, ag.PtyDraft, kit.CommandTextAreaOpts{
					Placeholder: act.Translate("Send input to Agent CLI…"),
					Font:        styles.TerminalFontFamily,
					MinLines:    1,
					MaxLines:    6,
					MinHeight:   36,
					Disabled:    ptyInputDisabled,
					OnChange:    aAct.ChangePtyDraft,
					OnSubmit: func(text string) {
						aAct.ChangePtyDraft(text)
						aAct.SubmitPtyDraft()
					},
				})
			})
			kit.PrimaryButton(c, tok, act.Translate("Send"), kit.ButtonOpts{
				Height:       36,
				Disabled:     ptyInputDisabled,
				ReduceMotion: reduceMotion,
			}, aAct.SubmitPtyDraft)
		})
	})
}

func renderAgentPTYHeaderBar(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	hasOpt bool,
	act uibridge.SessionActions,
	aAct uibridge.AgentSessionActions,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		badge := act.Translate("Agent PTY")
		if hasOpt && opt.Name != "" {
			badge += " · " + opt.Name
		} else if ag.SelectedAgentID != "" {
			badge += " · " + ag.SelectedAgentID
		}
		tone := styles.ToneSuccess
		if ag.PtyExited {
			tone = styles.ToneWarning
		}
		kit.StatusPill(c, tok, badge, tone, ag.PtyReady && !ag.PtyExited)
		if ag.PtyMouseTracking && ag.PtyReady && !ag.PtyExited {
			kit.StatusPill(c, tok, act.Translate("TUI Mouse"), styles.ToneAccent, true).
				Tooltip(act.Translate("Interactive TUI mode — click or scroll directly; hold Shift to select text."))
		}

		if ag.PtyTitle != "" {
			ui.Text(c, ag.PtyTitle).FontSize(styles.TextXS).TextColor(tok.ColorStageMuted).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
		} else if ag.CurrentCwd != "" {
			ui.Text(c, ag.CurrentCwd).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorStageMuted).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
		} else {
			ui.Box(c).Grow(1).MinWidth(0)
		}

		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			kit.KeycapButton(c, tok, act.Translate("Restart Agent"), kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, aAct.RestartPty)
			if ag.PtyAlive {
				kit.DangerButton(c, tok, act.Translate("Exit Terminal"), false, kit.ButtonOpts{
					Key:          "n4-pty-exit-btn",
					Height:       26,
					ReduceMotion: reduceMotion,
				}, aAct.ExitPty)
			}
			if !hasOpt || opt.SupportsStream {
				kit.PrimaryButton(c, tok, act.Translate("Back to Chat"), kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, func() {
					aAct.SwitchViewMode(0)
				})
			}
		})
	})
}

func renderAgentPTYKeysBar(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	hasOpt bool,
	ptyInputDisabled bool,
	act uibridge.SessionActions,
	aAct uibridge.AgentSessionActions,
	reduceMotion bool,
) {
	ui.ScrollHorizontal(c).WidthPercent(100).Height(30).Shrink(0).Scrollbars(false).Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Height(30).Children(func() {
			if hasOpt && ag.SelectedAgentID != "" {
				renderAgentModelEffortChips(c, tok, ag, opt, hasOpt, act, reduceMotion, false)
				kit.VerticalDivider(c, tok, 16)
			}
			for _, item := range []struct{ label, key string }{
				{"Esc", "esc"}, {"Tab", "tab"}, {"Shift+Tab", "shift+tab"},
				{"Ctrl+C", "ctrl+c"}, {"Ctrl+D", "ctrl+d"}, {"⌫", "backspace"},
				{"↑", "up"}, {"↓", "down"}, {"←", "left"}, {"→", "right"},
			} {
				k := item.key
				kit.KeycapButton(c, tok, item.label, kit.ButtonOpts{
					Height:       26,
					Disabled:     ptyInputDisabled,
					ReduceMotion: reduceMotion,
				}, func() {
					aAct.SendPtyKey(k)
				})
			}
			kit.KeycapButton(c, tok, act.Translate("Paste"), kit.ButtonOpts{
				Height:       26,
				Disabled:     ptyInputDisabled,
				ReduceMotion: reduceMotion,
			}, aAct.PastePty)
			kit.KeycapButton(c, tok, act.Translate("Copy"), kit.ButtonOpts{
				Icon:         icons.Copy,
				Height:       26,
				ReduceMotion: reduceMotion,
			}, aAct.CopyPtyOutput)
			kit.KeycapButton(c, tok, act.Translate("Clear"), kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, aAct.ClearPty)
		})
	})
}

func renderAgentPTYBanners(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	aAct uibridge.AgentSessionActions,
	reduceMotion bool,
) {
	if ag.CatalogLoaded && !hasSelectableAgent(ag.Agents) {
		kit.Banner(c, tok, icons.Alert,
			act.Translate("No enabled Agent CLIs available"),
			formatUnavailableAgentsSummary(ag.Agents, act.Translate),
			styles.ToneWarning,
			func() {
				kit.KeycapButton(c, tok, act.Translate("Refresh"), kit.ButtonOpts{
					Icon:         icons.Refresh,
					Height:       28,
					ReduceMotion: reduceMotion,
				}, aAct.RefreshCatalog)
			},
		)
	}

	if ag.CatalogLoaded && len(ag.AllowedRoots) == 0 {
		emptyDesc := act.Translate("Add at least one workspace directory in DeskPeer Settings on the remote host.")
		emptyBtn := act.Translate("Select workspace")
		if ag.CanManageRoots {
			emptyDesc = act.Translate("Authorize a discovered workspace or add one in DeskPeer Settings on the remote host.")
			emptyBtn = act.Translate("Authorize workspace")
		}
		kit.Banner(c, tok, icons.Alert,
			act.Translate("No allowed directories on host"),
			emptyDesc,
			styles.ToneWarning,
			func() {
				kit.KeycapButton(c, tok, emptyBtn, kit.ButtonOpts{
					Icon:         icons.Folder,
					Height:       28,
					ReduceMotion: reduceMotion,
				}, aAct.ToggleDirPicker)
			},
		)
	}

	if ag.PtyAlive && (ag.SelectedModel != ag.PtyModel || ag.SelectedEffort != ag.PtyEffort) {
		kit.Banner(c, tok, icons.Info,
			act.Translate("Model or reasoning effort updated"),
			act.Translate("Restart the Agent terminal to launch with the new model or reasoning effort."),
			styles.ToneAccent,
			func() {
				kit.PrimaryButton(c, tok, act.Translate("Restart Agent"), kit.ButtonOpts{
					Height:       26,
					ReduceMotion: reduceMotion,
				}, aAct.RestartPty)
			},
		)
	}

	errBanner := ag.PtyError
	if errBanner == "" && !ag.DirPickerOpen && !ag.HistoryOpen {
		errBanner = ag.ErrorText
	}
	if errBanner != "" {
		kit.Banner(c, tok, icons.ShieldAlert, act.Translate("Agent CLI error"), errBanner, styles.ToneDanger, nil)
	} else if ag.StatusBanner != "" && !ag.DirPickerOpen && !ag.HistoryOpen {
		kit.Banner(c, tok, icons.Info, act.Translate("Status"), ag.StatusBanner, styles.ToneNeutral, nil)
	}
}
