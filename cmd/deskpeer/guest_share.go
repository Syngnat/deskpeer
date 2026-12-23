package main

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/guestcode"
)

func (a *app) watchGuestShare() {
	var last guestcode.State
	var lastPolicy guestcode.SharePolicy
	var lastActive bool
	var lastTick int64
	lastIdentityFP := localAgentIdentityFingerprint()
	for !a.quitting.Load() {
		codePath := managedAgentGuestCodePath()
		state, err := guestcode.Load(codePath)
		if err != nil {
			state = guestcode.State{}
		}
		policy, policyErr := guestcode.LoadPolicy(guestcode.PolicyPathFor(codePath))
		if policyErr != nil {
			policy = guestcode.DefaultSharePolicy()
		}
		now := time.Now()
		active := state.Code != "" && !state.Expired(now)
		secTick := now.Unix()
		identityFP := localAgentIdentityFingerprint()
		identityChanged := identityFP != lastIdentityFP
		targetChanged := strings.TrimSpace(state.TargetID) != strings.TrimSpace(last.TargetID)
		changed := !reflect.DeepEqual(state, last) || !reflect.DeepEqual(policy, lastPolicy) || active != lastActive || !a.guestPolicyLoaded || identityChanged
		tickChanged := a.isUIVisible() && !a.shouldPauseGuestShareCountdown() && active && secTick != lastTick && (a.activeNav == navLocalHost || a.activeNav == navQuickConnect || a.activeNav == navWorkspace)
		if changed || tickChanged {
			var refreshedLocal *localAgentState
			if identityChanged || targetChanged {
				loaded := loadLocalAgentState("")
				refreshedLocal = &loaded
			}
			last = state
			lastPolicy = policy
			lastActive = active
			lastTick = secTick
			lastIdentityFP = identityFP
			a.update(func() {
				a.guestShare = state
				a.guestPolicy = policy
				a.guestPolicyLoaded = true
				if refreshedLocal != nil && a.user.ID != "" {
					next := *refreshedLocal
					next.Email = strings.TrimSpace(a.user.Email)
					merged := mergeLocalAgentState(a.localAgent, next)
					if !a.localAgent.sameIdentityData(merged) || targetChanged {
						a.localAgent = merged
						a.ensureNonLocalSelection()
						if liveID := liveLocalGuestTargetID(a.user.ID, state); liveID != "" && !deviceIDIn(a.devices, liveID) {
							a.requestDeviceRefresh()
						}
					}
				}
				if !active {
					a.guestCodeCopied = ""
					a.guestCodeCopySeq++
				}
			})
		}
		time.Sleep(1 * time.Second)
	}
}

