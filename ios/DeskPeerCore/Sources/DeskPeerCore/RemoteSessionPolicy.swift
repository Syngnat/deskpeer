import Foundation

public struct MonitorSelectionResult: Equatable, Sendable {
    public let selectedId: Int?
    public let shouldRequestSelect: Bool

    public init(selectedId: Int?, shouldRequestSelect: Bool) {
        self.selectedId = selectedId
        self.shouldRequestSelect = shouldRequestSelect
    }
}

public enum RemoteSessionPolicy {
    public static let errorCodeDesktopUnavailable = "desktop_unavailable"
    public static let errorCodeInputSASService = "input_sas_service_required"
    public static let errorCodeInputSecureDesktop = "input_secure_desktop_required"
    public static let errorCodeInputSecureInput = "input_secure_input"
    public static let errorCodeFileTransfer = Wire.errorCodeFileTransfer
    public static let desktopUnavailableWarningKey = CoreL10n.key("远端桌面视频暂时不可用（正在重新配置采集或处于安全桌面），正在等待恢复…")
    public static var desktopUnavailableWarningText: String { CoreL10n.t(desktopUnavailableWarningKey) }
    public static var sasRequiresServiceWarningText: String {
        CoreL10n.t("Ctrl+Alt+Del 未发送：远端 Windows 系统服务未运行，重启远端 DeskPeer 后将自动恢复。")
    }
    public static var secureDesktopRequiresServiceWarningText: String {
        CoreL10n.t("远端电脑处于 Windows 锁屏或 UAC 界面，因远端系统服务未运行暂时无法操作，重启远端 DeskPeer 后将自动恢复。")
    }
    public static var secureInputWarningText: String {
        CoreL10n.t("远端 Mac 正处于安全输入模式（如密码框、终端安全键盘输入或 1Password），macOS 会拦截模拟按键。请点击远端普通输入框后继续。")
    }

    private static let baseFatalRemoteErrorCodes: Set<String> = [
        "video_failed",
        "screen_permission_required",
        "screen_capture_failed",
    ]

    public static func isTransientDesktopUnavailableMessage(_ message: String?) -> Bool {
        let lower = (message ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !lower.isEmpty else { return false }
        return lower.contains("temporarily unavailable") || lower.contains("waiting to resume")
    }

    public static func isTransientDesktopUnavailableError(code: String?, message: String?) -> Bool {
        if code == errorCodeDesktopUnavailable {
            return true
        }
        return code == "video_failed" && isTransientDesktopUnavailableMessage(message)
    }

    public static func isFatalRemoteError(code: String?, message: String?) -> Bool {
        if isTransientDesktopUnavailableError(code: code, message: message) {
            return false
        }
        guard let code else { return false }
        return baseFatalRemoteErrorCodes.contains(code)
    }

    public static func shouldDeferCodecStallWatchdog(transientDesktopWarningActive: Bool) -> Bool {
        transientDesktopWarningActive
    }

    public static func isSecureDesktopBlockedError(code: String?, message: String?) -> Bool {
        if code == errorCodeInputSecureDesktop {
            return true
        }
        guard code == "input_privilege_required" else { return false }
        let lower = (message ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return lower.contains("lock screen") || lower.contains("deskpeer system service") || lower.contains("background service")
    }

    public static func shouldShowRemoteScreenLockPrompt(
        remoteScreenLocked: Bool,
        keyboardAllowed: Bool,
        keyboardOpen: Bool,
        secureDesktopBlocked: Bool
    ) -> Bool {
        remoteScreenLocked && keyboardAllowed && !keyboardOpen && !secureDesktopBlocked
    }

    public static func localizedRemoteError(code: String?, message: String?) -> String {
        if isTransientDesktopUnavailableError(code: code, message: message) {
            return desktopUnavailableWarningText
        }
        if code == errorCodeInputSASService {
            return sasRequiresServiceWarningText
        }
        if code == errorCodeInputSecureDesktop {
            return secureDesktopRequiresServiceWarningText
        }
        if code == errorCodeInputSecureInput {
            return secureInputWarningText
        }
        if code == errorCodeFileTransfer {
            return FileManagerErrorText.localized(code: code, fallback: message)
        }
        if code == "input_privilege_required", isSecureDesktopBlockedError(code: code, message: message) {
            return secureDesktopRequiresServiceWarningText
        }
        let trimmed = (message ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? CoreL10n.t("被控端返回错误") : trimmed
    }

    /// Resolves the active monitor when the agent sends a `monitors` list.
    /// Keeps a valid existing selection; otherwise prefers the agent's
    /// explicitly reported non-zero active monitor ID, then the primary
    /// monitor, then the first monitor. Requests `monitor.select` when
    /// targeting a non-first primary monitor on an older agent that omitted
    /// `monitor_id`.
    public static func resolveSelectedMonitor(
        monitors: [MonitorInfo],
        currentSelected: Int?,
        reportedMonitorId: Int?
    ) -> MonitorSelectionResult {
        guard let first = monitors.first else {
            return MonitorSelectionResult(selectedId: nil, shouldRequestSelect: false)
        }
        if let currentSelected, monitors.contains(where: { $0.id == currentSelected }) {
            return MonitorSelectionResult(selectedId: currentSelected, shouldRequestSelect: false)
        }
        if let reportedMonitorId, reportedMonitorId > 0, monitors.contains(where: { $0.id == reportedMonitorId }) {
            return MonitorSelectionResult(selectedId: reportedMonitorId, shouldRequestSelect: false)
        }
        let picked = monitors.first(where: { $0.primary == true })?.id ?? first.id
        let shouldRequestSelect = picked != first.id && reportedMonitorId != picked
        return MonitorSelectionResult(selectedId: picked, shouldRequestSelect: shouldRequestSelect)
    }
}
