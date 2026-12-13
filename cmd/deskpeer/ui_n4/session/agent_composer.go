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
		kit.Card(c, tok, 12, 14, 8, func() {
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
						if k.Key == ui.KeyEscape && (ag.Cockpit.SlashMenuOpen || ag.Cockpit.AtMenuOpen) {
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

			ui.Row(c).Key("n4-agent-composer-actions").WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
				if hasOpt && len(opt.Modes) > 0 {
					ui.Text(c, act.Translate("Agent mode")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted)
					for _, m := range opt.Modes {
						modeVal := m
						modeLabel := uibridge.FormatAgentModeLabel(modeVal, act.Translate)
						active := ag.SelectedMode == modeVal
						btnKey := "agent-mode-" + modeVal
						if active {
							kit.PrimaryButton(c, tok, modeLabel, kit.ButtonOpts{Key: btnKey, Height: 26, Radius: styles.RadiusPill, ReduceMotion: reduceMotion}, func() {
								aAct.SelectMode(modeVal)
							})
						} else {
							kit.KeycapButton(c, tok, modeLabel, kit.ButtonOpts{Key: btnKey, Height: 26, Radius: styles.RadiusPill, ReduceMotion: reduceMotion}, func() {
								aAct.SelectMode(modeVal)
							})
						}
					}
				}
				ui.Box(c).Grow(1).MinWidth(4)
				renderAgentComposerCockpitTools(c, tok, ag, agentReadyToSend, act, reduceMotion)
				kit.KeycapButton(c, tok, act.Translate("Attach"), kit.ButtonOpts{
					Icon:         icons.FileUpload,
					Height:       26,
					Radius:       styles.RadiusPill,
					Disabled:     !agentReadyToSend || ag.Running,
					ReduceMotion: reduceMotion,
				}, aAct.PickAttachments)
				kit.KeycapButton(c, tok, act.Translate("Paste image"), kit.ButtonOpts{
					Icon:         icons.Clipboard,
					Height:       26,
					Radius:       styles.RadiusPill,
					Disabled:     !agentReadyToSend || ag.Running,
					ReduceMotion: reduceMotion,
				}, aAct.PasteClipboardImage)
				if ag.Running {
					kit.DangerButton(c, tok, act.Translate("Stop"), true, kit.ButtonOpts{
						Height:       30,
						ReduceMotion: reduceMotion,
					}, aAct.CancelRun)
				} else {
					canSend := (strings.TrimSpace(draft) != "" || hasReadyAtt) && !hasUploadingAtt && agentReadyToSend
					kit.PrimaryButton(c, tok, act.Translate("Send"), kit.ButtonOpts{
						Icon:         icons.ArrowRight,
						Height:       30,
						Disabled:     !canSend,
						ReduceMotion: reduceMotion,
					}, aAct.SendPrompt)
				}
			})
		}).Width(920).MaxWidthPercent(100)
	})
}
