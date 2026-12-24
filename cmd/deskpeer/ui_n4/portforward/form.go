package portforward

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderRuleForm(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.PortForwardState,
	act uibridge.PortForwardActions,
	tr func(string) string,
	reduceMotion bool,
) {
	isReverse := st.FormDirection == "reverse"
	dirIdx := 0
	if isReverse {
		dirIdx = 1
	}

	ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(12).Children(func() {
			title := tr("New port forwarding rule")
			if st.EditingID != "" {
				title = tr("Edit port forwarding rule")
			}
			ui.Text(c, title).FontSize(styles.TextMD).FontWeight(700).TextColor(tok.ColorTextPrimary)

			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: tr("Forward (Remote → Local)"), Icon: icons.ArrowLeft},
				{Label: tr("Reverse (Local → Remote)"), Icon: icons.ArrowRight},
			}, dirIdx, true, false, reduceMotion, func(i int) {
				if i == 1 {
					act.SetDirection("reverse")
				} else {
					act.SetDirection("forward")
				}
			})

			// Reserve steady 2-line height so Forward <-> Reverse toggle never jumps anchors (L-028).
			hint := tr("Listen on a local port and forward TCP traffic to a service reachable from the remote host (e.g. remote MySQL, NAS, Web UI).")
			if isReverse {
				hint = tr("Listen on a port on the remote host and forward incoming TCP connections back to a service running on your local computer.")
			}
			ui.Box(c).WidthPercent(100).MinHeight(38).Children(func() {
				ui.Text(c, hint).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.4)
			})

			formFieldColumn(c, tok, tr("Rule name"), func() {
				kit.TextField(c, tok, st.FormName, kit.TextFieldOpts{
					Label:       tr("Rule name"),
					Placeholder: tr("e.g. Office MySQL / Home NAS / Local Dev Server"),
					Icon:        icons.Edit,
					Height:      36,
					OnChange:    act.SetName,
					OnSubmit:    act.SubmitForm,
				})
			})

			if !isReverse {
				renderForwardFields(c, tok, st, act, tr, reduceMotion)
			} else {
				renderReverseFields(c, tok, st, act, tr, reduceMotion)
			}

			kit.ToggleRow(c, tok,
				tr("Enable immediately after saving"),
				tr("Start forwarding right away as soon as the tunnel is connected."),
				st.FormEnableImmediately, false, reduceMotion, act.SetEnableImmediately,
			)

			if st.FormErr != "" {
				kit.Banner(c, tok, icons.Alert, tr("Invalid mapping"), st.FormErr, styles.ToneDanger, nil)
			}

			ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
				kit.KeycapButton(c, tok, tr("Cancel"), kit.ButtonOpts{Height: 36, ReduceMotion: reduceMotion}, act.CancelEdit)
				saveLbl := tr("Save rule")
				if st.FormEnableImmediately {
					saveLbl = tr("Save & enable")
				}
				kit.PrimaryButton(c, tok, saveLbl, kit.ButtonOpts{
					Icon:         icons.Check,
					Height:       36,
					ReduceMotion: reduceMotion,
				}, act.SubmitForm)
			})
		})
	})
}

func renderForwardFields(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.PortForwardState,
	act uibridge.PortForwardActions,
	tr func(string) string,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
		ui.Box(c).Grow(2).MinWidth(0).Children(func() {
			formFieldColumn(c, tok, tr("Remote target host"), func() {
				kit.TextField(c, tok, st.FormRemoteHost, kit.TextFieldOpts{
					Label:       tr("Remote target host"),
					Placeholder: "127.0.0.1",
					Icon:        icons.Server,
					Height:      36,
					OnChange:    act.SetRemoteHost,
					OnSubmit:    act.SubmitForm,
				})
			})
		})
		ui.Box(c).Grow(1).MinWidth(0).Children(func() {
			formFieldColumn(c, tok, tr("Remote target port"), func() {
				kit.TextField(c, tok, st.FormRemotePort, kit.TextFieldOpts{
					Label:       tr("Remote target port"),
					Placeholder: "3306",
					Height:      36,
					OnChange:    act.SetRemotePort,
					OnSubmit:    act.SubmitForm,
				})
			})
		})
	})

	ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
		ui.Box(c).Grow(1).MinWidth(0).Children(func() {
			formFieldColumn(c, tok, tr("Local listen port"), func() {
				kit.TextField(c, tok, st.FormLocalPort, kit.TextFieldOpts{
					Label:       tr("Local listen port"),
					Placeholder: "13306",
					Height:      36,
					OnChange:    act.SetLocalPort,
					OnSubmit:    act.SubmitForm,
				})
			})
		})
		ui.Box(c).Grow(2).MinWidth(0).Children(func() {
			kit.ToggleRow(c, tok,
				tr("Allow local LAN access (0.0.0.0)"),
				tr("Off binds 127.0.0.1 only (recommended)."),
				st.FormLocalExposeLAN, false, reduceMotion, act.SetLocalExposeLAN,
			)
		})
	})
}

func renderReverseFields(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.PortForwardState,
	act uibridge.PortForwardActions,
	tr func(string) string,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
		ui.Box(c).Grow(1).MinWidth(0).Children(func() {
			formFieldColumn(c, tok, tr("Remote listen port"), func() {
				kit.TextField(c, tok, st.FormRemotePort, kit.TextFieldOpts{
					Label:       tr("Remote listen port"),
					Placeholder: "8080",
					Height:      36,
					OnChange:    act.SetRemotePort,
					OnSubmit:    act.SubmitForm,
				})
			})
		})
		ui.Box(c).Grow(2).MinWidth(0).Children(func() {
			lanDisabled := st.HostCapsKnown && (st.HostLoopbackOnly || !st.HostAllowReverseLAN)
			lanSub := tr("Off binds 127.0.0.1 on the remote host.")
			if lanDisabled {
				lanSub = tr("Disabled by remote host loopback-only policy.")
			}
			kit.ToggleRow(c, tok,
				tr("Allow remote LAN access (0.0.0.0)"),
				lanSub,
				st.FormRemoteExposeLAN && !lanDisabled, lanDisabled, reduceMotion, act.SetRemoteExposeLAN,
			)
		})
	})

	ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
		ui.Box(c).Grow(2).MinWidth(0).Children(func() {
			formFieldColumn(c, tok, tr("Local target host"), func() {
				kit.TextField(c, tok, st.FormLocalHost, kit.TextFieldOpts{
					Label:       tr("Local target host"),
					Placeholder: "127.0.0.1",
					Icon:        icons.Laptop,
					Height:      36,
					OnChange:    act.SetLocalHost,
					OnSubmit:    act.SubmitForm,
				})
			})
		})
		ui.Box(c).Grow(1).MinWidth(0).Children(func() {
			formFieldColumn(c, tok, tr("Local target port"), func() {
				kit.TextField(c, tok, st.FormLocalPort, kit.TextFieldOpts{
					Label:       tr("Local target port"),
					Placeholder: "3000",
					Height:      36,
					OnChange:    act.SetLocalPort,
					OnSubmit:    act.SubmitForm,
				})
			})
		})
	})
}

func formFieldColumn(c *ui.Context, tok styles.Tokens, label string, field func()) {
	ui.Column(c).WidthPercent(100).Gap(5).Children(func() {
		ui.Text(c, label).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary).SingleLine()
		field()
	})
}
