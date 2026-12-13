package session

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderTerminalStage(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	term := st.Terminal
	tAct := act.Terminal
	inputDisabled := term.Exited || !term.Ready

	ui.Column(c).Fill().Padding(14).Gap(8).Background(tok.ColorStageBG).Children(func() {
		renderTerminalHeaderBar(c, tok, term, act, tAct, reduceMotion)
		renderTerminalKeysBar(c, tok, inputDisabled, act, tAct, reduceMotion)

		if term.ErrorText != "" {
			kit.Banner(c, tok, icons.ShieldAlert, act.Translate("Remote Shell error"), term.ErrorText, styles.ToneDanger, nil)
		} else if term.StatusBanner != "" {
			kit.Banner(c, tok, icons.Info, act.Translate("Status"), term.StatusBanner, styles.ToneNeutral, nil)
		}

		uibridge.ApplyAutoScroll(term.Scroll, term.ScrollFollow, false)
		caretRect := uibridge.ComputeTerminalCaretRect(term.CurRow, term.CurCol, term.Scroll, 12, 12, styles.TextSM, 1.45)
		termScroll := ui.Scroll(c).Key("n4-term-scroll").WidthPercent(100).Grow(1).MinHeight(0).Padding(12).Radius(styles.RadiusMD).
			Background(tok.ColorStageSurface).Border(1, tok.ColorStageBorder).
			KeepScrollbars(true).
			ScrollbarStyle(styles.ScrollbarStyle(tok, true)).
			Cursor(ui.CursorText).
			Focusable().
			TextCaret(caretRect).
			ContextMenu(func(m *ui.Menu) {
				if m.Item(act.Translate("Copy")).Chosen() {
					tAct.CopyOutput()
				}
				if m.Item(act.Translate("Paste")).Disabled(inputDisabled).Chosen() {
					tAct.Paste()
				}
				m.Separator()
				if m.Item(act.Translate("Select all")).Chosen() {
					tAct.SelectAll()
				}
				if m.Item(act.Translate("Clear")).Chosen() {
					tAct.Clear()
				}
			}).
			HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputPointerMove || ev.Kind == ui.InputPointerUp || ev.Kind == ui.InputScroll {
					if ev.Kind == ui.InputPointerDown && term.Handle != nil {
						term.Handle.Focus(c)
					}
					return tAct.HandlePointer(ev, 12, 12, styles.TextSM, 1.45)
				}
				return tAct.SendInputEvent(ev)
			})
		if term.Handle != nil {
			termScroll.Bind(term.Handle)
		}
		if term.FocusRequested {
			termScroll.Focus(ui.FocusOptions{PreventScroll: true})
		}
		if term.Scroll != nil {
			termScroll.TrackScroll(term.Scroll)
		}
		if cols, rows, ok := uibridge.EstimateAgentPtySize(termScroll.Bounds(), 12, 12, styles.TextSM, 1.45); ok {
			tAct.Resize(cols, rows)
		}
		termScroll.Children(func() {
			spans := uibridge.BuildTerminalRichSpans(term.StyledLines, term.Lines, term.CurRow, term.CurCol, term.Ready && !term.Exited, term.Selection, true, tok.ColorStageText, tok.ColorStageSurface)
			if len(spans) == 0 {
				ui.Text(c, act.Translate("Waiting for remote shell…")).Font(styles.TerminalFontFamily).FontSize(styles.TextSM).LineHeight(1.45).TextColor(tok.ColorStageMuted)
			} else {
				ui.RichText(c, spans...).Font(styles.TerminalFontFamily).FontSize(styles.TextSM).LineHeight(1.45).TextColor(tok.ColorStageText)
			}
		})

		ui.Row(c).Key("n4-term-input-row").WidthPercent(100).Gap(8).AlignItems(ui.End).Shrink(0).Children(func() {
			ui.Box(c).Key("n4-term-input-box").Grow(1).MinWidth(0).Children(func() {
				kit.CommandTextArea(c, tok, term.Draft, kit.CommandTextAreaOpts{
					Placeholder: act.Translate("Type command and press Enter…"),
					Font:        styles.TerminalFontFamily,
					MinLines:    1,
					MaxLines:    6,
					MinHeight:   36,
					Disabled:    inputDisabled,
					OnChange:    tAct.ChangeDraft,
					OnSubmit: func(text string) {
						tAct.ChangeDraft(text)
						tAct.SubmitDraft()
					},
				})
			})
			kit.PrimaryButton(c, tok, act.Translate("Send"), kit.ButtonOpts{
				Height:       36,
				Disabled:     inputDisabled,
				ReduceMotion: reduceMotion,
			}, tAct.SubmitDraft)
		})
	})
}

