package settings

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderPortForwardGlobalForm(
	c *ui.Context,
	tok styles.Tokens,
	pf uibridge.PortForwardGlobalSettingsState,
	act uibridge.Actions,
	pfAct uibridge.PortForwardGlobalSettingsActions,
	reduceMotion bool,
) {
	tr := act.Translate
	isReverse := pf.FormDirection == "reverse"
	dirIdx := 0
	if isReverse {
		dirIdx = 1
	}

	kit.Groove(c, tok, 14, 16, 12, styles.RadiusMD, func() {
		title := tr("New global mapping rule")
		if pf.EditingID != "" {
			title = tr("Edit global mapping rule")
		}
		ui.Text(c, title).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary)

		kit.SegmentedGroove(c, tok, []kit.SegmentItem{
			{Label: tr("Access remote (Local → Remote)"), Icon: icons.ArrowRight},
			{Label: tr("Expose local (Remote → Local)"), Icon: icons.ArrowLeft},
		}, dirIdx, true, false, reduceMotion, func(i int) {
			if i == 1 {
				pfAct.SetDirection("reverse")
			} else {
				pfAct.SetDirection("forward")
			}
		})

		// Fixed 2-line height so Forward <-> Reverse toggle stays anchor-stable (L-028).
		hint := tr("Listen on a local port and forward TCP traffic to a service reachable from the remote host (e.g. remote MySQL, NAS, Web UI).")
		if isReverse {
			hint = tr("Listen on a port on the remote host and forward incoming TCP connections back to a service running on your local computer.")
		}
		ui.Box(c).WidthPercent(100).MinHeight(38).Children(func() {
			ui.Text(c, hint).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.4)
		})

		pfFieldColumn(c, tok, tr("Rule name"), func() {
			kit.TextField(c, tok, pf.FormName, kit.TextFieldOpts{
				Label:       tr("Rule name"),
				Placeholder: tr("e.g. Office MySQL / Home NAS / Local Dev Server"),
				Icon:        icons.Edit,
				Height:      36,
				OnChange:    pfAct.SetName,
				OnSubmit:    pfAct.SubmitForm,
			})
		})

		if !isReverse {
			renderGlobalForwardFields(c, tok, pf, tr, pfAct, reduceMotion)
		} else {
			renderGlobalReverseFields(c, tok, pf, tr, pfAct, reduceMotion)
		}

		kit.ToggleRow(c, tok,
			tr("Enable by default on inheriting devices"),
			tr("Devices inheriting global rules will start this mapping automatically when connected."),
			pf.FormEnableImmediately, false, reduceMotion, pfAct.SetEnableImmediately,
		)

		if pf.FormErr != "" {
			kit.Banner(c, tok, icons.Alert, tr("Invalid mapping"), pf.FormErr, styles.ToneDanger, nil)
		}

		ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
			kit.KeycapButton(c, tok, tr("Cancel"), kit.ButtonOpts{Height: 34, ReduceMotion: reduceMotion}, pfAct.CancelEdit)
			kit.PrimaryButton(c, tok, tr("Save global rule"), kit.ButtonOpts{
				Icon:         icons.Check,
				Height:       34,
				ReduceMotion: reduceMotion,
			}, pfAct.SubmitForm)
		})
	})
}

func renderGlobalForwardFields(
	c *ui.Context,
	tok styles.Tokens,
	pf uibridge.PortForwardGlobalSettingsState,
	tr func(string) string,
	pfAct uibridge.PortForwardGlobalSettingsActions,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
		ui.Box(c).Grow(1).MinWidth(0).Children(func() {
			pfFieldColumn(c, tok, tr("Local listen port"), func() {
				kit.TextField(c, tok, pf.FormLocalPort, kit.TextFieldOpts{
					Label:       tr("Local listen port"),
					Placeholder: "13306",
					Height:      36,
					OnChange:    pfAct.SetLocalPort,
					OnSubmit:    pfAct.SubmitForm,
				})
			})
		})
		ui.Box(c).Grow(2).MinWidth(0).Children(func() {
			kit.ToggleRow(c, tok,
				tr("Allow local LAN access (0.0.0.0)"),
				tr("Off binds 127.0.0.1 only (recommended)."),
				pf.FormLocalExposeLAN, false, reduceMotion, pfAct.SetLocalExposeLAN,
			)
		})
	})

	ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
		ui.Box(c).Grow(2).MinWidth(0).Children(func() {
			pfFieldColumn(c, tok, tr("Remote target host"), func() {
				kit.TextField(c, tok, pf.FormRemoteHost, kit.TextFieldOpts{
					Label:       tr("Remote target host"),
					Placeholder: "127.0.0.1",
					Icon:        icons.Server,
					Height:      36,
					OnChange:    pfAct.SetRemoteHost,
					OnSubmit:    pfAct.SubmitForm,
				})
			})
		})
		ui.Box(c).Grow(1).MinWidth(0).Children(func() {
			pfFieldColumn(c, tok, tr("Remote target port"), func() {
				kit.TextField(c, tok, pf.FormRemotePort, kit.TextFieldOpts{
					Label:       tr("Remote target port"),
					Placeholder: "3306",
					Height:      36,
					OnChange:    pfAct.SetRemotePort,
					OnSubmit:    pfAct.SubmitForm,
				})
			})
		})
	})
}

func renderGlobalReverseFields(
	c *ui.Context,
	tok styles.Tokens,
	pf uibridge.PortForwardGlobalSettingsState,
	tr func(string) string,
	pfAct uibridge.PortForwardGlobalSettingsActions,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
		ui.Box(c).Grow(1).MinWidth(0).Children(func() {
			pfFieldColumn(c, tok, tr("Remote listen port"), func() {
				kit.TextField(c, tok, pf.FormRemotePort, kit.TextFieldOpts{
					Label:       tr("Remote listen port"),
					Placeholder: "8080",
					Height:      36,
					OnChange:    pfAct.SetRemotePort,
					OnSubmit:    pfAct.SubmitForm,
				})
			})
		})
		ui.Box(c).Grow(2).MinWidth(0).Children(func() {
			kit.ToggleRow(c, tok,
				tr("Allow remote LAN access (0.0.0.0)"),
				tr("Off binds 127.0.0.1 on the remote host."),
				pf.FormRemoteExposeLAN, false, reduceMotion, pfAct.SetRemoteExposeLAN,
			)
		})
	})

	ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
		ui.Box(c).Grow(2).MinWidth(0).Children(func() {
			pfFieldColumn(c, tok, tr("Local target host"), func() {
				kit.TextField(c, tok, pf.FormLocalHost, kit.TextFieldOpts{
					Label:       tr("Local target host"),
					Placeholder: "127.0.0.1",
					Icon:        icons.Laptop,
					Height:      36,
					OnChange:    pfAct.SetLocalHost,
					OnSubmit:    pfAct.SubmitForm,
				})
			})
		})
		ui.Box(c).Grow(1).MinWidth(0).Children(func() {
			pfFieldColumn(c, tok, tr("Local target port"), func() {
				kit.TextField(c, tok, pf.FormLocalPort, kit.TextFieldOpts{
					Label:       tr("Local target port"),
					Placeholder: "3000",
					Height:      36,
					OnChange:    pfAct.SetLocalPort,
					OnSubmit:    pfAct.SubmitForm,
				})
			})
		})
	})
}

func pfFieldColumn(c *ui.Context, tok styles.Tokens, label string, field func()) {
	ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
		ui.Text(c, label).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary).SingleLine()
		field()
	})
}
