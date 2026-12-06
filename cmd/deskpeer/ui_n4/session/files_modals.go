package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderFileManagerModals(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	m := st.Files.Modal
	if m.Kind == "" {
		return
	}
	kit.ModalOverlay(c, tok, m.Title, !m.Busy, act.Files.CloseModal, func() {
		ui.Box(c).Width(420).MaxWidthPercent(92).Children(func() {
			kit.HeroCard(c, tok, 20, 22, 12, func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
					ic := icons.FolderPlus
					if m.Kind == "rename" {
						ic = icons.Edit
					} else if m.Kind == "delete" {
						ic = icons.Trash
					}
					ui.Icon(c, icons.SVG(ic)).Size(18, 18).TextColor(tok.ColorTextPrimary)
					ui.Text(c, m.Title).FontSize(styles.TextMD).FontWeight(700).TextColor(tok.ColorTextPrimary).Grow(1)
					if !m.Busy {
						kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 26, true, false, reduceMotion, act.Files.CloseModal)
					}
				})

				if m.Message != "" {
					ui.Text(c, m.Message).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.45)
				}

				if m.Kind == "mkdir" || m.Kind == "rename" {
					placeholder := act.Translate("Enter folder name")
					if m.Kind == "rename" {
						placeholder = act.Translate("Enter new name")
					}
					kit.TextField(c, tok, m.InputValue, kit.TextFieldOpts{
						Label:       m.Title,
						Placeholder: placeholder,
						Height:      36,
						AutoFocus:   true,
						Disabled:    m.Busy,
						HasError:    m.ErrorText != "",
						OnChange:    act.Files.SetModalInput,
						OnSubmit:    act.Files.SubmitModal,
					})
				}

				if m.ErrorText != "" {
					kit.Banner(c, tok, icons.Alert, m.ErrorText, "", styles.ToneDanger, nil)
				}

				ui.Row(c).WidthPercent(100).Justify(ui.End).Gap(8).Children(func() {
					kit.KeycapButton(c, tok, act.Translate("Cancel"), kit.ButtonOpts{
						Height:       34,
						Disabled:     m.Busy,
						ReduceMotion: reduceMotion,
					}, act.Files.CloseModal)

					if m.Kind == "delete" {
						kit.DangerButton(c, tok, act.Translate("Delete"), true, kit.ButtonOpts{
							Icon:         icons.Trash,
							Height:       34,
							Disabled:     m.Busy,
							ReduceMotion: reduceMotion,
						}, act.Files.SubmitModal)
					} else {
						submitLbl := act.Translate("Create")
						if m.Kind == "rename" {
							submitLbl = act.Translate("Rename")
						}
						kit.PrimaryButton(c, tok, submitLbl, kit.ButtonOpts{
							Height:       34,
							Disabled:     m.Busy,
							ReduceMotion: reduceMotion,
						}, act.Files.SubmitModal)
					}
				})
			})
		})
	})
}
