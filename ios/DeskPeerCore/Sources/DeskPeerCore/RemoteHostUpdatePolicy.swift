import Foundation

public struct RemoteUpdateFleetSummary: Equatable, Sendable {
    public let targetVersion: String
    public let outdatedCount: Int
    public let updatableOnlineCount: Int
    public let updatingCount: Int

    public init(
        targetVersion: String,
        outdatedCount: Int,
        updatableOnlineCount: Int,
        updatingCount: Int
    ) {
        self.targetVersion = targetVersion
        self.outdatedCount = outdatedCount
        self.updatableOnlineCount = updatableOnlineCount
        self.updatingCount = updatingCount
    }
}

public enum RemoteHostUpdatePolicy {
    public static func normalizeVersion(_ raw: String) -> String {
        var trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.hasPrefix("v") || trimmed.hasPrefix("V") {
            trimmed.removeFirst()
        }
        guard !trimmed.isEmpty else { return "" }
        let beforeBuild = trimmed.split(separator: "+", maxSplits: 1).first.map(String.init) ?? trimmed
        let core = beforeBuild.split(separator: "-", maxSplits: 1).first.map(String.init) ?? beforeBuild
        let parts = core.split(separator: ".", omittingEmptySubsequences: false)
        guard !parts.isEmpty else { return "" }
        for part in parts {
            if part.isEmpty || !part.allSatisfy(\.isNumber) {
                return ""
            }
        }
        return trimmed
    }

    public static func maxVersion(_ left: String, _ right: String) -> String {
        let a = normalizeVersion(left)
        let b = normalizeVersion(right)
        if a.isEmpty { return b }
        if b.isEmpty { return a }
        return AppUpdateChecker.compareVersions(a, b) >= 0 ? a : b
    }

    public static func isOutdated(hostVersion: String, latestVersion: String) -> Bool {
        let latest = normalizeVersion(latestVersion)
        guard !latest.isEmpty else { return false }
        let host = normalizeVersion(hostVersion)
        guard !host.isEmpty else { return true }
        return AppUpdateChecker.compareVersions(host, latest) < 0
    }

    public static func summarize(devices: [Device], latestVersion: String) -> RemoteUpdateFleetSummary {
        let target = normalizeVersion(latestVersion)
        var outdated = 0
        var updatableOnline = 0
        var updating = 0
        for device in devices {
            guard device.isOwnedRemoteUpdateTarget else { continue }
            let inFlight = device.updateStatus?.isInFlight == true
            if inFlight {
                updating += 1
            }
            if isOutdated(hostVersion: device.appVersion, latestVersion: target) {
                outdated += 1
                if device.online && device.remoteUpdateCapable && !inFlight {
                    updatableOnline += 1
                }
            }
        }
        return RemoteUpdateFleetSummary(
            targetVersion: target,
            outdatedCount: outdated,
            updatableOnlineCount: updatableOnline,
            updatingCount: updating
        )
    }
}
