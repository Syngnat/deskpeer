import Foundation

public enum TerminalInputHelper {
    /// Encodes a single ASCII character with a latched Ctrl modifier into its
    /// corresponding control byte (Ctrl+@ = 0x00, Ctrl+A..Z = 0x01..0x1A,
    /// Ctrl+[ = 0x1B, Ctrl+\ = 0x1C, Ctrl+] = 0x1D, Ctrl+^ = 0x1E, Ctrl+_ = 0x1F,
    /// Ctrl+? = 0x7F).
    public static func encodeCtrlCharacter(_ character: Character) -> Data? {
        let scalars = character.unicodeScalars
        guard scalars.count == 1, let scalar = scalars.first, scalar.value < 0x80 else {
            return nil
        }
        let v = scalar.value
        if v >= 0x61 && v <= 0x7A { // a-z
            return Data([UInt8(v - 0x60)])
        }
        if v >= 0x41 && v <= 0x5A { // A-Z
            return Data([UInt8(v - 0x40)])
        }
        switch v {
        case 0x40, 0x20: // @ or Space -> NUL
            return Data([0x00])
        case 0x5B: // [ -> ESC
            return Data([0x1B])
        case 0x5C: // \ -> FS
            return Data([0x1C])
        case 0x5D: // ] -> GS
            return Data([0x1D])
        case 0x5E: // ^ -> RS
            return Data([0x1E])
        case 0x5F: // _ -> US
            return Data([0x1F])
        case 0x3F: // ? -> DEL
            return Data([0x7F])
        default:
            return nil
        }
    }

    public static func encodeCtrlText(_ text: String) -> Data? {
        if text == " " {
            return encodeCtrlCharacter(" ")
        }
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.count == 1, let first = trimmed.first else {
            return nil
        }
        return encodeCtrlCharacter(first)
    }
}

public enum TerminalFramePolicy {
    /// Returns true if an inbound `ready` / `output` / `exit` terminal frame belongs
    /// to the active `open` request generation (or carries no request_id for legacy hosts).
    public static func shouldAcceptFrame(messageRequestId: String?, activeRequestId: String) -> Bool {
        let incoming = messageRequestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let active = activeRequestId.trimmingCharacters(in: .whitespacesAndNewlines)
        if incoming.isEmpty || active.isEmpty {
            return true
        }
        return incoming == active
    }

    /// Resolves the human-readable shell display label from profile list, shellId, defaultShell, and raw shell name.
    public static func displayShellName(
        shells: [ShellProfile],
        shellId: String,
        defaultShell: String,
        fallbackShell: String
    ) -> String {
        let activeId = shellId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !activeId.isEmpty,
           let matched = shells.first(where: { $0.id == activeId }),
           !matched.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return matched.name
        }
        let fallback = fallbackShell.trimmingCharacters(in: .whitespacesAndNewlines)
        if !fallback.isEmpty {
            return fallback
        }
        let defId = defaultShell.trimmingCharacters(in: .whitespacesAndNewlines)
        if !defId.isEmpty,
           let matched = shells.first(where: { $0.id == defId }),
           !matched.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return matched.name
        }
        if let defProfile = shells.first(where: { $0.isDefault == true }),
           !defProfile.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return defProfile.name
        }
        return activeId.isEmpty ? "Shell" : activeId
    }

    public static func effectiveDefaultShellId(shells: [ShellProfile], defaultShell: String) -> String {
        let explicit = defaultShell.trimmingCharacters(in: .whitespacesAndNewlines)
        if !explicit.isEmpty {
            return explicit
        }
        return shells.first(where: { $0.isDefault == true })?.id ?? ""
    }
}

public enum TerminalErrorText {
    public static var channelNotOpen: String {
        CoreL10n.t("远程终端通道未就绪，请稍候重试。")
    }

    public static func localized(code: String?, fallback: String?) -> String {
        let normCode = code?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
        switch normCode {
        case "disabled", "terminal_disabled", "shell_disabled":
            return CoreL10n.t("目标设备尚未开启远程 Shell 模式，请在电脑端检查安全设置后重试。")
        case "terminal_unsupported", "shell_unsupported", "unsupported":
            return CoreL10n.t("目标设备的操作系统暂不支持远程 Shell 终端。")
        case "policy_error":
            return CoreL10n.t("无法加载目标设备的远程 Shell 策略配置，请检查电脑端配置后重试。")
        case "terminal_not_active", "pty_not_active":
            return CoreL10n.t("远程终端尚未启动或已退出，请重启终端后重试。")
        case "forbidden":
            return CoreL10n.t("当前会话没有执行该操作的权限。")
        case "no_active_console_user":
            return CoreL10n.t("被控端当前没有活动的桌面登录用户，无法启动远程会话。")
        case "shell_not_found", "invalid_shell", "shell_not_allowed", "shell_not_available":
            return CoreL10n.t("所选 Shell 不可用或未在目标电脑上安装。")
        case "too_many_requests":
            return CoreL10n.t("请求过于频繁，请稍候重试。")
        case "invalid_message":
            return CoreL10n.t("消息格式无效，请升级两侧 DeskPeer 后重试。")
        default:
            let trimmed = fallback?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            return trimmed.isEmpty ? CoreL10n.t("远程终端发生错误") : trimmed
        }
    }
}
