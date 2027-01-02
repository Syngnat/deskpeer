import CryptoKit
import Darwin
import DeskPeerCore
import Foundation

extension DeskPeerCoreVerify {
    static func verifyAgentAttachments() throws {
        let ackMsg = AgentMessage(
            type: AgentMessage.typeUploadAck,
            uploadId: "up-1",
            attachment: AgentAttachment(
                id: "up-1",
                name: "bug.png",
                mimeType: "image/png",
                size: 2048,
                isImage: true,
                relPath: ".deskpeer-attachments/up-1_bug.png"
            )
        )
        let encoded = try Wire.encoder.encode(ackMsg)
        let decoded = try Wire.decoder.decode(AgentMessage.self, from: encoded)
        expect(decoded == ackMsg, "AgentMessage upload_ack round-trips cleanly")

        var st = AgentSessionState(
            catalogLoaded: true,
            agents: [AgentDescriptor(id: "codex", name: "Codex", available: true, supportsStream: true, supportsPty: true, modes: ["approve-for-me"], defaultMode: "approve-for-me")],
            allowedRoots: ["/work/repo"],
            selectedAgentId: "codex",
            selectedCwd: "/work/repo",
            selectedMode: "approve-for-me"
        )
        st = AgentStreamReducer.beginAttachmentUpload(
            state: st,
            item: AgentAttachmentItem(id: "up-1", name: "bug.png", mimeType: "image/png", size: 2048, isImage: true, uploading: true, progress: 0)
        )
        expect(st.hasUploadingAttachments && !st.canSendPrompt, "Uploading attachment blocks send")
        st = AgentStreamReducer.reduce(state: st, message: ackMsg)
        expect(!st.hasUploadingAttachments && st.hasReadyAttachments && st.canSendPrompt, "upload_ack marks attachment ready")
        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "run-1", prompt: "", attachments: st.pendingAttachments)
        expect(st.pendingAttachments.isEmpty && st.messages.first?.attachments.count == 1, "Attachment-only prompt transfers pending attachments to user message")
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindError, text: "agent exited with code 2")
            )
        )
        expect(st.errorBanner == nil && st.messages.last?.error == "agent exited with code 2", "Run-scoped CLI error does not duplicate into top errorBanner")
        expect(AgentModeLabel.localized(for: AgentPermissionMode.ask) == "请求批准", "AgentModeLabel translates ask")
        expect(AgentModeLabel.localizedDescription(for: AgentPermissionMode.ask) == "编辑外部文件和使用互联网时始终询问", "AgentModeLabel ask subtitle matches")
        expect(AgentModeLabel.localized(for: "full-auto") == "帮我批准", "AgentModeLabel translates full-auto to approve-for-me")
        expect(AgentModeLabel.localized(for: "dontAsk") == "帮我批准", "AgentModeLabel translates dontAsk to approve-for-me")
        expect(AgentModeLabel.localizedDescription(for: AgentPermissionMode.approveForMe) == "仅对检测到的风险操作请求批准", "AgentModeLabel approve-for-me subtitle matches")
        expect(AgentModeLabel.localized(for: AgentPermissionMode.fullAccess) == "完全访问权限", "AgentModeLabel translates full-access")
        expect(AgentModeLabel.localizedDescription(for: AgentPermissionMode.fullAccess) == "可不受限制地访问互联网和你电脑上的任何文件", "AgentModeLabel full-access subtitle matches")
        expect(AgentModeLabel.localized(for: "auto_edit") == "请求批准", "AgentModeLabel maps legacy auto_edit")
        expect(AgentPermissionMode.resolveWireValue(tier: AgentPermissionMode.fullAccess, advertisedModes: ["ask", "approve-for-me", "full-access"]) == "full-access", "Modern host receives canonical full-access")
        expect(AgentPermissionMode.resolveWireValue(tier: AgentPermissionMode.fullAccess, advertisedModes: ["workspace-write", "read-only", "approve-for-me"]) == "approve-for-me", "Legacy codex host maps full-access to closest supported mode")
        expect(AgentPermissionMode.resolveWireValue(tier: AgentPermissionMode.ask, advertisedModes: ["acceptEdits", "plan", "dontAsk", "default"]) == "acceptEdits", "Legacy claude host maps ask to acceptEdits")
        st = AgentStreamReducer.beginAttachmentUpload(
            state: st,
            item: AgentAttachmentItem(id: "up-keep", name: "keep.txt", ready: true)
        )
        st = AgentStreamReducer.appendUserPrompt(
            state: st,
            runId: "run-retry",
            prompt: "retry",
            attachments: [],
            clearPendingAttachments: false
        )
        expect(st.pendingAttachments.contains(where: { $0.id == "up-keep" }), "Retry with clearPendingAttachments=false preserves composer attachments")
        expect(AgentAttachmentHelper.sanitizeFileName("../a:b?.png") == "a_b_.png", "AgentAttachmentHelper sanitizes filename")
        for code in ["attachment_too_large", "attachment_limit", "attachment_not_found", "upload_failed", "upload_not_found", "upload_exists"] {
            expect(AgentErrorText.localized(code: code, fallback: "RAW") != "RAW", "Attachment error code \(code) localized")
        }

        // Pocket Local AI Cockpit tests
        let minDiff = try Wire.decoder.decode(AgentGitDiff.self, from: Data("{}".utf8))
        expect(!minDiff.isGitRepo && minDiff.files.isEmpty, "AgentGitDiff omitempty safe defaults")
        let reqEsc = SessionRequestPayload(mode: Wire.modeTrusted, sessionKind: Wire.sessionKindShell, capabilities: [Wire.capabilityShell], initialCwd: "/work/repo")
        let reqEscDecoded = try Wire.decoder.decode(SessionRequestPayload.self, from: try Wire.encoder.encode(reqEsc))
        expect(reqEscDecoded.initialCwd == "/work/repo", "SessionRequestPayload initial_cwd roundtrip")
        let termOpenEsc = TerminalMessage(type: TerminalMessage.typeOpen, cols: 80, rows: 24, cwd: "/work/repo")
        let termEscDecoded = try Wire.decoder.decode(TerminalMessage.self, from: try Wire.encoder.encode(termOpenEsc))
        expect(termEscDecoded.cwd == "/work/repo", "TerminalMessage cwd roundtrip")

        var cockpitSt = AgentSessionState(
            catalogLoaded: true,
            agents: [
                AgentDescriptor(id: "codex", name: "Codex", available: true, supportsStream: true),
                AgentDescriptor(id: "claude", name: "Claude", available: true, supportsStream: true),
            ],
            allowedRoots: ["/work/repo"],
            selectedAgentId: "codex",
            selectedCwd: "/work/repo",
            supportsSnapshot: true,
            supportsTasks: true
        )
        cockpitSt = AgentStreamReducer.appendUserPrompt(state: cockpitSt, runId: "r1", prompt: "Fix")
        cockpitSt.activeTaskId = "t1"
        let apReq = AgentApprovalRequest(
            id: "ap-1",
            action: "bash",
            toolName: "run_command",
            title: "Run rm",
            risk: AgentCockpitPolicy.riskHigh,
            options: [
                AgentApprovalOption(id: "opt-1", label: "Yes, run command", decision: AgentCockpitPolicy.approvalAllowOnce),
                AgentApprovalOption(id: "opt-3", label: "Yes, always allow", decision: AgentCockpitPolicy.approvalAllowAlways)
            ]
        )
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindApprovalRequest, seq: 1, approval: apReq),
                taskId: "t1"
            )
        )
        expect(cockpitSt.pendingApproval?.id == "ap-1" && cockpitSt.pendingApproval?.options.count == 2 && cockpitSt.lastSeq == 1, "Cockpit approval_request sets pendingApproval with options and seq")

        let qReq = AgentQuestionRequest(
            id: "q-1",
            title: "Confirm target",
            questions: [
                AgentQuestionItem(
                    id: "env",
                    header: "Target",
                    question: "Which env?",
                    allowOther: true,
                    options: [AgentQuestionChoice(id: "staging", label: "Staging", recommended: true)]
                )
            ]
        )
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindQuestionRequest, seq: 2, question: qReq),
                taskId: "t1"
            )
        )
        expect(cockpitSt.pendingQuestion?.id == "q-1" && cockpitSt.messages.last?.question?.questions.count == 1, "Cockpit question_request sets pendingQuestion")
        var qResolved = qReq
        qResolved.status = AgentCockpitPolicy.questionStatusSubmitted
        qResolved.answers = [AgentQuestionAnswerItem(questionId: "env", selected: ["staging"])]
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindQuestionResolved, seq: 3, question: qResolved),
                taskId: "t1"
            )
        )
        expect(cockpitSt.pendingQuestion == nil && cockpitSt.messages.last?.question?.status == AgentCockpitPolicy.questionStatusSubmitted, "Cockpit question_resolved clears pendingQuestion and stores submitted status")
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, seq: 2, checkpointId: "cp-1", changedFiles: 1, artifacts: [AgentArtifact(id: "a1", name: "out.png", isImage: true)], escalateHint: AgentEscalateHint(target: "files", cwd: "/work/repo")),
                taskId: "t1"
            )
        )
        expect(cockpitSt.messages.last?.checkpointId == "cp-1" && cockpitSt.messages.last?.escalateHint?.target == "files", "Cockpit turn_done captures checkpoint and escalate_hint")
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeHandoffResult,
                runId: "r2",
                agentId: "claude",
                cwd: "/work/repo",
                prompt: "Next",
                taskId: "t2",
                task: AgentTaskSummary(taskId: "t2", runId: "r2", agentId: "claude", cwd: "/work/repo", status: AgentCockpitPolicy.taskStatusRunning)
            )
        )
        expect(cockpitSt.selectedAgentId == "claude" && cockpitSt.activeTaskId == "t2" && cockpitSt.activeRunId == "r2", "Cockpit handoff_result switches active agent and task")
        expect(AgentSlashCommand.matching("/sc").map(\.rawValue) == ["/screenshot"], "AgentSlashCommand matches /screenshot")
        expect(AgentSlashCommand.activeAtQuery(in: "edit @Main") == "Main", "AgentSlashCommand extracts @ query")
        let parsedRefs = AgentFileLinkParser.extractReferences(from: "Check Sources/App.swift:18")
        expect(parsedRefs.first?.path == "Sources/App.swift" && parsedRefs.first?.line == 18, "AgentFileLinkParser extracts file:line")
        let explicitRef = AgentFileReference(path: "Sources/App.swift", line: 42)
        expect(explicitRef.displayLabel == "Sources/App.swift:42", "AgentFileReference public init")

        // Subsequent catalog refresh must preserve user-selected approvalPolicy
        cockpitSt.approvalPolicy = AgentCockpitPolicy.approvalPolicyStrict
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: cockpitSt.agents,
                    allowedRoots: ["/work/repo"],
                    defaultAgentId: "codex",
                    defaultCwd: "/work/repo",
                    defaultApprovalPolicy: AgentCockpitPolicy.approvalPolicySafeAuto
                )
            )
        )
        expect(cockpitSt.approvalPolicy == AgentCockpitPolicy.approvalPolicyStrict, "Catalog refresh preserves user approvalPolicy")
        let asm = AgentArtifactAssembler()
        let rawSnap = Data("png-bytes".utf8)
        asm.begin(artifactId: "s1", artifact: AgentArtifact(id: "s1", name: "s.png", isImage: true, kind: "snapshot", attachmentId: "att-s1"), attachment: AgentAttachment(id: "att-s1", name: "s.png", size: Int64(rawSnap.count), isImage: true))
        expect(asm.appendChunk(artifactId: "s1", encodedData: rawSnap.base64EncodedString()), "AgentArtifactAssembler appends chunk")
        if case .success(let dl) = asm.finish(artifactId: "s1", expectedSha256: nil) {
            expect(dl.data == rawSnap && dl.toAttachmentItem().ready, "AgentArtifactAssembler finishes snapshot and converts to attachment")
        } else {
            expect(false, "AgentArtifactAssembler finish failed")
        }
        for code in ["not_git_repo", "file_not_found", "checkpoint_not_found", "task_limit", "no_reviewer_available"] {
            expect(AgentErrorText.localized(code: code, fallback: "RAW") != "RAW", "Cockpit error code \(code) localized")
        }

        // Verify upgrade reducers (manage, git status, arena, worktrees, workspace context, session meta, markdown export)
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(type: AgentMessage.typeManageAgentResult, ok: true, message: "OK")
        )
        expect(!cockpitSt.manageBusy && cockpitSt.manageStatus == "OK", "Manage result updates status")
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeWorkspaceContextResult,
                workspaceContext: AgentWorkspaceContext(cwd: "/work/repo", isGitRepo: true, branch: "main", mcpServerNames: ["deskpeer"])
            )
        )
        expect(cockpitSt.workspaceContext?.mcpServerNames == ["deskpeer"], "Workspace context reducer stores MCP server names")
        expect(AgentTranscriptFormatter.markdown(from: cockpitSt).contains("# DeskPeer AI Agent Transcript"), "Markdown exporter emits transcript header")

        // Live progress helpers & cancelled turn status
        expect(
            AgentLiveProgressHelper.unwrapShellCommand(#""C:\Program Files\PowerShell\7\pwsh.exe" -Command 'git status'"#) == "git status",
            "AgentLiveProgressHelper unwraps Windows PowerShell command"
        )
        expect(AgentLiveProgressHelper.formatElapsed(seconds: 75) == "1m 15s", "AgentLiveProgressHelper formats elapsed duration")
        let dispTool = AgentLiveProgressHelper.displayTool(AgentToolItem(id: "c1", name: "commandExecution", summary: #"/bin/bash -lc 'ls -la'"#, status: .running))
        expect(dispTool.name == "Shell" && dispTool.summary == "ls -la", "AgentLiveProgressHelper formats Codex commandExecution")
        let liveMsg = AgentChatMessage(id: "m-live", role: .assistant, tools: [AgentToolItem(id: "c1", name: "commandExecution", summary: "git status", status: .running)], isStreaming: true, activePhase: "tool")
        expect(AgentLiveProgressHelper.liveActivityText(for: liveMsg).contains("git status"), "AgentLiveProgressHelper reports active command")

        // Agent Crew protocol models, slash parser, reducer restoration & virtual-clock two-tap apply
        expect(AgentCrewReducer.parseCrewSlashGoal("/crew Build feature") == "Build feature", "AgentCrewReducer parses /crew goal")
        let crewSnap = AgentCrewRunSummary(
            crewId: "crew-v1",
            objective: "Build feature",
            coordinatorId: "codex",
            cwd: "/work/repo",
            integrationPath: "/work/repo/.deskpeer-wt/crew-v1-int",
            mergeClean: true,
            status: AgentCrewPolicy.statusReadyToApply,
            tasks: [AgentCrewTask(taskId: "t1", title: "Step 1", status: AgentCrewPolicy.taskCompleted)]
        )
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(type: AgentMessage.typeCrewSnapshot, crew: crewSnap)
        )
        expect(cockpitSt.activeCrew?.crewId == "crew-v1" && AgentCrewReducer.isCrewReadyToApply(cockpitSt.activeCrew), "Crew snapshot sets active ready_to_apply crew")
        expect(!AgentCrewReducer.armOrConfirmTwoTapAction(AgentCrewPolicy.actionApplyIntegration, nowMs: 1_000, in: &cockpitSt), "First tap arms apply_integration")
        expect(AgentCrewReducer.armOrConfirmTwoTapAction(AgentCrewPolicy.actionApplyIntegration, nowMs: 2_500, in: &cockpitSt), "Second tap confirms apply_integration")
    }

    static func verifyUpdateMirrorPolicy() async throws {
        // Update mirror policy, probe, SecureStore persistence, and auto mirror->GitHub fallback
        expect(UpdateSourceMode.fromWire(nil) == .auto, "UpdateSourceMode defaults to .auto")
        expect(UpdateSourceMode.fromWire("MIRROR") == .mirror, "UpdateSourceMode parses mirror")
        expect(UpdateSourceMode.fromWire("github") == .github, "UpdateSourceMode parses github")
        let mirrorBase = "http://203.0.113.10:8080/mirror/"
        let ghIpaURL = URL(string: "https://github.com/Syngnat/deskpeer/releases/download/v0.1.19/deskpeer-ios-0.1.19-unsigned.ipa")!
        let rewritten = UpdateMirrorPolicy.mirrorURL(for: ghIpaURL, mirrorBase: mirrorBase)
        expect(
            rewritten?.absoluteString == "http://203.0.113.10:8080/mirror/Syngnat/deskpeer/releases/download/v0.1.19/deskpeer-ios-0.1.19-unsigned.ipa",
            "UpdateMirrorPolicy rewrites DeskPeer GitHub asset URL"
        )
        expect(
            UpdateMirrorPolicy.mirrorURL(for: URL(string: "https://example.com/Syngnat/deskpeer/releases/download/v1/a.ipa")!, mirrorBase: mirrorBase) == nil,
            "UpdateMirrorPolicy rejects non-GitHub URL"
        )
        expect(
            UpdateMirrorPolicy.mobileManifestURL(repo: "Syngnat/deskpeer", mirrorBase: mirrorBase)?.absoluteString == "http://203.0.113.10:8080/mirror/Syngnat/deskpeer/releases/latest/download/mobile-release.json",
            "UpdateMirrorPolicy builds mobile-release.json mirror URL"
        )
        let autoCandidates = UpdateMirrorPolicy.assetDownloadCandidates(for: ghIpaURL, mirrorBase: mirrorBase, mode: .auto)
        expect(autoCandidates.count == 2 && autoCandidates[0] == rewritten && autoCandidates[1] == ghIpaURL, "Auto candidates try mirror then GitHub")
        expect(UpdateMirrorPolicy.assetDownloadCandidates(for: ghIpaURL, mirrorBase: "", mode: .mirror).isEmpty, "Mirror mode yields empty when mirrorBase unset")
        expect(UpdateMirrorPolicy.assetDownloadCandidates(for: ghIpaURL, mirrorBase: mirrorBase, mode: .github) == [ghIpaURL], "GitHub mode pins GitHub")
        let parsedEndpoint = UpdateMirrorPolicy.parseDialHostPort(mirrorBase)
        expect(parsedEndpoint?.host == "203.0.113.10" && parsedEndpoint?.port == 8080, "parseDialHostPort parses host and port")

        let probeSummary = await UpdateMirrorPolicy.probeSources(mirrorBase: mirrorBase) { host, _, _ in
            if host == "203.0.113.10" { return 24 }
            return 145
        }
        expect(probeSummary.mirror.configured && probeSummary.mirror.reachable && probeSummary.mirror.rttMs == 24, "probeSources measures mirror RTT")
        expect(probeSummary.github.configured && probeSummary.github.reachable && probeSummary.github.rttMs == 145, "probeSources measures GitHub RTT")

        let modeStore = InMemorySecureStore()
        expect(modeStore.loadUpdateSourceMode() == .auto, "SecureStore update source mode defaults to .auto")
        modeStore.saveUpdateSourceMode(.mirror)
        expect(modeStore.loadUpdateSourceMode() == .mirror, "SecureStore persists update source mode")

        let mirrorSampleBytes = Data(repeating: 0x5A, count: 4096)
        let mirrorSampleSha = SHA256.hash(data: mirrorSampleBytes).map { String(format: "%02x", $0) }.joined()
        let singleManifest = Data("""
        {"tag_name":"v0.1.19","draft":false,"prerelease":false,"body":"## 中文\\n- 修复更新源","assets":[
          {"name":"deskpeer-ios-0.1.19-unsigned.ipa","browser_download_url":"https://github.com/Syngnat/deskpeer/releases/download/v0.1.19/deskpeer-ios-0.1.19-unsigned.ipa","size":123,"digest":"sha256:\(mirrorSampleSha)"}
        ]}
        """.utf8)
        let singleRel = try AppUpdateChecker.selectLatestIosRelease(from: singleManifest, currentVersion: "0.1.18", locale: "zh-CN")
        expect(singleRel?.version == "0.1.19" && singleRel?.sha256 == mirrorSampleSha, "selectLatestIosRelease decodes single-object mobile-release.json")

        // Verify AUTO mode tries mirror first then falls back to GitHub on HTTP 502 (both checkForUpdate and downloadIpa)
        final class MirrorFallbackStubURLProtocol: URLProtocol, @unchecked Sendable {
            nonisolated(unsafe) static var handler: (@Sendable (URLRequest, MirrorFallbackStubURLProtocol, URLProtocolClient) -> Void)?
            override class func canInit(with request: URLRequest) -> Bool { true }
            override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
            override func startLoading() {
                guard let client, let h = Self.handler else { return }
                h(request, self, client)
            }
            override func stopLoading() {}
        }
        final class FallbackTraceBox: @unchecked Sendable {
            let lock = NSLock()
            var urls: [String] = []
            func append(_ s: String) {
                lock.lock()
                urls.append(s)
                lock.unlock()
            }
            func snapshot() -> [String] {
                lock.lock(); defer { lock.unlock() }
                return urls
            }
        }
        let fbTrace = FallbackTraceBox()
        MirrorFallbackStubURLProtocol.handler = { req, proto, client in
            let urlStr = req.url!.absoluteString
            fbTrace.append(urlStr)
            if req.url?.host == "203.0.113.10" {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 502, httpVersion: "HTTP/1.1", headerFields: nil)!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            if urlStr.contains("api.github.com") {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: Data("[\(String(decoding: singleManifest, as: UTF8.self))]".utf8))
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(mirrorSampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: mirrorSampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let fbConfig = URLSessionConfiguration.ephemeral
        fbConfig.protocolClasses = [MirrorFallbackStubURLProtocol.self]
        let fbSession = URLSession(configuration: fbConfig)
        let autoChecker = AppUpdateChecker(repo: "Syngnat/deskpeer", urlSession: fbSession, mirrorBase: mirrorBase, sourceMode: .auto)
        let fbRel = try await autoChecker.checkForUpdate(currentVersion: "0.1.18", locale: "zh-CN")
        expect(fbRel?.version == "0.1.19", "checkForUpdate falls back to GitHub when mirror fails in AUTO mode")
        let fbDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-fb-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: fbDir) }
        let fbRelSized = AppReleaseInfo(version: "0.1.19", tag: "v0.1.19", ipaName: "deskpeer-ios-0.1.19-unsigned.ipa", ipaUrl: ghIpaURL, size: Int64(mirrorSampleBytes.count), sha256: mirrorSampleSha)
        let fbFile = try await autoChecker.downloadIpa(fbRelSized, updatesDirectory: fbDir, maxAutoRetries: 0, retryBackoffMs: []) { _ in }
        expect(try Data(contentsOf: fbFile) == mirrorSampleBytes, "downloadIpa falls back to GitHub when mirror returns 502 in AUTO mode")
        let traced = fbTrace.snapshot()
        expect(traced.contains(where: { $0.contains("203.0.113.10") && $0.contains("mobile-release.json") }), "AUTO checkForUpdate tried Shenzhen mirror first")
        expect(traced.contains(where: { $0.contains("api.github.com") }), "AUTO checkForUpdate fell back to GitHub API")
        expect(traced.contains(where: { $0.contains("203.0.113.10") && $0.contains(".ipa") }), "AUTO downloadIpa tried Shenzhen mirror first")
        expect(traced.contains(where: { $0.contains("github.com/Syngnat/deskpeer") && $0.contains(".ipa") }), "AUTO downloadIpa fell back to GitHub asset")

        // Verify draft untagged-<hash> release URLs are canonicalized to the release tag.
        let untaggedIpa = URL(string: "https://github.com/Syngnat/deskpeer/releases/download/untagged-1f6f0ed42ca79b4a0568/deskpeer-ios-0.1.20-unsigned.ipa")!
        let untaggedTag = URL(string: "https://github.com/Syngnat/deskpeer/releases/tag/untagged-1f6f0ed42ca79b4a0568")!
        expect(
            UpdateMirrorPolicy.canonicalizeReleaseURL(untaggedIpa, tagName: "v0.1.20").absoluteString ==
                "https://github.com/Syngnat/deskpeer/releases/download/v0.1.20/deskpeer-ios-0.1.20-unsigned.ipa",
            "canonicalizeReleaseURL rewrites untagged asset URL to tag"
        )
        expect(
            UpdateMirrorPolicy.canonicalizeReleaseURL(untaggedTag, tagName: "v0.1.20").absoluteString ==
                "https://github.com/Syngnat/deskpeer/releases/tag/v0.1.20",
            "canonicalizeReleaseURL rewrites untagged tag URL to tag"
        )
        expect(
            UpdateMirrorPolicy.isMirrorURL(URL(string: "http://203.0.113.10:8080/mirror/Syngnat/deskpeer/releases/latest/download/mobile-release.json")!, mirrorBase: mirrorBase),
            "isMirrorURL matches mirror origin"
        )
        expect(!UpdateMirrorPolicy.isMirrorURL(ghIpaURL, mirrorBase: mirrorBase), "isMirrorURL rejects GitHub URL")
        let untaggedManifest = Data("""
        {"tag_name":"v0.1.20","html_url":"\(untaggedTag.absoluteString)","draft":false,"prerelease":false,"assets":[
          {"name":"deskpeer-ios-0.1.20-unsigned.ipa","browser_download_url":"\(untaggedIpa.absoluteString)","size":123,"digest":"sha256:\(mirrorSampleSha)"}
        ]}
        """.utf8)
        let canonRel = try AppUpdateChecker.selectLatestIosRelease(from: untaggedManifest, currentVersion: "0.1.19", locale: "zh-CN")
        expect(
            canonRel?.ipaUrl.absoluteString == "https://github.com/Syngnat/deskpeer/releases/download/v0.1.20/deskpeer-ios-0.1.20-unsigned.ipa",
            "selectLatestIosRelease canonicalizes untagged ipaUrl"
        )
        expect(
            canonRel?.releaseUrl?.absoluteString == "https://github.com/Syngnat/deskpeer/releases/tag/v0.1.20",
            "selectLatestIosRelease canonicalizes untagged releaseUrl"
        )

        // Verify finite progress clamping & thread-safe POSIX error descriptions (L-166).
        expect(UpdateMirrorPolicy.clampedProgress(.nan) == 0.0, "clampedProgress handles NaN")
        expect(UpdateMirrorPolicy.clampedProgress(.infinity) == 0.0, "clampedProgress handles +Inf")
        expect(UpdateMirrorPolicy.clampedProgress(-.infinity) == 0.0, "clampedProgress handles -Inf")
        expect(UpdateMirrorPolicy.clampedProgress(-0.25) == 0.0, "clampedProgress clamps negative to 0")
        expect(UpdateMirrorPolicy.clampedProgress(1.4) == 1.0, "clampedProgress clamps >1 to 1")
        expect(UpdateMirrorPolicy.progressPercent(.nan) == 0, "progressPercent handles NaN safely")
        expect(UpdateMirrorPolicy.progressPercent(0.426) == 43, "progressPercent rounds finite progress")
        let posixCodes: [Int32] = [ECONNREFUSED, ETIMEDOUT, ENETUNREACH, EHOSTUNREACH]
        let descriptions = await withTaskGroup(of: String.self) { group in
            for i in 0..<24 {
                let code = posixCodes[i % posixCodes.count]
                group.addTask { UpdateMirrorPolicy.posixErrorDescription(code) }
            }
            var collected: [String] = []
            for await text in group {
                collected.append(text)
            }
            return collected
        }
        expect(descriptions.count == 24 && descriptions.allSatisfy { !$0.isEmpty }, "concurrent posixErrorDescription returns non-empty descriptions")

        // Verify direct mirrorURLSession runs before proxied urlSession for mirror requests,
        // and AUTO mode preserves both Mirror and GitHub errors when both fail.
        final class DirectMirrorStubURLProtocol: URLProtocol, @unchecked Sendable {
            nonisolated(unsafe) static var handler: (@Sendable (URLRequest, DirectMirrorStubURLProtocol, URLProtocolClient) -> Void)?
            override class func canInit(with request: URLRequest) -> Bool { true }
            override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
            override func startLoading() {
                guard let client, let h = Self.handler else { return }
                h(request, self, client)
            }
            override func stopLoading() {}
        }
        let sessionTrace = FallbackTraceBox()
        DirectMirrorStubURLProtocol.handler = { req, proto, client in
            sessionTrace.append("direct:\(req.url!.absoluteString)")
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: singleManifest)
            client.urlProtocolDidFinishLoading(proto)
        }
        MirrorFallbackStubURLProtocol.handler = { req, proto, client in
            sessionTrace.append("proxy:\(req.url!.absoluteString)")
            let resp = HTTPURLResponse(url: req.url!, statusCode: 502, httpVersion: "HTTP/1.1", headerFields: nil)!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocolDidFinishLoading(proto)
        }
        let directConfig = URLSessionConfiguration.ephemeral
        directConfig.protocolClasses = [DirectMirrorStubURLProtocol.self]
        let directSession = URLSession(configuration: directConfig)
        let dualChecker = AppUpdateChecker(
            repo: "Syngnat/deskpeer",
            urlSession: fbSession,
            mirrorURLSession: directSession,
            mirrorBase: mirrorBase,
            sourceMode: .auto
        )
        let directRel = try await dualChecker.checkForUpdate(currentVersion: "0.1.18", locale: "zh-CN")
        expect(directRel?.version == "0.1.19", "mirrorURLSession succeeded directly without touching broken proxy session")
        expect(sessionTrace.snapshot().allSatisfy { $0.hasPrefix("direct:") }, "domestic mirror used direct mirrorURLSession first")

        // When both mirror and GitHub fail in AUTO mode, combined error preserves both causes.
        DirectMirrorStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 503, httpVersion: "HTTP/1.1", headerFields: nil)!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocolDidFinishLoading(proto)
        }
        var combinedErrText = ""
        do {
            _ = try await dualChecker.checkForUpdate(currentVersion: "0.1.18", locale: "zh-CN")
        } catch {
            combinedErrText = error.localizedDescription
        }
        expect(
            combinedErrText.contains("Mirror:") && combinedErrText.contains("GitHub:"),
            "AUTO mode preserves both Mirror and GitHub errors when both fail (got: \(combinedErrText))"
        )

        // Verify source-aware UpdateErrorGuide avoids blaming GitHub only for mirror/auto modes.
        let mirrorGuide = UpdateErrorGuide.classify(error: URLError(.timedOut), hasRelease: false, sourceMode: .mirror)
        expect(
            !mirrorGuide.title.contains("GitHub"),
            "MIRROR timeout title should not blame GitHub (got: \(mirrorGuide.title))"
        )
        let autoGuide = UpdateErrorGuide.classify(error: URLError(.timedOut), hasRelease: false, sourceMode: .auto)
        expect(
            !autoGuide.title.contains("GitHub") &&
                (autoGuide.summary.contains("镜像") || autoGuide.summary.lowercased().contains("mirror")),
            "AUTO timeout guide should avoid blaming GitHub alone and explain mirror+GitHub fallback (got title=\(autoGuide.title), summary=\(autoGuide.summary))"
        )
    }

    static func verifyRemoteHostUpdate() throws {
        expect(RemoteHostUpdatePolicy.normalizeVersion("v0.1.18") == "0.1.18", "normalizeVersion strips v prefix")
        expect(RemoteHostUpdatePolicy.normalizeVersion("dev") == "", "normalizeVersion rejects non-semver")
        expect(RemoteHostUpdatePolicy.maxVersion("0.1.18", "v0.1.19") == "0.1.19", "maxVersion selects higher version")
        expect(RemoteHostUpdatePolicy.isOutdated(hostVersion: "", latestVersion: "0.1.18"), "empty host version is outdated")
        expect(RemoteHostUpdatePolicy.isOutdated(hostVersion: "0.1.16", latestVersion: "0.1.18"), "older host version is outdated")
        expect(!RemoteHostUpdatePolicy.isOutdated(hostVersion: "0.1.18", latestVersion: "0.1.18"), "equal host version is up to date")

        let devices: [Device] = [
            Device(id: "win-1", name: "WinHost", platform: "windows", online: true, appVersion: "0.1.15", remoteUpdateCapable: true),
            Device(
                id: "mac-updating",
                name: "MacHost",
                platform: "darwin",
                online: true,
                appVersion: "0.1.16",
                remoteUpdateCapable: true,
                updateStatus: DeviceUpdateStatus(deviceId: "mac-updating", phase: "downloading", progress: 55)
            ),
            Device(id: "linux-off", name: "LinuxOff", platform: "linux", online: false, appVersion: "0.1.14"),
            Device(id: "win-legacy", name: "LegacyWin", platform: "windows", online: true, appVersion: "0.1.12", remoteUpdateCapable: false),
            Device(id: "mac-latest", name: "LatestMac", platform: "darwin", online: true, appVersion: "0.1.18", remoteUpdateCapable: true),
            Device(id: "ext-1", name: "ExternalPC", platform: "windows", online: true, appVersion: "0.1.10", remoteUpdateCapable: true, accessScope: "external"),
            Device(id: "wol-capable", name: "RouterNew", platform: "linux", role: "wol_relay", online: true, appVersion: "0.1.15", remoteUpdateCapable: true),
            Device(id: "wol-legacy", name: "RouterOld", platform: "linux", role: "wol_relay", online: true, appVersion: "0.1.10", remoteUpdateCapable: false),
        ]
        let summary = RemoteHostUpdatePolicy.summarize(devices: devices, latestVersion: "0.1.18")
        expect(summary.targetVersion == "0.1.18", "summary targetVersion")
        expect(summary.outdatedCount == 6, "summary outdatedCount")
        expect(summary.updatableOnlineCount == 2, "summary updatableOnlineCount")
        expect(summary.updatingCount == 1, "summary updatingCount")

        let rawDevice = Data("""
        {
          "id": "dev-1",
          "name": "Studio Mac",
          "platform": "darwin",
          "role": "target",
          "online": true,
          "app_version": "0.1.16",
          "remote_update_capable": true,
          "update_status": {
            "request_id": "req-1",
            "device_id": "dev-1",
            "phase": "downloading",
            "current_version": "0.1.16",
            "target_version": "0.1.18",
            "progress": 64,
            "updated_at": 1700000000
          }
        }
        """.utf8)
        let decoded = try Wire.decoder.decode(Device.self, from: rawDevice)
        expect(decoded.appVersion == "0.1.16", "decoded Device appVersion")
        expect(decoded.remoteUpdateCapable, "decoded Device remoteUpdateCapable")
        expect(decoded.updateStatus?.phase == "downloading", "decoded Device updateStatus phase")
        expect(decoded.updateStatus?.progress == 64, "decoded Device updateStatus progress")
        expect(decoded.updateStatus?.isInFlight == true, "decoded Device updateStatus isInFlight")

        let rawPresence = Data("""
        {"device_id":"dev-1","online":true,"app_version":"0.1.18","remote_update_capable":true}
        """.utf8)
        let presence = try Wire.decoder.decode(PresencePayload.self, from: rawPresence)
        expect(presence.appVersion == "0.1.18" && presence.remoteUpdateCapable, "decoded PresencePayload update fields")
    }

    static func verifyPasswordAuthModelsAndErrors() throws {
        let reqData = try Wire.encoder.encode(PasswordResetRequestBody(email: "alice@example.com", locale: "zh-Hans"))
        let reqStr = String(decoding: reqData, as: UTF8.self)
        expect(reqStr.contains("\"email\":\"alice@example.com\""), "PasswordResetRequestBody encodes email")
        expect(reqStr.contains("\"locale\":\"zh-Hans\""), "PasswordResetRequestBody encodes locale")

        let confirmData = try Wire.encoder.encode(PasswordResetConfirmBody(email: "alice@example.com", code: "482910", newPassword: "new-password-123"))
        let confirmStr = String(decoding: confirmData, as: UTF8.self)
        expect(confirmStr.contains("\"new_password\":\"new-password-123\""), "PasswordResetConfirmBody encodes new_password")

        let changeData = try Wire.encoder.encode(ChangePasswordBody(currentPassword: "old-password", newPassword: "new-password"))
        let changeStr = String(decoding: changeData, as: UTF8.self)
        expect(changeStr.contains("\"current_password\":\"old-password\""), "ChangePasswordBody encodes current_password")
        expect(changeStr.contains("\"new_password\":\"new-password\""), "ChangePasswordBody encodes new_password")

        let caps = try Wire.decoder.decode(
            AuthCapabilitiesResponse.self,
            from: Data("""
            {"password_reset_enabled":true,"register_email_verification_required":true,"registration_open":true}
            """.utf8)
        )
        expect(caps.passwordResetEnabled && caps.registerEmailVerificationRequired && caps.registrationOpen, "AuthCapabilitiesResponse decodes fields")

        let resetResp = try Wire.decoder.decode(
            PasswordResetRequestResponse.self,
            from: Data("""
            {"ok":true,"cooldown_sec":60,"expires_in_sec":600}
            """.utf8)
        )
        expect(resetResp.ok && resetResp.cooldownSec == 60 && resetResp.expiresInSec == 600, "PasswordResetRequestResponse decodes fields")

        let changeResp = try Wire.decoder.decode(
            ChangePasswordResponse.self,
            from: Data("""
            {"ok":true,"access_token":"acc-new","refresh_token":"ref-new","token_type":"Bearer","expires_in":900,"user":{"id":"u1","email":"alice@example.com","role":"user"}}
            """.utf8)
        )
        let auth = changeResp.toAuthResponse()
        expect(auth.accessToken == "acc-new" && auth.refreshToken == "ref-new" && auth.expiresIn == 900 && auth.user.email == "alice@example.com", "ChangePasswordResponse converts to AuthResponse")

        let coolErr = ApiClient.parseApiError(
            status: 429,
            data: Data("""
            {"error":{"code":"cooldown_active","message":"please wait 42 seconds"},"retry_after_sec":42}
            """.utf8),
            retryAfterHeader: "40"
        )
        expect(coolErr.status == 429 && coolErr.code == "cooldown_active" && coolErr.retryAfterSec == 42, "parseApiError extracts retry_after_sec")

        let headerOnlyErr = ApiClient.parseApiError(
            status: 429,
            data: Data("""
            {"error":{"code":"cooldown_active","message":"please wait"}}
            """.utf8),
            retryAfterHeader: "35"
        )
        expect(headerOnlyErr.code == "cooldown_active" && headerOnlyErr.retryAfterSec == 35, "parseApiError falls back to Retry-After header")

        let wrongCur = ApiClient.parseApiError(
            status: 401,
            data: Data("""
            {"error":{"code":"invalid_current_password","message":"current password is incorrect"}}
            """.utf8)
        )
        expect(wrongCur.status == 401 && wrongCur.code == "invalid_current_password" && wrongCur.retryAfterSec == nil, "parseApiError parses invalid_current_password")
    }

    static func verifyAgentHistoryMessagesRestore() throws {
        let raw = Data("""
        {
          "type": "history_messages",
          "request_id": "req-hl-9",
          "agent_id": "agy",
          "conversation_id": "conv-agy-1",
          "has_more": true,
          "total_messages": 6,
          "messages": [
            {"role": "user", "text": "Pull code and install DeskPeer"},
            {"role": "assistant", "text": "Installed cleanly.", "thinking": "Checked repo", "model": "gemini-4", "tools": [{"name": "run_command", "summary": "git pull"}]}
          ]
        }
        """.utf8)
        let msg = try Wire.decoder.decode(AgentMessage.self, from: raw)
        expect(msg.type == AgentMessage.typeHistoryMessages && msg.messages?.count == 2 && msg.hasMore == true && msg.totalMessages == 6, "AgentMessage decodes history_messages with omitempty defaults")

        let agy = AgentDescriptor(id: "agy", name: "Antigravity CLI", kind: "agy", available: true, supportsStream: true, supportsPty: true)
        var st = AgentSessionState(agents: [agy], allowedRoots: ["/work"], selectedAgentId: "agy", selectedCwd: "/work")
        st = AgentStreamReducer.openHistory(state: st, item: AgentHistoryItem(agentId: "agy", cwd: "/work", conversationId: "conv-agy-1", title: "Pull Code"))
        st.pendingHistoryLoadRequestId = "req-hl-9"

        let stale = AgentStreamReducer.reduce(state: st, message: AgentMessage(
            type: AgentMessage.typeHistoryMessages,
            requestId: "other-req",
            conversationId: "conv-agy-1",
            messages: [AgentHistoryMessage(role: "user", text: "stale")]
        ))
        expect(stale.messages.isEmpty, "history_messages ignores stale request_id")

        let restored = AgentStreamReducer.reduce(state: st, message: msg)
        expect(restored.pendingHistoryLoadRequestId == nil && restored.messages.count == 2 && restored.messages[0].text == "Pull code and install DeskPeer" && restored.messages[1].tools.count == 1, "history_messages restores user and assistant messages")

        let liveRaw = Data("""
        {
          "type": "history_messages",
          "refresh": true,
          "in_progress": true,
          "agent_id": "codex",
          "conversation_id": "conv-agy-1",
          "messages": [
            {"role": "user", "text": "Pull code and install DeskPeer"},
            {
              "role": "assistant",
              "text": "Running tests…",
              "in_progress": true,
              "tools": [
                {"name": "file_change", "summary": "main.go", "status": "success"},
                {"name": "commandExecution", "summary": "go test ./...", "status": "running"}
              ]
            }
          ]
        }
        """.utf8)
        let liveMsg = try Wire.decoder.decode(AgentMessage.self, from: liveRaw)
        expect(liveMsg.inProgress == true, "AgentMessage decodes top-level in_progress=true")
        let omittedInProgress = try Wire.decoder.decode(AgentMessage.self, from: Data(#"{"type":"history_messages","conversation_id":"conv-agy-1"}"#.utf8))
        expect(omittedInProgress.inProgress == nil, "AgentMessage decodes omitted in_progress as nil")

        let wrongConvInit = AgentStreamReducer.reduce(state: st, message: AgentMessage(
            type: AgentMessage.typeHistoryMessages,
            conversationId: "other-conv",
            messages: [AgentHistoryMessage(role: "user", text: "wrong")]
        ))
        expect(wrongConvInit.pendingHistoryLoadRequestId == "req-hl-9" && wrongConvInit.messages.isEmpty, "mismatched conversationId preserves pendingHistoryLoadRequestId")

        let refreshed = AgentStreamReducer.reduce(state: restored, message: liveMsg)
        expect(refreshed.messages.count == 2 && refreshed.messages[1].isStreaming && refreshed.messages[1].tools[1].status == .running, "history_messages live refresh preserves streaming and running tool status")
        let summary = AgentToolActivityHelper.summarize(tools: refreshed.messages[1].tools, isStreaming: true)
        expect(summary.contains("运行中") && summary.contains("已编辑 1 个文件") && summary.contains("已运行 1 条命令"), "AgentToolActivityHelper summarizes active edits and commands")

        let multiTools = [
            AgentToolItem(id: "m1", name: "update_focus", summary: "focus", status: .succeeded),
            AgentToolItem(id: "m2", name: "update_steps", summary: "steps", status: .succeeded),
            AgentToolItem(id: "e1", name: "fileChange", summary: "a.go, b.go", status: .succeeded),
        ]
        expect(AgentToolActivityHelper.visibleTools(multiTools).count == 1, "AgentToolActivityHelper filters internal meta tools")
        expect(AgentToolActivityHelper.summarize(tools: multiTools, isStreaming: false).contains("已编辑 2 个文件"), "AgentToolActivityHelper counts multi-file comma-joined edit summaries")

        let userOnlyActive = AgentStreamReducer.reduce(state: refreshed, message: AgentMessage(
            type: AgentMessage.typeHistoryMessages,
            agentId: "codex",
            conversationId: "conv-agy-1",
            refresh: true,
            messages: [AgentHistoryMessage(role: "user", text: "Next task")],
            totalMessages: 10,
            inProgress: true
        ))
        expect(userOnlyActive.messages.count == 4 && userOnlyActive.messages[0].id == "hist-1" && !userOnlyActive.messages[1].isStreaming && userOnlyActive.messages[2].id == "hist-10" && userOnlyActive.messages[3].id == "hist-live" && userOnlyActive.messages[3].isStreaming, "trailing-user active refresh retains settled prefix, synthesizes hist-live, and anchors IDs to totalMessages")

        let settled = AgentStreamReducer.reduce(state: userOnlyActive, message: AgentMessage(
            type: AgentMessage.typeHistoryMessages,
            agentId: "codex",
            conversationId: "conv-agy-1",
            refresh: true,
            messages: [
                AgentHistoryMessage(role: "user", text: "Next task"),
                AgentHistoryMessage(role: "assistant", text: "Done.", inProgress: false),
            ],
            totalMessages: 11,
            inProgress: false
        ))
        expect(settled.messages.count == 4 && settled.messages[3].id == "hist-11" && !settled.messages[3].isStreaming, "completion refresh settles streaming=false")

        var runningSt = settled
        runningSt.activeRunId = "run-local-1"
        expect(AgentStreamReducer.reduce(state: runningSt, message: liveMsg).messages[3].text == "Done.", "active run ignores history refresh push")

        let freshChat = AgentStreamReducer.startNewConversation(state: refreshed)
        expect(AgentStreamReducer.reduce(state: freshChat, message: liveMsg).messages.isEmpty, "new conversation ignores stale history refresh push")

        let oldHost = AgentStreamReducer.reduce(state: st, message: AgentMessage(
            type: AgentMessage.typeError,
            requestId: "req-hl-9",
            error: "unknown agent message type",
            errorCode: "invalid_message"
        ))
        expect(oldHost.pendingHistoryLoadRequestId == nil && oldHost.errorBanner == nil, "history_load invalid_message from older host fails silently")
    }

    static func verifyAgentModelEffortAndSlashCommands() throws {
        let raw = Data("""
        {
          "type": "catalog",
          "catalog": {
            "default_agent_id": "codex",
            "default_cwd": "/work",
            "allowed_roots": ["/work"],
            "agents": [
              {
                "id": "codex",
                "name": "Codex CLI",
                "kind": "codex",
                "available": true,
                "supports_stream": true,
                "supports_pty": true,
                "default_model": "gpt-5.4",
                "reasoning_efforts": ["low", "medium", "high", "xhigh"],
                "default_effort": "medium",
                "models": [
                  {"id": "gpt-5.4", "label": "GPT-5.4", "supported_efforts": ["low", "medium", "high", "xhigh"], "default_effort": "medium"},
                  {"id": "gpt-5.4-mini", "label": "GPT-5.4 Mini", "supported_efforts": ["low", "medium"], "default_effort": "low"}
                ],
                "slash_commands": [
                  {"command": "/plan", "description": "Plan mode"}
                ]
              },
              {
                "id": "claude",
                "name": "Claude Code",
                "kind": "claude",
                "available": true,
                "supports_stream": true,
                "supports_pty": true
              }
            ]
          }
        }
        """.utf8)
        let msg = try Wire.decoder.decode(AgentMessage.self, from: raw)
        var st = AgentStreamReducer.reduce(state: AgentSessionState(), message: msg)
        expect(st.selectedAgent?.models.count == 2 && st.selectedAgent?.slashCommands.count == 1, "AgentDescriptor decodes models, efforts, and slash_commands")

        st = AgentStreamReducer.selectModel(state: st, model: "gpt-5.4")
        st = AgentStreamReducer.selectEffort(state: st, effort: "xhigh")
        expect(st.selectedModel == "gpt-5.4" && st.selectedEffort == "xhigh", "selectModel and selectEffort update per-agent state")

        st = AgentStreamReducer.selectModel(state: st, model: "gpt-5.4-mini")
        expect(st.selectedModel == "gpt-5.4-mini" && st.selectedEffort == "", "selectModel clamps unsupported reasoning effort")

        st = AgentStreamReducer.selectAgent(state: st, agentId: "claude")
        expect(st.selectedModel == "", "per-agent model state is isolated across agents")
        st = AgentStreamReducer.selectAgent(state: st, agentId: "codex")
        expect(st.selectedModel == "gpt-5.4-mini", "returning to agent restores its selected model")

        let runWire = try Wire.encoder.encode(AgentMessage(type: AgentMessage.typeRun, model: "gpt-5.4", reasoningEffort: "xhigh"))
        let runDecoded = try Wire.decoder.decode(AgentMessage.self, from: runWire)
        expect(runDecoded.model == "gpt-5.4" && runDecoded.reasoningEffort == "xhigh", "AgentMessage round-trips reasoning_effort")

        let matches = AgentSlashCommand.matchingAll("／", cliCommands: st.selectedAgent?.slashCommands ?? [])
        expect(matches.contains(where: { $0.command == "/plan" && $0.isCli }) && matches.contains(where: { $0.command == "/diff" && !$0.isCli }), "matchingAll handles full-width Chinese slash and merges CLI commands")
        let filtered = AgentSlashCommand.matchingAll("／pl", cliCommands: st.selectedAgent?.slashCommands ?? [])
        expect(filtered.map(\.command) == ["/plan"], "matchingAll filters CLI slash commands with full-width slash")
    }

    static func verifyAgentMarkdownParser() {
        let sample = """
        ---

        ### 修复方案建议

        无需改动 `release.sh` 和 `.env`，只需统一调整。

        1. **方案 A（推荐，保持统一格式 `YYYY-MM-DD_HH-MM-SS-startup.log`） **
          - 归档时间戳改为取**被归档文件最后一条日志的写入时间**（跟踪 `lastWriteTime`）。
            - 跨天切割 → `2026-12-11_23-59-59-startup.log`
        - [x] 完成 `snake_case_name` 校验与 ~~旧逻辑~~ 清理，详见 [文档](https://example.com)

        > 引用说明：保持 *向后兼容*

        | 方案 | 命名示例 |
        | --- | :---: |
        | **A** | `startup.log` |

        ```swift
        print("ok")
        ```
        """
        let blocks = AgentMarkdownParser.parseBlocks(sample)
        expect(blocks.count == 10, "AgentMarkdownParser parses 10 GFM blocks")
        expect(blocks[0] == .horizontalRule, "HR parsed")
        expect(blocks[1] == .heading(level: 3, text: "修复方案建议"), "H3 parsed")
        if case let .orderedItem(_, marker, text) = blocks[3] {
            expect(marker == "1.", "ordered marker parsed")
            let spans = AgentMarkdownParser.parseInline(text)
            expect(spans.contains(where: { $0.bold && !$0.code && $0.text.contains("方案 A") }), "bold text parsed even with space before closing **")
            expect(spans.contains(where: { $0.bold && $0.code && $0.text == "YYYY-MM-DD_HH-MM-SS-startup.log" }), "nested inline code inside bold")
            expect(!spans.contains(where: { $0.text.contains("**") }), "no raw ** left")
        } else {
            expect(false, "expected ordered item at index 3")
        }
        if case let .bulletItem(indent, text) = blocks[4] {
            expect(indent == 1, "nested bullet indent level 1")
            let spans = AgentMarkdownParser.parseInline(text)
            expect(spans.contains(where: { $0.bold && $0.text == "被归档文件最后一条日志的写入时间" }), "CJK-adjacent bold parsed")
        } else {
            expect(false, "expected bullet item at index 4")
        }
        if case let .taskItem(_, checked, text) = blocks[6] {
            expect(checked, "checked task parsed")
            let spans = AgentMarkdownParser.parseInline(text)
            expect(spans.contains(where: { $0.code && $0.text == "snake_case_name" && !$0.italic }), "snake_case code preserved")
            expect(spans.contains(where: { $0.strike && $0.text == "旧逻辑" }), "strikethrough parsed")
            expect(spans.contains(where: { $0.linkURL == "https://example.com" && $0.text == "文档" }), "link parsed")
        } else {
            expect(false, "expected task item at index 6")
        }
        if case let .table(headers, aligns, rows) = blocks[8] {
            expect(headers == ["方案", "命名示例"] && aligns == ["left", "center"] && rows.count == 1, "GFM table parsed")
        } else {
            expect(false, "expected table at index 8")
        }
        expect(blocks[9] == .codeBlock(language: "swift", code: "print(\"ok\")"), "fenced code block parsed")
        let plainSnake = AgentMarkdownParser.parseInline("check my_var_name and *em*")
        expect(plainSnake.contains(where: { !$0.italic && $0.text.contains("my_var_name") }) && plainSnake.contains(where: { $0.italic && $0.text == "em" }), "plain snake_case stays unitalicized")
    }

    static func verifyAgentProjectTree() {
        let st = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice", "/Users/alice/work/deskpeer", "/Users/alice/work/cross-agent-root"],
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/deskpeer", agentIds: ["agy"], allowed: true, sessionCount: 2, lastUsedAt: 200),
                AgentDiscoveredWorkspace(path: "/Users/alice/work/gonavi", agentIds: ["agy"], allowed: true, sessionCount: 1, lastUsedAt: 300),
                AgentDiscoveredWorkspace(path: "/Users/alice/work/other", agentIds: ["codex"], allowed: true, sessionCount: 1, lastUsedAt: 700),
            ],
            canManageRoots: true,
            recentSessions: [
                AgentHistoryItem(agentId: "agy", cwd: "/Users/alice/work/deskpeer", conversationId: "c1", title: "Continue Open Code Session", updatedAt: 500, source: "native", origin: "client"),
                AgentHistoryItem(agentId: "agy", cwd: "/Users/alice/work/deskpeer", conversationId: "c2", title: "CLI Debug Run", updatedAt: 450, source: "native", origin: "cli"),
                AgentHistoryItem(agentId: "agy", cwd: "/Users/alice/work/gonavi", conversationId: "c3", title: "GoNavi Issue", updatedAt: 600, source: "native", origin: "client"),
                AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/other", conversationId: "c4", title: "Codex Session", updatedAt: 700, source: "native", origin: "cli"),
            ],
            selectedAgentId: "agy",
            selectedCwd: "/Users/alice/work/deskpeer",
            conversationId: "c1"
        )
        let groups = AgentProjectTreeBuilder.build(state: st)
        expect(groups.count == 2, "AgentProjectTreeBuilder hides umbrella home root and filters by selected agent")
        expect(groups[0].name == "deskpeer" && groups[0].isCurrent && groups[0].sessions.map(\.conversationId) == ["c1", "c2"], "current project pinned first with sorted sessions")
        expect(groups[1].name == "gonavi" && groups[1].sessions.map(\.conversationId) == ["c3"], "second project grouped cleanly")
        expect(!groups.contains(where: { $0.name == "other" || $0.name == "cross-agent-root" }), "selected agent sidebar excludes other agent and global allowed roots")

        let cliOnly = AgentProjectTreeBuilder.build(state: st, originFilter: "cli")
        expect(cliOnly.first?.sessions.map(\.conversationId) == ["c2"], "originFilter cli keeps only CLI sessions")

        let searched = AgentProjectTreeBuilder.build(state: st, query: "GoNavi")
        expect(searched.count == 1 && searched[0].name == "gonavi", "query filters projects and sessions")

        let emptyAgy = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice/work/alpha", "/Users/alice/work/beta"],
            discoveredWorkspaces: [],
            selectedAgentId: "agy"
        )
        expect(AgentProjectTreeBuilder.build(state: emptyAgy).map(\.name) == ["alpha", "beta"], "allowed roots used as fallback when selected agent has no projects")

        let otherAgentOnly = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice/work/alpha", "/Users/alice/work/beta"],
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/other", agentIds: ["codex"], allowed: true, sessionCount: 1, lastUsedAt: 700),
            ],
            selectedAgentId: "agy"
        )
        expect(AgentProjectTreeBuilder.build(state: otherAgentOnly).isEmpty, "allowed roots do not leak when another agent has discovered workspaces")

        let umbrella = AgentSessionState(
            catalogLoaded: true,
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice", agentIds: ["claude"], allowed: true, sessionCount: 0, lastUsedAt: 0),
                AgentDiscoveredWorkspace(path: "/Users/alice/work/deskpeer", agentIds: ["claude"], allowed: true, sessionCount: 1, lastUsedAt: 100),
            ],
            selectedAgentId: "claude"
        )
        expect(AgentProjectTreeBuilder.build(state: umbrella).map(\.name) == ["deskpeer"], "empty umbrella parent hidden even when agent matches")

        let archiveState = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice/work/active", "/Users/alice/work/empty"],
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/active", agentIds: ["codex"], allowed: true, sessionCount: 1, lastUsedAt: 200),
                AgentDiscoveredWorkspace(path: "/Users/alice/work/empty", agentIds: ["codex"], allowed: true, sessionCount: 0, lastUsedAt: 0),
            ],
            recentSessions: [
                AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/active", conversationId: "active-1", title: "Active", updatedAt: 300),
                AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/old", conversationId: "archived-1", title: "Archived", updatedAt: 250, archived: true),
            ],
            selectedAgentId: "codex",
            selectedCwd: "/Users/alice/work/active"
        )
        expect(AgentProjectTreeBuilder.build(state: archiveState).map(\.name) == ["active", "empty"], "default tree shows active workspaces and hides archived ones")
        expect(AgentProjectTreeBuilder.build(state: archiveState, hideEmptyWorkspaces: true).map(\.name) == ["active"], "hideEmptyWorkspaces removes zero-session workspaces")
        expect(AgentProjectTreeBuilder.build(state: archiveState, archiveFilter: "archived").map(\.name) == ["old"], "archiveFilter archived shows only archived sessions")
        expect(Set(AgentProjectTreeBuilder.build(state: archiveState, archiveFilter: "all").map(\.name)) == Set(["active", "empty", "old"]), "archiveFilter all merges active, archived, and discovered workspaces")
        let knownSessionCountState = AgentSessionState(
            catalogLoaded: true,
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/has-history", agentIds: ["codex"], allowed: true, sessionCount: 3),
            ],
            selectedAgentId: "codex"
        )
        expect(
            AgentProjectTreeBuilder.build(state: knownSessionCountState, hideEmptyWorkspaces: true).map(\.name) == ["has-history"],
            "hideEmptyWorkspaces keeps workspaces with known sessions even when rows are not loaded"
        )
        let mergedCatalog = AgentHistoryMerge.mergeCatalog(
            [AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/active", conversationId: "active-1", title: "Active")],
            existing: [AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/old", conversationId: "archived-1", title: "Archived", archived: true)]
        )
        expect(mergedCatalog.count == 2 && mergedCatalog.contains(where: { $0.archived && $0.conversationId == "archived-1" }), "catalog merge preserves archived history rows")

        expect(AgentProjectTreeBuilder.currentConversationTitle(state: st) == "Continue Open Code Session", "currentConversationTitle resolves active history title")
        expect(AgentProjectTreeBuilder.formatRelativeAge(unixSec: 100_000 - 30, nowSec: 100_000) == "now", "relative age now")
        expect(AgentProjectTreeBuilder.formatRelativeAge(unixSec: 100_000 - 7200, nowSec: 100_000) == "2h", "relative age hours")
        expect(AgentProjectTreeBuilder.formatRelativeAge(unixSec: 1000000 - 86400 * 3, nowSec: 1000000) == "3d", "relative age days")

        // Remote host file browse & attach wire + reducer verification
        let hostBrowseMsg = try! Wire.decoder.decode(
            AgentMessage.self,
            from: Data(#"{"type":"host_browse_result","request_id":"hb-1","cwd":"/repo","path":"/Users/me/Desktop","parent_path":"/Users/me","host_roots":[{"id":"workspace","label":"Workspace","path":"/repo","kind":"workspace"},{"id":"all_disks","label":"All Disks","kind":"all"}],"host_entries":[{"name":"shot.png","path":"/Users/me/Desktop/shot.png","size":2048,"is_image":true}]}"#.utf8)
        )
        expect(
            hostBrowseMsg.type == AgentMessage.typeHostBrowseResult &&
            hostBrowseMsg.parentPath == "/Users/me" &&
            hostBrowseMsg.hostRoots?.count == 2 &&
            hostBrowseMsg.hostEntries?.first?.isImage == true,
            "AgentMessage decodes host_browse_result with omitempty tolerance"
        )
        var hfState = AgentSessionState(
            selectedCwd: "/repo",
            isLoadingHostBrowse: true,
            pendingHostBrowseRequestId: "hb-1"
        )
        // Stale reply ignored
        let staleBrowse = AgentMessage(type: AgentMessage.typeHostBrowseResult, requestId: "hb-stale", path: "/stale")
        hfState = AgentStreamReducer.reduce(state: hfState, message: staleBrowse)
        expect(hfState.isLoadingHostBrowse && hfState.hostBrowsePath.isEmpty, "stale host_browse_result ignored")
        // Matching reply applied
        hfState = AgentStreamReducer.reduce(state: hfState, message: hostBrowseMsg)
        expect(!hfState.isLoadingHostBrowse && hfState.hostBrowsePath == "/Users/me/Desktop" && hfState.hostBrowseEntries.count == 1, "matching host_browse_result populates state")
        // Host attach error removes failed host attachment and sets hostBrowseError
        hfState.pendingAttachments = [
            AgentAttachmentItem(id: "up-h1", name: "shot.png", size: 2048, isImage: true, hostPath: "/Users/me/Desktop/shot.png", uploading: true),
        ]
        hfState = AgentStreamReducer.reduce(
            state: hfState,
            message: AgentMessage(type: AgentMessage.typeError, uploadId: "up-h1", error: "forbidden", errorCode: "path_forbidden")
        )
        expect(hfState.pendingAttachments.isEmpty && !(hfState.hostBrowseError ?? "").isEmpty, "failed host file attach removes pending chip and sets hostBrowseError")
        // Old-host invalid_message maps to upgrade message
        hfState.isLoadingHostBrowse = true
        hfState.pendingHostBrowseRequestId = "hb-old"
        hfState = AgentStreamReducer.reduce(
            state: hfState,
            message: AgentMessage(type: AgentMessage.typeError, requestId: "hb-old", error: "unknown agent message type \"host_browse\"", errorCode: "invalid_message")
        )
        expect(!hfState.isLoadingHostBrowse && (hfState.hostBrowseError ?? "").contains("DeskPeer"), "old host invalid_message maps to upgrade hint")

        // Windows/macOS host-confirmed text focus -> mobile tap-gated IME open
        let textFocusMsg = try! Wire.decoder.decode(
            ControlMessage.self,
            from: Data(#"{"type":"input.text_focus","enabled":true}"#.utf8)
        )
        expect(textFocusMsg.type == Wire.controlTextInputFocus && textFocusMsg.enabled == true, "ControlMessage decodes input.text_focus")
        var imeFocusTrigger = RemoteImeAutoTrigger()
        expect(imeFocusTrigger.onTextInputFocus(focused: true, nowMs: 1_000) == .none, "passive input.text_focus never opens IME")
        expect(
            imeFocusTrigger.onPrimaryTap(nowMs: 2_000, isTrackpad: false, currentCursorShape: "none", tapX: 0.5, tapY: 0.8, prevCursorX: 0.5, prevCursorY: 0.8) == .none,
            "tap while cursor is hidden arms pending wait"
        )
        expect(imeFocusTrigger.onTextInputFocus(focused: true, nowMs: 2_140) == .openNow, "host input.text_focus opens IME even when cursor stayed none/default")
        expect(imeFocusTrigger.onTextInputFocus(focused: true, nowMs: 2_200) == .none, "consumed tap does not double-open on duplicate focus pulse")

        // iOS VideoToolbox HEVC Annex-B parser & hardware-encoder recommendation policy
        expect(
            VideoCodecNegotiation.h265CodecParameters["profile-id"] == "1" &&
            VideoCodecNegotiation.h265CodecParameters["tier-flag"] == "0" &&
            VideoCodecNegotiation.h265CodecParameters["tx-mode"] == "SRST",
            "h265CodecParameters matches Pion HEVCMainFmtp"
        )
        let sampleVPS = Data([0x40, 0x01, 0x0c, 0x01, 0xff, 0xff, 0x01, 0x60])
        let sampleSPS = Data([0x42, 0x01, 0x01, 0x01, 0x60, 0x00, 0x00, 0x03])
        let samplePPS = Data([0x44, 0x01, 0xc1, 0x72, 0x86, 0x0c, 0x42, 0x24])
        let sampleIDR = Data([0x26, 0x01, 0xaf, 0x11, 0x22, 0x33])
        var hevcKey = Data([0x00, 0x00, 0x00, 0x01])
        hevcKey.append(sampleVPS)
        hevcKey.append(contentsOf: [0x00, 0x00, 0x01])
        hevcKey.append(sampleSPS)
        hevcKey.append(contentsOf: [0x00, 0x00, 0x00, 0x01])
        hevcKey.append(samplePPS)
        hevcKey.append(contentsOf: [0x00, 0x00, 0x00, 0x01, 0x46, 0x01, 0x50]) // AUD skipped
        hevcKey.append(contentsOf: [0x00, 0x00, 0x00, 0x01])
        hevcKey.append(sampleIDR)
        let parsedHevc = VideoCodecConfigParser.parseHEVCAnnexBFrame(hevcKey)
        expect(
            parsedHevc.vps == sampleVPS &&
            parsedHevc.sps == sampleSPS &&
            parsedHevc.pps == samplePPS &&
            parsedHevc.containsIRAP &&
            parsedHevc.hasVCLSlice &&
            parsedHevc.hvccPayload == Data([0x00, 0x00, 0x00, 0x06]) + sampleIDR &&
            parsedHevc.preDecodeAction(isKeyframe: true, hasActiveSession: false) == .decode,
            "parseHEVCAnnexBFrame extracts VPS/SPS/PPS, skips AUD, and emits 4-byte HVCC payload"
        )
        let corruptHevc = VideoCodecConfigParser.parseHEVCAnnexBFrame(Data([0x12, 0x34, 0x56, 0x78, 0x9a]))
        expect(
            corruptHevc.preDecodeAction(isKeyframe: true, hasActiveSession: true) == .requestKeyframe &&
            corruptHevc.preDecodeAction(isKeyframe: false, hasActiveSession: false) == .requestKeyframe &&
            corruptHevc.preDecodeAction(isKeyframe: false, hasActiveSession: true) == .acceptWithoutDecode,
            "corrupt/non-Annex-B HEVC requests keyframe when needed"
        )
        let seiAndParams = VideoCodecConfigParser.parseHEVCAnnexBFrame(
            Data([0x00, 0x00, 0x00, 0x01]) + sampleVPS + Data([0x00, 0x00, 0x00, 0x01, 0x4e, 0x01, 0x05, 0x01, 0xaa])
        )
        expect(
            !seiAndParams.hasVCLSlice &&
            seiAndParams.preDecodeAction(isKeyframe: true, hasActiveSession: false) == .acceptWithoutDecode,
            "VPS+SEI without VCL slice is accepted without calling VideoToolbox"
        )
        let macRec = VideoCodecNegotiation.resolveHostCodecRecommendation(
            selectedCodec: .av1,
            activeCodec: .av1,
            negotiatedCodecs: [.hevc, .av1, .h264],
            remoteHardwareEncoders: [.hevc, .h264],
            localHardwareDecodeCodecs: [.hevc, .av1, .h264]
        )
        expect(
            macRec == HostCodecRecommendation(activeCodec: .av1, hostUsesSoftwareEncoding: true, localUsesSoftwareDecode: false),
            "recommends hardware HEVC when Mac host encodes AV1 on CPU"
        )
        expect(
            VideoCodecNegotiation.resolveHostCodecRecommendation(
                selectedCodec: .av1,
                activeCodec: .av1,
                negotiatedCodecs: [.hevc, .av1, .h264],
                remoteHardwareEncoders: [.hevc, .av1, .h264],
                localHardwareDecodeCodecs: [.hevc, .av1, .h264]
            ) == nil,
            "does not warn when both host and client have hardware AV1"
        )

        // iOS software I420 upload ring keeps GPU-busy slots retired until completion.
        var uploadRing = SoftwareFrameUploadRing(capacity: 3)
        expect(uploadRing.freeSlotCount == 3, "upload ring starts with three free slots")
        let slotA = uploadRing.acquire()
        let slotB = uploadRing.acquire()
        let slotC = uploadRing.acquire()
        expect(
            slotA != nil && slotB != nil && slotC != nil &&
            Set([slotA!, slotB!, slotC!]).count == 3 &&
            uploadRing.acquire() == nil,
            "upload ring hand out three distinct slots without blocking"
        )
        uploadRing.cancelAcquire(slotC!)
        expect(
            uploadRing.freeSlotCount == 1 &&
            uploadRing.acquire() == slotC &&
            uploadRing.freeSlotCount == 0,
            "cancelAcquire returns an unpublished upload slot"
        )
        uploadRing.cancelAcquire(slotC!)
        uploadRing.activate(slotA!)
        uploadRing.retainForDraw(slotA!)
        uploadRing.retainForDraw(slotA!)
        uploadRing.activate(slotB!)
        expect(
            uploadRing.activeSlot == slotB &&
            uploadRing.freeSlotCount == 1 &&
            !uploadRing.releaseAfterDraw(slotA!) &&
            uploadRing.releaseAfterDraw(slotA!) &&
            uploadRing.freeSlotCount == 2,
            "replaced upload slot stays retired until all GPU draws finish"
        )
        uploadRing.retainForDraw(slotB!)
        expect(
            !uploadRing.clearActive() &&
            uploadRing.activeSlot == nil &&
            uploadRing.freeSlotCount == 2 &&
            uploadRing.releaseAfterDraw(slotB!) &&
            uploadRing.freeSlotCount == 3,
            "hardware frame transition retires software slot until GPU completes"
        )
        let idle = uploadRing.acquire()!
        uploadRing.activate(idle)
        let replacement = uploadRing.acquire()!
        expect(
            uploadRing.activate(replacement) &&
            uploadRing.activeSlot == replacement &&
            uploadRing.freeSlotCount == 2,
            "replacing idle active upload slot frees it immediately"
        )

        // Mobile Agent top bar subtitle combines Agent and workspace without duplicating fallback title.
        let claudeDesc = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true)
        let subFull = AgentSessionState(
            agents: [claudeDesc],
            selectedAgentId: "claude",
            selectedCwd: "/work/deskpeer",
            messages: [AgentChatMessage(id: "u1", role: .user, text: "Fix layout")]
        )
        expect(
            AgentProjectTreeBuilder.currentTopBarSubtitle(state: subFull) == "Claude Code · deskpeer",
            "top bar subtitle formats agent name and workspace"
        )
        let subDup = AgentSessionState(selectedAgentId: "", selectedCwd: "/work/deskpeer")
        expect(
            AgentProjectTreeBuilder.currentTopBarSubtitle(state: subDup).isEmpty,
            "top bar subtitle suppresses duplicate workspace fallback title"
        )
        let subAgentFallback = AgentSessionState(agents: [claudeDesc], selectedAgentId: "claude", selectedCwd: "")
        expect(
            AgentProjectTreeBuilder.currentTopBarSubtitle(state: subAgentFallback).isEmpty,
            "top bar subtitle suppresses duplicate agent fallback title when cwd and messages are empty"
        )

        // Batch A verification: SessionKind.portForward, Permissions.forSessionKind, multi-turn taskId, worktree Cwd, dirs/history reqId isolation
        expect(
            SessionKind.normalize("port_forward") == .portForward &&
            Permissions.forSessionKind(.files).files &&
            !Permissions.forSessionKind(.files).agentCLI &&
            Permissions.forSessionKind(.shell).terminal &&
            Permissions.forSessionKind(.desktop).screen,
            "SessionKind.portForward and guest escalation permission remapping"
        )
        var mt = AgentSessionState(agents: [claudeDesc], selectedAgentId: "claude", selectedCwd: "/repo", useWorktree: true)
        mt = AgentStreamReducer.appendUserPrompt(state: mt, runId: "mt-1", prompt: "Turn 1")
        mt = AgentStreamReducer.reduce(
            state: mt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "mt-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "c-mt", seq: 3),
                taskId: "mt-1",
                seq: 3,
                branch: "dp/mt-1",
                worktreePath: "/repo/.deskpeer-worktrees/mt-1"
            )
        )
        expect(mt.effectiveInspectionCwd == "/repo/.deskpeer-worktrees/mt-1", "worktree path overrides effectiveInspectionCwd")
        mt = AgentStreamReducer.appendUserPrompt(state: mt, runId: "mt-2", prompt: "Turn 2")
        expect(mt.activeTaskId == "mt-2" && mt.lastSeq == 0, "Turn 2 rotates activeTaskId and resets lastSeq")
        mt = AgentStreamReducer.reduce(
            state: mt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "mt-2",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ok-turn-2", seq: 1),
                taskId: "mt-2",
                seq: 1
            )
        )
        expect(mt.messages.last?.text == "ok-turn-2", "Turn 2 receives live text_delta after Turn 1 discarded")

        // Batch B verification: total_tools, reconnect task_subscribed restoration, tool summary dedupe, multi-approvals
        let hmB = try? Wire.decoder.decode(
            AgentHistoryMessage.self,
            from: Data(#"{"role":"assistant","text":"hi","total_tools":82,"tools":[{"name":"edit_file","summary":"./x.go","status":"done"}]}"#.utf8)
        )
        expect(hmB?.totalTools == 82, "AgentHistoryMessage decodes total_tools")
        expect(
            AgentToolActivityHelper.classify("listfiles") == "search" &&
            AgentToolActivityHelper.classify("create") == "edit" &&
            AgentLiveProgressHelper.displayTool(AgentToolItem(id: "w1", name: "terminal", summary: "/bin/sh -c 'echo ok'", status: .running)).summary == "echo ok",
            "Batch B tool classification and terminal shell unwrap parity"
        )
        let recon = AgentStreamReducer.prepareForReconnect(state: mt)
        expect(!(recon.messages.last?.isCancelled ?? true), "prepareForReconnect does not mark task-backed run cancelled")

        // Batch C verification: streaming markdown prefix cache, 32 MiB byte-bounded cache, and haptic cue key
        let mdCache = AgentMarkdownCache(maxEntries: 8)
        let streamSample = "# Title\n\nIntro `code`.\n\n```go\nvar x = 1\n```\n\nTrailing line"
        let s1 = mdCache.parseBlocks("# Title\n\nIntro `co")
        let s2 = mdCache.parseBlocks(streamSample)
        let s3 = mdCache.parseBlocks(streamSample)
        expect(
            s1 == AgentMarkdownParser.parseBlocks("# Title\n\nIntro `co") &&
            s2 == AgentMarkdownParser.parseBlocks(streamSample) &&
            s3 == s2 &&
            mdCache.stats.prefixHits >= 1 &&
            mdCache.stats.exactHits >= 1,
            "AgentMarkdownCache reuses completed streaming prefixes and memoizes repeated ticks"
        )

        let byteCache = AgentByteBoundedCache<Int>(maxBytes: 32 * 1024 * 1024, maxEntries: 16)
        _ = byteCache.put(id: "a", byteCost: 20 * 1024 * 1024, value: 1)
        _ = byteCache.put(id: "b", byteCost: 20 * 1024 * 1024, value: 2)
        expect(
            byteCache.totalBytes <= 32 * 1024 * 1024 &&
            byteCache.value(for: "a") == nil &&
            byteCache.value(for: "b") == 2,
            "AgentByteBoundedCache enforces 32 MiB byte cap via LRU eviction"
        )
        byteCache.clear()
        expect(byteCache.totalBytes == 0 && byteCache.entryCount == 0, "AgentByteBoundedCache clear() resets bytes and entries")

        // Background persistence across conversation switches + live re-attach verification
        var bgSt = AgentStreamReducer.reduce(
            state: AgentSessionState(),
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: [AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)],
                    allowedRoots: ["/repo"],
                    defaultAgentId: "claude",
                    defaultCwd: "/repo",
                    recentSessions: [AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-a", title: "Conv A", updatedAt: 50)],
                    supportsTasks: true
                )
            )
        )
        bgSt = AgentStreamReducer.openHistory(
            state: bgSt,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-a", title: "Conv A")
        )
        bgSt = AgentStreamReducer.appendUserPrompt(state: bgSt, runId: "bg-run-a", prompt: "Keep running in background")
        bgSt = AgentStreamReducer.startNewConversation(state: bgSt)
        expect(bgSt.activeRunId == nil && bgSt.discardedRunIds.contains("bg-run-a") && bgSt.detachedRuns["bg-run-a"]?.prompt == "Keep running in background", "New Chat detaches active run without marking cancelled")
        bgSt = AgentStreamReducer.appendUserPrompt(state: bgSt, runId: "bg-run-b", prompt: "Second concurrent chat")
        bgSt = AgentStreamReducer.reduce(
            state: bgSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "bg-run-a",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "LEAK", seq: 9),
                taskId: "bg-run-a",
                seq: 9
            )
        )
        expect(bgSt.lastSeq == 0 && !bgSt.messages.contains(where: { $0.text.contains("LEAK") }), "Detached background live events never leak or advance foreground lastSeq")

        // Switch back to Conv A: history_messages + task_subscribed + replay merges prior history + single user bubble + live streaming assistant bubble
        bgSt = AgentStreamReducer.openHistory(
            state: bgSt,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-a", title: "Conv A")
        )
        bgSt = AgentStreamReducer.reduce(
            state: bgSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "bg-run-b",
                agentId: "claude",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindSessionInit, conversationId: "conv-b-new"),
                taskId: "bg-run-b"
            )
        )
        expect(bgSt.conversationId == "conv-a" && bgSt.recentSessions.contains(where: { $0.conversationId == "conv-b-new" }), "Detached session_init upserts new conversation into recentSessions without clobbering active chat")
        bgSt = AgentStreamReducer.reduce(
            state: bgSt,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                agentId: "claude",
                conversationId: "conv-a",
                messages: [
                    AgentHistoryMessage(role: "user", text: "Prior Q"),
                    AgentHistoryMessage(role: "assistant", text: "Prior A"),
                    AgentHistoryMessage(role: "user", text: "Keep running in background"),
                    AgentHistoryMessage(role: "assistant", text: "Partial", inProgress: true),
                ],
                totalMessages: 4
            )
        )
        let bgTaskA = AgentTaskSummary(
            taskId: "bg-run-a",
            runId: "bg-run-a",
            agentId: "claude",
            cwd: "/repo",
            conversationId: "conv-a",
            title: "Keep running in background",
            status: AgentCockpitPolicy.taskStatusRunning,
            lastSeq: 1
        )
        bgSt = AgentStreamReducer.reduce(
            state: bgSt,
            message: AgentMessage(type: AgentMessage.typeTaskSubscribed, taskId: "bg-run-a", lastSeq: 1, task: bgTaskA)
        )
        bgSt = AgentStreamReducer.reduce(
            state: bgSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "bg-run-a",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Live reattached answer", seq: 1),
                taskId: "bg-run-a",
                seq: 1,
                replay: true
            )
        )
        expect(
            bgSt.activeRunId == "bg-run-a" &&
            bgSt.isRunning &&
            bgSt.messages.count == 4 &&
            bgSt.messages[2].role == .user &&
            bgSt.messages[2].text == "Keep running in background" &&
            bgSt.messages[3].role == .assistant &&
            bgSt.messages[3].isStreaming &&
            bgSt.messages[3].text == "Live reattached answer",
            "Re-attaching running conversation merges settled history + deduplicated user prompt + live streaming assistant bubble"
        )

        // Rapid navigation hijack guard + pre-replay live seq=4 race guard
        bgSt = AgentStreamReducer.openHistory(state: bgSt, item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-a", title: "Conv A"))
        bgSt = AgentStreamReducer.startNewConversation(state: bgSt)
        var bgTaskA4 = bgTaskA
        bgTaskA4.lastSeq = 4
        bgSt = AgentStreamReducer.reduce(state: bgSt, message: AgentMessage(type: AgentMessage.typeTaskSubscribed, taskId: "bg-run-a", lastSeq: 4, task: bgTaskA4))
        expect(bgSt.conversationId.isEmpty && bgSt.activeRunId == nil && bgSt.messages.isEmpty, "Stale task_subscribed after rapid New Chat does not hijack view")

        bgSt = AgentStreamReducer.openHistory(state: bgSt, item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-a", title: "Conv A"))
        bgSt = AgentStreamReducer.reduce(
            state: bgSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "bg-run-a",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "4", seq: 4),
                taskId: "bg-run-a",
                seq: 4,
                replay: false
            )
        )
        bgSt = AgentStreamReducer.reduce(state: bgSt, message: AgentMessage(type: AgentMessage.typeTaskUpdate, taskId: "bg-run-a", task: bgTaskA4))
        bgSt = AgentStreamReducer.reduce(state: bgSt, message: AgentMessage(type: AgentMessage.typeTaskSubscribed, taskId: "bg-run-a", lastSeq: 4, task: bgTaskA4))
        for s in Int64(1)...Int64(4) {
            bgSt = AgentStreamReducer.reduce(
                state: bgSt,
                message: AgentMessage(
                    type: AgentMessage.typeEvent,
                    runId: "bg-run-a",
                    event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "\(s)", seq: s),
                    taskId: "bg-run-a",
                    seq: s,
                    replay: true
                )
            )
        }
        expect(bgSt.messages.last?.text == "1234" && bgSt.lastSeq == 4 && !bgSt.awaitingReattachReplay, "Pre-replay live event + task_update never drops background replay 1..4")

        // CR #1 & CR #7 verification: background completion sync, fast-finish history_messages race, task_not_found recovery, and selectAgent/selectWorkspace cleanup
        let codexDesc = AgentDescriptor(id: "codex", name: "OpenAI Codex", available: true, supportsStream: true, supportsPty: true)
        var crBase = AgentStreamReducer.reduce(
            state: AgentSessionState(),
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: [claudeDesc, codexDesc],
                    allowedRoots: ["/repo", "/other"],
                    defaultAgentId: "claude",
                    defaultCwd: "/repo",
                    supportsTasks: true
                )
            )
        )
        crBase = AgentStreamReducer.openHistory(state: crBase, item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-cr1", title: "CR1"))
        crBase = AgentStreamReducer.appendUserPrompt(state: crBase, runId: "cr1-bg", prompt: "BG finish")
        crBase = AgentStreamReducer.reduce(
            state: crBase,
            message: AgentMessage(
                type: AgentMessage.typeTaskUpdate,
                taskId: "cr1-bg",
                task: AgentTaskSummary(taskId: "cr1-bg", runId: "cr1-bg", agentId: "claude", cwd: "/repo", conversationId: "conv-cr1", title: "BG finish", status: AgentCockpitPolicy.taskStatusRunning)
            )
        )
        crBase = AgentStreamReducer.startNewConversation(state: crBase)
        crBase = AgentStreamReducer.reduce(
            state: crBase,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "cr1-bg",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "conv-cr1", exitCode: 0),
                taskId: "cr1-bg"
            )
        )
        expect(crBase.detachedRuns["cr1-bg"] == nil && crBase.tasks.first(where: { $0.taskId == "cr1-bg" })?.status == AgentCockpitPolicy.taskStatusDone, "CR #1A: detached turn_done marks task done and removes detachedRuns entry")

        var fastRace = crBase
        fastRace.tasks = [AgentTaskSummary(taskId: "cr1-fast", runId: "cr1-fast", agentId: "claude", cwd: "/repo", conversationId: "conv-fast", title: "Fast Q", status: AgentCockpitPolicy.taskStatusRunning)]
        fastRace = AgentStreamReducer.openHistory(state: fastRace, item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-fast", title: "Fast"))
        fastRace.pendingHistoryLoadRequestId = "req-fast"
        fastRace = AgentStreamReducer.reduce(
            state: fastRace,
            message: AgentMessage(
                type: AgentMessage.typeTaskSubscribed,
                taskId: "cr1-fast",
                task: AgentTaskSummary(taskId: "cr1-fast", runId: "cr1-fast", agentId: "claude", cwd: "/repo", conversationId: "conv-fast", title: "Fast Q", status: AgentCockpitPolicy.taskStatusDone)
            )
        )
        fastRace = AgentStreamReducer.reduce(
            state: fastRace,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                requestId: "req-fast",
                agentId: "claude",
                conversationId: "conv-fast",
                messages: [
                    AgentHistoryMessage(role: "user", text: "Old Q"),
                    AgentHistoryMessage(role: "assistant", text: "Old A"),
                    AgentHistoryMessage(role: "user", text: "Fast Q"),
                    AgentHistoryMessage(role: "assistant", text: "Fast A"),
                ],
                totalMessages: 4
            )
        )
        expect(fastRace.messages.map(\.text) == ["Old Q", "Old A", "Fast Q", "Fast A"], "CR #1B: history_messages after fast-finish task_subscribed(done) loads full transcript without drop or duplication")

        var evictedSt = crBase
        evictedSt.tasks = [AgentTaskSummary(taskId: "cr1-ev", runId: "cr1-ev", agentId: "claude", cwd: "/repo", conversationId: "conv-ev", title: "Ev Q", status: AgentCockpitPolicy.taskStatusRunning)]
        evictedSt = AgentStreamReducer.openHistory(state: evictedSt, item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-ev", title: "Ev"))
        evictedSt = AgentStreamReducer.reduce(state: evictedSt, message: AgentMessage(type: AgentMessage.typeError, error: "task not found", errorCode: "task_not_found"))
        expect(evictedSt.activeRunId == nil && !evictedSt.awaitingReattachReplay && evictedSt.errorBanner == nil && evictedSt.messages.allSatisfy({ !$0.isStreaming }), "CR #1C: task_not_found during reattach settles spinner without bogus error banner")

        var cr7St = crBase
        cr7St.activeRunId = "cr7-orig"
        cr7St.activeTaskId = "cr7-orig"
        cr7St.messages = [
            AgentChatMessage(id: "cr7-orig-u", runId: "cr7-orig", role: .user, text: "Prompt"),
            AgentChatMessage(id: "cr7-orig", runId: "cr7-orig", role: .assistant, isStreaming: true, agentId: "", agentName: ""),
        ]
        cr7St.statusBanner = "Busy"
        cr7St.pendingApproval = AgentApprovalRequest(id: "ap-cr7", title: "Approve")
        cr7St.pendingQuestion = AgentQuestionRequest(id: "q-cr7", title: "Ask")
        cr7St.steerTargetDispatchId = "disp-cr7"
        cr7St.armedCrewAction = AgentCrewPolicy.actionApplyIntegration
        cr7St.armedCrewActionAtMs = 500
        let cr7Switched = AgentStreamReducer.selectAgent(state: cr7St, agentId: "codex")
        expect(
            cr7Switched.detachedRuns["cr7-orig"]?.agentId == "claude" &&
            cr7Switched.messages.isEmpty &&
            cr7Switched.statusBanner == nil &&
            cr7Switched.pendingApproval == nil &&
            cr7Switched.pendingQuestion == nil &&
            cr7Switched.steerTargetDispatchId == nil &&
            cr7Switched.armedCrewAction.isEmpty &&
            cr7Switched.armedCrewActionAtMs == 0,
            "CR #7: selectAgent detaches under original agentId and clears messages, banners, approvals, questions, and steer/armed state"
        )

        try verifyAgentUxFourPillars()
    }

    static func verifyAgentUxFourPillars() throws {
        let claude = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)
        var st = AgentSessionState(
            catalogLoaded: true,
            agents: [claude],
            allowedRoots: ["/work/app"],
            selectedAgentId: "claude",
            selectedCwd: "/work/app",
            conversationId: "conv-fg",
            supportsTasks: true
        )

        // Pillar 1: 1:1 chronological interleaved timeline (live stream + history_messages restore + fallback)
        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "r-tl", prompt: "Inspect & patch")
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindThinkingDelta, text: "Plan first")))
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Checking files.")))
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, tool: AgentToolCall(id: "t1", name: "read_file", summary: "a.swift", status: "running"))))
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, tool: AgentToolCall(id: "t2", name: "read_file", summary: "b.swift", status: "running"))))
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, tool: AgentToolCall(id: "t1", status: "success"))))
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, tool: AgentToolCall(id: "t2", status: "success"))))
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Need permission.")))
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindApprovalRequest, approval: AgentApprovalRequest(id: "ap-1", title: "Run test"))))
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, tool: AgentToolCall(id: "t3", name: "bash", summary: "swift test", status: "running"))))
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindQuestionRequest, question: AgentQuestionRequest(id: "q-1", title: "Confirm target"))))
        st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-tl", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "All green.")))

        let liveAsst = st.messages.last!
        let timeline = AgentMessageTimelineBuilder.build(from: liveAsst)
        expect(timeline.count == 8, "Interleaved timeline builds 8 chronological items")
        if timeline.count == 8 {
            if case .thinking(_, let th) = timeline[0] { expect(th == "Plan first", "Timeline[0] is thinking") } else { expect(false, "Timeline[0] expected thinking") }
            if case .text(_, let t0) = timeline[1] { expect(t0 == "Checking files.", "Timeline[1] is intro text") } else { expect(false, "Timeline[1] expected text") }
            if case .toolGroup(_, let g1) = timeline[2] { expect(g1.map(\.id) == ["t1", "t2"], "Timeline[2] groups contiguous tools t1,t2") } else { expect(false, "Timeline[2] expected toolGroup") }
            if case .text(_, let t1) = timeline[3] { expect(t1 == "Need permission.", "Timeline[3] is middle text") } else { expect(false, "Timeline[3] expected text") }
            if case .approval(_, let ap) = timeline[4] { expect(ap.id == "ap-1", "Timeline[4] is approval") } else { expect(false, "Timeline[4] expected approval") }
            if case .toolGroup(_, let g2) = timeline[5] { expect(g2.map(\.id) == ["t3"], "Timeline[5] is single tool t3") } else { expect(false, "Timeline[5] expected single toolGroup") }
            if case .question(_, let q) = timeline[6] { expect(q.id == "q-1", "Timeline[6] is question") } else { expect(false, "Timeline[6] expected question") }
            if case .text(_, let t2) = timeline[7] { expect(t2 == "All green.", "Timeline[7] is final text") } else { expect(false, "Timeline[7] expected text") }
        }

        var histSt = AgentStreamReducer.openHistory(state: st, item: AgentHistoryItem(agentId: "claude", cwd: "/work/app", conversationId: "conv-hist", title: "Hist"))
        histSt.pendingHistoryLoadRequestId = "hl-blocks"
        histSt = AgentStreamReducer.reduce(
            state: histSt,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                requestId: "hl-blocks",
                agentId: "claude",
                conversationId: "conv-hist",
                messages: [
                    AgentHistoryMessage(role: "user", text: "Hi"),
                    AgentHistoryMessage(
                        role: "assistant",
                        text: "First\n\nSecond",
                        thinking: "Deep",
                        tools: [
                            AgentHistoryToolItem(id: "", name: "read", summary: "f1", status: "success"),
                            AgentHistoryToolItem(id: "call-2", name: "edit", summary: "f2", status: "success"),
                        ],
                        blocks: [
                            AgentHistoryBlock(kind: "thinking", text: "Deep"),
                            AgentHistoryBlock(kind: "text", text: "First"),
                            AgentHistoryBlock(kind: "tool", toolId: "ht-1"),
                            AgentHistoryBlock(kind: "tool", toolId: "call-2"),
                            AgentHistoryBlock(kind: "text", text: "Second"),
                        ]
                    ),
                ]
            )
        )
        let histItems = AgentMessageTimelineBuilder.build(from: histSt.messages[1])
        expect(histItems.count == 4, "History blocks restore 1:1 into thinking -> text -> toolGroup(2) -> text")

        // Pillar 2: Non-destructive disconnect/reconnect + post-catalog auto-resume + UserDefaults store + auto-reconnect policy
        var dropSt = st
        dropSt.detachedRuns["bg-keep"] = AgentDetachedRun(runId: "bg-keep", taskId: "bg-keep", agentId: "claude", cwd: "/work/app", conversationId: "conv-bg", prompt: "Background job")
        dropSt.tasks = [AgentTaskSummary(taskId: "bg-keep", runId: "bg-keep", agentId: "claude", cwd: "/work/app", conversationId: "conv-bg", title: "Background job", status: "running")]
        let paused = AgentStreamReducer.pauseForTransportDisconnect(state: dropSt)
        let prepped = AgentStreamReducer.prepareForReconnect(state: paused)
        expect(
            prepped.activeRunId == "r-tl" &&
            prepped.activeTaskId == "r-tl" &&
            !prepped.discardedRunIds.contains("r-tl") &&
            prepped.detachedRuns["bg-keep"] != nil &&
            prepped.tasks.count == 1 &&
            prepped.messages.last?.isStreaming == true &&
            prepped.messages.last?.error == nil &&
            prepped.messages.last?.tools.last?.status == .running &&
            prepped.messages.last?.statusText == AgentStreamReducer.reconnectingBackgroundStatusText,
            "prepareForReconnect & pauseForTransportDisconnect preserve activeRunId, detachedRuns, tasks, and running tool without red error"
        )

        let activeHostTask = AgentTaskSummary(taskId: "host-t9", runId: "host-t9", agentId: "claude", agentName: "Claude Code", cwd: "/work/app", conversationId: "conv-host-9", title: "Host running", status: "running", updatedAt: 200)
        let freshCat = AgentCatalog(agents: [claude], allowedRoots: ["/work/app"], defaultAgentId: "claude", defaultCwd: "/work/app", supportsTasks: true, activeTasks: [activeHostTask])
        let afterFreshCat = AgentStreamReducer.reduce(state: AgentSessionState(), message: AgentMessage(type: AgentMessage.typeCatalog, catalog: freshCat))
        let freshPlan = AgentPostCatalogPlan.plan(beforeCatalog: AgentSessionState(), afterCatalog: afterFreshCat, catalog: freshCat)
        expect(freshPlan.adoptTask?.taskId == "host-t9" && freshPlan.subscribeTaskId == "host-t9" && freshPlan.loadHistoryConversationId == "conv-host-9", "Fresh reopen auto-attaches active non-worker host task")

        let suiteName = "deskpeer.verify.lastsession.\(UUID().uuidString)"
        if let suite = UserDefaults(suiteName: suiteName) {
            defer { suite.removePersistentDomain(forName: suiteName) }
            AgentLastSessionStore.save(deviceId: "dev-1", cwd: "/work/app", agentId: "claude", conversationId: "conv-saved", defaults: suite)
            let loaded = AgentLastSessionStore.load(deviceId: "dev-1", defaults: suite)
            let seeded = AgentLastSessionStore.seedInitialState(from: loaded)
            expect(seeded?.selectedCwd == "/work/app" && seeded?.selectedAgentId == "claude" && seeded?.conversationId == "conv-saved", "AgentLastSessionStore persists and seeds per-device last session")
        }
        expect(
            AgentAutoReconnectPolicy.shouldAutoReconnectAgentDrop(everConnected: true, attempt: 0, isGuest: false, hasPin: false, isUnexpectedDrop: true) &&
            !AgentAutoReconnectPolicy.shouldAutoReconnectAgentDrop(everConnected: true, attempt: 3, isGuest: false, hasPin: false, isUnexpectedDrop: true) &&
            !AgentAutoReconnectPolicy.shouldForceTurn(wasForceTurn: false, attempt: 1, hasTurnAvailable: true) &&
            AgentAutoReconnectPolicy.shouldForceTurn(wasForceTurn: false, attempt: 2, hasTurnAvailable: true),
            "AgentAutoReconnectPolicy enforces 3 attempts and P2P->TURN fallback"
        )

        // Pillar 3: Background conversation live badges, unreadDoneConversationIds & cross-conversation Needs-You banner
        var badgeSt = prepped
        badgeSt.conversationId = "conv-fg"
        badgeSt.tasks = [
            AgentTaskSummary(taskId: "t-ap", runId: "t-ap", agentId: "claude", cwd: "/work/app", conversationId: "conv-ap", title: "<USER_REQUEST>Approve deploy</USER_REQUEST>", status: "awaiting_approval", updatedAt: 50),
            AgentTaskSummary(taskId: "t-run", runId: "t-run", agentId: "claude", cwd: "/work/app", conversationId: "conv-run", title: "Agent task", status: "running", updatedAt: 40),
        ]
        expect(AgentBackgroundStatusHelper.badge(forConversationId: "conv-ap", in: badgeSt) == .awaitingApproval, "Background awaiting_approval badge")
        expect(AgentBackgroundStatusHelper.badge(forConversationId: "conv-run", in: badgeSt) == .running, "Background running badge")
        let banner = AgentBackgroundStatusHelper.backgroundNeedsYouBanner(in: badgeSt)
        expect(banner?.conversationId == "conv-ap" && banner?.title == "Approve deploy", "Needs-You banner picks awaiting_approval background conversation with sanitized title")

        badgeSt = AgentStreamReducer.reduce(
            state: badgeSt,
            message: AgentMessage(
                type: AgentMessage.typeTaskUpdate,
                taskId: "t-run",
                task: AgentTaskSummary(taskId: "t-run", runId: "t-run", agentId: "claude", cwd: "/work/app", conversationId: "conv-run", title: "Build", status: "done", updatedAt: 60)
            )
        )
        expect(badgeSt.unreadDoneConversationIds.contains("conv-run") && AgentBackgroundStatusHelper.badge(forConversationId: "conv-run", in: badgeSt) == .unreadDone, "Detached background completion marks unreadDone badge")
        badgeSt = AgentStreamReducer.openHistory(state: badgeSt, item: AgentHistoryItem(agentId: "claude", cwd: "/work/app", conversationId: "conv-run", title: "Build"))
        expect(!badgeSt.unreadDoneConversationIds.contains("conv-run"), "Opening conversation clears unreadDone badge")

        // Pillar 4: Elapsed clock, localized stages, drive-root filtering & title sanitizer
        expect(AgentLiveProgressHelper.formatElapsedClock(seconds: 5) == "00:05" && AgentLiveProgressHelper.formatElapsedClock(seconds: 3665) == "1:01:05", "formatElapsedClock formats mm:ss and h:mm:ss")
        expect(!AgentLiveProgressHelper.localizeStatus("Preparing workspace checkpoint…").isEmpty && !AgentLiveProgressHelper.localizeStatus("Waiting for model response…").isEmpty && !AgentLiveProgressHelper.localizeStatus("Starting Claude Code…").isEmpty, "New host stage statuses localize cleanly")
        expect(AgentPathHelper.isBareFilesystemRoot("C:\\") && AgentPathHelper.isBareFilesystemRoot("D:/") && AgentPathHelper.isBareFilesystemRoot("/") && !AgentPathHelper.isBareFilesystemRoot("/Users/dev/app"), "isBareFilesystemRoot detects bare OS roots only")
        expect(
            AgentTitleSanitizer.sanitize("<USER_REQUEST>Fix Set<String> crash</USER_REQUEST>") == "Fix Set<String> crash" &&
            AgentTitleSanitizer.sanitize("550e8400-e29b-41d4-a716-446655440000").isEmpty &&
            AgentTitleSanitizer.sanitize("Agent task").isEmpty,
            "AgentTitleSanitizer strips XML wrapper tags while keeping generics and rejecting UUID/Agent task"
        )

        // CR2 regressions: public AgentBackgroundReattach, awaitingFreshCatalog gate, sticky-scroll state, decided approval vs question
        expect(
            AgentBackgroundReattach.isActiveTaskStatus("running") &&
            AgentBackgroundReattach.isActiveTaskStatus("awaiting_approval") &&
            AgentBackgroundReattach.isTerminalTaskStatus("done") &&
            !AgentBackgroundReattach.isTerminalTaskStatus("running") &&
            !AgentBackgroundReattach.isTerminalTaskStatus(""),
            "AgentBackgroundReattach.isActiveTaskStatus/isTerminalTaskStatus are public across module boundaries"
        )
        expect(
            paused.catalogLoaded &&
            paused.awaitingFreshCatalog &&
            prepped.catalogLoaded &&
            prepped.awaitingFreshCatalog &&
            !AgentAutoReconnectPolicy.shouldResetReconnectAttempt(phaseConnected: true, agentState: prepped),
            "pauseForTransportDisconnect/prepareForReconnect set awaitingFreshCatalog=true to prevent premature reconnect attempt reset"
        )
        let afterReconnectCat = AgentStreamReducer.reduce(state: prepped, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: freshCat))
        expect(
            !afterReconnectCat.awaitingFreshCatalog &&
            AgentAutoReconnectPolicy.shouldResetReconnectAttempt(phaseConnected: true, agentState: afterReconnectCat),
            "Fresh typeCatalog clears awaitingFreshCatalog and unlocks reconnect attempt reset"
        )

        var scroll = AgentStickyScrollState()
        scroll.handleDrag(translationWidth: 40, translationHeight: 14, now: 1.0)
        expect(scroll.autoFollowBottom, "Horizontal drag never pauses sticky scroll")
        scroll.handleDrag(translationWidth: 2, translationHeight: 18, now: 2.0)
        scroll.handleBottomVisibilityChanged(visible: false, now: 2.1)
        scroll.handleBottomVisibilityChanged(visible: true, now: 3.0)
        expect(!scroll.autoFollowBottom, "Tool-card collapse never snaps back sticky scroll")
        scroll.handleBottomVisibilityChanged(visible: false, now: 3.1)
        scroll.handleDrag(translationWidth: 2, translationHeight: -20, now: 4.0)
        scroll.handleBottomVisibilityChanged(visible: true, now: 4.5)
        expect(scroll.autoFollowBottom, "Active user downward scroll re-engages sticky scroll")

        let decidedApTask = AgentTaskSummary(
            taskId: "t-decided-ap",
            runId: "t-decided-ap",
            agentId: "claude",
            cwd: "/work/app",
            conversationId: "conv-decided-ap",
            title: "Follow-up Q",
            status: AgentCockpitPolicy.taskStatusRunning,
            updatedAt: 999,
            pendingApproval: AgentApprovalRequest(id: "ap-old", title: "Old", decision: "approve"),
            pendingQuestion: AgentQuestionRequest(id: "q-live", title: "Confirm?", status: "")
        )
        let decidedSt = AgentSessionState(
            catalogLoaded: true,
            agents: [claude],
            selectedAgentId: "claude",
            selectedCwd: "/work/app",
            conversationId: "conv-fg",
            supportsTasks: true,
            tasks: [decidedApTask]
        )
        let decidedBanner = AgentBackgroundStatusHelper.backgroundNeedsYouBanner(in: decidedSt)
        expect(
            decidedBanner?.status == AgentCockpitPolicy.taskStatusAwaitingInput &&
            decidedBanner?.isAwaitingApproval == false,
            "Decided pendingApproval paired with pendingQuestion classifies as awaiting_input"
        )
    }
}