func renderTerminalHeaderBar(
	c *ui.Context,
	tok styles.Tokens,
	term uibridge.TerminalSessionState,
	act uibridge.SessionActions,
	tAct uibridge.TerminalActions,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		badge := act.Translate("CLI Terminal")
		if term.IsShellSession {
			badge = act.Translate("Remote Shell")
		}
		activeName := ""
		for _, sh := range term.Shells {
			if term.ShellID != "" && strings.EqualFold(sh.ID, term.ShellID) {
				activeName = sh.Name
				break
			}
		}
		if activeName != "" {
			badge += " · " + activeName
		} else if term.Shell != "" {
			badge += " · " + filepath.Base(term.Shell)
		}
		tone := styles.ToneSuccess
		if term.Exited {
			tone = styles.ToneWarning
		}
		kit.StatusPill(c, tok, badge, tone, term.Ready && !term.Exited)

		if len(term.Shells) > 0 {
			ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).MaxWidth(420).Height(28).Scrollbars(false).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Height(28).Children(func() {
					for _, item := range term.Shells {
						sh := item
						selected := term.ShellID != "" && strings.EqualFold(sh.ID, term.ShellID)
						isDef := (term.DefaultShell != "" && strings.EqualFold(term.DefaultShell, sh.ID)) ||
							(term.DefaultShell == "" && sh.IsDefault)
						lbl := sh.Name
						if isDef {
							lbl += " · " + act.Translate("Default")
						}
						btnKey := "shell-opt-" + sh.ID
						if selected {
							kit.PrimaryButton(c, tok, lbl, kit.ButtonOpts{
								Key:          btnKey,
								Height:       26,
								Radius:       styles.RadiusPill,
								ReduceMotion: reduceMotion,
							}, func() { tAct.SwitchShell(sh.ID) })
						} else {
							kit.KeycapButton(c, tok, lbl, kit.ButtonOpts{
								Key:          btnKey,
								Height:       26,
								Radius:       styles.RadiusPill,
								ReduceMotion: reduceMotion,
							}, func() { tAct.SwitchShell(sh.ID) })
						}
					}
				})
			})
		}

		if term.Title != "" {
			ui.Text(c, term.Title).FontSize(styles.TextXS).TextColor(tok.ColorStageMuted).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
		} else {
			ui.Box(c).Grow(1).MinWidth(0)
		}

		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			if term.CanManageShells && term.ShellID != "" && !strings.EqualFold(term.ShellID, term.DefaultShell) {
				kit.KeycapButton(c, tok, act.Translate("Set as default"), kit.ButtonOpts{
					Key:          "shell-set-default",
					Icon:         icons.Check,
					Height:       26,
					ReduceMotion: reduceMotion,
				}, func() {
					tAct.SetDefault(term.ShellID)
				})
			}
			if term.Exited {
				kit.PrimaryButton(c, tok, act.Translate("Restart shell"), kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, tAct.Restart)
			} else if term.IsShellSession {
				kit.KeycapButton(c, tok, act.Translate("Restart shell"), kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, tAct.Restart)
			}
		})
	})
}

func renderTerminalKeysBar(
	c *ui.Context,
	tok styles.Tokens,
	inputDisabled bool,
	act uibridge.SessionActions,
	tAct uibridge.TerminalActions,
	reduceMotion bool,
) {
	ui.ScrollHorizontal(c).WidthPercent(100).Height(30).Shrink(0).Scrollbars(false).Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Height(30).Children(func() {
			for _, item := range []struct{ label, key string }{
				{"Esc", "esc"}, {"Tab", "tab"}, {"Shift+Tab", "shift+tab"},
				{"Ctrl+C", "ctrl+c"}, {"Ctrl+D", "ctrl+d"}, {"⌫", "backspace"},
				{"↑", "up"}, {"↓", "down"}, {"←", "left"}, {"→", "right"},
			} {
				k := item.key
				kit.KeycapButton(c, tok, item.label, kit.ButtonOpts{
					Height:       26,
					Disabled:     inputDisabled,
					ReduceMotion: reduceMotion,
				}, func() {
					tAct.SendKey(k)
				})
			}
			kit.KeycapButton(c, tok, act.Translate("Paste"), kit.ButtonOpts{
				Height:       26,
				Disabled:     inputDisabled,
				ReduceMotion: reduceMotion,
			}, tAct.Paste)
			kit.KeycapButton(c, tok, act.Translate("Copy"), kit.ButtonOpts{
				Icon:         icons.Copy,
				Height:       26,
				ReduceMotion: reduceMotion,
			}, tAct.CopyOutput)
			kit.KeycapButton(c, tok, act.Translate("Clear"), kit.ButtonOpts{Height: 26, ReduceMotion: reduceMotion}, tAct.Clear)
		})
	})
}
