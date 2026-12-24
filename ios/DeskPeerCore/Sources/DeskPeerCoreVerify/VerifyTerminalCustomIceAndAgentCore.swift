import CryptoKit
import Darwin
import DeskPeerCore
import Foundation

extension DeskPeerCoreVerify {
    static func verifyDesktopWarningsAndIme() throws {
        // Non-fatal desktop_unavailable warnings & primary monitor default selection
        do {
            let transientMsg = "Remote desktop is temporarily unavailable (UAC or lock screen). Waiting to resume..."
            expect(!RemoteSessionPolicy.isFatalRemoteError(code: RemoteSessionPolicy.errorCodeDesktopUnavailable, message: transientMsg), "desktop_unavailable is non-fatal")
            expect(RemoteSessionPolicy.isTransientDesktopUnavailableError(code: RemoteSessionPolicy.errorCodeDesktopUnavailable, message: transientMsg), "desktop_unavailable classified transient")
            expect(!RemoteSessionPolicy.isFatalRemoteError(code: "video_failed", message: transientMsg), "legacy v0.0.55 video_failed transient warning does not disconnect")
            expect(RemoteSessionPolicy.isFatalRemoteError(code: "video_failed", message: "RTP screen video failed: encoder crashed"), "real video_failed remains fatal")
            expect(RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeDesktopUnavailable, message: transientMsg) == RemoteSessionPolicy.desktopUnavailableWarningText, "desktop_unavailable localized")
            expect(RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeInputSASService, message: "service required") == RemoteSessionPolicy.sasRequiresServiceWarningText, "SAS error localized")
            expect(!RemoteSessionPolicy.sasRequiresServiceWarningText.contains("设置") && !RemoteSessionPolicy.sasRequiresServiceWarningText.lowercased().contains("settings"), "SAS warning omits manual Settings guidance")
            expect(RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeInputSecureDesktop, message: "lock screen") == RemoteSessionPolicy.secureDesktopRequiresServiceWarningText, "secure desktop error localized")
            expect(!RemoteSessionPolicy.secureDesktopRequiresServiceWarningText.contains("设置") && !RemoteSessionPolicy.secureDesktopRequiresServiceWarningText.lowercased().contains("settings"), "secure desktop warning omits manual Settings guidance")
            expect(!RemoteSessionPolicy.isFatalRemoteError(code: RemoteSessionPolicy.errorCodeInputSecureInput, message: "secure keyboard entry"), "secure input error is non-fatal")
            expect(RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeInputSecureInput, message: "secure keyboard entry") == RemoteSessionPolicy.secureInputWarningText, "secure input error localized")
            expect(RemoteSessionPolicy.localizedRemoteError(code: "input_privilege_required", message: "Remote PC is on the Windows lock screen or UAC prompt.") == RemoteSessionPolicy.secureDesktopRequiresServiceWarningText, "legacy lock screen input_privilege_required localized")
            expect(RemoteSessionPolicy.isSecureDesktopBlockedError(code: RemoteSessionPolicy.errorCodeInputSecureDesktop, message: nil), "secure desktop code recognized")
            expect(RemoteSessionPolicy.isSecureDesktopBlockedError(code: "input_privilege_required", message: "background service is not running"), "legacy background service message recognized")
            expect(!RemoteSessionPolicy.isSecureDesktopBlockedError(code: "input_privilege_required", message: "UIPI elevated window"), "UIPI is not secure desktop")
            expect(RemoteSessionPolicy.shouldShowRemoteScreenLockPrompt(remoteScreenLocked: true, keyboardAllowed: true, keyboardOpen: false, secureDesktopBlocked: false), "lock prompt shown when unlocked by error")
            expect(!RemoteSessionPolicy.shouldShowRemoteScreenLockPrompt(remoteScreenLocked: true, keyboardAllowed: true, keyboardOpen: false, secureDesktopBlocked: true), "lock prompt hidden when secure desktop blocked")

            let display2Primary = [
                MonitorInfo(id: 0, name: "Display 1", width: 1920, height: 1080, primary: false),
                MonitorInfo(id: 1, name: "Display 2", width: 2560, height: 1440, primary: true),
            ]
            expect(
                RemoteSessionPolicy.resolveSelectedMonitor(monitors: display2Primary, currentSelected: nil, reportedMonitorId: 1) == MonitorSelectionResult(selectedId: 1, shouldRequestSelect: false),
                "primary display 2 selected without extra select on new agent"
            )
            expect(
                RemoteSessionPolicy.resolveSelectedMonitor(monitors: display2Primary, currentSelected: nil, reportedMonitorId: nil) == MonitorSelectionResult(selectedId: 1, shouldRequestSelect: true),
                "primary display 2 selected and requests switch on legacy agent"
            )
            expect(
                RemoteSessionPolicy.resolveSelectedMonitor(monitors: display2Primary, currentSelected: 0, reportedMonitorId: 1) == MonitorSelectionResult(selectedId: 0, shouldRequestSelect: false),
                "explicit display 1 selection preserved"
            )
            expect(
                RemoteSessionPolicy.shouldDeferCodecStallWatchdog(transientDesktopWarningActive: true),
                "codec stall watchdog defers during transient desktop unavailable warning"
            )
            expect(
                !RemoteSessionPolicy.shouldDeferCodecStallWatchdog(transientDesktopWarningActive: false),
                "codec stall watchdog fires normally without transient desktop warning"
            )

            // RemoteImeAutoTrigger: passive hover never opens, tap opens on text, far button cancels.
            var imeTrigger = RemoteImeAutoTrigger()
            expect(imeTrigger.onCursorShapeChanged(shape: "text", nowMs: 1_000) == .none, "passive text hover does not open IME")
            expect(imeTrigger.onPrimaryTap(nowMs: 1_000, isTrackpad: false, currentCursorShape: "default", tapX: 0.5, tapY: 0.8, prevCursorX: 0.2, prevCursorY: 0.2) == .none, "direct tap waits for host text cursor")
            expect(imeTrigger.onCursorShapeChanged(shape: "text", nowMs: 1_080) == .openNow, "host text cursor after direct tap opens IME")
            expect(imeTrigger.onPrimaryTap(nowMs: 4_000, isTrackpad: false, currentCursorShape: "text", tapX: 0.52, tapY: 0.8, prevCursorX: 0.5, prevCursorY: 0.8) == .openNow, "same-spot re-tap re-opens IME immediately")
            if case .waitConfirm(let delayMs, let token) = imeTrigger.onPrimaryTap(nowMs: 6_000, isTrackpad: false, currentCursorShape: "text", tapX: 0.08, tapY: 0.12, prevCursorX: 0.52, prevCursorY: 0.8, rttMs: 40) {
                expect(delayMs == 200, "far-tap confirm delay respects RTT lower bound")
                expect(imeTrigger.onCursorShapeChanged(shape: "pointer", nowMs: 6_060) == .none, "non-text cursor cancels far-tap confirmation")
                expect(imeTrigger.onConfirmTimeout(token: token, currentCursorShape: "pointer") == .none, "cancelled far-tap token does not open IME")
            } else {
                expect(false, "far tap from stale text cursor returns waitConfirm")
            }
            expect(imeTrigger.onPrimaryTap(nowMs: 9_000, isTrackpad: true, currentCursorShape: "text") == .openNow, "trackpad click on text opens IME immediately")

            // Keyboard viewport lift: ignores floating iPad keyboard, lifts landscape bottom input into visible strip, leaves top input untouched.
            expect(
                TouchGestureMath.keyboardOverlapInView(containerMaxYInWindow: 820, containerHeight: 820, keyboardMinYInWindow: 500, keyboardWidth: 320, windowWidth: 1180) == 0,
                "floating iPad keyboard produces zero overlap"
            )
            let kbOverlap = TouchGestureMath.keyboardOverlapInView(containerMaxYInWindow: 393, containerHeight: 393, keyboardMinYInWindow: 123, keyboardWidth: 852, windowWidth: 852)
            expect(abs(kbOverlap - 270) < 0.01, "docked landscape keyboard overlap computed accurately")
            let liftedY = TouchGestureMath.computeKeyboardViewportLift(viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 1.0, panY: 0.0, cursorNormY: 0.85, keyboardOverlapHeight: kbOverlap)
            let apparentCursorY = 0.85 * 393.0 - liftedY
            expect(liftedY > 240 && liftedY <= kbOverlap && apparentCursorY > 20 && apparentCursorY < 103, "landscape keyboard lift places bottom input inside visible strip")
            expect(
                TouchGestureMath.computeKeyboardViewportLift(viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 1.0, panY: 0.0, cursorNormY: 0.08, keyboardOverlapHeight: kbOverlap) == 0,
                "top input already above keyboard needs no lift"
            )
            // Safe-area-inset iPhone landscape keyboard (<85% width) and lock-screen password box anchor
            let phoneNarrowOverlap = TouchGestureMath.keyboardOverlapInView(
                containerMaxYInWindow: 393, containerHeight: 393,
                keyboardMinYInWindow: 108, keyboardWidth: 700, windowWidth: 852,
                isPhone: true
            )
            expect(abs(phoneNarrowOverlap - 285.0) < 0.01, "iPhone landscape inset keyboard keeps full docked overlap")
            let winLockFocusY = TouchGestureMath.effectiveKeyboardFocusNormY(cursorNormY: 0.50, remoteScreenLocked: true, targetPlatform: "windows")
            let macLockFocusY = TouchGestureMath.effectiveKeyboardFocusNormY(cursorNormY: 0.20, remoteScreenLocked: true, targetPlatform: "darwin")
            expect(abs(winLockFocusY - 0.68) < 0.001 && abs(macLockFocusY - 0.86) < 0.001, "lock screen clamps focus anchor to host OS password field")
            let winLockLift = TouchGestureMath.computeKeyboardViewportLift(viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 1.0, panY: 0.0, cursorNormY: winLockFocusY, keyboardOverlapHeight: phoneNarrowOverlap)
            let winLockVisibleY = 0.68 * 393.0 - winLockLift
            expect(winLockVisibleY > 20 && winLockVisibleY < 88, "Windows lock-screen password box lifts cleanly above iPhone landscape keyboard")
            let macLockLift = TouchGestureMath.computeKeyboardViewportLift(viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 1.0, panY: 0.0, cursorNormY: macLockFocusY, keyboardOverlapHeight: phoneNarrowOverlap)
            let macLockVisibleY = 0.86 * 393.0 - macLockLift
            expect(macLockVisibleY > 20 && macLockVisibleY < 88, "macOS lock-screen password box lifts cleanly above iPhone landscape keyboard")
        }

    }

    static func verifyHeadlessTerminal() throws {
        // Headless CLI terminal wire protocol & VT100/ANSI screen buffer
        do {
            expect(Wire.channelTerminal == "terminal" && DataChannelLabels.terminal == "terminal", "terminal DataChannel label matches wire spec")
            expect(Wire.controlTerminalMode == "terminal.mode", "terminal.mode control label matches wire spec")

            // SessionAcceptPayload.headless (present true / omitted -> false)
            let acceptHeadless = try Wire.decoder.decode(
                SessionAcceptPayload.self,
                from: Data(#"{"accepted":true,"headless":true}"#.utf8)
            )
            expect(acceptHeadless.accepted && acceptHeadless.headless, "SessionAcceptPayload decodes headless=true")

            let acceptLegacy = try Wire.decoder.decode(
                SessionAcceptPayload.self,
                from: Data(#"{"accepted":true,"video_codecs":["vp9"]}"#.utf8)
            )
            expect(acceptLegacy.accepted && !acceptLegacy.headless, "SessionAcceptPayload omits headless -> defaults false")

            // Permissions.terminal (present true / omitted -> false)
            let permsTerminal = try Wire.decoder.decode(
                Permissions.self,
                from: Data(#"{"clipboard":true,"files":true,"terminal":true}"#.utf8)
            )
            expect(permsTerminal.terminal && permsTerminal.files && permsTerminal.clipboard && !permsTerminal.screen, "Permissions decodes terminal=true")

            let permsLegacy = try Wire.decoder.decode(
                Permissions.self,
                from: Data(#"{"screen":true,"mouse":true,"keyboard":true}"#.utf8)
            )
            expect(!permsLegacy.terminal && permsLegacy.screen, "Permissions omits terminal -> defaults false")

            // TerminalMessage JSON round-trip & optional field defaults
            let openMsg = TerminalMessage(type: TerminalMessage.typeOpen, cols: 80, rows: 28)
            let openData = try Wire.encoder.encode(openMsg)
            let decodedOpen = try Wire.decoder.decode(TerminalMessage.self, from: openData)
            expect(decodedOpen == openMsg, "TerminalMessage open round-trip")

            let readyMsg = try Wire.decoder.decode(
                TerminalMessage.self,
                from: Data(#"{"type":"ready","shell":"/bin/bash","cols":100,"rows":30}"#.utf8)
            )
            expect(readyMsg.type == "ready" && readyMsg.shell == "/bin/bash" && readyMsg.cols == 100 && readyMsg.rows == 30 && readyMsg.data == nil, "TerminalMessage ready decodes cleanly")

            // TerminalPolicy.clampSize & Base64 round-trip / 64 KiB limit
            let defSize = TerminalPolicy.clampSize(cols: 0, rows: -5)
            expect(defSize.cols == 100 && defSize.rows == 30, "clampSize <=0 uses defaults 100x30")
            let minSize = TerminalPolicy.clampSize(cols: 5, rows: 1)
            expect(minSize.cols == 20 && minSize.rows == 5, "clampSize clamps minimums 20x5")
            let maxSize = TerminalPolicy.clampSize(cols: 999, rows: 500)
            expect(maxSize.cols == 300 && maxSize.rows == 120, "clampSize clamps maximums 300x120")

            let sampleBytes = Data("\u{1B}[32mhello\u{1B}[0m 中文\r\n".utf8)
            let encodedSample = TerminalPolicy.encodeData(sampleBytes)
            let decodedSample = try TerminalPolicy.decodeData(encodedSample)
            expect(decodedSample == sampleBytes, "TerminalPolicy Base64 round-trip preserves ANSI and UTF-8 bytes")
            let emptyDecoded = try TerminalPolicy.decodeData("")
            expect(TerminalPolicy.encodeData(Data()) == "" && emptyDecoded.isEmpty, "TerminalPolicy handles empty payload")

            let exactLimit = Data(repeating: 0x41, count: TerminalPolicy.maxChunkBytes)
            let decodedExact = try TerminalPolicy.decodeData(TerminalPolicy.encodeData(exactLimit))
            expect(decodedExact.count == TerminalPolicy.maxChunkBytes, "TerminalPolicy accepts exact 64 KiB chunk")

            let overLimit = Data(repeating: 0x42, count: TerminalPolicy.maxChunkBytes + 1)
            var overLimitThrew = false
            do {
                _ = try TerminalPolicy.decodeData(TerminalPolicy.encodeData(overLimit))
            } catch TerminalError.payloadTooLarge {
                overLimitThrew = true
            }
            expect(overLimitThrew, "TerminalPolicy rejects >64 KiB chunk")

            var invalidB64Threw = false
            do {
                _ = try TerminalPolicy.decodeData("!!!not-valid-base64!!!")
            } catch TerminalError.invalidBase64 {
                invalidB64Threw = true
            }
            expect(invalidB64Threw, "TerminalPolicy rejects malformed Base64")

            // TerminalScreen: ANSI SGR strip, \r overwrite, \b backspace, \t tab, OSC BEL & ST title, split UTF-8, CSI 2J+H, scrollback cap
            let screen = TerminalScreen(cols: 80, rows: 24)
            screen.write(Data("\u{1B}]0;ops@prod\u{07}".utf8))
            screen.write(Data("\u{1B}[32mhello\u{1B}[0m\u{1B}(B world\u{1B})0\r\n".utf8))
            screen.write(Data("loading 10%\rloading 100%\r\n".utf8))
            screen.write(Data("abx\u{08} \u{08}c\r\n".utf8))
            screen.write(Data("a\tb\r\n".utf8))
            let zh = [UInt8]("中文测试".utf8)
            screen.write(Data(zh[0..<2]))
            screen.write(Data(zh[2..<5]))
            screen.write(Data(zh[5..<zh.count]))

            let snap1 = screen.snapshot()
            expect(snap1.title == "ops@prod", "OSC BEL sets title")
            let joined1 = snap1.lines.joined(separator: "\n")
            expect(joined1.contains("hello world"), "ANSI SGR stripped cleanly")
            expect(joined1.contains("loading 100%") && !joined1.contains("loading 10%"), "carriage return overwrites line")
            expect(joined1.contains("abc"), "backspace edits line")
            expect(joined1.contains("a       b"), "tab expands to 8-col stop")
            expect(joined1.contains("中文测试"), "UTF-8 split across chunks decodes intact")
            expect(!joined1.contains("\u{1B}"), "no raw ESC leaked into snapshot")

            // OSC ST terminator + CSI 2J + H clear
            screen.write(Data("\u{1B}]2;deploy@edge\u{1B}\\".utf8))
            screen.write(Data("\u{1B}[2J\u{1B}[Hfresh".utf8))
            let snap2 = screen.snapshot()
            expect(snap2.title == "deploy@edge", "OSC ST updates title")
            expect(snap2.lines.last == "fresh", "CSI 2J + H clears screen and starts at origin")

            // Cursor moves + erase line + resize + clear
            screen.write(Data("\r\nline2\u{1B}[1A\u{1B}[3GXX\u{1B}[K".utf8))
            let snap3 = screen.snapshot()
            expect(snap3.lines.contains("frXX"), "CSI A/G/K cursor movement and line erase work")
            screen.resize(cols: 40, rows: 10)
            let snapResized = screen.snapshot()
            expect(snapResized.cols == 40 && snapResized.rows == 10, "resize updates dimensions")
            screen.clear()
            let snapCleared = screen.snapshot()
            expect(snapCleared.lines == [""] && snapCleared.cursorRow == 0 && snapCleared.cursorCol == 0, "clear resets grid and scrollback")

            // Scrollback cap (max 2000 lines + visible grid)
            let scrollScreen = TerminalScreen(cols: 40, rows: 5)
            var bulk = ""
            for i in 1...2060 {
                bulk += "L\(i)\r\n"
            }
            scrollScreen.write(Data(bulk.utf8))
            let scrollSnap = scrollScreen.snapshot()
            expect(scrollSnap.lines.count <= TerminalScreen.defaultMaxScrollback + 5, "scrollback capped at 2000 lines plus visible rows")
            expect(scrollSnap.lines.contains("L2060") && !scrollSnap.lines.contains("L1"), "oldest lines evicted beyond scrollback cap")
        }

    }

    static func verifyCustomIceAndLanguage() async throws {
        // Account-scoped Custom STUN/TURN & Per-Node ICE credentials
        do {
            // 1. TurnNodeInfo backward-compatible decoding (username/credential/custom present & omitted)
            let customNodeJson = Data(#"{"host":"203.0.113.50","label":"香港自建","urls":["turn:203.0.113.50:3478?transport=udp","turn:203.0.113.50:3478?transport=tcp"],"max_kbps":200000,"username":"custom-u","credential":"custom-c","custom":true}"#.utf8)
            let decodedCustomNode = try Wire.decoder.decode(TurnNodeInfo.self, from: customNodeJson)
            expect(
                decodedCustomNode.host == "203.0.113.50" &&
                decodedCustomNode.displayName == "香港自建" &&
                decodedCustomNode.maxKbps == 200000 &&
                decodedCustomNode.username == "custom-u" &&
                decodedCustomNode.credential == "custom-c" &&
                decodedCustomNode.custom == true,
                "TurnNodeInfo decodes username, credential, and custom=true"
            )

            let legacyNodeJson = Data(#"{"host":"43.139.148.5","urls":["turn:43.139.148.5:3478?transport=udp"]}"#.utf8)
            let decodedLegacyNode = try Wire.decoder.decode(TurnNodeInfo.self, from: legacyNodeJson)
            expect(
                decodedLegacyNode.username == nil &&
                decodedLegacyNode.credential == nil &&
                decodedLegacyNode.custom == false &&
                decodedLegacyNode.maxKbps == 0,
                "TurnNodeInfo defaults omitted username/credential to nil and custom to false"
            )

            // 2. CustomIceRequest & CustomIceResponse JSON round-trip & Go omitempty decoding
            let customReq = CustomIceRequest(
                mode: CustomIceRequest.modeMerge,
                stunUrls: ["stun:203.0.113.50:3478"],
                turnNodes: [
                    CustomTurnNodeInput(
                        host: "203.0.113.50:3478",
                        label: "香港自建",
                        urls: [],
                        maxKbps: 200000,
                        authType: CustomIceRequest.authTypeSecret,
                        authSecret: "super-secret-key"
                    ),
                    CustomTurnNodeInput(
                        host: "",
                        label: "备用静态",
                        urls: ["turns:turn.backup.example:5349?transport=tcp"],
                        maxKbps: 20000,
                        authType: CustomIceRequest.authTypeStatic,
                        username: "alice",
                        password: "pw-123"
                    ),
                ]
            )
            let encodedReq = try Wire.encoder.encode(customReq)
            let encodedReqStr = String(data: encodedReq, encoding: .utf8) ?? ""
            expect(
                encodedReqStr.contains("\"stun_urls\"") &&
                encodedReqStr.contains("\"turn_nodes\"") &&
                encodedReqStr.contains("\"max_kbps\":200000") &&
                encodedReqStr.contains("\"auth_type\":\"secret\"") &&
                encodedReqStr.contains("\"auth_secret\":\"super-secret-key\""),
                "CustomIceRequest encodes snake_case wire keys"
            )
            let decodedReq = try Wire.decoder.decode(CustomIceRequest.self, from: encodedReq)
            expect(decodedReq == customReq, "CustomIceRequest JSON round-trip preserves all fields")

            let wireRespJson = Data(#"""
            {
              "mode": "merge",
              "stun_urls": ["stun:203.0.113.50:3478"],
              "turn_nodes": [
                {
                  "host": "203.0.113.50",
                  "label": "香港自建",
                  "urls": ["turn:203.0.113.50:3478?transport=udp", "turn:203.0.113.50:3478?transport=tcp"],
                  "max_kbps": 200000,
                  "auth_type": "secret",
                  "has_secret": true
                },
                {
                  "host": "turn.backup.example",
                  "urls": ["turns:turn.backup.example:5349?transport=tcp"],
                  "auth_type": "static",
                  "username": "alice",
                  "has_password": true
                }
              ],
              "updated_at": "2026-12-05T08:00:00Z"
            }
            """#.utf8)
            let decodedResp = try Wire.decoder.decode(CustomIceResponse.self, from: wireRespJson)
            expect(
                decodedResp.mode == "merge" &&
                decodedResp.stunUrls == ["stun:203.0.113.50:3478"] &&
                decodedResp.turnNodes.count == 2 &&
                decodedResp.turnNodes[0].hasSecret &&
                !decodedResp.turnNodes[0].hasPassword &&
                decodedResp.turnNodes[0].maxKbps == 200000 &&
                decodedResp.turnNodes[1].authType == "static" &&
                decodedResp.turnNodes[1].username == "alice" &&
                decodedResp.turnNodes[1].hasPassword &&
                decodedResp.turnNodes[1].maxKbps == 0 &&
                decodedResp.updatedAt == "2026-12-05T08:00:00Z",
                "CustomIceResponse decodes masked server JSON and omitted fields"
            )
            let roundTrippedResp = try Wire.decoder.decode(CustomIceResponse.self, from: try Wire.encoder.encode(decodedResp))
            expect(roundTrippedResp == decodedResp, "CustomIceResponse JSON round-trip matches")

            let minimalResp = try Wire.decoder.decode(CustomIceResponse.self, from: Data(#"{"mode":"off"}"#.utf8))
            expect(minimalResp == CustomIceResponse(mode: "off"), "CustomIceResponse decodes minimal off payload")

            // 3. TurnNodeSelector.extractNodes, selectCredentials & repairFakeIceCredentials preserve per-node credentials & custom
            let mergeCreds = IceCredentials(
                urls: [
                    "stun:203.0.113.50:3478",
                    "stun:43.139.148.5:3478",
                    "turn:203.0.113.50:3478?transport=udp",
                    "turn:203.0.113.50:3478?transport=tcp",
                    "turn:43.139.148.5:3478?transport=udp",
                ],
                username: "official-u",
                credential: "official-c",
                expiresAt: 1800000000,
                turnNodes: [
                    TurnNodeInfo(
                        host: "203.0.113.50",
                        label: "香港自建",
                        urls: ["turn:203.0.113.50:3478?transport=udp", "turn:203.0.113.50:3478?transport=tcp"],
                        maxKbps: 200000,
                        username: "custom-u",
                        credential: "custom-c",
                        custom: true
                    ),
                    TurnNodeInfo(
                        host: "43.139.148.5",
                        label: "官方广州",
                        urls: ["turn:43.139.148.5:3478?transport=udp"],
                        maxKbps: 3200,
                        username: "official-u",
                        credential: "official-c",
                        custom: false
                    ),
                ]
            )
            let extractedMerge = TurnNodeSelector.extractNodes(from: mergeCreds)
            expect(
                extractedMerge.count == 2 &&
                extractedMerge[0].custom &&
                extractedMerge[0].username == "custom-u" &&
                extractedMerge[0].credential == "custom-c" &&
                !extractedMerge[1].custom &&
                extractedMerge[1].username == "official-u",
                "extractNodes preserves username, credential, and custom flag"
            )

            let (selectedCustom, chosenCustomHost) = TurnNodeSelector.selectCredentials(mergeCreds, preferredHost: "203.0.113.50", probes: [])
            expect(
                chosenCustomHost == "203.0.113.50" &&
                selectedCustom.username == "custom-u" &&
                selectedCustom.credential == "custom-c" &&
                selectedCustom.turnNodes?.count == 1 &&
                selectedCustom.turnNodes?.first?.custom == true &&
                selectedCustom.turnNodes?.first?.username == "custom-u" &&
                selectedCustom.turnNodes?.first?.credential == "custom-c" &&
                !selectedCustom.urls.contains("turn:43.139.148.5:3478?transport=udp"),
                "selectCredentials narrows to custom node and copies per-node credentials to top-level"
            )

            let fakeCustomCreds = IceCredentials(
                urls: ["turn:turn.custom.example:3478?transport=udp"],
                username: "fallback-u",
                credential: "fallback-c",
                turnNodes: [
                    TurnNodeInfo(
                        host: "turn.custom.example",
                        label: "自建域名",
                        urls: ["turn:turn.custom.example:3478?transport=udp"],
                        maxKbps: 100000,
                        username: "custom-u",
                        credential: "custom-c",
                        custom: true
                    ),
                ]
            )
            let repairedCustom = NatProbe.repairFakeIceCredentials(fakeCustomCreds) { host in
                if host == "turn.custom.example" { return ["198.18.0.9"] }
                if host == "stun.custom.example" { return ["203.0.113.99"] }
                return []
            }
            expect(
                repairedCustom.turnNodes?.first?.host == "203.0.113.99" &&
                repairedCustom.turnNodes?.first?.username == "custom-u" &&
                repairedCustom.turnNodes?.first?.credential == "custom-c" &&
                repairedCustom.turnNodes?.first?.custom == true,
                "repairFakeIceCredentials preserves per-node credentials and custom flag"
            )

            // 4. buildIceServerSpecs splits custom + official TURN nodes with distinct credentials
            let p2pSpecs = TurnNodeSelector.buildIceServerSpecs(creds: mergeCreds, forceTurn: false)
            expect(
                p2pSpecs.count == 1 &&
                p2pSpecs[0] == IceServerSpec(urls: ["stun:203.0.113.50:3478", "stun:43.139.148.5:3478"], username: nil, credential: nil),
                "buildIceServerSpecs(forceTurn: false) emits credential-less STUN spec"
            )

            let mergeTurnSpecs = TurnNodeSelector.buildIceServerSpecs(creds: mergeCreds, forceTurn: true)
            expect(
                mergeTurnSpecs.count == 2 &&
                mergeTurnSpecs[0] == IceServerSpec(
                    urls: ["turn:203.0.113.50:3478?transport=udp", "turn:203.0.113.50:3478?transport=tcp"],
                    username: "custom-u",
                    credential: "custom-c"
                ) &&
                mergeTurnSpecs[1] == IceServerSpec(
                    urls: ["turn:43.139.148.5:3478?transport=udp"],
                    username: "official-u",
                    credential: "official-c"
                ),
                "buildIceServerSpecs(forceTurn: true) splits custom and official TURN servers with distinct credentials"
            )

            let narrowedSpecs = TurnNodeSelector.buildIceServerSpecs(creds: selectedCustom, forceTurn: true)
            expect(
                narrowedSpecs.count == 1 &&
                narrowedSpecs[0].username == "custom-u" &&
                narrowedSpecs[0].credential == "custom-c" &&
                narrowedSpecs[0].urls == ["turn:203.0.113.50:3478?transport=udp", "turn:203.0.113.50:3478?transport=tcp"],
                "buildIceServerSpecs on narrowed custom creds emits single custom TURN spec"
            )

            let legacyOnlyCreds = IceCredentials(
                urls: ["stun:43.139.148.5:3478", "turn:43.139.148.5:3478?transport=udp"],
                username: "legacy-u",
                credential: "legacy-c",
                turnNodes: nil
            )
            let legacyTurnSpecs = TurnNodeSelector.buildIceServerSpecs(creds: legacyOnlyCreds, forceTurn: true)
            expect(
                legacyTurnSpecs == [IceServerSpec(urls: ["turn:43.139.148.5:3478?transport=udp"], username: "legacy-u", credential: "legacy-c")],
                "buildIceServerSpecs falls back to top-level credentials without turnNodes"
            )

            let stunOnlyCustomCreds = IceCredentials(urls: ["stun:203.0.113.50:3478"], turnNodes: [])
            expect(TurnNodeSelector.buildIceServerSpecs(creds: stunOnlyCustomCreds, forceTurn: true).isEmpty, "buildIceServerSpecs returns empty for forceTurn when no TURN URLs exist")

            // 5. CustomIceFormHelper validation & conversion
            let drafts = CustomIceFormHelper.drafts(from: decodedResp.turnNodes)
            expect(drafts.count == 2 && drafts[0].hasSavedSecret && drafts[1].hasSavedPassword && drafts[0].maxKbps == 200000, "CustomIceFormHelper.drafts preserves masked saved flags")
            let preservedSecretDraft = CustomIceFormHelper.validateAndMakeDraft(
                addressInput: drafts[0].addressInput,
                savedHost: drafts[0].savedHost,
                label: "香港 200M",
                authType: CustomIceRequest.authTypeSecret,
                authSecret: "",
                hasSavedSecret: true,
                username: "",
                savedUsername: "",
                password: "",
                hasSavedPassword: false,
                maxMbpsInput: "200"
            )
            if case .success(let d) = preservedSecretDraft {
                let inp = d.toInput()
                expect(inp.maxKbps == 200000 && inp.authSecret.isEmpty && inp.urls.count == 2, "Blank secret preserves saved secret for unchanged host and converts Mbps -> maxKbps")
            } else {
                expect(false, "Expected preservedSecretDraft to succeed")
            }
            let invalidOffEmpty = CustomIceFormHelper.buildRequest(mode: CustomIceRequest.modeCustomOnly, stunInput: "", nodes: [])
            if case .failure = invalidOffEmpty {
                // expected
            } else {
                expect(false, "custom_only without STUN or TURN must fail validation")
            }

            // 5b. CustomIceEditorState load/commit/duplicate-host/preserve checks (verifies cross-module public API)
            var editorDrafts = drafts
            var editorState = CustomIceEditorState()
            expect(!editorState.isEditing && !editorState.hasAddressInput, "CustomIceEditorState starts clean")
            editorState.load(from: editorDrafts[0])
            expect(editorState.isEditing && editorState.hasAddressInput && editorState.canPreserveSecret && !editorState.canPreservePassword, "CustomIceEditorState loads saved secret node")
            editorState.label = "香港 200M 更新"
            editorState.maxMbps = "200"
            if case .success = editorState.commit(into: &editorDrafts) {
                expect(!editorState.isEditing && editorDrafts[0].label == "香港 200M 更新" && editorDrafts[0].maxKbps == 200000, "CustomIceEditorState updates existing node in place")
            } else {
                expect(false, "Expected CustomIceEditorState commit to succeed")
            }
            editorState.address = "203.0.113.50:3478"
            editorState.secret = "another-secret-123"
            if case .failure = editorState.commit(into: &editorDrafts) {
                // duplicate host rejected as expected
            } else {
                expect(false, "CustomIceEditorState must reject duplicate host")
            }
            editorState.reset()
            expect(!editorState.hasAddressInput, "CustomIceEditorState reset clears fields")

            // 6. ApiClient custom ICE HTTP endpoints & 404 fallback on getCustomIce()
            final class CustomIceStubProtocol: URLProtocol, @unchecked Sendable {
                nonisolated(unsafe) static var handler: (@Sendable (URLRequest) -> (Int, Data))?
                override class func canInit(with request: URLRequest) -> Bool { true }
                override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
                override func startLoading() {
                    guard let client, let h = Self.handler else { return }
                    let (status, data) = h(request)
                    let resp = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
                    client.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
                    client.urlProtocol(self, didLoad: data)
                    client.urlProtocolDidFinishLoading(self)
                }
                override func stopLoading() {}
            }
            let cfg = URLSessionConfiguration.ephemeral
            cfg.protocolClasses = [CustomIceStubProtocol.self]
            let stubSession = URLSession(configuration: cfg)
            defer { stubSession.invalidateAndCancel() }
            let stubStore = InMemorySecureStore()
            let stubClient = ApiClient(secureStore: stubStore, defaultServerURL: "http://127.0.0.1:8080", urlSession: stubSession)
            CustomIceStubProtocol.handler = { req in
                let path = req.url?.path ?? ""
                if path == "/api/v1/auth/login" {
                    return (200, Data(#"{"access_token":"tok","refresh_token":"ref","expires_in":3600,"user":{"id":"u1","email":"a@b.com","role":"user"}}"#.utf8))
                }
                if path == "/api/v1/ice/custom" && req.httpMethod == "GET" {
                    return (404, Data(#"{"error":{"code":"not_found","message":"not found"}}"#.utf8))
                }
                if path == "/api/v1/ice/custom" && req.httpMethod == "PUT" {
                    return (200, wireRespJson)
                }
                if path == "/api/v1/ice/custom" && req.httpMethod == "DELETE" {
                    return (200, Data(#"{"mode":"off"}"#.utf8))
                }
                return (500, Data())
            }
            _ = try await stubClient.login(email: "a@b.com", password: "password123")
            let got404 = try await stubClient.getCustomIce()
            expect(got404 == CustomIceResponse(mode: "off"), "ApiClient.getCustomIce treats HTTP 404 as mode=off")
            let updatedIce = try await stubClient.updateCustomIce(customReq)
            expect(updatedIce.mode == "merge" && updatedIce.turnNodes.count == 2, "ApiClient.updateCustomIce decodes PUT response")
            let deletedIce = try await stubClient.deleteCustomIce()
            expect(deletedIce == CustomIceResponse(mode: "off"), "ApiClient.deleteCustomIce resets to mode=off")
        }

        // AppLanguage wire values stay aligned with desktop `normalizeLangTag`.
        expect(AppLanguage.normalize("zh-CN") == .zhHans && AppLanguage.normalize("en-US") == .english, "AppLanguage normalizes zh/en aliases")
        expect(AppLanguage.normalize("fr") == .system && AppLanguage.normalize(nil) == .system, "AppLanguage unknown values follow system")
        expect(AppLanguage.system.usesChinese(systemPreferred: ["zh-Hans-CN"]) && !AppLanguage.system.usesChinese(systemPreferred: ["en-US"]), "AppLanguage system follows first preferred language")
        CoreL10n.install { $0 == "信令服务返回错误" ? "Signaling server returned an error" : $0 }
        expect(SignalErrorFormatter.format(nil) == "Signaling server returned an error", "CoreL10n hook translates core error messages")
        CoreL10n.reset()
        expect(SignalErrorFormatter.format(nil) == "信令服务返回错误", "CoreL10n.reset restores default Chinese source strings")

    }

    static func verifyRemoteAgentCliCore() throws {
        // Remote Agent CLI models, reducer, markdown splitter & TerminalScreen alt-screen/DECSTBM
        do {
            expect(SessionKind.normalize("agent") == .agent && SessionKind.normalize("desktop") == .desktop && SessionKind.normalize(nil) == .desktop, "SessionKind normalizes agent/desktop")
            expect(DataChannelLabels.agent == "agent" && ControlMessageType.agentMode == "agent.mode", "Agent DataChannel & Control constants match wire contract")

            let agentPerms = Permissions.agentOnly()
            expect(agentPerms.agentCLI && !agentPerms.screen && !agentPerms.mouse && !agentPerms.keyboard && !agentPerms.terminal, "Permissions.agentOnly locks out screen/input/terminal")

            let req = SessionRequestPayload(
                mode: Wire.modeTrusted,
                sessionKind: Wire.sessionKindAgent,
                capabilities: [Wire.capabilityAgentCLI],
                requestedPermissions: agentPerms
            )
            let reqRoundTrip = try Wire.decoder.decode(SessionRequestPayload.self, from: try Wire.encoder.encode(req))
            expect(reqRoundTrip.sessionKind == "agent" && reqRoundTrip.requestedPermissions == agentPerms, "SessionRequestPayload preserves session_kind and agent_cli permissions")

            let accept = try Wire.decoder.decode(SessionAcceptPayload.self, from: Data(#"{"accepted":true,"headless":true,"session_kind":"agent"}"#.utf8))
            expect(accept.accepted && accept.headless && accept.isAgentSession, "SessionAcceptPayload decodes session_kind=agent")

            let catalogWire = Data("""
            {
              "type": "catalog",
              "catalog": {
                "agents": [
                  {"id": "agy", "name": "Antigravity CLI", "available": true, "supports_stream": true, "supports_pty": true, "modes": ["accept-edits", "plan"], "default_mode": "accept-edits"},
                  {"id": "tui", "name": "Custom TUI", "available": true, "supports_stream": false, "supports_pty": true}
                ],
                "allowed_roots": ["/workspace"],
                "default_agent_id": "agy",
                "default_cwd": "/workspace/app",
                "recent_sessions": [
                  {"agent_id": "agy", "cwd": "/workspace/app", "conversation_id": "conv-0", "title": "Init", "updated_at": 1765000000}
                ]
              }
            }
            """.utf8)
            let catalogMsg = try Wire.decoder.decode(AgentMessage.self, from: catalogWire)
            expect(catalogMsg.type == AgentMessage.typeCatalog && catalogMsg.catalog?.agents.count == 2, "AgentMessage decodes Go omitempty catalog")

            let evNil = try Wire.decoder.decode(AgentStreamEvent.self, from: Data(#"{"kind":"tool_start","tool_id":"t1","tool_name":"bash"}"#.utf8))
            expect(evNil.toolSuccess == nil && evNil.toolName == "bash", "AgentStreamEvent decodes omitted tool_success as nil")

            let evRound = AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t1", toolName: "bash", toolOutput: "ok", toolSuccess: false, durationMs: 500, inputTokens: 10, outputTokens: 20, exitCode: 1)
            )
            expect(try Wire.decoder.decode(AgentMessage.self, from: try Wire.encoder.encode(evRound)) == evRound, "AgentMessage event round-trips identically")

            let rawPty = Data("hello agent pty\r\n".utf8)
            expect((try? AgentPolicy.decodePtyData(AgentPolicy.encodePtyData(rawPty))) == rawPty, "AgentPolicy base64 PTY round-trip")
            let oversized = Data(repeating: 0x41, count: AgentPolicy.maxPtyChunk + 1).base64EncodedString()
            var oversizedRejected = false
            do { _ = try AgentPolicy.decodePtyData(oversized) } catch { oversizedRejected = true }
            expect(oversizedRejected, "AgentPolicy rejects oversized PTY chunk")

            var st = AgentStreamReducer.reduce(state: AgentSessionState(), message: catalogMsg)
            expect(st.catalogLoaded && st.selectedAgentId == "agy" && st.selectedCwd == "/workspace/app" && st.selectedMode == "accept-edits" && st.interactionMode == .chat, "AgentStreamReducer applies catalog defaults")

            st = AgentStreamReducer.appendUserPrompt(state: st, runId: "r1", prompt: "Fix bug")
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindSessionInit, conversationId: "conv-99", model: "gemini-2.5")))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindThinkingDelta, text: "Thinking")))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t1", toolName: "read_file", toolSummary: "main.go")))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t1", toolOutput: "a\n")))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t1", toolOutput: "b", toolSuccess: true)))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Fixed:\n```go\nfmt.Println()\n```")))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, durationMs: 840, inputTokens: 100, outputTokens: 40, exitCode: 0)))
            let lastMsg = st.messages.last
            expect(st.activeRunId == nil && st.conversationId == "conv-99" && lastMsg?.isStreaming == false && lastMsg?.tools.first?.status == .succeeded && lastMsg?.durationMs == 840, "AgentStreamReducer reduces streaming chat, tools, thinking, and turn_done")
            expect(AgentMarkdownSplitter.split(lastMsg?.text ?? "") == [.text("Fixed:"), .code(language: "go", content: "fmt.Println()")], "AgentMarkdownSplitter splits prose and fenced code")

            st = AgentStreamReducer.selectAgent(state: st, agentId: "tui")
            expect(st.interactionMode == .pty && st.conversationId.isEmpty, "Selecting PTY-only agent switches mode to pty")
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typePtyReady, conversationId: "pty-c1"))
            expect(st.ptyReady && !st.ptyExited && st.conversationId == "pty-c1", "Reducer handles pty_ready")
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typePtyExit, exitCode: 130))
            expect(!st.ptyReady && st.ptyExited && st.ptyExitCode == 130, "Reducer handles pty_exit")

            // Stale runId ignoring, mode symmetry on openHistory/selectAgent, PTY generation guard & AgentSendError
            var guardState = AgentStreamReducer.reduce(
                state: AgentSessionState(),
                message: AgentMessage(
                    type: AgentMessage.typeCatalog,
                    catalog: AgentCatalog(
                        agents: [
                            AgentDescriptor(id: "agy", name: "Antigravity CLI", kind: "agy", available: true, supportsStream: true, supportsPty: true, modes: ["accept-edits"], defaultMode: "accept-edits"),
                            AgentDescriptor(id: "tui", name: "PTY Only", kind: "tui", available: true, supportsStream: false, supportsPty: true),
                            AgentDescriptor(id: "chatonly", name: "Chat Only", kind: "chat", available: true, supportsStream: true, supportsPty: false),
                        ],
                        allowedRoots: ["/workspace", "/other"],
                        defaultAgentId: "agy",
                        defaultCwd: "/workspace/app"
                    )
                )
            )
            guardState = AgentStreamReducer.appendUserPrompt(state: guardState, runId: "r-cancel", prompt: "Slow task")
            guardState = AgentStreamReducer.reduce(state: guardState, message: AgentMessage(
                type: AgentMessage.typeEvent, runId: "r-cancel",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-run", toolName: "bash")
            ))
            guardState = AgentStreamReducer.discardActiveRun(state: guardState, error: "Channel failed")
            expect(
                guardState.activeRunId == nil &&
                guardState.discardedRunIds.contains("r-cancel") &&
                guardState.errorBanner == "Channel failed" &&
                guardState.messages.last?.isStreaming == false &&
                guardState.messages.last?.tools.first?.status == .failed,
                "discardActiveRun clears activeRunId, stops streaming, and marks running tools failed"
            )
            let beforeStale = guardState
            for staleMsg in [
                AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindSessionInit, conversationId: "stale-conv")),
                AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost")),
                AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "ghost-t", toolName: "bash")),
                AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "stale-conv-2")),
                AgentMessage(type: AgentMessage.typeError, runId: "r-cancel", error: "stale err"),
            ] {
                guardState = AgentStreamReducer.reduce(state: guardState, message: staleMsg)
            }
            expect(guardState == beforeStale, "Reducer drops all stale events and errors for discarded runId")

            guardState = AgentStreamReducer.appendUserPrompt(state: guardState, runId: "r-hist", prompt: "Before history")
            guardState = AgentStreamReducer.openHistory(
                state: guardState,
                item: AgentHistoryItem(agentId: "tui", cwd: "/workspace/app", conversationId: "hist-tui", title: "TUI Session")
            )
            expect(guardState.interactionMode == .pty && guardState.conversationId == "hist-tui" && guardState.messages.isEmpty, "openHistory enforces PTY mode for PTY-only agent and discards active run")
            guardState = AgentStreamReducer.reduce(state: guardState, message: AgentMessage(
                type: AgentMessage.typeEvent, runId: "r-hist",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost")
            ))
            expect(guardState.messages.isEmpty && guardState.conversationId == "hist-tui", "Late event from pre-history run does not recreate ghost message")

            guardState = AgentStreamReducer.openHistory(
                state: guardState,
                item: AgentHistoryItem(agentId: "chatonly", cwd: "/workspace/app", conversationId: "hist-chat", title: "Chat Session")
            )
            expect(guardState.interactionMode == .chat && guardState.selectedAgentId == "chatonly", "openHistory symmetrically switches back to chat for stream-only agent")

            guardState = AgentStreamReducer.selectAgent(state: guardState, agentId: "tui")
            expect(guardState.interactionMode == .pty, "selectAgent switches to pty for PTY-only agent")
            guardState = AgentStreamReducer.selectAgent(state: guardState, agentId: "chatonly")
            expect(guardState.interactionMode == .chat, "selectAgent symmetrically switches to chat for stream-only agent")

            guardState = AgentStreamReducer.appendUserPrompt(state: guardState, runId: "r-new", prompt: "Before new")
            guardState = AgentStreamReducer.startNewConversation(state: guardState)
            guardState = AgentStreamReducer.reduce(state: guardState, message: AgentMessage(
                type: AgentMessage.typeEvent, runId: "r-new",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost new")
            ))
            expect(guardState.messages.isEmpty && guardState.conversationId.isEmpty, "startNewConversation discards active run and drops late events")

            guardState.ptyGeneration = 3
            guardState.ptyReady = false
            guardState.ptyExited = false
            guardState.ptyLines = []
            guardState.ptyTitle = ""
            expect(
                AgentStreamReducer.applyPtySnapshot(state: guardState, generation: 2, lines: ["stale"], title: "old", markReady: true) == guardState,
                "applyPtySnapshot ignores stale generation"
            )
            guardState = AgentStreamReducer.applyPtySnapshot(state: guardState, generation: 3, lines: ["resized"], title: "", markReady: false)
            expect(guardState.ptyLines == ["resized"] && !guardState.ptyReady, "applyPtySnapshot(markReady: false) updates lines without setting ptyReady")
            guardState = AgentStreamReducer.applyPtySnapshot(state: guardState, generation: 3, lines: ["prompt$"], title: "zsh", markReady: true)
            expect(guardState.ptyLines == ["prompt$"] && guardState.ptyTitle == "zsh" && guardState.ptyReady, "applyPtySnapshot(markReady: true) sets ptyReady for matching generation")
            guardState = AgentStreamReducer.reduce(state: guardState, message: AgentMessage(type: AgentMessage.typePtyExit, exitCode: 0))
            guardState = AgentStreamReducer.applyPtySnapshot(state: guardState, generation: 3, lines: ["prompt$", "exit"], title: "", markReady: true)
            expect(!guardState.ptyReady && guardState.ptyExited && guardState.ptyLines == ["prompt$", "exit"], "applyPtySnapshot never sets ptyReady after pty_exit")

            expect(
                !AgentSendError.channelNotOpen.localizedMessage.isEmpty &&
                AgentSendError.payloadTooLarge(maxBytes: AgentPolicy.maxMessageBytes).localizedMessage.contains("58") &&
                !AgentSendError.encodeFailed.localizedMessage.isEmpty,
                "AgentSendError provides localized error messages"
            )

            // TerminalScreen alt-screen (?1049h/l), DECSTBM scroll region, CSI L/M/@/P/X/d, ESC M
            let altScreen = TerminalScreen(cols: 40, rows: 5)
            altScreen.write(Data("m0\r\nm1\r\nm2\r\nm3\r\nm4\r\nm5".utf8))
            altScreen.write(Data("\u{1B}[?1049h\u{1B}[1;1HALT1\r\nALT2".utf8))
            let inAlt = altScreen.snapshot()
            expect(inAlt.inAltScreen && inAlt.lines == ["ALT1", "ALT2"], "TerminalScreen enters alt-screen isolating scrollback")
            altScreen.write(Data("\u{1B}[?1049l".utf8))
            let outAlt = altScreen.snapshot()
            expect(!outAlt.inAltScreen && outAlt.lines == ["m0", "m1", "m2", "m3", "m4", "m5"], "TerminalScreen restores main screen and scrollback after ?1049l")

            let regScreen = TerminalScreen(cols: 30, rows: 5)
            regScreen.write(Data("HDR\r\nR1\r\nR2\r\nR3\r\nFTR".utf8))
            regScreen.write(Data("\u{1B}[2;4r\u{1B}[4;1H\nR4".utf8))
            expect(regScreen.snapshot().lines == ["HDR", "R2", "R3", "R4", "FTR"], "TerminalScreen honors DECSTBM scroll region")
            regScreen.write(Data("\u{1B}[2;1H\u{1B}[1LINS".utf8))
            expect(regScreen.snapshot().lines == ["HDR", "INS", "R2", "R3", "FTR"], "TerminalScreen handles CSI L insert lines")
            regScreen.write(Data("\u{1B}[2;1H\u{1B}[1M".utf8))
            expect(regScreen.snapshot().lines == ["HDR", "R2", "R3", "", "FTR"], "TerminalScreen handles CSI M delete lines")
            regScreen.write(Data("\u{1B}[2;1H\u{1B}MTOP".utf8))
            expect(regScreen.snapshot().lines == ["HDR", "TOP", "R2", "R3", "FTR"], "TerminalScreen handles ESC M reverse index")
            let chScreen = TerminalScreen(cols: 20, rows: 5)
            chScreen.write(Data("abcdef\u{1B}[1;3H\u{1B}[2@XY\u{1B}[1;3H\u{1B}[2P\u{1B}[1;2H\u{1B}[2X\u{1B}[3d\u{1B}[1Gline3\u{1B}Pignored-dcs\u{1B}\\OK".utf8))
            expect(chScreen.snapshot().lines == ["a  def", "", "line3OK"], "TerminalScreen handles CSI @/P/X/d and absorbs DCS control strings")

            // Cross-platform AgentPathHelper (POSIX + Windows paths)
            expect(AgentPathHelper.lastComponent(of: "/Users/dev/WorkSpace/app/") == "app", "AgentPathHelper extracts POSIX last component")
            expect(AgentPathHelper.lastComponent(of: "C:\\Users\\dev\\WorkSpace\\app\\") == "app", "AgentPathHelper extracts Windows last component")
            expect(AgentPathHelper.parentPath(of: "/Users/dev/WorkSpace/app", withinRoots: ["/Users/dev/WorkSpace"]) == "/Users/dev/WorkSpace", "AgentPathHelper navigates up inside POSIX root")
            expect(AgentPathHelper.parentPath(of: "/Users/dev/WorkSpace", withinRoots: ["/Users/dev/WorkSpace"]) == nil, "AgentPathHelper blocks escaping above POSIX root")
            expect(AgentPathHelper.parentPath(of: "C:\\Users\\dev\\WorkSpace\\app", withinRoots: ["C:\\Users\\dev\\WorkSpace"]) == "C:\\Users\\dev\\WorkSpace", "AgentPathHelper navigates up inside Windows root")
            expect(AgentPathHelper.parentPath(of: "C:\\Users\\dev\\WorkSpace", withinRoots: ["C:\\Users\\dev\\WorkSpace"]) == nil, "AgentPathHelper blocks escaping above Windows root")
        }
    }
}
