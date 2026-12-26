import Foundation

public enum SignalErrorFormatter {
    public static func format(_ raw: String?) -> String {
        let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if trimmed.isEmpty {
            return CoreL10n.t("信令服务返回错误")
        }
        let lower = trimmed.lowercased()
        if lower == "target device is offline" {
            return CoreL10n.t("目标设备当前未连接到信令服务器，请检查目标电脑的网络、代理设置或 DeskPeer 运行状态。")
        }
        if lower.contains("target device has no encryption key") ||
            lower.contains("target device is missing signing key") {
            return CoreL10n.t("目标设备的安全密钥为空或不完整，请重启对方电脑上的 DeskPeer 后重试连接。")
        }
        if lower.contains("dtls fingerprint") ||
            lower.contains("session security verification failed") ||
            lower.contains("missing signing key") {
            return CoreL10n.t("会话安全签名校验失败，请重启本机和目标电脑上的 DeskPeer 后重新连接。")
        }
        if lower.contains("identity is incomplete") ||
            lower.contains("identity is corrupted") ||
            lower.contains("decode identity") ||
            lower.contains("invalid ed25519 private key") ||
            lower.contains("invalid x25519 private key") ||
            lower.contains("identity is required") {
            return CoreL10n.t("本机身份密钥为空或已损坏，重启 DeskPeer 即可自动重建；如仍异常，请退出账号后重新登录。")
        }
        if lower.contains("remote device authentication expired") {
            return CoreL10n.t("目标设备登录凭证已过期，请在目标电脑上重新登录 DeskPeer 后再连接。")
        }
        if lower.contains("remote agent cli mode is not enabled") ||
            lower.contains("agent cli mode is disabled") ||
            lower.contains("remote ai agent mode is not enabled") {
            return CoreL10n.t("目标设备已关闭远程 AI Agent 模式或无权访问，请检查账号登录或宿主机策略后重试。")
        }
        if lower.contains("external guest access to agent cli is disabled") ||
            lower.contains("external guest agent cli access is disabled") ||
            lower.contains("external guest access to ai agent is disabled") {
            return CoreL10n.t("目标设备已禁止外部访客访问远程 AI Agent，请登录同一账号或在电脑端开启访客权限。")
        }
        if lower.contains("no enabled and available agent clis") ||
            lower.contains("no enabled agent clis available") ||
            lower.contains("no enabled and available ai agents") {
            return CoreL10n.t("目标设备暂无已启用且可用的 AI Agent，请在电脑端检查安装与白名单配置。")
        }
        if lower.contains("agent cli policy could not be loaded") ||
            lower.contains("ai agent policy could not be loaded") {
            return CoreL10n.t("无法加载目标设备的 AI Agent 策略配置，请检查电脑端配置后重试。")
        }
        if lower.contains("remote shell mode is not enabled") ||
            lower.contains("shell mode is disabled") ||
            lower.contains("remote shell terminal is disabled") ||
            lower.contains("remote terminal is disabled") {
            return CoreL10n.t("目标设备尚未开启远程 Shell 模式，请在电脑端检查安全设置后重试。")
        }
        if lower.contains("remote shell terminal is not supported") ||
            lower.contains("remote terminal is not supported") ||
            lower.contains("terminal is not supported on this") {
            return CoreL10n.t("目标设备的操作系统暂不支持远程 Shell 终端。")
        }
        if lower.contains("external guest access to shell is disabled") ||
            lower.contains("external guest access to remote shell is disabled") {
            return CoreL10n.t("目标设备已禁止外部访客访问远程 Shell，请登录同一账号或在电脑端开启权限。")
        }
        if lower.contains("file transfer is disabled") {
            return CoreL10n.t("目标设备已关闭文件传输权限，请在电脑端开启后重试。")
        }
        return trimmed
    }
}
