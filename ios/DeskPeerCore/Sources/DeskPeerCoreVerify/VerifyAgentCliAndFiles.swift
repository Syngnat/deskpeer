import CryptoKit
import Darwin
import DeskPeerCore
import Foundation

extension DeskPeerCoreVerify {
    static func verifyAgentCliFixesCore() throws {
        // 1. AgentPathHelper Windows drive root & Unix root
        expect(AgentPathHelper.isPath("C:\\workspace", withinRoot: "C:\\"), "AgentPathHelper matches Windows drive root C:\\")
        expect(AgentPathHelper.isPath("C:/workspace/sub", withinRoot: "C:\\"), "AgentPathHelper matches mixed slash under C:\\")
        expect(!AgentPathHelper.isPath("D:\\workspace", withinRoot: "C:\\"), "AgentPathHelper rejects different Windows drive")
        expect(!AgentPathHelper.isPath("C:\\work2", withinRoot: "C:\\work"), "AgentPathHelper enforces Windows boundary")
        expect(AgentPathHelper.isPath("/Users/dev/app", withinRoot: "/"), "AgentPathHelper matches Unix root /")
        expect(!AgentPathHelper.isPath("/workspace2", withinRoot: "/workspace"), "AgentPathHelper enforces Unix boundary")

        // 2. Additive wire contract & omitempty safety
        let minAgent = try Wire.decoder.decode(AgentDescriptor.self, from: Data(#"{"id":"claude","name":"Claude Code","available":true}"#.utf8))
        expect(!minAgent.disabled, "AgentDescriptor defaults disabled=false")
        expect(minAgent.statusReason.isEmpty, "AgentDescriptor defaults statusReason empty")
        expect(minAgent.isSelectable, "AgentDescriptor isSelectable=true when available && !disabled")

        let disAgent = try Wire.decoder.decode(AgentDescriptor.self, from: Data(#"{"id":"codex","name":"Codex","available":true,"disabled":true,"status_reason":"Disabled in host settings"}"#.utf8))
        expect(disAgent.disabled, "AgentDescriptor decodes disabled=true")
        expect(disAgent.statusReason == "Disabled in host settings", "AgentDescriptor decodes status_reason")
        expect(!disAgent.isSelectable, "Disabled AgentDescriptor is not selectable")

        let emptyWs = try Wire.decoder.decode(AgentDiscoveredWorkspace.self, from: Data("{}".utf8))
        expect(emptyWs.path.isEmpty && emptyWs.agentIds.isEmpty && !emptyWs.allowed && emptyWs.sessionCount == 0 && emptyWs.lastUsedAt == 0, "AgentDiscoveredWorkspace decodes empty JSON safely")

        let richCat = try Wire.decoder.decode(AgentCatalog.self, from: Data("""
        {
          "agents":[{"id":"claude","name":"Claude Code","available":true,"supports_stream":true,"supports_pty":true}],
          "allowed_roots":["/workspace"],
          "default_agent_id":"claude",
          "default_cwd":"/workspace",
          "discovered_workspaces":[{"path":"/workspace/repo","agent_ids":["claude"],"allowed":true,"session_count":3,"last_used_at":1765001000}],
          "can_manage_roots":true,
          "recent_sessions":[{"agent_id":"claude","cwd":"/workspace","conversation_id":"c1","title":"Native","source":"native","archived":true}]
        }
        """.utf8))
        expect(richCat.canManageRoots, "AgentCatalog decodes can_manage_roots")
        expect(richCat.discoveredWorkspaces.count == 1, "AgentCatalog decodes discovered_workspaces")
        expect(richCat.discoveredWorkspaces[0].sessionCount == 3, "AgentDiscoveredWorkspace decodes session_count")
        expect(richCat.recentSessions[0].source == "native", "AgentHistoryItem decodes source")
        expect(richCat.recentSessions[0].archived, "AgentHistoryItem decodes archived")
        let legacyHistory = try Wire.decoder.decode(AgentHistoryItem.self, from: Data(#"{"agent_id":"claude","cwd":"/workspace","conversation_id":"legacy"}"#.utf8))
        expect(!legacyHistory.archived, "AgentHistoryItem defaults archived=false for legacy hosts")

        let refreshWire = try Wire.encoder.encode(AgentMessage(type: AgentMessage.typeCatalog, requestId: "r1", refresh: true))
        let refreshMsg = try Wire.decoder.decode(AgentMessage.self, from: refreshWire)
        expect(refreshMsg.refresh == true, "AgentMessage round-trips refresh=true")
        expect(AgentMessage.typeAddRoot == "add_root", "AgentMessage.typeAddRoot matches wire value")

        // 3. Empty state guards
        let emptyAg = AgentSessionState()
        expect(!emptyAg.hasSelectableAgent, "Empty state has no selectable agent")
        expect(!emptyAg.canUseChat, "Empty state disables chat")
        expect(!emptyAg.canUsePty, "Empty state disables pty")
        expect(!emptyAg.canSendPrompt, "Empty state disables send")

        var adv = AgentStreamReducer.reduce(
            state: emptyAg,
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: [
                        AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true),
                        AgentDescriptor(id: "codex", name: "OpenAI Codex", available: true, supportsStream: true, supportsPty: true),
                        AgentDescriptor(id: "off", name: "Off CLI", available: true, disabled: true, statusReason: "Disabled in host settings", supportsStream: true, supportsPty: true),
                        AgentDescriptor(id: "ptyonly", name: "PTY Only", available: true, supportsStream: false, supportsPty: true),
                        AgentDescriptor(id: "chatonly", name: "Chat Only", available: true, supportsStream: true, supportsPty: false),
                    ],
                    allowedRoots: ["/workspace"],
                    defaultAgentId: "claude",
                    defaultCwd: "/workspace"
                )
            )
        )
        adv = AgentStreamReducer.selectAgent(state: adv, agentId: "off")
        expect(adv.selectedAgentId == "claude", "selectAgent ignores disabled agent")
        adv = AgentStreamReducer.openHistory(state: adv, item: AgentHistoryItem(agentId: "off", cwd: "/workspace", conversationId: "c-off"))
        expect(adv.selectedAgentId == "claude", "openHistory rejects disabled agent")
        expect(adv.errorBanner?.contains("Disabled in host settings") == true, "openHistory reports disabled statusReason")

        // 4. Run-less typeError preserves active streaming run
        adv = AgentStreamReducer.appendUserPrompt(state: adv, runId: "r-live", prompt: "Check repo")
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t1", toolName: "bash")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeError, error: "list_dirs failed"))
        expect(adv.activeRunId == "r-live", "Run-less typeError keeps activeRunId")
        expect(adv.messages.last?.isStreaming == true, "Run-less typeError keeps streaming state")
        expect(adv.messages.last?.tools.first?.status == .running, "Run-less typeError keeps tool running")
        expect(adv.errorBanner == "list_dirs failed", "Run-less typeError sets errorBanner")

        // 5. Parallel tool isolation + cumulative output dedup + split chunk join + 64 KiB cap
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t2", toolName: "grep", toolOutput: "m1")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t2", toolOutput: "m1\nm2")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t2", toolOutput: "m1\nm2\nend", toolSuccess: true)))
        expect(adv.messages.last?.tools.count == 2, "Parallel unknown toolId creates second tool")
        expect(adv.messages.last?.tools[0].status == .running, "Parallel tool does not hijack running t1")
        expect(adv.messages.last?.tools[1].output == "m1\nm2\nend", "Cumulative tool updates deduplicate prefix cleanly")

        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "", toolOutput: "hel")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t1", toolOutput: "lo", toolSuccess: true)))
        expect(adv.messages.last?.tools[0].output == "hello", "tool_end joins split chunks without spurious newline")

        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-dots", toolName: "test")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-dots", toolOutput: ".")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-dots", toolOutput: ".")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-dots", toolOutput: ".")))
        expect(adv.messages.last?.tools.first(where: { $0.id == "t-dots" })?.output == "...", "kindToolUpdate preserves repeated identical '.' chunks")

        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-ok", toolName: "test")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-ok", toolOutput: "ok\n")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-ok", toolOutput: "ok\n")))
        expect(adv.messages.last?.tools.first(where: { $0.id == "t-ok" })?.output == "ok\nok\n", "kindToolUpdate preserves repeated identical 'ok\\n' chunks")
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t-ok", toolOutput: "ok\nok\n", toolSuccess: true)))
        expect(adv.messages.last?.tools.first(where: { $0.id == "t-ok" })?.output == "ok\nok\n", "kindToolEnd still deduplicates final identical output")

        let hugeOut = String(repeating: "日志0123456789\n", count: 5000)
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-cap", toolName: "sh", toolOutput: hugeOut)))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-cap", toolOutput: "END_CAP")))
        let cappedOut = adv.messages.last?.tools.first(where: { $0.id == "t-cap" })?.output ?? ""
        expect(cappedOut.utf8.count <= AgentStreamReducer.maxToolOutputBytes, "tool output capped at 64 KiB")
        expect(cappedOut.hasSuffix("END_CAP"), "tool output keeps tail when capped")

        let hugeThinking = String(repeating: "思考过程ABCD", count: 12000)
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindThinkingDelta, text: hugeThinking)))
        let thinkingLen = adv.messages.last?.thinking.utf8.count ?? 0
        expect(thinkingLen <= AgentStreamReducer.maxThinkingBytes, "thinking capped at maxThinkingBytes")

        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, exitCode: 0)))

        // 6. Switching agent clears stale messages while preserving original agentName prior to switch + prepareForReconnect preserves conversation
        expect(adv.messages.first(where: { $0.runId == "r-live" && $0.role == .assistant })?.agentName == "Claude Code", "First assistant keeps original agentName")
        adv = AgentStreamReducer.selectAgent(state: adv, agentId: "codex")
        expect(adv.messages.isEmpty, "selectAgent(changed) clears previous agent messages")
        adv = AgentStreamReducer.appendUserPrompt(state: adv, runId: "r-codex", prompt: "Second")
        let a2 = adv.messages.first(where: { $0.runId == "r-codex" && $0.role == .assistant })
        expect(a2?.agentName == "OpenAI Codex", "Second assistant gets new agentName")

        let recon = AgentStreamReducer.prepareForReconnect(state: adv)
        expect(
            recon.messages.count == adv.messages.count &&
            recon.selectedAgentId == "codex" &&
            recon.activeRunId == "r-codex" &&
            !recon.discardedRunIds.contains("r-codex") &&
            recon.messages.last?.statusText == AgentStreamReducer.reconnectingBackgroundStatusText,
            "prepareForReconnect preserves messages/agent and keeps activeRunId alive non-destructively"
        )

        // 7. kindError discards runId so trailing turn_done after New Chat is ignored
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-codex", event: AgentStreamEvent(kind: AgentStreamEvent.kindError, error: "boom")))
        expect(adv.discardedRunIds.contains("r-codex") && adv.activeRunId == nil, "kindError inserts runId into discardedRunIds")
        adv = AgentStreamReducer.startNewConversation(state: adv)
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-codex", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "ghost")))
        expect(adv.messages.isEmpty && adv.conversationId.isEmpty, "Trailing turn_done after kindError+NewChat never creates ghost message")

        // 8. pty_ready clears errorBanner+ptyError; PTY->Chat clears pty* state; addingRootPath auto-selects newly allowed root
        adv = AgentStreamReducer.selectAgent(state: adv, agentId: "ptyonly")
        adv.ptyError = "err"
        adv.errorBanner = "err"
        adv.ptyTitle = "old"
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typePtyReady, conversationId: "p1"))
        expect(adv.ptyReady && adv.ptyError == nil && adv.errorBanner == nil, "pty_ready clears ptyError and errorBanner")
        adv = AgentStreamReducer.selectAgent(state: adv, agentId: "chatonly")
        expect(adv.interactionMode == .chat && !adv.ptyReady && adv.ptyTitle.isEmpty && adv.ptyLines.isEmpty, "PTY-only -> Chat-only clears pty* state")

        adv.addingRootPath = "/new-repo"
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(
            type: AgentMessage.typeCatalog,
            catalog: AgentCatalog(
                agents: [AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)],
                allowedRoots: ["/workspace", "/new-repo"],
                defaultAgentId: "claude",
                defaultCwd: "/workspace"
            )
        ))
        expect(adv.selectedCwd == "/new-repo" && adv.addingRootPath == nil, "Catalog after add_root auto-selects newly authorized root")

        // 9. TerminalScreen.clear preserves OSC title & alt-screen; reset performs full teardown
        let titleScreen = TerminalScreen(cols: 40, rows: 10)
        titleScreen.write(Data("\u{1B}]2;agent-title\u{07}hi".utf8))
        expect(titleScreen.snapshot().title == "agent-title", "TerminalScreen captures OSC title")
        titleScreen.clear()
        expect(titleScreen.snapshot().title == "agent-title", "TerminalScreen.clear preserves OSC title")
        expect(titleScreen.snapshot().lines.joined().trimmingCharacters(in: .whitespaces).isEmpty, "TerminalScreen.clear wipes grid")
        titleScreen.reset()
        expect(titleScreen.snapshot().title.isEmpty, "TerminalScreen.reset clears OSC title")

        // 10. SignalErrorFormatter localizes AI Agent & Remote Shell host rejections
        expect(SignalErrorFormatter.format("Remote Agent CLI mode is not enabled on this device.").contains("AI Agent"), "SignalErrorFormatter localizes disabled AI Agent")
        expect(SignalErrorFormatter.format("External guest access to Agent CLI is disabled on this device.").contains("外部访客"), "SignalErrorFormatter localizes guest Agent CLI denial")
        expect(SignalErrorFormatter.format("No enabled and available Agent CLIs on this device.").contains("白名单"), "SignalErrorFormatter localizes no enabled Agent CLI")
        expect(SignalErrorFormatter.format("Agent CLI policy could not be loaded on this device.").contains("策略配置"), "SignalErrorFormatter localizes Agent CLI policy load error")
        expect(SignalErrorFormatter.format("Remote Shell mode is not enabled on this device.").contains("Shell"), "SignalErrorFormatter localizes disabled Remote Shell")
        expect(SignalErrorFormatter.format("External guest access to Remote Shell is disabled on this device.").contains("Shell"), "SignalErrorFormatter localizes guest Remote Shell denial")

        // 11. Remote Shell wire contract & helpers
        expect(SessionKind.normalize("shell") == .shell && SessionKind.normalize("SHELL") == .shell, "SessionKind normalizes shell")
        let shellPerms = Permissions.shellOnly()
        expect(!shellPerms.screen && !shellPerms.mouse && !shellPerms.keyboard && shellPerms.clipboard && !shellPerms.clipboardFiles && !shellPerms.files && !shellPerms.audioSystem && !shellPerms.audioMic && shellPerms.terminal && !shellPerms.agentCLI, "Permissions.shellOnly matches exact contract")
        expect(SessionAcceptPayload(accepted: true, sessionKind: Wire.sessionKindShell).isShellSession, "SessionAcceptPayload.isShellSession recognizes shell")

        let shellsMsg = TerminalMessage(
            type: Wire.terminalMsgShells,
            requestId: "req-1",
            shellId: "pwsh",
            defaultShell: "pwsh",
            shells: [ShellProfile(id: "pwsh", name: "PowerShell 7", path: "C:\\pwsh.exe", isDefault: true)],
            canManageShells: true
        )
        let encShells = try! JSONEncoder().encode(shellsMsg)
        let decShells = try! JSONDecoder().decode(TerminalMessage.self, from: encShells)
        expect(decShells.type == "shells" && decShells.requestId == "req-1" && decShells.shellId == "pwsh" && decShells.defaultShell == "pwsh" && decShells.canManageShells == true && decShells.shells?.first?.isDefault == true, "TerminalMessage shells wire round-trip matches contract")
        expect(TerminalFramePolicy.shouldAcceptFrame(messageRequestId: "req-2", activeRequestId: "req-2"), "Matching requestId accepted")
        expect(!TerminalFramePolicy.shouldAcceptFrame(messageRequestId: "req-1", activeRequestId: "req-2"), "Stale requestId dropped")
        expect(TerminalFramePolicy.shouldAcceptFrame(messageRequestId: "", activeRequestId: "req-2"), "Legacy empty requestId accepted")
        expect(TerminalInputHelper.encodeCtrlText("c") == Data([0x03]) && TerminalInputHelper.encodeCtrlText("[") == Data([0x1B]) && TerminalInputHelper.encodeCtrlText("中") == nil, "TerminalInputHelper encodes Ctrl bytes safely")
        expect(TerminalErrorText.localized(code: "shell_not_available", fallback: nil).contains("Shell"), "TerminalErrorText localizes shell_not_available")

        // 12. Agent CLI CR v2 regressions (1.1, 1.2/1.3, 1.4, 1.5, 1.6, 2.2, 2.4)
        let crCatA = AgentCatalog(
            agents: [AgentDescriptor(id: "claude", name: "Claude", available: true, supportsStream: true, supportsPty: true)],
            allowedRoots: ["/work/a", "/work/b"],
            defaultAgentId: "claude",
            defaultCwd: "/work/a",
            recentSessions: [AgentHistoryItem(agentId: "claude", cwd: "/work/a", conversationId: "conv-1", title: "Old", updatedAt: 100)]
        )
        var cr = AgentStreamReducer.reduce(state: AgentSessionState(), message: AgentMessage(type: AgentMessage.typeCatalog, catalog: crCatA))
        cr.conversationId = "conv-1"
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: crCatA))
        expect(cr.conversationId == "conv-1", "1.1: unchanged agent/cwd preserves conversationId")
        let crCatB = AgentCatalog(agents: crCatA.agents, allowedRoots: ["/work/b"], defaultAgentId: "claude", defaultCwd: "/work/b", recentSessions: [])
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: crCatB))
        expect(cr.selectedCwd == "/work/b" && cr.conversationId.isEmpty && cr.recentSessions.isEmpty, "1.1 & 1.6: changed cwd clears conversationId and empty recentSessions replaces old list")

        cr.dirsByPath[AgentPathHelper.normalizedKey("/work/b")] = [AgentDirEntry(name: "sub", path: "/work/b/sub")]
        cr.addingRootPath = "/var/link-repo"
        let crCatSym = AgentCatalog(agents: crCatA.agents, allowedRoots: ["/work/b", "/private/var/link-repo"], defaultAgentId: "claude", defaultCwd: "/work/b")
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: crCatSym))
        expect(cr.selectedCwd == "/private/var/link-repo" && cr.dirsByPath.isEmpty, "1.2 & 1.3: symlink add_root matches newly added root and invalidates dirsByPath")

        cr = AgentStreamReducer.beginListDirs(state: cr, cwd: "/private/var/link-repo", requestId: "d-1")
        cr = AgentStreamReducer.beginListDirs(state: cr, cwd: "/private/var/link-repo/sub", requestId: "d-2")
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeDirs, requestId: "d-1", cwd: "/private/var/link-repo", dirs: [AgentDirEntry(name: "stale", path: "/private/var/link-repo/stale")]))
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeError, requestId: "d-1", error: "stale err"))
        expect(cr.dirsByPath.isEmpty && cr.isLoadingDirs && cr.errorBanner == nil, "1.4: out-of-order dirs and stale list_dirs errors are dropped")
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeDirs, requestId: "d-2", cwd: "/private/var/link-repo/sub", dirs: [AgentDirEntry(name: "fresh", path: "/private/var/link-repo/sub/fresh")]))
        expect(!cr.isLoadingDirs && cr.currentDirEntries.first?.name == "fresh", "1.4: matching dirs request updates cache")

        expect(AgentPathHelper.pathsEqual("C:\\Users\\Dev\\Repo\\", "c:/users/dev/repo"), "1.5: Windows path normalization is case/slash-insensitive")
        expect(AgentPathHelper.pathsEqual("\\\\?\\C:\\Work\\App", "C:/work/app/"), "1.5: Windows extended prefix normalized")
        expect(!AgentPathHelper.pathsEqual("/Users/Alice/Repo", "/Users/alice/Repo"), "1.5: POSIX path comparison remains case-sensitive")

        cr = AgentStreamReducer.startNewConversation(state: cr)
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeEvent, runId: "orphan", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost")))
        expect(cr.messages.isEmpty, "2.2: refuses to spawn bubble when activeRunId == nil")
        cr = AgentStreamReducer.appendUserPrompt(state: cr, runId: "active-1", prompt: "hi")
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeEvent, runId: "wrong-1", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "wrong")))
        expect(cr.messages.last?.text == "", "2.2: rejects event with mismatched runId")
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeEvent, runId: "active-1", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, exitCode: 0)))
        expect(cr.discardedRunIds.contains("active-1"), "2.2: records runId on turn_done")
        for i in 0..<40 {
            cr = AgentStreamReducer.appendUserPrompt(state: cr, runId: "cap-\(i)", prompt: "p")
            cr = AgentStreamReducer.startNewConversation(state: cr)
        }
        expect(cr.discardedRunIds.count <= 32, "2.2: discardedRunIds bounded to 32")

        let allAgentCodes = [
            "disabled", "forbidden", "frame_too_large", "conversation_not_allowed", "pty_input_backpressure",
            "no_allowed_roots", "workspace_not_allowed", "agent_not_allowed", "stream_not_supported",
            "pty_not_supported", "run_already_active", "pty_not_active", "no_active_console_user",
            "too_many_requests", "invalid_workspace", "policy_error", "agent_not_enabled",
            "invalid_message", "pty_resize_failed", "invalid_pty_input"
        ]
        for code in allAgentCodes {
            expect(AgentErrorText.localized(code: code, fallback: "RAW") != "RAW", "2.4: localized error mapped for \(code)")
        }

        // 13. VT alt-screen clear, CSI L/M col reset, CJK width & combining marks (3.1, 3.2)
        let vt3 = TerminalScreen(cols: 20, rows: 6)
        vt3.write(Data("line1\r\nline2\r\nline3\r\nline4\r\nline5\r\nline6\r\nline7\r\nline8".utf8))
        vt3.write(Data("\u{1B}[?1049halt".utf8))
        vt3.clear()
        expect(vt3.snapshot().inAltScreen, "3.1: clear() preserves alt-screen mode")
        vt3.write(Data("\u{1B}[?1049l".utf8))
        expect(vt3.snapshot().lines.contains("line1"), "3.1: alt-screen clear preserves main scrollback")
        vt3.reset()
        vt3.write(Data("abcde\u{1B}[1L".utf8))
        expect(vt3.snapshot().cursorCol == 0, "3.1: CSI L resets cursorCol to 0")
        vt3.write(Data("xyz\u{1B}[1M".utf8))
        expect(vt3.snapshot().cursorCol == 0, "3.1: CSI M resets cursorCol to 0")

        let cjk = TerminalScreen(cols: 24, rows: 6)
        cjk.write(Data("你好A".utf8))
        expect(cjk.snapshot().lines.first == "你好A" && cjk.snapshot().cursorCol == 5, "3.2: CJK characters occupy 2 cells each")
        let clipVt = TerminalScreen(cols: 24, rows: 6)
        let prefix19 = String(repeating: "a", count: 19)
        clipVt.write(Data((prefix19 + "你").utf8))
        clipVt.resize(cols: 20, rows: 6)
        expect(clipVt.snapshot().lines.first == prefix19, "3.2: resize clears split wide glyph at right edge")
        let comb = TerminalScreen(cols: 24, rows: 6)
        comb.write(Data("e\u{0301}x".utf8))
        expect(comb.snapshot().cursorCol == 2, "3.2: combining mark has width 0")

        // 14. Background policy channel readiness (4.3) & GuestSession reuse (4.4)
        expect(!SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: true, agentChannelPresent: true, agentChannelOpen: false, shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false), "4.3: agent mode requires open agent channel")
        expect(!SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false, shellOrHeadlessMode: true, terminalChannelPresent: true, terminalChannelOpen: false), "4.3: shell mode requires open terminal channel")
        expect(SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false, shellOrHeadlessMode: true, terminalChannelPresent: true, terminalChannelOpen: true), "4.3: shell mode healthy when ICE & terminal channel open")
        let gNow: Int64 = 1_700_000_000
        let gs = GuestSession(deviceId: "guest-1", token: "t", target: Device(id: "d1", name: "Host", platform: "darwin"), code: "123456789", expiresAt: gNow + 300, allowUnattended: true)
        expect(gs.isValid(forCode: "123-456-789", nowSeconds: gNow) && !gs.isValid(forCode: "123456789", nowSeconds: gNow + 295), "4.4: GuestSession validates code and expiry before reuse")

    }

    static func verifyDualPaneFileTransfer() throws {
        // 15. Dual-Pane File Transfer Protocol, Chunk Reassembly, Breadcrumbs, Traversal Guard, Transfer Queue & Background Policy
        do {
            // SessionKind.files & wire constants & FilesOnly permissions
            expect(SessionKind.normalize("files") == .files && SessionKind.normalize(" FILES ") == .files, "SessionKind normalizes files")
            expect(Wire.sessionKindFiles == "files" && Wire.capabilityFiles == "files" && Wire.controlFilesMode == "files.mode" && DataChannelLabels.fs == "fs", "Files wire constants match Go")
            let fp = Permissions.filesOnly()
            expect(fp.files && !fp.screen && !fp.mouse && !fp.keyboard && !fp.clipboard && !fp.clipboardFiles && !fp.audioSystem && !fp.audioMic && !fp.terminal && !fp.agentCLI, "Permissions.filesOnly sets files=true only")
            expect(SessionAcceptPayload(accepted: true, sessionKind: "files").isFilesSession && !SessionAcceptPayload(accepted: true, sessionKind: "desktop").isFilesSession, "SessionAcceptPayload.isFilesSession checks files kind")

            let ctrlProg = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"file.progress","file_id":"0123456789abcdef0123456789abcdef","file_name":"a.txt","file_path":"/tmp/a.txt","file_done":true,"sent":12,"total":12}"#.utf8))
            expect(ctrlProg.type == ControlMessageType.fileProgress && ctrlProg.fileDone == true && ctrlProg.filePath == "/tmp/a.txt" && ctrlProg.sent == 12, "ControlMessage decodes file.progress")
            let clipOffer = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"clipboard.files.offer","clipboard_offer_id":"off-1","file_count":2,"total":2048,"clipboard_files":[{"name":"report.pdf","size":1024},{"name":"docs","is_dir":true}]}"#.utf8))
            expect(clipOffer.type == ControlMessageType.clipboardFilesOffer && clipOffer.clipboardOfferId == "off-1" && clipOffer.fileCount == 2 && clipOffer.clipboardFiles?.count == 2 && clipOffer.clipboardFiles?[1].isDir == true && clipOffer.clipboardFiles?[1].size == 0, "ControlMessage decodes clipboard.files.offer with omitempty")
            let clipReady = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"clipboard.files.ready","clipboard_batch_id":"batch-1","enabled":true}"#.utf8))
            expect(clipReady.type == ControlMessageType.clipboardFilesReady && clipReady.clipboardBatchId == "batch-1" && clipReady.enabled == true && clipReady.clipboardHash == nil, "ControlMessage decodes clipboard.files.ready")
            let clipApplied = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"clipboard.applied","clipboard_hash":"abcd1234","enabled":true}"#.utf8))
            expect(clipApplied.type == ControlMessageType.clipboardApplied && clipApplied.clipboardHash == "abcd1234" && clipApplied.enabled == true, "ControlMessage decodes clipboard.applied")
            let hostStatsFull = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"video.stats","host_video_stats":{"encoder":"nvenc-d3d11","capture":"dxgi-d3d11-zerocopy","serialized":true,"target_fps":60,"encode_fps":60.0,"capture_fps":12.5,"repeat_fps":47.5,"empty_packets":1,"pipe_dropped":4,"encode_mean_ms":1.4,"encode_p95_ms":2.3,"capture_mean_ms":2.1,"bitrate_kbps":66355}}"#.utf8))
            expect(hostStatsFull.type == ControlMessageType.videoStats && hostStatsFull.hostVideoStats?.encoder == "nvenc-d3d11" && hostStatsFull.hostVideoStats?.serialized == true && hostStatsFull.hostVideoStats?.emptyPackets == 1 && hostStatsFull.hostVideoStats?.pipeDropped == 4 && hostStatsFull.hostVideoStats?.bitrateKbps == 66355, "ControlMessage decodes full video.stats")
            let hostStatsSparse = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"video.stats","host_video_stats":{"encoder":"libsvtav1","encode_fps":58.2}}"#.utf8))
            expect(hostStatsSparse.hostVideoStats?.encoder == "libsvtav1" && hostStatsSparse.hostVideoStats?.serialized == false && hostStatsSparse.hostVideoStats?.emptyPackets == 0 && hostStatsSparse.hostVideoStats?.pipeDropped == 0 && hostStatsSparse.hostVideoStats?.capture == "", "ControlMessage decodes sparse video.stats with Go omitempty")

            // FSMessage JSON round-trip + Go omitempty minimal decode
            let helloMsg = FSMessage(
                type: FSMessageType.hello,
                requestId: "req-h1",
                ok: true,
                platform: "windows",
                deviceName: "Work-PC",
                separator: "\\",
                homeDir: "C:\\Users\\Alice",
                downloadDir: "C:\\Users\\Alice\\Downloads",
                roots: [
                    FSRoot(id: "all_disks", label: "All Disks", path: "", kind: "all"),
                    FSRoot(id: "drive_c", label: "C:\\", path: "C:\\", kind: "drive", totalBytes: 500_000_000_000, freeBytes: 120_000_000_000),
                ]
            )
            let helloData = try Wire.encoder.encode(helloMsg)
            let helloDec = try Wire.decoder.decode(FSMessage.self, from: helloData)
            expect(helloDec == helloMsg && helloDec.isOK && helloDec.roots?.count == 2 && helloDec.roots?[1].freeBytes == 120_000_000_000, "FSMessage hello round-trips cleanly")

            let minEntry = try Wire.decoder.decode(FSEntry.self, from: Data(#"{"name":"readme.md","path":"/readme.md","is_dir":false,"size":42,"mod_time":1700000000}"#.utf8))
            expect(!minEntry.hidden && !minEntry.readOnly && minEntry.size == 42, "FSEntry decodes Go omitempty fields safely")
            let minAck = try Wire.decoder.decode(FSMessage.self, from: Data(#"{"type":"download_ack","transfer_id":"tid-1","ok":true,"file_count":3,"total_bytes":4096,"empty_dirs":["empty/sub"]}"#.utf8))
            expect(minAck.isOK && minAck.transferId == "tid-1" && minAck.fileCount == 3 && minAck.totalBytes == 4096 && minAck.emptyDirs == ["empty/sub"], "FSMessage download_ack decodes cleanly")

            // Binary file frame round-trip including dest_dir, rel_path, transfer_id
            let fileId = "0123456789abcdef0123456789abcdef"
            let sha = String(repeating: "a", count: 64)
            let manifest = FileTransferManifest(
                id: fileId,
                name: "report.pdf",
                size: 1024,
                sha256: sha,
                modified: "2026-12-06T12:00:00Z",
                destDir: "/Users/foo/Desktop",
                relPath: "docs/report.pdf",
                transferId: "tx-99"
            )
            let mFrame = try FileTransferWire.encodeManifest(manifest)
            expect(mFrame.first == FileTransferWire.frameManifest, "Manifest frame starts with byte 1")
            if case .manifest(let mDec) = try FileTransferWire.decodeFrame(mFrame) {
                expect(mDec == manifest && mDec.destDir == "/Users/foo/Desktop" && mDec.relPath == "docs/report.pdf" && mDec.transferId == "tx-99", "Manifest frame round-trips extended fields")
            } else {
                expect(false, "Expected manifest frame")
            }
            let payloadBytes = Data([0xDE, 0xAD, 0xBE, 0xEF])
            let cFrame = try FileTransferWire.encodeChunk(id: fileId, offset: 65536, payload: payloadBytes)
            expect(cFrame.count == FileTransferWire.chunkHeaderSize + 4, "Chunk frame has exact 41-byte header + payload")
            if case .chunk(let cid, let off, let pl) = try FileTransferWire.decodeFrame(cFrame) {
                expect(cid == fileId && off == 65536 && pl == payloadBytes, "Chunk frame decodes ID, big-endian offset, and payload")
            } else {
                expect(false, "Expected chunk frame")
            }
            if case .complete(let comp) = try FileTransferWire.decodeFrame(try FileTransferWire.encodeComplete(FileTransferComplete(id: fileId))) {
                expect(comp.id == fileId, "Complete frame round-trips")
            } else {
                expect(false, "Expected complete frame")
            }
            if case .cancel(let canc) = try FileTransferWire.decodeFrame(try FileTransferWire.encodeCancel(FileTransferCancel(id: fileId, reason: "user"))) {
                expect(canc.id == fileId && canc.reason == "user", "Cancel frame round-trips")
            } else {
                expect(false, "Expected cancel frame")
            }

            // Resumable large-file wire models round-trip + Go omitempty tolerance
            let capHello = FSMessage(
                type: FSMessageType.hello,
                ok: true,
                capabilities: [FSCapability.resumeV1, FSCapability.streamingSHA256, FSCapability.largeFiles]
            )
            let capHelloDec = try Wire.decoder.decode(FSMessage.self, from: try Wire.encoder.encode(capHello))
            expect(capHelloDec.capabilities == capHello.capabilities, "FSMessage hello round-trips capabilities")
            let rqMsg = FSMessage(
                type: FSMessageType.resumeQuery,
                requestId: "rq-1",
                name: "archive.iso",
                transferId: "tx-1",
                resumeKey: "abcdef0123456789abcdef0123456789",
                fingerprint: "dp-fp-v1:0123456789abcdef",
                fileSize: Int64(5) << 30,
                destDir: "/tmp/dest",
                relPath: "iso/archive.iso"
            )
            let rqDec = try Wire.decoder.decode(FSMessage.self, from: try Wire.encoder.encode(rqMsg))
            expect(rqDec == rqMsg && rqDec.fileSize == Int64(5) << 30 && rqDec.resumeKey == rqMsg.resumeKey, "FSMessage resume_query round-trips")
            let raMsg = FSMessage(
                type: FSMessageType.resumeAck,
                requestId: "rq-1",
                ok: true,
                resumeKey: rqMsg.resumeKey,
                resumeOffset: Int64(4) << 20,
                tailSha256: String(repeating: "b", count: 64)
            )
            let raDec = try Wire.decoder.decode(FSMessage.self, from: try Wire.encoder.encode(raMsg))
            expect(raDec == raMsg && raDec.resumeOffset == Int64(4) << 20 && raDec.tailSha256 == raMsg.tailSha256, "FSMessage resume_ack round-trips")
            let streamManifestFrame = try FileTransferWire.encodeManifest(FileTransferManifest(
                id: fileId,
                name: "video.mkv",
                size: Int64(4) << 30,
                offset: Int64(8) << 20,
                resumeKey: rqMsg.resumeKey,
                fingerprint: rqMsg.fingerprint
            ))
            if case .manifest(let smDec) = try FileTransferWire.decodeFrame(streamManifestFrame) {
                expect(smDec.sha256.isEmpty && smDec.resolvedOffset == Int64(8) << 20 && smDec.resumeKey == rqMsg.resumeKey && smDec.fingerprint == rqMsg.fingerprint, "Streaming FileTransferManifest round-trips resume fields")
            } else {
                expect(false, "Expected streaming manifest frame")
            }
            let minManifestData = Data([FileTransferWire.frameManifest]) + Data(#"{"id":"0123456789abcdef0123456789abcdef","name":"a.bin","size":1024}"#.utf8)
            if case .manifest(let minMDec) = try FileTransferWire.decodeFrame(minManifestData) {
                expect(minMDec.sha256.isEmpty && minMDec.resolvedOffset == 0 && minMDec.resumeKey == nil, "FileTransferManifest decodes Go omitempty sha256 safely")
            } else {
                expect(false, "Expected minimal manifest frame")
            }
            let rangeCompFrame = try FileTransferWire.encodeComplete(FileTransferComplete(
                id: fileId,
                sha256: String(repeating: "1", count: 64),
                rangeSha256: String(repeating: "2", count: 64)
            ))
            if case .complete(let rcDec) = try FileTransferWire.decodeFrame(rangeCompFrame) {
                expect(rcDec.sha256 == String(repeating: "1", count: 64) && rcDec.rangeSha256 == String(repeating: "2", count: 64), "FileTransferComplete round-trips sha256 and range_sha256")
            } else {
                expect(false, "Expected complete frame with range_sha256")
            }

            // FileTransferResume primitives: FastFingerprint, dirty-tail truncation, corrupt wipe, stale sweep, and queue resume state
            let resumeDir = FileManager.default.temporaryDirectory.appendingPathComponent("dp-resume-verify-\(Wire.newId().prefix(8))", isDirectory: true)
            try FileManager.default.createDirectory(at: resumeDir, withIntermediateDirectories: true)
            defer { try? FileManager.default.removeItem(at: resumeDir) }
            var sampleBytes = [UInt8](repeating: 0, count: 256 * 1024)
            for idx in 0..<sampleBytes.count {
                let mixed = (idx * 31) + ((idx >> 8) * 17)
                sampleBytes[idx] = UInt8(truncatingIfNeeded: mixed)
            }
            let sampleData = Data(sampleBytes)
            let sampleSrc = resumeDir.appendingPathComponent("sample.bin")
            try sampleData.write(to: sampleSrc)
            let sampleFP = try FileTransferResume.fastFingerprint(url: sampleSrc, expectedSize: Int64(sampleData.count))
            expect(FileTransferResume.isValidFingerprint(sampleFP), "FastFingerprint produces valid dp-fp-v1 fingerprint")

            let dstSubDir = resumeDir.appendingPathComponent("dst", isDirectory: true)
            try FileManager.default.createDirectory(at: dstSubDir, withIntermediateDirectories: true)
            let probe0 = try FileTransferResume.probeResume(
                approvedBase: dstSubDir,
                relPath: "sub/sample.bin",
                name: "sample.bin",
                size: Int64(sampleData.count),
                fingerprint: sampleFP
            )
            expect(probe0.resumeOffset == 0 && FileTransferSafety.isValidFileId(probe0.resumeKey), "Initial probe returns offset=0 and valid key")

            // Seed committed 128 KiB + 8 KiB dirty crash tail -> probeResume truncates cleanly to 128 KiB
            let subDst = dstSubDir.appendingPathComponent("sub", isDirectory: true)
            try FileManager.default.createDirectory(at: subDst, withIntermediateDirectories: true)
            let committed = Int64(128 * 1024)
            let partURL = FileTransferResume.partURL(in: subDst, resumeKey: probe0.resumeKey)!
            let metaURL = FileTransferResume.metaURL(in: subDst, resumeKey: probe0.resumeKey)!
            var dirty = Data(sampleData.prefix(Int(committed)))
            dirty.append(Data(repeating: 0xEE, count: 8192))
            try dirty.write(to: partURL)
            let expectedTail = try FileTransferResume.tailSHA256(url: sampleSrc, endOffset: committed)
            try FileTransferResume.writeMetaAtomic(
                ResumeMeta(
                    resumeKey: probe0.resumeKey,
                    name: "sample.bin",
                    relPath: "sub/sample.bin",
                    size: Int64(sampleData.count),
                    fingerprint: sampleFP,
                    received: committed,
                    tailSha256: expectedTail,
                    updatedAt: 1_700_000_000
                ),
                to: metaURL
            )
            let probe1 = try FileTransferResume.probeResume(
                approvedBase: dstSubDir,
                relPath: "sub/sample.bin",
                name: "sample.bin",
                size: Int64(sampleData.count),
                fingerprint: sampleFP,
                nowSeconds: 1_700_000_100
            )
            expect(probe1.resumeOffset == committed && probe1.tailSha256 == expectedTail, "probeResume truncates dirty tail and verifies TailSHA256")

            // Active resume key must be rejected with resumeConflict before touching disk
            var conflictHit = false
            do {
                _ = try FileTransferResume.probeResume(
                    approvedBase: dstSubDir,
                    relPath: "sub/sample.bin",
                    name: "sample.bin",
                    size: Int64(sampleData.count),
                    fingerprint: sampleFP,
                    activeKeys: [probe0.resumeKey]
                )
            } catch FileTransferResumeError.resumeConflict {
                conflictHit = true
            }
            expect(conflictHit, "probeResume rejects activeKeys with resumeConflict")

            // Backdate both .part and .meta mtimes to match meta.updatedAt (mirrors Go os.Chtimes)
            let staleDate = Date(timeIntervalSince1970: 1_700_000_000)
            try FileManager.default.setAttributes([.modificationDate: staleDate], ofItemAtPath: partURL.path)
            try FileManager.default.setAttributes([.modificationDate: staleDate], ofItemAtPath: metaURL.path)

            // Virtual-clock recursive stale sweep from parent dstSubDir skips active keys and deletes expired nested partials
            let keptActive = FileTransferResume.sweepStaleResumes(
                in: dstSubDir,
                nowSeconds: 1_700_000_000 + FileTransferWire.resumeTTLSeconds + 3600,
                activeKeys: [probe0.resumeKey]
            )
            expect(keptActive == 0 && FileManager.default.fileExists(atPath: partURL.path), "sweepStaleResumes skips active resume keys")
            let swept = FileTransferResume.sweepStaleResumes(
                in: dstSubDir,
                nowSeconds: 1_700_000_000 + FileTransferWire.resumeTTLSeconds + 3600
            )
            expect(swept == 1 && !FileManager.default.fileExists(atPath: partURL.path), "sweepStaleResumes removes expired partial and meta")

            // FSMessage skip_rel_paths round-trip and omitempty safety
            let dlSkipMsg = FSMessage(
                type: FSMessageType.download,
                requestId: "dl-skip-1",
                paths: ["/remote/folder"],
                transferId: "dl-skip-1",
                skipRelPaths: ["folder/done.bin"]
            )
            let dlSkipDec = try Wire.decoder.decode(FSMessage.self, from: try Wire.encoder.encode(dlSkipMsg))
            expect(dlSkipDec.skipRelPaths == ["folder/done.bin"], "FSMessage round-trips skip_rel_paths")

            // FileTransferQueueState resumable state transitions & multi-file resumed out-of-order ack
            var rqState = FileTransferQueueState()
            rqState.enqueue(FileTransferJob(id: "job-r1", direction: .download, title: "folder", fileCount: 2, totalBytes: 300, status: .running))
            rqState.markFileCompleted(transferId: "job-r1", completedBytesTotal: 100)
            rqState.markFailed(transferId: "job-r1", error: "disconnected", resumable: true)
            expect(rqState.hasResumableJobs && rqState.resumableCount == 1 && rqState.jobs[0].canResume, "Failed resumable job exposes canResume")
            rqState.markResuming(transferId: "job-r1")
            expect(!rqState.hasResumableJobs && rqState.jobs[0].status == .queued && rqState.jobs[0].error == nil && rqState.jobs[0].completedFiles == 1, "markResuming preserves completedFiles for downloads")
            rqState.markFileCompleted(transferId: "job-r1", completedBytesTotal: 300)
            rqState.markDownloadAck(
                transferId: "job-r1",
                fileCount: 1,
                totalBytes: 200,
                ok: true,
                error: nil,
                baseCompletedFiles: 1,
                baseCompletedBytes: 100
            )
            expect(rqState.jobs[0].status == .completed && rqState.jobs[0].fileCount == 2 && rqState.jobs[0].totalBytes == 300, "Out-of-order resumed download_ack uses baseCompletedFiles without double-counting")

            // Media import filename normalization (preserves existing ext, appends fallback ext, sanitizes invalid names)
            expect(
                FileTransferSafety.normalizedMediaImportName(rawName: "IMG_1024.HEIC", fallbackPrefix: "photo", fallbackExtension: "jpg") == "IMG_1024.HEIC",
                "normalizedMediaImportName preserves existing extension"
            )
            expect(
                FileTransferSafety.normalizedMediaImportName(rawName: "clip_4k", fallbackPrefix: "video", fallbackExtension: ".MOV") == "clip_4k.mov",
                "normalizedMediaImportName appends lowercase fallback extension"
            )
            let fallbackMedia = FileTransferSafety.normalizedMediaImportName(rawName: "../bad", fallbackPrefix: "photo", fallbackExtension: "jpg")
            expect(
                fallbackMedia.hasPrefix("photo-") && fallbackMedia.hasSuffix(".jpg") && !fallbackMedia.contains("/"),
                "normalizedMediaImportName rejects traversal with safe fallback"
            )

            // Chunked list reassembly (out-of-order + interleaved request IDs)
            var assembler = FSListAssembler()
            let e0 = FSEntry(name: "a.txt", path: "/a.txt", isDir: false, size: 1, modTime: 1)
            let e1 = FSEntry(name: "b.txt", path: "/b.txt", isDir: false, size: 2, modTime: 2)
            let e2 = FSEntry(name: "c.txt", path: "/c.txt", isDir: false, size: 3, modTime: 3)
            expect(assembler.add(FSMessage(type: FSMessageType.list, requestId: "r-single", entries: [e0], chunkIdx: 0, chunkCnt: 1)) == [e0], "Single-chunk list resolves immediately")
            expect(assembler.add(FSMessage(type: FSMessageType.list, requestId: "r-multi", entries: [e2], chunkIdx: 2, chunkCnt: 3)) == nil, "Chunk 2/3 waits")
            expect(assembler.add(FSMessage(type: FSMessageType.list, requestId: "r-multi", entries: [e0], chunkIdx: 0, chunkCnt: 3)) == nil, "Chunk 0/3 waits")
            let assembled = assembler.add(FSMessage(type: FSMessageType.list, requestId: "r-multi", entries: [e1], chunkIdx: 1, chunkCnt: 3))
            expect(assembled == [e0, e1, e2], "Chunked list reassembles strictly in chunkIdx order")

            // Windows & POSIX breadcrumbs
            let winCrumbs = FSPathHelper.buildBreadcrumbs(path: "E:\\Desktop\\Docs", separator: "\\", allLabel: "All")
            expect(
                winCrumbs.map(\.label) == ["All", "E:", "Desktop", "Docs"] &&
                winCrumbs.map(\.path) == ["", "E:\\", "E:\\Desktop", "E:\\Desktop\\Docs"],
                "Windows breadcrumbs split drive and folders"
            )
            let winDriveRoot = FSPathHelper.buildBreadcrumbs(path: "C:\\", separator: "\\", allLabel: "All")
            expect(winDriveRoot.map(\.label) == ["All", "C:"] && winDriveRoot.map(\.path) == ["", "C:\\"], "Windows drive root breadcrumb")
            let uncCrumbs = FSPathHelper.buildBreadcrumbs(path: "\\\\nas\\media\\photos", separator: "\\", allLabel: "All")
            expect(uncCrumbs.map(\.label) == ["All", "\\\\nas\\media", "photos"] && uncCrumbs.map(\.path) == ["", "\\\\nas\\media", "\\\\nas\\media\\photos"], "Windows UNC breadcrumbs")
            let posixCrumbs = FSPathHelper.buildBreadcrumbs(path: "/Users/foo/Desktop", separator: "/", allLabel: "All")
            expect(
                posixCrumbs.map(\.label) == ["All", "Users", "foo", "Desktop"] &&
                posixCrumbs.map(\.path) == ["", "/Users", "/Users/foo", "/Users/foo/Desktop"],
                "POSIX breadcrumbs split segments cleanly"
            )
            let posixRoot = FSPathHelper.buildBreadcrumbs(path: "/", separator: "/", allLabel: "All")
            expect(posixRoot.map(\.label) == ["All", "/"] && posixRoot.map(\.path) == ["", "/"], "POSIX root breadcrumb")

            // safeRelPath traversal & injection rejection
            expect(FileTransferSafety.safeRelPath("project/src/main.swift") == "project/src/main.swift", "safeRelPath accepts clean nested path")
            let badRelPaths = ["", "../evil.txt", "a/../b", "/etc/passwd", "dir/", "a\\b", "C:evil.txt", "a/b:c", "a//b", "./a", (1...17).map { "d\($0)" }.joined(separator: "/")]
            for bad in badRelPaths {
                expect(FileTransferSafety.safeRelPath(bad) == nil, "safeRelPath rejects \(bad)")
            }
            expect(FileTransferSafety.safeRelPath((1...16).map { "d\($0)" }.joined(separator: "/")) != nil, "safeRelPath accepts max depth 16")
            let baseContainer = URL(fileURLWithPath: "/tmp/deskpeer-box", isDirectory: true)
            expect(FileTransferSafety.isPathInsideContainer(baseContainer.appendingPathComponent("sub/file.txt"), container: baseContainer), "isPathInsideContainer allows inside path")
            expect(!FileTransferSafety.isPathInsideContainer(baseContainer.appendingPathComponent("../escape.txt"), container: baseContainer), "isPathInsideContainer rejects parent escape")

            // Transfer queue state transitions
            var q = FileTransferQueueState()
            q.enqueue(FileTransferJob(id: "dl-1", direction: .download, title: "docs", fileCount: 2, status: .queued))
            expect(q.activeCount == 1 && !q.hasClearableJobs, "Queued job is active")
            q.markDownloadAck(transferId: "dl-1", fileCount: 2, totalBytes: 1000, ok: true, error: nil)
            expect(q.jobs[0].status == .running && q.jobs[0].totalBytes == 1000, "download_ack starts running download")
            q.updateProgress(transferId: "dl-1", transferredBytes: 500, currentFileName: "a.pdf")
            expect(abs(q.jobs[0].progress - 0.5) < 0.001 && q.jobs[0].currentFileName == "a.pdf", "updateProgress advances ratio")
            q.markFileCompleted(transferId: "dl-1", completedBytesTotal: 500)
            expect(q.jobs[0].status == .running && q.jobs[0].completedFiles == 1, "1/2 file keeps job running")
            q.markFileCompleted(transferId: "dl-1", completedBytesTotal: 1000)
            expect(q.jobs[0].status == .completed && q.jobs[0].progress == 1.0 && q.activeCount == 0 && q.hasClearableJobs, "2/2 file completes download job")

            q.enqueue(FileTransferJob(id: "dl-empty", direction: .download, title: "emptyFolder", fileCount: 0, status: .queued))
            q.markDownloadAck(transferId: "dl-empty", fileCount: 0, totalBytes: 0, ok: true, error: nil)
            expect(q.jobs.first(where: { $0.id == "dl-empty" })?.status == .completed, "Empty-dir-only download_ack completes immediately")

            // Out-of-order cross-channel race: file completes on "files" before "download_ack" arrives on "fs"
            q.enqueue(FileTransferJob(id: "dl-ooo", direction: .download, title: "folder", fileCount: 0, status: .queued))
            q.markFileCompleted(transferId: "dl-ooo", completedBytesTotal: 256)
            expect(q.jobs.first(where: { $0.id == "dl-ooo" })?.status != .completed, "Download with fileCount=0 stays active until download_ack arrives")
            q.markDownloadAck(transferId: "dl-ooo", fileCount: 1, totalBytes: 256, ok: true, error: nil)
            expect(q.jobs.first(where: { $0.id == "dl-ooo" })?.status == .completed, "Late download_ack completes job when completedFiles >= fileCount")

            q.enqueue(FileTransferJob(id: "up-1", direction: .upload, title: "video.mp4", fileCount: 1, totalBytes: 2000, status: .running))
            q.markCanceled(transferId: "up-1")
            q.updateProgress(transferId: "up-1", transferredBytes: 1500)
            expect(q.jobs.first(where: { $0.id == "up-1" })?.status == .canceled, "Canceled terminal job ignores late progress")

            q.enqueue(FileTransferJob(id: "up-live", direction: .upload, title: "live.zip", fileCount: 1, totalBytes: 500, status: .running))
            q.clearCompleted()
            expect(q.jobs.count == 1 && q.jobs[0].id == "up-live", "clearCompleted retains active jobs and purges terminal ones")

            // SessionBackgroundPolicy for .files mode
            expect(!SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false, shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false, filesMode: true, fsChannelPresent: true, fsChannelOpen: false, filesChannelPresent: true, filesChannelOpen: true), "files mode requires open fs channel")
            expect(!SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false, shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false, filesMode: true, fsChannelPresent: true, fsChannelOpen: true, filesChannelPresent: true, filesChannelOpen: false), "files mode requires open files channel")
            expect(SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false, shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false, filesMode: true, fsChannelPresent: true, fsChannelOpen: true, filesChannelPresent: true, filesChannelOpen: true), "files mode healthy when peer + ICE + fs + files channels open")
            expect(SignalErrorFormatter.format("File transfer is disabled on the remote device.").contains("文件传输"), "SignalErrorFormatter localizes file transfer disabled")

            // CR-v3 regression checks
            // 1. FileTransferSafety.isValidFileId strict 32-char hex
            expect(FileTransferSafety.isValidFileId("0123456789abcdef0123456789abcdef"), "isValidFileId accepts 32-char lower hex")
            expect(FileTransferSafety.isValidFileId("0123456789ABCDEF0123456789ABCDEF"), "isValidFileId accepts 32-char upper hex")
            expect(!FileTransferSafety.isValidFileId("../../../../etc/passwd0123456789"), "isValidFileId rejects 32-byte path traversal")
            expect(!FileTransferSafety.isValidFileId("0123456789abcdef/123456789abcdef"), "isValidFileId rejects slash")
            expect(!FileTransferSafety.isValidFileId("0123456789abcdefg123456789abcdef"), "isValidFileId rejects non-hex char")
            expect(!FileTransferSafety.isValidFileId("0123456789abcdef"), "isValidFileId rejects short id")

            // 2. FSListAssembler chunkCnt > 4096 DoS rejection
            var dosAssembler = FSListAssembler()
            let dosMsg = FSMessage(
                type: FSMessageType.list,
                requestId: "req-dos",
                entries: [FSEntry(name: "a", path: "/a")],
                chunkIdx: 0,
                chunkCnt: FSListAssembler.maxChunkCount + 1
            )
            expect(dosAssembler.add(dosMsg) == nil, "FSListAssembler rejects chunkCnt > 4096")
            let badIdxMsg = FSMessage(
                type: FSMessageType.list,
                requestId: "req-bad-idx",
                entries: [FSEntry(name: "a", path: "/a")],
                chunkIdx: 3,
                chunkCnt: 3
            )
            expect(dosAssembler.add(badIdxMsg) == nil, "FSListAssembler rejects out-of-range chunkIdx")

            // 3. FileTransferQueueState failAllActive & late download_ack(ok: false)
            var q3 = FileTransferQueueState()
            q3.enqueue(FileTransferJob(id: "dl-late", direction: .download, title: "docs", fileCount: 2, status: .queued))
            q3.markDownloadAck(transferId: "dl-late", fileCount: 2, totalBytes: 1000, ok: true, error: nil)
            expect(q3.jobs.first(where: { $0.id == "dl-late" })?.status == .running, "dl-late starts running after ok ack")
            q3.markDownloadAck(transferId: "dl-late", fileCount: 2, totalBytes: 1000, ok: false, error: "io_error")
            expect(q3.jobs.first(where: { $0.id == "dl-late" })?.status == .failed, "late download_ack(ok:false) fails running download")

            q3.enqueue(FileTransferJob(id: "up-1", direction: .upload, title: "a.bin", fileCount: 1, totalBytes: 100, status: .running))
            q3.enqueue(FileTransferJob(id: "dl-2", direction: .download, title: "b.bin", fileCount: 1, totalBytes: 200, status: .queued))
            q3.enqueue(FileTransferJob(id: "done-1", direction: .upload, title: "c.bin", fileCount: 1, totalBytes: 50, status: .completed))
            q3.failAllActive(error: FileManagerErrorText.channelClosed)
            expect(q3.jobs.first(where: { $0.id == "up-1" })?.status == .failed, "failAllActive fails running upload")
            expect(q3.jobs.first(where: { $0.id == "dl-2" })?.status == .failed, "failAllActive fails queued download")
            expect(q3.jobs.first(where: { $0.id == "done-1" })?.status == .completed, "failAllActive preserves completed jobs")

            // 4. Ctrl+Space encoding
            expect(TerminalInputHelper.encodeCtrlText(" ") == Data([0x00]), "Ctrl+Space encodes NUL 0x00")
            expect(TerminalInputHelper.encodeCtrlText("  ") == nil, "Ctrl+double-space rejected")

            // 5. AgentStreamReducer ptyReady on fatal vs transient error + addingRootPath preservation
            var agState = AgentStreamReducer.reduce(
                state: AgentSessionState(),
                message: AgentMessage(
                    type: AgentMessage.typeCatalog,
                    catalog: AgentCatalog(
                        agents: [AgentDescriptor(id: "claude", name: "Claude", available: true, supportsStream: true, supportsPty: true)],
                        allowedRoots: ["/work"],
                        defaultAgentId: "claude",
                        defaultCwd: "/work"
                    )
                )
            )
            agState = AgentStreamReducer.reduce(state: agState, message: AgentMessage(type: AgentMessage.typePtyReady, conversationId: "c-pty"))
            expect(agState.ptyReady, "PTY becomes ready")
            // Transient PTY backpressure error preserves ptyReady
            agState = AgentStreamReducer.reduce(state: agState, message: AgentMessage(type: AgentMessage.typeError, error: "busy", errorCode: "pty_input_backpressure"))
            expect(agState.ptyReady, "transient PTY error preserves ptyReady")
            // Fatal revocation error clears ptyReady
            agState = AgentStreamReducer.reduce(state: agState, message: AgentMessage(type: AgentMessage.typeError, error: "revoked", errorCode: "no_allowed_roots"))
            expect(!agState.ptyReady, "no_allowed_roots clears ptyReady")
            expect(agState.ptyError != nil, "no_allowed_roots sets ptyError")

            agState = AgentStreamReducer.beginAddRoot(state: agState, cwd: "/extra/new-repo", requestId: "req-add-1")
            // Unrelated concurrent catalog refresh without /extra/new-repo preserves addingRootPath
            agState = AgentStreamReducer.reduce(
                state: agState,
                message: AgentMessage(
                    type: AgentMessage.typeCatalog,
                    requestId: "req-other-catalog",
                    catalog: AgentCatalog(
                        agents: agState.agents,
                        allowedRoots: ["/work"],
                        defaultAgentId: "claude",
                        defaultCwd: "/work"
                    )
                )
            )
            expect(agState.addingRootPath == "/extra/new-repo", "unrelated catalog refresh preserves addingRootPath")
            // Unrelated list_dirs error preserves addingRootPath
            agState = AgentStreamReducer.reduce(state: agState, message: AgentMessage(type: AgentMessage.typeError, requestId: "req-dirs-9", error: "not found"))
            expect(agState.addingRootPath == "/extra/new-repo", "unrelated error preserves addingRootPath")
            // Matching add_root error clears addingRootPath
            agState = AgentStreamReducer.reduce(state: agState, message: AgentMessage(type: AgentMessage.typeError, requestId: "req-add-1", error: "denied"))
            expect(agState.addingRootPath == nil && agState.pendingAddRootRequestId == nil, "matching add_root error clears addingRootPath")

            agState = AgentStreamReducer.beginAddRoot(state: agState, cwd: "/extra/new-repo-2", requestId: "req-add-2")
            agState = AgentStreamReducer.reduce(
                state: agState,
                message: AgentMessage(
                    type: AgentMessage.typeCatalog,
                    requestId: "req-add-2",
                    catalog: AgentCatalog(
                        agents: agState.agents,
                        allowedRoots: ["/work", "/extra/new-repo-2"],
                        defaultAgentId: "claude",
                        defaultCwd: "/work"
                    )
                )
            )
            expect(agState.addingRootPath == nil && agState.selectedCwd == "/extra/new-repo-2", "catalog with authorized root clears addingRootPath and selects it")

            // 6. SignalErrorFormatter, TerminalErrorText, RemoteSessionPolicy new error localizations
            expect(SignalErrorFormatter.format("Remote shell terminal is disabled on this device.").contains("远程 Shell"), "SignalErrorFormatter localizes Go shell disabled")
            expect(SignalErrorFormatter.format("Remote shell terminal is not supported on this operating system.").contains("操作系统"), "SignalErrorFormatter localizes Go shell unsupported OS")
            expect(TerminalErrorText.localized(code: "terminal_unsupported", fallback: nil).contains("操作系统"), "TerminalErrorText localizes terminal_unsupported")
            expect(TerminalErrorText.localized(code: "policy_error", fallback: nil).contains("策略配置"), "TerminalErrorText localizes policy_error")
            expect(TerminalErrorText.localized(code: "terminal_not_active", fallback: nil).contains("尚未启动"), "TerminalErrorText localizes terminal_not_active")
            expect(RemoteSessionPolicy.localizedRemoteError(code: Wire.errorCodeFileTransfer, message: "File transfer is disabled on this device.").contains("文件传输"), "RemoteSessionPolicy localizes file_transfer_failed disabled")
            expect(RemoteSessionPolicy.localizedRemoteError(code: Wire.errorCodeFileTransfer, message: "permission_denied").contains("文件传输"), "RemoteSessionPolicy localizes file_transfer_failed permission_denied")
            expect(RemoteSessionPolicy.localizedRemoteError(code: Wire.errorCodeFileTransfer, message: "").contains("文件"), "RemoteSessionPolicy localizes empty file_transfer_failed")
        }

    }

    static func verifyUpdateErrorsAndTerminalPaste() throws {
        // 16. Guided update error classifier (all 9 categories, OS-locale tag preservation, resume hint, and CoreL10n)
        do {
            let customReleaseURL = URL(string: "https://github.com/Syngnat/deskpeer/releases/tag/v0.0.64")!

            // 1. Timeout (direct URLError, localized wrapped tag, and raw deadline)
            let gTimeoutDirect = UpdateErrorGuide.classify(error: URLError(.timedOut), hasRelease: false)
            expect(
                gTimeoutDirect.category == .timeout &&
                !gTimeoutDirect.canResume &&
                gTimeoutDirect.steps.count == 2 &&
                gTimeoutDirect.technicalDetail.contains("[NSURLErrorDomain:-1001]") &&
                gTimeoutDirect.manualDownloadURL == AppUpdateChecker.defaultReleasesURL,
                "UpdateErrorGuide classifies URLError.timedOut with domain:code tag and default releases URL"
            )
            let gTimeoutWrappedZh = UpdateErrorGuide.classify(
                error: AppUpdateError.network("无法连接更新服务器：请求超时。 [NSURLErrorDomain:-1001]"),
                hasRelease: true,
                releaseURL: customReleaseURL
            )
            expect(
                gTimeoutWrappedZh.category == .timeout &&
                gTimeoutWrappedZh.canResume &&
                gTimeoutWrappedZh.manualDownloadURL == customReleaseURL &&
                gTimeoutWrappedZh.steps[0].contains("断点续传"),
                "UpdateErrorGuide classifies wrapped localized timeout tag and preserves releaseURL + resume step"
            )
            expect(
                UpdateErrorGuide.classify(rawMessage: "Get https://github.com: context deadline exceeded").category == .timeout,
                "UpdateErrorGuide classifies context deadline exceeded as timeout"
            )

            // 2. Offline
            expect(UpdateErrorGuide.classify(error: URLError(.notConnectedToInternet)).category == .offline, "UpdateErrorGuide classifies notConnectedToInternet as offline")
            expect(UpdateErrorGuide.classify(error: URLError(.dataNotAllowed)).category == .offline, "UpdateErrorGuide classifies dataNotAllowed as offline")
            expect(UpdateErrorGuide.classify(rawMessage: "The Internet connection appears to be offline.").category == .offline, "UpdateErrorGuide classifies offline string")

            // 3. DNS
            expect(UpdateErrorGuide.classify(error: URLError(.cannotFindHost)).category == .dns, "UpdateErrorGuide classifies cannotFindHost as dns")
            expect(UpdateErrorGuide.classify(error: URLError(.dnsLookupFailed)).category == .dns, "UpdateErrorGuide classifies dnsLookupFailed as dns")
            expect(UpdateErrorGuide.classify(rawMessage: "lookup api.github.com: no such host").category == .dns, "UpdateErrorGuide classifies no such host as dns")

            // 4. TLS / Certificate
            expect(UpdateErrorGuide.classify(error: URLError(.serverCertificateUntrusted)).category == .tlsCertificate, "UpdateErrorGuide classifies serverCertificateUntrusted as tlsCertificate")
            expect(UpdateErrorGuide.classify(error: URLError(.secureConnectionFailed)).category == .tlsCertificate, "UpdateErrorGuide classifies secureConnectionFailed as tlsCertificate")
            expect(UpdateErrorGuide.classify(rawMessage: "x509: certificate signed by unknown authority").category == .tlsCertificate, "UpdateErrorGuide classifies x509 certificate error")

            // 5. Connection reset / interrupted
            let gReset = UpdateErrorGuide.classify(error: URLError(.networkConnectionLost), hasRelease: true)
            expect(gReset.category == .connectionReset && gReset.canResume, "UpdateErrorGuide classifies networkConnectionLost with hasRelease as resumable connectionReset")
            let gInterrupted = UpdateErrorGuide.classify(rawMessage: CoreL10n.t("下载已中断，点击可断点续传。"), hasRelease: true)
            expect(gInterrupted.category == .connectionReset && gInterrupted.canResume, "UpdateErrorGuide classifies interrupted download notice as resumable connectionReset")
            let gCheckReset = UpdateErrorGuide.classify(rawMessage: "connection reset by peer", hasRelease: false)
            expect(gCheckReset.category == .connectionReset && !gCheckReset.canResume, "UpdateErrorGuide classifies check connection reset without resume")

            // 6. HTTP 403 / 429 / 5xx & badServerResponse
            for msg in ["检查更新失败（HTTP 403）。", "检查更新失败（HTTP 429）。", "下载安装包失败（HTTP 502）。", "HTTP 503 Service Unavailable"] {
                expect(UpdateErrorGuide.classify(rawMessage: msg).category == .httpRateLimitOrServer, "UpdateErrorGuide classifies \(msg) as httpRateLimitOrServer")
            }
            expect(UpdateErrorGuide.classify(error: URLError(.badServerResponse)).category == .httpRateLimitOrServer, "UpdateErrorGuide classifies badServerResponse as httpRateLimitOrServer")

            // 7. Integrity / checksum (takes precedence over HTTP 206 Range)
            expect(UpdateErrorGuide.classify(error: AppUpdateError.checksumMismatch).category == .integrity, "UpdateErrorGuide classifies checksumMismatch as integrity")
            expect(UpdateErrorGuide.classify(error: AppUpdateError.noRelease).category == .integrity, "UpdateErrorGuide classifies noRelease as integrity")
            expect(UpdateErrorGuide.classify(rawMessage: CoreL10n.t("下载安装包失败（HTTP 206 Range 校验失败）。")).category == .integrity, "UpdateErrorGuide classifies HTTP 206 Range failure as integrity")
            expect(UpdateErrorGuide.classify(rawMessage: "SHA-256 checksum mismatch").category == .integrity, "UpdateErrorGuide classifies SHA-256 mismatch as integrity")

            // 8. Disk space / permission
            let outOfSpace = NSError(domain: NSCocoaErrorDomain, code: NSFileWriteOutOfSpaceError, userInfo: nil)
            expect(UpdateErrorGuide.classify(error: outOfSpace).category == .diskSpaceOrPermission, "UpdateErrorGuide classifies NSFileWriteOutOfSpaceError as diskSpaceOrPermission")
            let posixNoSpace = NSError(domain: NSPOSIXErrorDomain, code: 28, userInfo: nil)
            expect(UpdateErrorGuide.classify(error: posixNoSpace).category == .diskSpaceOrPermission, "UpdateErrorGuide classifies POSIX ENOSPC as diskSpaceOrPermission")
            expect(UpdateErrorGuide.classify(rawMessage: "准备下载目录失败：No space left on device [NSPOSIXErrorDomain:28]").category == .diskSpaceOrPermission, "UpdateErrorGuide classifies wrapped ENOSPC tag as diskSpaceOrPermission")

            // 9. Fallback / unknown + localization hook
            let gUnknownCheck = UpdateErrorGuide.classify(rawMessage: "unexpected glitch", hasRelease: false)
            let gUnknownDl = UpdateErrorGuide.classify(rawMessage: "unexpected glitch", hasRelease: true)
            expect(
                gUnknownCheck.category == .unknown &&
                gUnknownCheck.title == "检查更新失败" &&
                gUnknownDl.title == "下载更新安装包失败" &&
                gUnknownCheck.technicalDetail == "unexpected glitch" &&
                gUnknownCheck.steps.count == 2,
                "UpdateErrorGuide classifies fallback unknown errors with phase-appropriate title and raw detail"
            )

            CoreL10n.install { key in
                key == "连接 GitHub 超时" ? "Connection to GitHub timed out" : key
            }
            let translatedGuide = UpdateErrorGuide.classify(error: URLError(.timedOut))
            CoreL10n.reset()
            expect(translatedGuide.title == "Connection to GitHub timed out", "UpdateErrorGuide routes titles through CoreL10n")
        }

        // 17. Uncapped custom TURN node maxKbps parity with Go client.DefaultUncappedCustomTURNMaxKbps
        do {
            let uncappedCustom = TurnNodeInfo(host: "203.0.113.10", label: "Custom Unlimited", urls: ["turn:203.0.113.10:3478?transport=udp"], maxKbps: 0, custom: true)
            let cappedCustom = TurnNodeInfo(host: "203.0.113.11", label: "Custom 20M", urls: ["turn:203.0.113.11:3478?transport=udp"], maxKbps: 20_000, custom: true)
            let official3M = TurnNodeInfo(host: "43.139.148.5", label: "Official 4M", urls: ["turn:43.139.148.5:3478?transport=udp"], maxKbps: 3_200, custom: false)
            let officialLegacy = TurnNodeInfo(host: "43.139.148.6", label: "Official Legacy", urls: ["turn:43.139.148.6:3478?transport=udp"], maxKbps: 0, custom: false)

            let mixedCreds = IceCredentials(urls: [], turnNodes: [uncappedCustom, cappedCustom, official3M, officialLegacy])
            expect(TurnNodeSelector.defaultUncappedCustomTURNMaxKbps == 100_000, "defaultUncappedCustomTURNMaxKbps is 100_000")
            expect(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "203.0.113.10") == 100_000, "Uncapped custom TURN resolves to 100_000 kbps")
            expect(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "203.0.113.11") == 20_000, "Explicitly capped custom TURN preserves 20_000 kbps")
            expect(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "43.139.148.5") == 3_200, "Official TURN preserves 3_200 kbps")
            expect(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "43.139.148.6") == 0, "Legacy official TURN with maxKbps=0 returns 0")

            let customOnlyCreds = IceCredentials(urls: [], turnNodes: [uncappedCustom])
            expect(TurnNodeSelector.nodeMaxKbps(in: customOnlyCreds, host: "") == 100_000, "Empty host with uncapped custom node resolves to 100_000 kbps")
            let mergedCreds = IceCredentials(urls: [], turnNodes: [uncappedCustom, official3M])
            expect(TurnNodeSelector.nodeMaxKbps(in: mergedCreds, host: "") == 3_200, "Empty host across uncapped custom + 3.2M official uses conservative minimum 3_200")
            expect(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "") == 0, "Empty host returns 0 when any non-custom node lacks a cap")
        }

        // 18. Multi-line terminal command & paste CR normalization
        do {
            let threeLines = "cmd1\ncmd2\r\ncmd3\r\n"
            expect(TerminalInputHelper.formatCommandInput(threeLines) == "cmd1\rcmd2\rcmd3\r", "formatCommandInput normalizes CRLF/LF and strips duplicate trailing CR")
            expect(TerminalInputHelper.formatCommandInput("cmd1\ncmd2\ncmd3") == "cmd1\rcmd2\rcmd3\r", "formatCommandInput preserves 3 lines as CR-separated commands")
            expect(TerminalInputHelper.formatCommandInput("cmd1\r\ncmd2") == "cmd1\rcmd2\r", "formatCommandInput normalizes pure CRLF without bare LF/CR")
            expect(TerminalInputHelper.formatCommandInput("") == "\r", "formatCommandInput on empty string returns CR")
            expect(TerminalInputHelper.formatPasteInput("a\r\nb\nc") == "a\rb\rc", "formatPasteInput normalizes CRLF and LF to CR")
            expect(TerminalInputHelper.formatPasteInput("a\r\nb") == "a\rb", "formatPasteInput normalizes pure CRLF to CR")
        }

    }

    static func verifyMobileMediaCRFixes() throws {
        // 19. Mobile Media CR Fixes (P0-8 auto codec, P0-9 VT recovery, P0-10 Metal zoom, P1-15 touch/scroll, P2 color & pointer dedup)
        do {
            // P0-8: Auto mode trusts host-selected VP9 without forcing AV1 or emitting fallback warning
            let autoDecision = VideoCodecNegotiation.resolveAutoVideoStatusDecision(
                reported: .vp9,
                negotiated: [.av1, .vp9, .vp8]
            )
            expect(autoDecision?.activateCodec == .vp9, "Auto video.status activates host-selected VP9")
            expect(autoDecision?.preserveAutoPreference == true, "Auto video.status preserves AUTO preference")
            expect(autoDecision?.emitFallbackWarning == false, "Auto video.status emits no false fallback warning")
            expect(autoDecision?.sendCodecOverride == nil, "Auto video.status sends no codec override")
            expect(VideoCodecNegotiation.resolveAutoVideoStatusDecision(reported: .auto, negotiated: [.av1, .vp9]) == nil, "Non-RTP auto status yields nil")

            // P0-9: VideoToolbox -17694 / -8969 delta recovery & repeated keyframe threshold
            var resets = 0
            var kfFails = 0
            expect(
                VideoToolboxErrorPolicy.classify(
                    status: VideoToolboxErrorPolicy.videoDecoderReferenceMissingErr,
                    isKeyframe: false,
                    consecutiveResetFailures: &resets,
                    consecutiveKeyframeFailures: &kfFails
                ) == .requestKeyframe && resets == 0 && kfFails == 0,
                "VT -17694 on non-keyframe requests keyframe without permanent failure"
            )
            expect(
                VideoToolboxErrorPolicy.classify(
                    status: VideoToolboxErrorPolicy.codecBadDataErr,
                    isKeyframe: false,
                    consecutiveResetFailures: &resets,
                    consecutiveKeyframeFailures: &kfFails
                ) == .requestKeyframe && resets == 0 && kfFails == 0,
                "VT -8969 on non-keyframe requests keyframe without permanent failure"
            )
            expect(
                VideoToolboxErrorPolicy.classify(
                    status: VideoToolboxErrorPolicy.videoDecoderReferenceMissingErr,
                    isKeyframe: true,
                    consecutiveResetFailures: &resets,
                    consecutiveKeyframeFailures: &kfFails
                ) == .resetSessionAndRequestKeyframe && kfFails == 1,
                "First VT keyframe failure resets session and requests keyframe"
            )
            expect(
                VideoToolboxErrorPolicy.classify(
                    status: VideoToolboxErrorPolicy.codecBadDataErr,
                    isKeyframe: true,
                    consecutiveResetFailures: &resets,
                    consecutiveKeyframeFailures: &kfFails
                ) == .resetSessionAndRequestKeyframe && kfFails == 2,
                "Second VT keyframe failure resets session and requests keyframe"
            )
            expect(
                VideoToolboxErrorPolicy.classify(
                    status: VideoToolboxErrorPolicy.codecBadDataErr,
                    isKeyframe: true,
                    consecutiveResetFailures: &resets,
                    consecutiveKeyframeFailures: &kfFails
                ) == .permanentFailure && kfFails == 3,
                "Third consecutive VT keyframe failure trips permanent software fallback"
            )

            // P0-10: Metal native-resolution zoom layout caps drawable dimension to <= 4096px
            let layout1x = TouchGestureMath.zoomedMetalRendererLayout(
                viewWidth: 390, viewHeight: 844, zoomScale: 1.0, panX: 0, panY: 0, screenScale: 3.0
            )
            expect(layout1x.originX == 0 && layout1x.originY == 0 && layout1x.width == 390 && layout1x.height == 844 && layout1x.contentScaleFactor == 3.0, "1x Metal layout matches container at full @3x scale")
            let layout4x = TouchGestureMath.zoomedMetalRendererLayout(
                viewWidth: 390, viewHeight: 844, zoomScale: 4.0, panX: 0, panY: 0, screenScale: 3.0
            )
            expect(abs(layout4x.width - 1560) < 0.01 && abs(layout4x.height - 3376) < 0.01, "4x Metal layout scales frame to 4x container")
            expect(layout4x.height * layout4x.contentScaleFactor <= 4096.5 && layout4x.contentScaleFactor >= 1.0, "4x Metal layout caps drawable size safely within 4096px")

            // P1-15: Two-finger scroll step = 9pt, pinch/scroll intent disambiguation, uniform split-deck delta
            expect(TouchGestureMath.twoFingerScrollStepPt == 9.0, "iOS two-finger scroll step is 9pt")
            expect(TouchGestureMath.classifyTwoFingerIntent(centroidDistPt: 16, spanDeltaPt: 2) == .scroll, "Two-finger parallel drag classifies as scroll")
            expect(TouchGestureMath.classifyTwoFingerIntent(centroidDistPt: 4, spanDeltaPt: 22) == .zoom, "Two-finger pinch classifies as zoom")
            expect(TouchGestureMath.classifyTwoFingerIntent(centroidDistPt: 5, spanDeltaPt: 5) == .undecided, "Small two-finger motion stays undecided")
            let (sdx, sdy) = TouchGestureMath.splitDeckNormalizedDelta(dxPt: 20, dyPt: 20, padWidthPt: 390, padHeightPt: 146, sensitivity: 1.0)
            expect(abs(sdx - sdy) < 1e-9, "Split deck applies uniform X/Y normalization scale without vertical skew")

            // P2: VP9 color metadata parsing (BT.709 limited vs BT.601 full-range)
            // Construct minimal VP9 profile 0 keyframe (1920x1080): BT.709 (colorSpace=2), limited range (0)
            let vp9LimitedBytes: [UInt8] = [
                0x82,             // marker=2, profile=0, show_existing=0, keyframe=0, show=1, error_resilient=0
                0x49, 0x83, 0x42, // sync code
                0x40,             // color_space=2 (010), color_range=0 (0), width_minus_1 high 4 bits = 0000
                0x77, 0xF0,       // width_minus_1 = 1919 (0x077F), height_minus_1 high 4 bits = 0000
                0x43, 0x70,       // height_minus_1 = 1079 (0x0437), trailing bits
                0x00,
            ]
            let parsedVp9 = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9LimitedBytes))
            expect(parsedVp9?.width == 1920 && parsedVp9?.height == 1080, "VP9 parser extracts 1920x1080")
            expect(parsedVp9?.colourPrimaries == 1 && parsedVp9?.transferCharacteristics == 1 && parsedVp9?.matrixCoefficients == 1 && parsedVp9?.fullRange == false, "VP9 parser preserves BT.709 limited range metadata")

            // BT.601 (colorSpace=1), full range (1)
            let vp9FullBytes: [UInt8] = [
                0x82,
                0x49, 0x83, 0x42,
                0x30,             // color_space=1 (001), color_range=1 (1), width high 4 bits = 0000
                0x77, 0xF0,
                0x43, 0x70,
                0x00,
            ]
            let parsedVp9Full = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9FullBytes))
            expect(parsedVp9Full?.colourPrimaries == 6 && parsedVp9Full?.matrixCoefficients == 6 && parsedVp9Full?.fullRange == true, "VP9 parser preserves BT.601 full range metadata")

            // P2: Pointer move pixel deduplication
            var dedup = PointerMoveDeduplicator()
            expect(dedup.shouldSend(x: 0.5, y: 0.5, remoteWidth: 1920, remoteHeight: 1080), "First pointer move sends")
            expect(!dedup.shouldSend(x: 0.5001, y: 0.5001, remoteWidth: 1920, remoteHeight: 1080), "Same-pixel sub-pixel jitter is deduplicated")
            expect(dedup.shouldSend(x: 0.501, y: 0.5, remoteWidth: 1920, remoteHeight: 1080), "Distinct remote pixel sends")
            dedup.reset()
            expect(dedup.shouldSend(x: 0.501, y: 0.5, remoteWidth: 1920, remoteHeight: 1080), "Reset allows resending same pixel")

            // Round 2 P0-3: VideoToolboxLifecycleGate & configureSession retry policy
            var vtGate = VideoToolboxLifecycleGate()
            expect(vtGate.preDecode(isKeyframe: false) == .proceed, "Foreground gate proceeds normally")
            expect(vtGate.setBackgrounded(true) == true, "Entering background requests VT session teardown once")
            expect(vtGate.setBackgrounded(true) == false, "Repeated background notification is idempotent")
            expect(vtGate.preDecode(isKeyframe: true) == .dropWhileBackgrounded, "Background gate drops keyframes without calling VT")
            expect(vtGate.preDecode(isKeyframe: false) == .dropWhileBackgrounded, "Background gate drops delta frames without calling VT")
            expect(vtGate.setBackgrounded(false) == false, "Returning to foreground arms needsKeyframeAfterResume")
            expect(vtGate.needsKeyframeAfterResume, "needsKeyframeAfterResume is armed on foreground resume")
            expect(vtGate.preDecode(isKeyframe: false) == .requestKeyframeAfterResume, "Delta frame after resume requests keyframe")
            expect(vtGate.preDecode(isKeyframe: true) == .proceed && !vtGate.needsKeyframeAfterResume, "Keyframe after resume clears flag and proceeds")

            var cfgResets = 0
            var cfgKf = 0
            expect(
                VideoToolboxErrorPolicy.classifyConfigureFailure(
                    status: VideoToolboxErrorPolicy.invalidSessionErr,
                    consecutiveResetFailures: &cfgResets,
                    consecutiveKeyframeFailures: &cfgKf
                ) == .resetSessionAndRequestKeyframe,
                "First configureSession failure retries cleanly instead of instant permanent failure"
            )
            expect(
                VideoToolboxErrorPolicy.classifyConfigureFailure(
                    status: VideoToolboxErrorPolicy.invalidSessionErr,
                    consecutiveResetFailures: &cfgResets,
                    consecutiveKeyframeFailures: &cfgKf
                ) == .resetSessionAndRequestKeyframe,
                "Second configureSession failure retries cleanly"
            )
            expect(
                VideoToolboxErrorPolicy.classifyConfigureFailure(
                    status: VideoToolboxErrorPolicy.invalidSessionErr,
                    consecutiveResetFailures: &cfgResets,
                    consecutiveKeyframeFailures: &cfgKf
                ) == .permanentFailure,
                "Third consecutive configureSession failure trips permanent software fallback"
            )

            // Round 2 P1-1: Metal UV-crop math matches RemoteViewport.mapZoomedLocalToRemote pixel-for-pixel
            let crop1x = TouchGestureMath.computeMetalViewportCrop(
                viewWidth: 390, viewHeight: 844, frameWidth: 1920, frameHeight: 1080,
                zoomScale: 1.0, panX: 0, panY: 0
            )
            expect(crop1x != nil && abs(crop1x!.u0) < 1e-6 && abs(crop1x!.u1 - 1.0) < 1e-6, "1x Metal UV crop covers full width")
            let crop2x = TouchGestureMath.computeMetalViewportCrop(
                viewWidth: 390, viewHeight: 844, frameWidth: 1920, frameHeight: 1080,
                zoomScale: 2.0, panX: 0, panY: 0
            )
            expect(crop2x != nil && abs(crop2x!.u0 - 0.25) < 1e-4 && abs(crop2x!.u1 - 0.75) < 1e-4, "2x centered Metal UV crop samples [0.25..0.75]")
            let cropZP = TouchGestureMath.computeMetalViewportCrop(
                viewWidth: 390, viewHeight: 844, frameWidth: 1920, frameHeight: 1080,
                zoomScale: 3.0, panX: -80, panY: 40
            )!
            let mappedCenter = RemoteViewport.mapZoomedLocalToRemote(
                localX: 195, localY: 422, viewWidth: 390, viewHeight: 844,
                remoteWidth: 1920, remoteHeight: 1080, zoomScale: 3.0, panX: -80, panY: 40
            )!
            let tX = (0.0 - cropZP.ndcLeft) / (cropZP.ndcRight - cropZP.ndcLeft)
            let tY = (cropZP.ndcTop - 0.0) / (cropZP.ndcTop - cropZP.ndcBottom)
            let uCenter = cropZP.u0 + tX * (cropZP.u1 - cropZP.u0)
            let vCenter = cropZP.v0 + tY * (cropZP.v1 - cropZP.v0)
            expect(abs(uCenter - mappedCenter.x) < 1e-5 && abs(vCenter - mappedCenter.y) < 1e-5, "Metal UV crop aligns pixel-for-pixel with RemoteViewport touch mapping")

            // Round 2 P1-2: ZeroPlayoutDelay field trial exact parameter syntax
            expect(
                VideoCodecNegotiation.zeroPlayoutDelayFieldTrialKey == "WebRTC-ZeroPlayoutDelay" &&
                    VideoCodecNegotiation.zeroPlayoutDelayFieldTrialValue == "min_pacing:0ms,max_decode_queue_size:4",
                "iOS ZeroPlayoutDelay field trial uses min_pacing:0ms,max_decode_queue_size:4"
            )

            // Round 2 P2-3: VP9 CS_SMPTE_170 (3) and CS_BT_2020 (5) color space mapping
            let vp9Smpte170: [UInt8] = [0x82, 0x49, 0x83, 0x42, 0x60, 0x77, 0xF0, 0x43, 0x70, 0x00]
            let parsedSmpte = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9Smpte170))
            expect(parsedSmpte?.colourPrimaries == 6 && parsedSmpte?.transferCharacteristics == 6 && parsedSmpte?.matrixCoefficients == 6, "VP9 CS_SMPTE_170 maps to BT.601 (6,6,6)")
            let vp9Bt2020: [UInt8] = [0x82, 0x49, 0x83, 0x42, 0xA0, 0x77, 0xF0, 0x43, 0x70, 0x00]
            let parsed2020 = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9Bt2020))
            expect(parsed2020?.colourPrimaries == 9 && parsed2020?.transferCharacteristics == 14 && parsed2020?.matrixCoefficients == 9, "VP9 CS_BT_2020 maps to BT.2020 (9,14,9)")

            // Round 2 P2-4: Zoomed virtual-cursor edge auto-pan
            expect(
                TouchGestureMath.autoPanForZoomedCursor(
                    normalizedX: 0.95, normalizedY: 0.5, viewWidth: 390, viewHeight: 844,
                    remoteWidth: 1920, remoteHeight: 1080, zoomScale: 1.0, panX: 0, panY: 0
                ) == nil,
                "1x viewport does not edge auto-pan"
            )
            let edgePan = TouchGestureMath.autoPanForZoomedCursor(
                normalizedX: 0.95, normalizedY: 0.5, viewWidth: 390, viewHeight: 844,
                remoteWidth: 1920, remoteHeight: 1080, zoomScale: 2.0, panX: 0, panY: 0
            )
            expect(edgePan != nil && edgePan!.0 < 0.0, "2x zoomed cursor near right edge pans viewport negatively")

            // v0.0.72: HEVC/H264 negotiation & video_caps omitempty tolerance
            let allCodecs: [VideoCodec] = [.vp8, .vp9, .h264, .av1, .hevc]
            expect(VideoCodecNegotiation.negotiationOrder(local: allCodecs, remote: allCodecs) == [.hevc, .av1, .h264, .vp9, .vp8], "negotiationOrder prioritizes hevc->av1->h264->vp9->vp8")
            expect(VideoCodec.fromWire("h265") == .hevc && VideoCodec.fromWire("avc") == .h264, "fromWire aliases h265/avc")
            expect(VideoCodec.fromRtpName("video/H265") == .hevc && VideoCodec.fromRtpName("video/H264") == .h264, "fromRtpName maps H265/H264")
            let legacyReqCaps = try Wire.decoder.decode(SessionRequestPayload.self, from: Data(#"{"mode":"trusted","video_codecs":["vp9"]}"#.utf8))
            expect(legacyReqCaps.videoCaps == nil, "SessionRequestPayload tolerates omitted video_caps")
            let richAcceptCaps = try Wire.decoder.decode(SessionAcceptPayload.self, from: Data(#"{"accepted":true,"video_codecs":["hevc","av1"],"video_caps":{"hevc_444":true}}"#.utf8))
            expect(richAcceptCaps.videoCaps?.hevc444 == true && richAcceptCaps.videoCaps?.h264High == false, "SessionAcceptPayload decodes partial video_caps with omitempty bool defaults")
        }

    }
}