// guestShareConsoleView implements D04: Dedicated 3-column Guest Share Security Console.
func (a *app) guestShareConsoleView(c *ui.Context, p palette) {
	codePath := managedAgentGuestCodePath()
	policyPath := guestcode.PolicyPathFor(codePath)
	state := a.guestShare
	active := state.Code != "" && !state.Expired(time.Now())
	policy := guestcode.DefaultSharePolicy()
	if a.guestPolicyLoaded {
		policy = a.guestPolicy
	}
	savePolicy := func(next guestcode.SharePolicy) {
		a.guestPolicy = next
		a.guestPolicyLoaded = true
		if err := guestcode.SavePolicy(policyPath, next); err != nil {
			a.showToast(readableError(err), badgeDanger)
		} else {
			a.showToast(tr("Pre-connection guest policy updated"), badgeSuccess)
		}
	}

	fp := "UNVERIFIED"
	if a.identity != nil {
		if pub, err := a.identity.PublicBundle(); err == nil && pub != "" {
			fp = client.FormatPublicKeyFingerprint(pub)
		}
	}

	ui.Row(c).Fill().Background(p.WindowBG).Children(func() {
		// LEFT / MAIN CONSOLE
		ui.Scroll(c).Grow(1).HeightPercent(100).Children(func() {
			ui.Column(c).WidthPercent(100).Padding(18, 22, 26, 22).Gap(14).Children(func() {
				elevatedCard(c, p, 18, 20, 14, func() {
					remainingSec := int64(0)
					progress := float32(0)
					ttlSec := state.ExpiresAt - state.UpdatedAt
					if ttlSec <= 0 {
						ttlSec = 600
					}
					if active {
						remainingSec = state.ExpiresAt - time.Now().Unix()
						if remainingSec < 0 {
							remainingSec = 0
						}
						progress = float32(remainingSec) / float32(ttlSec)
					}
					ttlMins := max(1, int((ttlSec+30)/60))
					mins := remainingSec / 60
					secs := remainingSec % 60
					ringLabel := fmt.Sprintf("%d:%02d", mins, secs)
					if !active {
						ringLabel = "0:00"
					}

					ui.Row(c).WidthPercent(100).Gap(16).AlignItems(ui.Center).Children(func() {
						circularProgressRing(c, p, 84, progress, p.Accent, ringLabel, trf("TTL %dm", ttlMins))
						ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
							tText(c, "Share this PC").FontSize(18).FontWeight(700).TextColor(p.Text)
							codeText := "••• ••• •••"
							if active {
								codeText = formatRemoteCode(state.Code)
							}
							ui.Text(c, codeText).FontSize(26).FontWeight(700).LetterSpacing(2).TextColor(p.Accent)
							ui.Row(c).Gap(6).Children(func() {
								pillBadge(c, p, trf("%dm TTL", ttlMins), badgeAccent)
								pillBadge(c, p, "One-time session", badgeNeutral)
								if state.Locked {
									pillBadge(c, p, "Locked", badgeDanger)
								}
							})
						})
					})

					ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
						copyLabel := "Copy code"
						copyIcon := copySVG
						if active && a.guestCodeCopied == state.Code {
							copyLabel = "Copied"
							copyIcon = checkSVG
						}
						primaryButton(c, p, copyLabel, copyIcon, !active, func() {
							if !active {
								return
							}
							if err := clipboard.New().Write(clipboard.KindText, []byte(state.Code)); err != nil {
								a.showToast(tr("Copy failed"), badgeDanger)
								return
							}
							a.guestCodeCopySeq++
							seq := a.guestCodeCopySeq
							a.guestCodeCopied = state.Code
							a.showToast(tr("Remote code copied"), badgeSuccess)
							go func() {
								time.Sleep(2 * time.Second)
								a.update(func() {
									if a.guestCodeCopySeq == seq {
										a.guestCodeCopied = ""
									}
								})
							}()
						})
						secondaryButton(c, p, "Rotate Code Now", refreshSVG, false, func() {
							if err := guestcode.RequestRotate(guestcode.RotateRequestPathFor(codePath)); err != nil {
								a.showToast(readableError(err), badgeDanger)
							} else {
								a.showToast(tr("Rotation requested"), badgeAccent)
							}
						})
					})

					ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
					inspectorMeta(c, p, "Local PC", localHostName()+" ("+localPlatformLabel()+")")
					inspectorMeta(c, p, "Fingerprint", "Ed25519 "+fp)
					if runtime.GOOS == "darwin" {
						ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
							tText(c, "macOS permissions").FontSize(11).TextColor(p.TextMuted)
							ui.Box(c).Grow(1)
							secondaryButton(c, p, "macOS permissions", shieldSVG, false, func() {
								a.showMacPermissions = true
								a.selectNav(navSettings)
							}).Height(28)
						})
					}
				})

				// Audit Feed Card
				elevatedCard(c, p, 14, 16, 8, func() {
					tText(c, "Audit Feed").FontSize(12).FontWeight(700).TextColor(p.Text)
					if len(state.AuditEvents) == 0 {
						tText(c, "No guest connection events recorded yet.").FontSize(11).TextColor(p.TextMuted)
					} else {
						limit := len(state.AuditEvents)
						if limit > 6 {
							limit = 6
						}
						for i := 0; i < limit; i++ {
							ev := state.AuditEvents[i]
							ts := time.Unix(ev.Timestamp, 0).Local().Format("15:04:05")
							ui.Row(c).WidthPercent(100).Padding(6, 9).Radius(7).Background(p.SurfaceSubtle).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, ts).FontSize(10).TextColor(p.Accent)
								ui.Text(c, ev.Kind).FontSize(10.5).FontWeight(650).TextColor(p.Text)
								ui.Text(c, ev.Summary).FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle().Grow(1)
							})
						}
					}
				})
			})
		})

		// CENTER STANDBY CONDUIT (80px)
		ui.Column(c).Width(80).HeightPercent(100).Shrink(0).Center().Children(func() {
			miniOpticalBridgeWithMotion(c, p, 44, "Standby guest optical conduit", a.shouldAnimateBackgroundOptical())
		})

		// RIGHT COLUMN (340px): Pre-Connection Guest Permission Policy
		ui.Column(c).
			Width(340).
			HeightPercent(100).
			Shrink(0).
			Background(p.SidebarBG).
			Border(1, p.Border).
			Padding(16, 14).
			Gap(10).
			Children(func() {
				tText(c, "Pre-connection Guest Permissions").FontSize(12).FontWeight(700).TextColor(p.Text)
				tText(c, "Applied automatically as the default ceiling when a guest connects.").FontSize(10.5).LineHeight(1.4).TextColor(p.TextMuted)

				permInput := policy.DefaultPermissions.Mouse && policy.DefaultPermissions.Keyboard
				permClip := policy.DefaultPermissions.Clipboard
				permFiles := policy.DefaultPermissions.Files
				permAudio := policy.DefaultPermissions.AudioSystem
				lockOnJoin := policy.LockOnJoin

				compactToggleRow(c, p, "Mouse & keyboard", "Allow remote mouse and keyboard control.", &permInput, func(v bool) {
					policy.DefaultPermissions.Mouse = v
					policy.DefaultPermissions.Keyboard = v
					savePolicy(policy)
				})
				compactToggleRow(c, p, "Clipboard", "Allow bidirectional text/image clipboard.", &permClip, func(v bool) {
					policy.DefaultPermissions.Clipboard = v
					savePolicy(policy)
				})
				compactToggleRow(c, p, "File transfer", "Allow file transfers during guest session.", &permFiles, func(v bool) {
					policy.DefaultPermissions.Files = v
					savePolicy(policy)
				})
				compactToggleRow(c, p, "Audio", "Allow guest to hear system audio.", &permAudio, func(v bool) {
					policy.DefaultPermissions.AudioSystem = v
					savePolicy(policy)
				})
				compactToggleRow(c, p, "One-time lock on join", "Automatically lock guest share code once a session starts.", &lockOnJoin, func(v bool) {
					policy.LockOnJoin = v
					savePolicy(policy)
				})
			})
	})
}

