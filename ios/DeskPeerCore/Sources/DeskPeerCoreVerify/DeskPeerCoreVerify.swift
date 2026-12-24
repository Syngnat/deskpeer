import CryptoKit
import Darwin
import DeskPeerCore
import Foundation

func expect(_ condition: Bool, _ message: String) {
    if !condition {
        fputs("FAIL: \(message)\n", stderr)
        exit(1)
    }
}

@main
struct DeskPeerCoreVerify {
    static func main() async throws {
        try verifyCryptoAndProtocol()
        try verifyInputViewportAndUrls()
        try await verifyNatProbeAndVirtualMouse()
        try await verifyUpdateCheckerAndResumable()
        try await verifyUpdateHardening()
        try await verifyBackgroundDownloader()
        try await verifyParallelIpaDownloadAndErrors()
        try verifyVideoCodecAndMediaPolicy()
        try await verifyNatProbeAdvanced()
        try await verifyEncoderAndTurnNodes()
        try verifyDesktopWarningsAndIme()
        try verifyHeadlessTerminal()
        try await verifyCustomIceAndLanguage()
        try verifyRemoteAgentCliCore()
        try verifyAgentCliFixesCore()
        try verifyDualPaneFileTransfer()
        try verifyUpdateErrorsAndTerminalPaste()
        try verifyMobileMediaCRFixes()
        try verifyAgentAttachments()
        try await verifyUpdateMirrorPolicy()
        try verifyRemoteHostUpdate()
        try verifyPasswordAuthModelsAndErrors()
        try verifyAgentHistoryMessagesRestore()
        try verifyAgentModelEffortAndSlashCommands()
        verifyAgentMarkdownParser()
        verifyAgentProjectTree()

        print("DeskPeerCoreVerify: all checks passed")
    }
}