func (a *app) guestShareCard(c *ui.Context, p palette) {
	state := a.guestShare
	active := state.Code != "" && !state.Expired(time.Now())
	elevatedCard(c, p, 14, 18, 8, func() {
		ui.Row(c).WidthPercent(100).Gap(12).AlignItems(ui.Center).Children(func() {
			iconWell(c, p, linkSVG, 34, active)
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				tText(c, "Share this PC").FontSize(13.5).FontWeight(600).TextColor(p.Text)
				if active {
					tText(c, "On another device, open Remote code and enter this temporary code.").FontSize(11.5).LineHeight(1.4).TextColor(p.TextMuted)
				} else {
					tText(c, "DeskPeer is preparing this PC for remote sharing...").FontSize(11.5).LineHeight(1.4).TextColor(p.TextMuted)
				}
			})
			if active {
				ui.Text(c, formatRemoteCode(state.Code)).FontSize(19).FontWeight(700).TextColor(p.Accent)
			}
		})
	})
}

func guestCodeDigits(raw string) string {
	var digits strings.Builder
	for _, r := range raw {
		if r < '0' || r > '9' {
			continue
		}
		digits.WriteRune(r)
		if digits.Len() == 9 {
			break
		}
	}
	return digits.String()
}

func groupGuestCode(digits string) string {
	switch len(digits) {
	case 0:
		return ""
	case 1, 2, 3:
		return digits
	case 4, 5, 6:
		return digits[:3] + " " + digits[3:]
	default:
		return digits[:3] + " " + digits[3:6] + " " + digits[6:]
	}
}

func formatGuestCodeInput(raw string) string {
	return groupGuestCode(guestCodeDigits(raw))
}

func formatGuestCodeInputWithCaret(raw string, caret int) (string, int) {
	formatted := formatGuestCodeInput(raw)
	runes := []rune(raw)
	caret = min(max(caret, 0), len(runes))
	digitsBeforeCaret := 0
	for _, r := range runes[:caret] {
		if r >= '0' && r <= '9' {
			digitsBeforeCaret++
		}
	}
	if digitsBeforeCaret == 0 {
		return formatted, 0
	}
	digitsSeen := 0
	for i, r := range []rune(formatted) {
		if r < '0' || r > '9' {
			continue
		}
		digitsSeen++
		if digitsSeen == digitsBeforeCaret {
			return formatted, i + 1
		}
	}
	return formatted, len([]rune(formatted))
}

func formatRemoteCode(code string) string {
	digits := guestCodeDigits(code)
	if len(digits) != 9 {
		return strings.TrimSpace(code)
	}
	return groupGuestCode(digits)
}
