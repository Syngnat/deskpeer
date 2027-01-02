import CryptoKit
import Foundation

public enum Wire {
    public static let version = 1
    public static let subprotocol = "deskpeer.v1"

    public static let typeClientHello = "client.hello"
    public static let typeSessionRequest = "session.request"
    public static let typeSessionAccept = "session.accept"
    public static let typeSessionReject = "session.reject"
    public static let typeSignalOffer = "signal.offer"
    public static let typeSignalAnswer = "signal.answer"
    public static let typeSignalIce = "signal.ice"
    public static let typeSessionEnd = "session.end"
    public static let typePresenceUpdate = "presence.update"
    public static let typePreferencesUpdate = "preferences.update"
    public static let typeDeviceUpdateRequest = "device.update.request"
    public static let typeDeviceUpdateStatus = "device.update.status"
    public static let typePing = "ping"
    public static let typePong = "pong"
    public static let typeError = "error"

    public static let modeAttended = "attended"
    public static let modeUnattended = "unattended"
    public static let modeTrusted = "trusted"

    public static let sessionKindDesktop = "desktop"
    public static let sessionKindAgent = "agent"
    public static let sessionKindShell = "shell"
    public static let sessionKindFiles = "files"
    public static let sessionKindPortForward = "port_forward"
    public static let capabilityAgentCLI = "agent_cli"
    public static let capabilityShell = "shell"
    public static let capabilityFiles = "files"
    public static let capabilityPortForward = "port_forward"
    public static let capabilityRemoteUpdate = "remote_update"

    public static let terminalMsgShells = "shells"
    public static let terminalMsgSetDefault = "set_default"

    public static let channelControl = "control"
    public static let channelInput = "input"
    public static let channelPointer = "pointer"
    public static let channelClipboard = "clipboard"
    public static let channelFiles = "files"
    public static let channelFS = "fs"
    public static let channelAudioSystem = "audio-system"
    public static let channelAudioMic = "audio-mic"
    public static let channelTerminal = "terminal"
    public static let channelAgent = "agent"
    public static let channelPortForward = "port-forward"

    public static let controlTerminalMode = "terminal.mode"
    public static let controlAgentMode = "agent.mode"
    public static let controlFilesMode = "files.mode"
    public static let controlPortForwardMode = "port_forward.mode"
    public static let controlFileProgress = "file.progress"
    public static let controlClipboardApplied = "clipboard.applied"
    public static let controlClipboardFilesOffer = "clipboard.files.offer"
    public static let controlClipboardFilesPrepare = "clipboard.files.prepare"
    public static let controlClipboardFilesAccept = "clipboard.files.accept"
    public static let controlClipboardFilesReady = "clipboard.files.ready"
    public static let controlClipboardFilesPull = "clipboard.files.pull"
    public static let controlMouseLock = "mouse_lock"
    public static let controlCursorShape = "cursor.shape"
    public static let controlTextInputFocus = "input.text_focus"
    public static let controlScreenLockState = "screen.lock_state"
    public static let controlScreenshotRequest = "screen.snapshot.request"
    public static let controlScreenshotChunk = "screen.snapshot.chunk"
    public static let controlScreenshotError = "screen.snapshot.error"
    public static let controlUIWindowsRequest = "ui.windows.request"
    public static let controlUIWindowsResult = "ui.windows.result"
    public static let controlUIFocusWindow = "ui.window.focus"
    public static let controlUIFocusResult = "ui.window.focus.result"
    public static let controlUIMoveWindow = "ui.window.move"
    public static let controlUIMoveResult = "ui.window.move.result"
    public static let controlUITreeRequest = "ui.tree.request"
    public static let controlUITreeResult = "ui.tree.result"
    public static let controlUIActionRequest = "ui.action.request"
    public static let controlUIActionResult = "ui.action.result"
    public static let controlOCRRequest = "screen.ocr.request"
    public static let controlOCRResult = "screen.ocr.result"
    public static let controlMobileListRequest = "mobile.devices.request"
    public static let controlMobileListResult = "mobile.devices.result"
    public static let controlMobileActionRequest = "mobile.action.request"
    public static let controlMobileActionResult = "mobile.action.result"
    public static let controlVideoStats = "video.stats"
    public static let controlLockOnDisconnect = "session.lock_on_disconnect"
    public static let errorCodeAgentCLI = "agent_cli_failed"
    public static let errorCodeFileTransfer = "file_transfer_failed"
    public static let errorCodePortForward = "port_forward_failed"
    public static let errorCodePolicyBlocked = "policy_blocked"

    public static func newId() -> String {
        var bytes = [UInt8](repeating: 0, count: 16)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        return bytes.map { String(format: "%02x", $0) }.joined()
    }

    public static func nowSeconds() -> Int64 {
        Int64(Date().timeIntervalSince1970)
    }

    public static let encoder: JSONEncoder = {
        let enc = JSONEncoder()
        return enc
    }()

    public static let decoder: JSONDecoder = {
        let dec = JSONDecoder()
        return dec
    }()
}

public enum SessionKind: String, Codable, Equatable, CaseIterable, Sendable {
    case desktop = "desktop"
    case files = "files"
    case agent = "agent"
    case shell = "shell"
    case portForward = "port_forward"

    public static func normalize(_ value: String?) -> SessionKind {
        switch (value ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case SessionKind.files.rawValue:
            return .files
        case SessionKind.agent.rawValue:
            return .agent
        case SessionKind.shell.rawValue:
            return .shell
        case SessionKind.portForward.rawValue:
            return .portForward
        default:
            return .desktop
        }
    }
}

public enum DataChannelLabels {
    public static let control = Wire.channelControl
    public static let input = Wire.channelInput
    public static let pointer = Wire.channelPointer
    public static let clipboard = Wire.channelClipboard
    public static let files = Wire.channelFiles
    public static let fs = Wire.channelFS
    public static let audioSystem = Wire.channelAudioSystem
    public static let audioMic = Wire.channelAudioMic
    public static let terminal = Wire.channelTerminal
    public static let agent = Wire.channelAgent
    public static let portForward = Wire.channelPortForward
}

public enum ControlMessageType {
    public static let terminalMode = Wire.controlTerminalMode
    public static let agentMode = Wire.controlAgentMode
    public static let filesMode = Wire.controlFilesMode
    public static let portForwardMode = Wire.controlPortForwardMode
    public static let fileProgress = Wire.controlFileProgress
    public static let clipboardApplied = Wire.controlClipboardApplied
    public static let clipboardFilesOffer = Wire.controlClipboardFilesOffer
    public static let clipboardFilesPrepare = Wire.controlClipboardFilesPrepare
    public static let clipboardFilesAccept = Wire.controlClipboardFilesAccept
    public static let clipboardFilesReady = Wire.controlClipboardFilesReady
    public static let clipboardFilesPull = Wire.controlClipboardFilesPull
    public static let mouseLock = Wire.controlMouseLock
    public static let videoStats = Wire.controlVideoStats
}

public struct Envelope: Codable, Sendable {
    public var v: Int
    public var id: String
    public var type: String
    public var ts: Int64
    public var sessionId: String?
    public var deviceId: String?
    public var targetDeviceId: String?
    public var payload: JSONValue?

    enum CodingKeys: String, CodingKey {
        case v, id, type, ts, payload
        case sessionId = "session_id"
        case deviceId = "device_id"
        case targetDeviceId = "target_device_id"
    }

    public init(
        v: Int = Wire.version,
        id: String = Wire.newId(),
        type: String,
        ts: Int64 = Wire.nowSeconds(),
        sessionId: String? = nil,
        deviceId: String? = nil,
        targetDeviceId: String? = nil,
        payload: JSONValue? = nil
    ) {
        self.v = v
        self.id = id
        self.type = type
        self.ts = ts
        self.sessionId = sessionId
        self.deviceId = deviceId
        self.targetDeviceId = targetDeviceId
        self.payload = payload
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        v = try c.decodeIfPresent(Int.self, forKey: .v) ?? Wire.version
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        ts = try c.decodeIfPresent(Int64.self, forKey: .ts) ?? 0
        sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId)
        deviceId = try c.decodeIfPresent(String.self, forKey: .deviceId)
        targetDeviceId = try c.decodeIfPresent(String.self, forKey: .targetDeviceId)
        payload = try c.decodeIfPresent(JSONValue.self, forKey: .payload)
    }

    public func decodePayload<T: Decodable>(_ asType: T.Type) throws -> T? {
        guard let payload else { return nil }
        let data = try Wire.encoder.encode(payload)
        return try Wire.decoder.decode(T.self, from: data)
    }

    public static func make<T: Encodable>(
        type: String,
        sessionId: String? = nil,
        deviceId: String? = nil,
        targetDeviceId: String? = nil,
        payloadObject: T
    ) throws -> Envelope {
        let data = try Wire.encoder.encode(payloadObject)
        let jsonValue = try Wire.decoder.decode(JSONValue.self, from: data)
        return Envelope(
            type: type,
            sessionId: sessionId,
            deviceId: deviceId,
            targetDeviceId: targetDeviceId,
            payload: jsonValue
        )
    }
}

public enum JSONValue: Codable, Equatable, Sendable {
    case null
    case bool(Bool)
    case number(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if container.decodeNil() {
            self = .null
        } else if let b = try? container.decode(Bool.self) {
            self = .bool(b)
        } else if let n = try? container.decode(Double.self) {
            self = .number(n)
        } else if let s = try? container.decode(String.self) {
            self = .string(s)
        } else if let arr = try? container.decode([JSONValue].self) {
            self = .array(arr)
        } else if let obj = try? container.decode([String: JSONValue].self) {
            self = .object(obj)
        } else {
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "Unsupported JSON value")
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        switch self {
        case .null:
            try container.encodeNil()
        case .bool(let b):
            try container.encode(b)
        case .number(let n):
            try container.encode(n)
        case .string(let s):
            try container.encode(s)
        case .array(let arr):
            try container.encode(arr)
        case .object(let obj):
            try container.encode(obj)
        }
    }
}

public struct User: Codable, Equatable, Sendable {
    public var id: String
    public var email: String
    public var role: String
    public var createdAt: String?

    enum CodingKeys: String, CodingKey {
        case id, email, role
        case createdAt = "created_at"
    }

    public init(id: String, email: String, role: String = "user", createdAt: String? = nil) {
        self.id = id
        self.email = email
        self.role = role
        self.createdAt = createdAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        email = try c.decodeIfPresent(String.self, forKey: .email) ?? ""
        role = try c.decodeIfPresent(String.self, forKey: .role) ?? "user"
        createdAt = try c.decodeIfPresent(String.self, forKey: .createdAt)
    }
}

public struct DeviceMACCandidate: Codable, Equatable, Sendable {
    public var mac: String
    public var interfaceName: String
    public var ipv4: String
    public var wired: Bool
    public var primary: Bool

    enum CodingKeys: String, CodingKey {
        case mac, ipv4, wired, primary
        case interfaceName = "interface"
    }

    public init(mac: String = "", interfaceName: String = "", ipv4: String = "", wired: Bool = false, primary: Bool = false) {
        self.mac = mac
        self.interfaceName = interfaceName
        self.ipv4 = ipv4
        self.wired = wired
        self.primary = primary
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        mac = try c.decodeIfPresent(String.self, forKey: .mac) ?? ""
        interfaceName = try c.decodeIfPresent(String.self, forKey: .interfaceName) ?? ""
        ipv4 = try c.decodeIfPresent(String.self, forKey: .ipv4) ?? ""
        wired = try c.decodeIfPresent(Bool.self, forKey: .wired) ?? false
        primary = try c.decodeIfPresent(Bool.self, forKey: .primary) ?? false
    }
}

public struct DeviceUpdateStatus: Codable, Equatable, Sendable {
    public var requestId: String
    public var deviceId: String
    public var phase: String
    public var currentVersion: String
    public var targetVersion: String
    public var progress: Int
    public var error: String
    public var updatedAt: Int64

    enum CodingKeys: String, CodingKey {
        case phase, progress, error
        case requestId = "request_id"
        case deviceId = "device_id"
        case currentVersion = "current_version"
        case targetVersion = "target_version"
        case updatedAt = "updated_at"
    }

    public init(
        requestId: String = "",
        deviceId: String = "",
        phase: String = "",
        currentVersion: String = "",
        targetVersion: String = "",
        progress: Int = 0,
        error: String = "",
        updatedAt: Int64 = 0
    ) {
        self.requestId = requestId
        self.deviceId = deviceId
        self.phase = phase
        self.currentVersion = currentVersion
        self.targetVersion = targetVersion
        self.progress = progress
        self.error = error
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        requestId = try c.decodeIfPresent(String.self, forKey: .requestId) ?? ""
        deviceId = try c.decodeIfPresent(String.self, forKey: .deviceId) ?? ""
        phase = try c.decodeIfPresent(String.self, forKey: .phase) ?? ""
        currentVersion = try c.decodeIfPresent(String.self, forKey: .currentVersion) ?? ""
        targetVersion = try c.decodeIfPresent(String.self, forKey: .targetVersion) ?? ""
        progress = try c.decodeIfPresent(Int.self, forKey: .progress) ?? 0
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        updatedAt = try c.decodeIfPresent(Int64.self, forKey: .updatedAt) ?? 0
    }

    public var isInFlight: Bool {
        switch phase.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "queued", "checking", "downloading", "installing", "restarting":
            return true
        default:
            return false
        }
    }
}

public struct Device: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var platform: String
    public var publicKey: String?
    public var role: String
    public var createdAt: String?
    public var lastSeenAt: String?
    public var online: Bool
    public var groupName: String
    public var favorite: Bool
    public var authPolicy: String
    public var macAddress: String
    public var macCandidates: [DeviceMACCandidate]
    public var lastIp: String
    public var preferredCodec: String
    public var tags: String
    public var deviceCode: String
    public var appVersion: String
    public var remoteUpdateCapable: Bool
    public var updateStatus: DeviceUpdateStatus?
    public var accessScope: String

    enum CodingKeys: String, CodingKey {
        case id, name, platform, role, online, favorite, tags
        case publicKey = "public_key"
        case createdAt = "created_at"
        case lastSeenAt = "last_seen_at"
        case groupName = "group_name"
        case authPolicy = "auth_policy"
        case macAddress = "mac_address"
        case macCandidates = "mac_candidates"
        case lastIp = "last_ip"
        case preferredCodec = "preferred_codec"
        case deviceCode = "device_code"
        case appVersion = "app_version"
        case remoteUpdateCapable = "remote_update_capable"
        case updateStatus = "update_status"
        case accessScope = "access_scope"
    }

    public init(
        id: String,
        name: String,
        platform: String = "unknown",
        publicKey: String? = nil,
        role: String = "target",
        createdAt: String? = nil,
        lastSeenAt: String? = nil,
        online: Bool = false,
        groupName: String = "",
        favorite: Bool = false,
        authPolicy: String = "trusted",
        macAddress: String = "",
        macCandidates: [DeviceMACCandidate] = [],
        lastIp: String = "",
        preferredCodec: String = "auto",
        tags: String = "",
        deviceCode: String = "",
        appVersion: String = "",
        remoteUpdateCapable: Bool = false,
        updateStatus: DeviceUpdateStatus? = nil,
        accessScope: String = ""
    ) {
        self.id = id
        self.name = name
        self.platform = platform
        self.publicKey = publicKey
        self.role = role
        self.createdAt = createdAt
        self.lastSeenAt = lastSeenAt
        self.online = online
        self.groupName = groupName
        self.favorite = favorite
        self.authPolicy = authPolicy
        self.macAddress = macAddress
        self.macCandidates = macCandidates
        self.lastIp = lastIp
        self.preferredCodec = preferredCodec
        self.tags = tags
        self.deviceCode = deviceCode
        self.appVersion = appVersion
        self.remoteUpdateCapable = remoteUpdateCapable
        self.updateStatus = updateStatus
        self.accessScope = accessScope
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decode(String.self, forKey: .name)
        platform = try c.decodeIfPresent(String.self, forKey: .platform) ?? "unknown"
        publicKey = try c.decodeIfPresent(String.self, forKey: .publicKey)
        role = try c.decodeIfPresent(String.self, forKey: .role) ?? "target"
        createdAt = try c.decodeIfPresent(String.self, forKey: .createdAt)
        lastSeenAt = try c.decodeIfPresent(String.self, forKey: .lastSeenAt)
        online = try c.decodeIfPresent(Bool.self, forKey: .online) ?? false
        groupName = try c.decodeIfPresent(String.self, forKey: .groupName) ?? ""
        favorite = try c.decodeIfPresent(Bool.self, forKey: .favorite) ?? false
        authPolicy = try c.decodeIfPresent(String.self, forKey: .authPolicy) ?? "trusted"
        macAddress = try c.decodeIfPresent(String.self, forKey: .macAddress) ?? ""
        macCandidates = try c.decodeIfPresent([DeviceMACCandidate].self, forKey: .macCandidates) ?? []
        lastIp = try c.decodeIfPresent(String.self, forKey: .lastIp) ?? ""
        preferredCodec = try c.decodeIfPresent(String.self, forKey: .preferredCodec) ?? "auto"
        tags = try c.decodeIfPresent(String.self, forKey: .tags) ?? ""
        deviceCode = try c.decodeIfPresent(String.self, forKey: .deviceCode) ?? ""
        appVersion = try c.decodeIfPresent(String.self, forKey: .appVersion) ?? ""
        remoteUpdateCapable = try c.decodeIfPresent(Bool.self, forKey: .remoteUpdateCapable) ?? false
        updateStatus = try c.decodeIfPresent(DeviceUpdateStatus.self, forKey: .updateStatus)
        accessScope = try c.decodeIfPresent(String.self, forKey: .accessScope) ?? ""
    }

    public func fingerprintShort() -> String {
        let raw = (publicKey ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !raw.isEmpty else { return "UNVERIFIED" }
        let digest = SHA256.hash(data: Data(raw.utf8))
        let hex = digest.prefix(8).map { String(format: "%02X", $0) }.joined()
        return "\(hex.prefix(4))·\(hex.dropFirst(4).prefix(4))·\(hex.dropFirst(8).prefix(4))·\(hex.dropFirst(12).prefix(4))"
    }

    public var isMobilePlatform: Bool {
        let normalized = platform.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return normalized == "android" || normalized == "ios"
    }

    public var isWoLRelay: Bool {
        role.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "wol_relay"
    }

    public var isSelectedMacWireless: Bool {
        let selected = macAddress.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !selected.isEmpty else { return false }
        for cand in macCandidates {
            if cand.mac.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == selected {
                return !cand.wired
            }
        }
        return false
    }

    public var isRemoteControllable: Bool {
        role.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "controller" && !isWoLRelay && !isMobilePlatform
    }

    public var isExternal: Bool {
        accessScope.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "external"
    }

    public var isOwnedRemoteUpdateTarget: Bool {
        (isRemoteControllable || isWoLRelay) && !isExternal
    }

    public func isVisibleInDeviceList(selfControllerId: String?) -> Bool {
        if let selfControllerId, !selfControllerId.isEmpty, id == selfControllerId {
            return false
        }
        if role.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "controller" {
            return isMobilePlatform
        }
        return true
    }

    public static func stripControllerSuffix(_ name: String) -> String {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        let suffix = " (controller)"
        if trimmed.count > suffix.count && trimmed.lowercased().hasSuffix(suffix) {
            return String(trimmed.dropLast(suffix.count)).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        return trimmed
    }

    public static func filterVisibleDevices(_ list: [Device], selfControllerId: String?) -> [Device] {
        var out: [Device] = []
        var mobileIdx: [String: Int] = [:]
        for raw in list {
            guard raw.isVisibleInDeviceList(selfControllerId: selfControllerId) else { continue }
            if raw.role.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "controller" && raw.isMobilePlatform {
                var dev = raw
                let clean = stripControllerSuffix(raw.name)
                if !clean.isEmpty {
                    dev.name = clean
                }
                let key = "\(dev.platform.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()):\(dev.name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased())"
                if let prevIdx = mobileIdx[key] {
                    let cur = out[prevIdx]
                    let devSeen = dev.lastSeenAt ?? ""
                    let curSeen = cur.lastSeenAt ?? ""
                    let devCreated = dev.createdAt ?? ""
                    let curCreated = cur.createdAt ?? ""
                    let devPub = dev.publicKey ?? ""
                    let curPub = cur.publicKey ?? ""
                    let prefer: Bool
                    if dev.online != cur.online {
                        prefer = dev.online
                    } else if devSeen != curSeen {
                        prefer = devSeen > curSeen
                    } else if devCreated != curCreated {
                        prefer = devCreated > curCreated
                    } else {
                        prefer = !devPub.isEmpty && curPub.isEmpty
                    }
                    if prefer {
                        out[prevIdx] = dev
                    }
                    continue
                }
                mobileIdx[key] = out.count
                out.append(dev)
            } else {
                out.append(raw)
            }
        }
        return out
    }
}

public struct AccountPreferences: Codable, Equatable, Sendable {
    public var themePreset: String
    public var colorMode: String
    public var language: String
    public var defaultCodec: String
    public var bitrateCapMbps: Int
    public var defaultTurn: Bool
    public var autoLockOnDisconnect: Bool
    public var defaultAllowClipboard: Bool
    public var defaultAllowFiles: Bool
    public var updatedAt: String

    enum CodingKeys: String, CodingKey {
        case themePreset = "theme_preset"
        case colorMode = "color_mode"
        case language
        case defaultCodec = "default_codec"
        case bitrateCapMbps = "bitrate_cap_mbps"
        case defaultTurn = "default_turn"
        case autoLockOnDisconnect = "auto_lock_on_disconnect"
        case defaultAllowClipboard = "default_allow_clipboard"
        case defaultAllowFiles = "default_allow_files"
        case updatedAt = "updated_at"
    }

    public init(
        themePreset: String = "12t",
        colorMode: String = "system",
        language: String = "system",
        defaultCodec: String = "auto",
        bitrateCapMbps: Int = 0,
        defaultTurn: Bool = false,
        autoLockOnDisconnect: Bool = false,
        defaultAllowClipboard: Bool = true,
        defaultAllowFiles: Bool = true,
        updatedAt: String = ""
    ) {
        self.themePreset = themePreset
        self.colorMode = colorMode
        self.language = language
        self.defaultCodec = defaultCodec
        self.bitrateCapMbps = bitrateCapMbps
        self.defaultTurn = defaultTurn
        self.autoLockOnDisconnect = autoLockOnDisconnect
        self.defaultAllowClipboard = defaultAllowClipboard
        self.defaultAllowFiles = defaultAllowFiles
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        themePreset = try c.decodeIfPresent(String.self, forKey: .themePreset) ?? "12t"
        colorMode = try c.decodeIfPresent(String.self, forKey: .colorMode) ?? "system"
        language = try c.decodeIfPresent(String.self, forKey: .language) ?? "system"
        defaultCodec = try c.decodeIfPresent(String.self, forKey: .defaultCodec) ?? "auto"
        bitrateCapMbps = try c.decodeIfPresent(Int.self, forKey: .bitrateCapMbps) ?? 0
        defaultTurn = try c.decodeIfPresent(Bool.self, forKey: .defaultTurn) ?? false
        autoLockOnDisconnect = try c.decodeIfPresent(Bool.self, forKey: .autoLockOnDisconnect) ?? false
        defaultAllowClipboard = try c.decodeIfPresent(Bool.self, forKey: .defaultAllowClipboard) ?? true
        defaultAllowFiles = try c.decodeIfPresent(Bool.self, forKey: .defaultAllowFiles) ?? true
        updatedAt = try c.decodeIfPresent(String.self, forKey: .updatedAt) ?? ""
    }
}

public struct ThemePresetDescriptor: Codable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var layout: String?
    public var `default`: Bool?
}

public struct PreferencesResponse: Codable, Sendable {
    public var preferences: AccountPreferences
    public var availablePresets: [ThemePresetDescriptor]?

    enum CodingKeys: String, CodingKey {
        case preferences
        case availablePresets = "available_presets"
    }
}

public struct DevicePatch: Codable, Sendable {
    public var name: String?
    public var groupName: String?
    public var favorite: Bool?
    public var authPolicy: String?
    public var macAddress: String?
    public var lastIp: String?
    public var preferredCodec: String?
    public var tags: String?

    enum CodingKeys: String, CodingKey {
        case name, favorite, tags
        case groupName = "group_name"
        case authPolicy = "auth_policy"
        case macAddress = "mac_address"
        case lastIp = "last_ip"
        case preferredCodec = "preferred_codec"
    }

    public init(
        name: String? = nil,
        groupName: String? = nil,
        favorite: Bool? = nil,
        authPolicy: String? = nil,
        macAddress: String? = nil,
        lastIp: String? = nil,
        preferredCodec: String? = nil,
        tags: String? = nil
    ) {
        self.name = name
        self.groupName = groupName
        self.favorite = favorite
        self.authPolicy = authPolicy
        self.macAddress = macAddress
        self.lastIp = lastIp
        self.preferredCodec = preferredCodec
        self.tags = tags
    }
}

public struct WakeDeviceRequest: Codable, Sendable {
    public var macAddress: String?
    public var broadcastAddr: String?
    public var relayDeviceId: String?

    enum CodingKeys: String, CodingKey {
        case macAddress = "mac_address"
        case broadcastAddr = "broadcast_addr"
        case relayDeviceId = "relay_device_id"
    }

    public init(macAddress: String? = nil, broadcastAddr: String? = nil, relayDeviceId: String? = nil) {
        self.macAddress = macAddress
        self.broadcastAddr = broadcastAddr
        self.relayDeviceId = relayDeviceId
    }
}

public struct WakeRelayResult: Codable, Equatable, Sendable {
    public var relayDeviceId: String
    public var relayDeviceName: String
    public var relayRole: String
    public var ok: Bool
    public var method: String
    public var error: String

    enum CodingKeys: String, CodingKey {
        case relayDeviceId = "relay_device_id"
        case relayDeviceName = "relay_device_name"
        case relayRole = "relay_role"
        case ok
        case method
        case error
    }

    public init(
        relayDeviceId: String = "",
        relayDeviceName: String = "",
        relayRole: String = "",
        ok: Bool = false,
        method: String = "",
        error: String = ""
    ) {
        self.relayDeviceId = relayDeviceId
        self.relayDeviceName = relayDeviceName
        self.relayRole = relayRole
        self.ok = ok
        self.method = method
        self.error = error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        relayDeviceId = try c.decodeIfPresent(String.self, forKey: .relayDeviceId) ?? ""
        relayDeviceName = try c.decodeIfPresent(String.self, forKey: .relayDeviceName) ?? ""
        relayRole = try c.decodeIfPresent(String.self, forKey: .relayRole) ?? ""
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? false
        method = try c.decodeIfPresent(String.self, forKey: .method) ?? ""
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }
}

public struct WakeDeviceResponse: Codable, Equatable, Sendable {
    public var targetDeviceId: String
    public var macAddress: String
    public var relaysTried: Int
    public var relaysSucceeded: Int
    public var results: [WakeRelayResult]
    public var offlineGateways: [String]
    public var targetMacWired: Bool?
    public var wiredMacAvailable: String

    enum CodingKeys: String, CodingKey {
        case targetDeviceId = "target_device_id"
        case macAddress = "mac_address"
        case relaysTried = "relays_tried"
        case relaysSucceeded = "relays_succeeded"
        case results
        case offlineGateways = "offline_gateways"
        case targetMacWired = "target_mac_wired"
        case wiredMacAvailable = "wired_mac_available"
    }

    public init(
        targetDeviceId: String = "",
        macAddress: String = "",
        relaysTried: Int = 0,
        relaysSucceeded: Int = 0,
        results: [WakeRelayResult] = [],
        offlineGateways: [String] = [],
        targetMacWired: Bool? = nil,
        wiredMacAvailable: String = ""
    ) {
        self.targetDeviceId = targetDeviceId
        self.macAddress = macAddress
        self.relaysTried = relaysTried
        self.relaysSucceeded = relaysSucceeded
        self.results = results
        self.offlineGateways = offlineGateways
        self.targetMacWired = targetMacWired
        self.wiredMacAvailable = wiredMacAvailable
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        targetDeviceId = try c.decodeIfPresent(String.self, forKey: .targetDeviceId) ?? ""
        macAddress = try c.decodeIfPresent(String.self, forKey: .macAddress) ?? ""
        relaysTried = try c.decodeIfPresent(Int.self, forKey: .relaysTried) ?? 0
        relaysSucceeded = try c.decodeIfPresent(Int.self, forKey: .relaysSucceeded) ?? 0
        results = try c.decodeIfPresent([WakeRelayResult].self, forKey: .results) ?? []
        offlineGateways = try c.decodeIfPresent([String].self, forKey: .offlineGateways) ?? []
        targetMacWired = try c.decodeIfPresent(Bool.self, forKey: .targetMacWired)
        wiredMacAvailable = try c.decodeIfPresent(String.self, forKey: .wiredMacAvailable) ?? ""
    }
}

public struct WakeOutcomeEvaluation: Equatable, Sendable {
    public var isError: Bool
    public var succeededVia: String
    public var failedDetail: String
    public var offlineGateways: [String]
    public var noRelaysTried: Bool
    public var wirelessMacWarning: Bool

    public init(
        isError: Bool,
        succeededVia: String = "",
        failedDetail: String = "",
        offlineGateways: [String] = [],
        noRelaysTried: Bool = false,
        wirelessMacWarning: Bool = false
    ) {
        self.isError = isError
        self.succeededVia = succeededVia
        self.failedDetail = failedDetail
        self.offlineGateways = offlineGateways
        self.noRelaysTried = noRelaysTried
        self.wirelessMacWarning = wirelessMacWarning
    }
}

public enum WakeOutcomePolicy {
    public static func evaluate(response resp: WakeDeviceResponse, device: Device) -> WakeOutcomeEvaluation {
        var succeededNames: [String] = []
        var failedDetails: [String] = []
        var gatewaySucceeded = false
        var gatewayFailed = false

        for r in resp.results {
            let trimmedName = r.relayDeviceName.trimmingCharacters(in: .whitespacesAndNewlines)
            let name = !trimmedName.isEmpty
                ? trimmedName
                : (!r.relayDeviceId.isEmpty ? String(r.relayDeviceId.prefix(8)) : "relay")
            let isGateway = r.relayRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "wol_relay"
            if r.ok {
                succeededNames.append(name)
                if isGateway { gatewaySucceeded = true }
            } else {
                if isGateway { gatewayFailed = true }
                let trimmedErr = r.error.trimmingCharacters(in: .whitespacesAndNewlines)
                failedDetails.append("\(name): \(trimmedErr.isEmpty ? "timeout" : trimmedErr)")
            }
        }

        let offlineGws = resp.offlineGateways
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
        let wirelessWarn = resp.targetMacWired == false || (resp.targetMacWired == nil && device.isSelectedMacWireless)

        if resp.relaysSucceeded > 0 && !(gatewayFailed && !gatewaySucceeded) {
            let via = succeededNames.isEmpty ? "\(resp.relaysSucceeded)" : succeededNames.joined(separator: ", ")
            return WakeOutcomeEvaluation(
                isError: false,
                succeededVia: via,
                failedDetail: failedDetails.joined(separator: "; "),
                offlineGateways: gatewaySucceeded ? [] : offlineGws,
                wirelessMacWarning: wirelessWarn
            )
        }
        if gatewayFailed && !gatewaySucceeded {
            let detail = failedDetails.isEmpty ? "timeout" : failedDetails.joined(separator: "; ")
            return WakeOutcomeEvaluation(
                isError: true,
                succeededVia: succeededNames.joined(separator: ", "),
                failedDetail: detail,
                offlineGateways: offlineGws,
                wirelessMacWarning: wirelessWarn
            )
        }
        if resp.relaysTried == 0 {
            return WakeOutcomeEvaluation(
                isError: !offlineGws.isEmpty,
                offlineGateways: offlineGws,
                noRelaysTried: true,
                wirelessMacWarning: wirelessWarn
            )
        }
        let fallbackErr = resp.results.first(where: { !$0.error.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty })?.error ?? "timeout"
        let detail = failedDetails.isEmpty ? fallbackErr : failedDetails.joined(separator: "; ")
        return WakeOutcomeEvaluation(
            isError: true,
            failedDetail: detail,
            offlineGateways: offlineGws,
            wirelessMacWarning: wirelessWarn
        )
    }
}

public struct PresencePayload: Codable, Sendable {
    public var deviceId: String
    public var online: Bool
    public var appVersion: String
    public var remoteUpdateCapable: Bool

    enum CodingKeys: String, CodingKey {
        case deviceId = "device_id"
        case online
        case appVersion = "app_version"
        case remoteUpdateCapable = "remote_update_capable"
    }

    public init(
        deviceId: String,
        online: Bool,
        appVersion: String = "",
        remoteUpdateCapable: Bool = false
    ) {
        self.deviceId = deviceId
        self.online = online
        self.appVersion = appVersion
        self.remoteUpdateCapable = remoteUpdateCapable
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        deviceId = try c.decodeIfPresent(String.self, forKey: .deviceId) ?? ""
        online = try c.decodeIfPresent(Bool.self, forKey: .online) ?? false
        appVersion = try c.decodeIfPresent(String.self, forKey: .appVersion) ?? ""
        remoteUpdateCapable = try c.decodeIfPresent(Bool.self, forKey: .remoteUpdateCapable) ?? false
    }
}

public struct RemoteUpdateDeviceRequest: Codable, Sendable {
    public var targetVersion: String

    enum CodingKeys: String, CodingKey {
        case targetVersion = "target_version"
    }

    public init(targetVersion: String = "") {
        self.targetVersion = targetVersion
    }
}

public struct RemoteUpdateDeviceResult: Codable, Equatable, Sendable {
    public var requestId: String
    public var deviceId: String
    public var deviceName: String
    public var currentVersion: String
    public var accepted: Bool
    public var reason: String

    enum CodingKeys: String, CodingKey {
        case accepted, reason
        case requestId = "request_id"
        case deviceId = "device_id"
        case deviceName = "device_name"
        case currentVersion = "current_version"
    }

    public init(
        requestId: String = "",
        deviceId: String = "",
        deviceName: String = "",
        currentVersion: String = "",
        accepted: Bool = false,
        reason: String = ""
    ) {
        self.requestId = requestId
        self.deviceId = deviceId
        self.deviceName = deviceName
        self.currentVersion = currentVersion
        self.accepted = accepted
        self.reason = reason
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        requestId = try c.decodeIfPresent(String.self, forKey: .requestId) ?? ""
        deviceId = try c.decodeIfPresent(String.self, forKey: .deviceId) ?? ""
        deviceName = try c.decodeIfPresent(String.self, forKey: .deviceName) ?? ""
        currentVersion = try c.decodeIfPresent(String.self, forKey: .currentVersion) ?? ""
        accepted = try c.decodeIfPresent(Bool.self, forKey: .accepted) ?? false
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
    }
}

public struct RemoteUpdateAllRequest: Codable, Sendable {
    public var targetVersion: String
    public var excludeDeviceId: String
    public var deviceIds: [String]

    enum CodingKeys: String, CodingKey {
        case targetVersion = "target_version"
        case excludeDeviceId = "exclude_device_id"
        case deviceIds = "device_ids"
    }

    public init(targetVersion: String = "", excludeDeviceId: String = "", deviceIds: [String] = []) {
        self.targetVersion = targetVersion
        self.excludeDeviceId = excludeDeviceId
        self.deviceIds = deviceIds
    }
}

public struct RemoteUpdateAllResponse: Codable, Equatable, Sendable {
    public var requestId: String
    public var dispatched: Int
    public var skipped: Int
    public var results: [RemoteUpdateDeviceResult]

    enum CodingKeys: String, CodingKey {
        case dispatched, skipped, results
        case requestId = "request_id"
    }

    public init(requestId: String = "", dispatched: Int = 0, skipped: Int = 0, results: [RemoteUpdateDeviceResult] = []) {
        self.requestId = requestId
        self.dispatched = dispatched
        self.skipped = skipped
        self.results = results
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        requestId = try c.decodeIfPresent(String.self, forKey: .requestId) ?? ""
        dispatched = try c.decodeIfPresent(Int.self, forKey: .dispatched) ?? 0
        skipped = try c.decodeIfPresent(Int.self, forKey: .skipped) ?? 0
        results = try c.decodeIfPresent([RemoteUpdateDeviceResult].self, forKey: .results) ?? []
    }
}

public struct QrApproveResponse: Codable, Sendable {
    public var approved: Bool
    public var qrId: String
    public var status: String

    enum CodingKeys: String, CodingKey {
        case approved, status
        case qrId = "qr_id"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        approved = try c.decodeIfPresent(Bool.self, forKey: .approved) ?? false
        qrId = try c.decodeIfPresent(String.self, forKey: .qrId) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
    }
}

public struct AuthResponse: Codable, Sendable {
    public var accessToken: String
    public var refreshToken: String
    public var tokenType: String?
    public var expiresIn: Int64
    public var user: User

    enum CodingKeys: String, CodingKey {
        case user
        case accessToken = "access_token"
        case refreshToken = "refresh_token"
        case tokenType = "token_type"
        case expiresIn = "expires_in"
    }
}

public struct AuthCapabilitiesResponse: Codable, Equatable, Sendable {
    public var passwordResetEnabled: Bool
    public var registerEmailVerificationRequired: Bool
    public var registrationOpen: Bool

    enum CodingKeys: String, CodingKey {
        case passwordResetEnabled = "password_reset_enabled"
        case registerEmailVerificationRequired = "register_email_verification_required"
        case registrationOpen = "registration_open"
    }

    public init(
        passwordResetEnabled: Bool = false,
        registerEmailVerificationRequired: Bool = false,
        registrationOpen: Bool = true
    ) {
        self.passwordResetEnabled = passwordResetEnabled
        self.registerEmailVerificationRequired = registerEmailVerificationRequired
        self.registrationOpen = registrationOpen
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        passwordResetEnabled = try c.decodeIfPresent(Bool.self, forKey: .passwordResetEnabled) ?? false
        registerEmailVerificationRequired = try c.decodeIfPresent(Bool.self, forKey: .registerEmailVerificationRequired) ?? false
        registrationOpen = try c.decodeIfPresent(Bool.self, forKey: .registrationOpen) ?? true
    }
}

public struct PasswordResetRequestBody: Encodable, Equatable, Sendable {
    public var email: String
    public var locale: String

    public init(email: String, locale: String = "") {
        self.email = email
        self.locale = locale
    }
}

public struct PasswordResetRequestResponse: Codable, Equatable, Sendable {
    public var ok: Bool
    public var cooldownSec: Int
    public var expiresInSec: Int

    enum CodingKeys: String, CodingKey {
        case ok
        case cooldownSec = "cooldown_sec"
        case expiresInSec = "expires_in_sec"
    }

    public init(ok: Bool = true, cooldownSec: Int = 60, expiresInSec: Int = 600) {
        self.ok = ok
        self.cooldownSec = cooldownSec
        self.expiresInSec = expiresInSec
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? true
        cooldownSec = try c.decodeIfPresent(Int.self, forKey: .cooldownSec) ?? 60
        expiresInSec = try c.decodeIfPresent(Int.self, forKey: .expiresInSec) ?? 600
    }
}

public struct PasswordResetConfirmBody: Encodable, Equatable, Sendable {
    public var email: String
    public var code: String
    public var newPassword: String

    enum CodingKeys: String, CodingKey {
        case email, code
        case newPassword = "new_password"
    }

    public init(email: String, code: String, newPassword: String) {
        self.email = email
        self.code = code
        self.newPassword = newPassword
    }
}

public struct ChangePasswordBody: Encodable, Equatable, Sendable {
    public var currentPassword: String
    public var newPassword: String

    enum CodingKeys: String, CodingKey {
        case currentPassword = "current_password"
        case newPassword = "new_password"
    }

    public init(currentPassword: String, newPassword: String) {
        self.currentPassword = currentPassword
        self.newPassword = newPassword
    }
}

public struct ChangePasswordResponse: Codable, Sendable {
    public var ok: Bool
    public var accessToken: String
    public var refreshToken: String
    public var tokenType: String?
    public var expiresIn: Int64
    public var user: User

    enum CodingKeys: String, CodingKey {
        case ok, user
        case accessToken = "access_token"
        case refreshToken = "refresh_token"
        case tokenType = "token_type"
        case expiresIn = "expires_in"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? true
        accessToken = try c.decode(String.self, forKey: .accessToken)
        refreshToken = try c.decode(String.self, forKey: .refreshToken)
        tokenType = try c.decodeIfPresent(String.self, forKey: .tokenType)
        expiresIn = try c.decode(Int64.self, forKey: .expiresIn)
        user = try c.decode(User.self, forKey: .user)
    }

    public func toAuthResponse() -> AuthResponse {
        AuthResponse(
            accessToken: accessToken,
            refreshToken: refreshToken,
            tokenType: tokenType,
            expiresIn: expiresIn,
            user: user
        )
    }
}

public struct DeviceListResponse: Codable, Sendable {
    public var devices: [Device]

    public init(devices: [Device] = []) {
        self.devices = devices
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        devices = try c.decodeIfPresent([Device].self, forKey: .devices) ?? []
    }
}

public struct TurnNodeInfo: Codable, Equatable, Sendable {
    public let host: String
    public let label: String?
    public let urls: [String]
    public let maxKbps: Int
    public let username: String?
    public let credential: String?
    public let custom: Bool

    enum CodingKeys: String, CodingKey {
        case host, label, urls, username, credential, custom
        case maxKbps = "max_kbps"
    }

    public init(
        host: String,
        label: String? = nil,
        urls: [String],
        maxKbps: Int = 0,
        username: String? = nil,
        credential: String? = nil,
        custom: Bool = false
    ) {
        self.host = host
        self.label = label
        self.urls = urls
        self.maxKbps = maxKbps
        self.username = username
        self.credential = credential
        self.custom = custom
    }

    public var displayName: String {
        let trimmedLabel = label?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return trimmedLabel.isEmpty ? host : trimmedLabel
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label)
        urls = try c.decodeIfPresent([String].self, forKey: .urls) ?? []
        maxKbps = try c.decodeIfPresent(Int.self, forKey: .maxKbps) ?? 0
        username = try c.decodeIfPresent(String.self, forKey: .username)
        credential = try c.decodeIfPresent(String.self, forKey: .credential)
        custom = try c.decodeIfPresent(Bool.self, forKey: .custom) ?? false
    }
}

public struct IceCredentials: Codable, Equatable, Sendable {
    public var urls: [String]
    public var username: String
    public var credential: String
    public var expiresAt: Int64
    public let turnNodes: [TurnNodeInfo]?

    enum CodingKeys: String, CodingKey {
        case urls, username, credential
        case expiresAt = "expires_at"
        case turnNodes = "turn_nodes"
    }

    public init(
        urls: [String],
        username: String = "",
        credential: String = "",
        expiresAt: Int64 = 0,
        turnNodes: [TurnNodeInfo]? = nil
    ) {
        self.urls = urls
        self.username = username
        self.credential = credential
        self.expiresAt = expiresAt
        self.turnNodes = turnNodes
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        urls = try c.decodeIfPresent([String].self, forKey: .urls) ?? []
        username = try c.decodeIfPresent(String.self, forKey: .username) ?? ""
        credential = try c.decodeIfPresent(String.self, forKey: .credential) ?? ""
        expiresAt = try c.decodeIfPresent(Int64.self, forKey: .expiresAt) ?? 0
        turnNodes = try c.decodeIfPresent([TurnNodeInfo].self, forKey: .turnNodes)
    }
}

public struct CustomTurnNodeInput: Codable, Equatable, Sendable {
    public var host: String
    public var label: String
    public var urls: [String]
    public var maxKbps: Int
    public var authType: String
    public var authSecret: String
    public var username: String
    public var password: String

    enum CodingKeys: String, CodingKey {
        case host, label, urls, username, password
        case maxKbps = "max_kbps"
        case authType = "auth_type"
        case authSecret = "auth_secret"
    }

    public init(
        host: String = "",
        label: String = "",
        urls: [String] = [],
        maxKbps: Int = 0,
        authType: String = CustomIceRequest.authTypeSecret,
        authSecret: String = "",
        username: String = "",
        password: String = ""
    ) {
        self.host = host
        self.label = label
        self.urls = urls
        self.maxKbps = maxKbps
        self.authType = authType
        self.authSecret = authSecret
        self.username = username
        self.password = password
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        urls = try c.decodeIfPresent([String].self, forKey: .urls) ?? []
        maxKbps = try c.decodeIfPresent(Int.self, forKey: .maxKbps) ?? 0
        authType = try c.decodeIfPresent(String.self, forKey: .authType) ?? CustomIceRequest.authTypeSecret
        authSecret = try c.decodeIfPresent(String.self, forKey: .authSecret) ?? ""
        username = try c.decodeIfPresent(String.self, forKey: .username) ?? ""
        password = try c.decodeIfPresent(String.self, forKey: .password) ?? ""
    }
}

public struct CustomIceRequest: Codable, Equatable, Sendable {
    public static let modeOff = "off"
    public static let modeCustomOnly = "custom_only"
    public static let modeMerge = "merge"

    public static let authTypeSecret = "secret"
    public static let authTypeStatic = "static"

    public var mode: String
    public var stunUrls: [String]
    public var turnNodes: [CustomTurnNodeInput]

    enum CodingKeys: String, CodingKey {
        case mode
        case stunUrls = "stun_urls"
        case turnNodes = "turn_nodes"
    }

    public init(
        mode: String = CustomIceRequest.modeOff,
        stunUrls: [String] = [],
        turnNodes: [CustomTurnNodeInput] = []
    ) {
        self.mode = mode
        self.stunUrls = stunUrls
        self.turnNodes = turnNodes
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? CustomIceRequest.modeOff
        stunUrls = try c.decodeIfPresent([String].self, forKey: .stunUrls) ?? []
        turnNodes = try c.decodeIfPresent([CustomTurnNodeInput].self, forKey: .turnNodes) ?? []
    }
}

public struct CustomTurnNodeView: Codable, Equatable, Sendable {
    public var host: String
    public var label: String
    public var urls: [String]
    public var maxKbps: Int
    public var authType: String
    public var hasSecret: Bool
    public var username: String
    public var hasPassword: Bool

    enum CodingKeys: String, CodingKey {
        case host, label, urls, username
        case maxKbps = "max_kbps"
        case authType = "auth_type"
        case hasSecret = "has_secret"
        case hasPassword = "has_password"
    }

    public init(
        host: String = "",
        label: String = "",
        urls: [String] = [],
        maxKbps: Int = 0,
        authType: String = CustomIceRequest.authTypeSecret,
        hasSecret: Bool = false,
        username: String = "",
        hasPassword: Bool = false
    ) {
        self.host = host
        self.label = label
        self.urls = urls
        self.maxKbps = maxKbps
        self.authType = authType
        self.hasSecret = hasSecret
        self.username = username
        self.hasPassword = hasPassword
    }

    public var displayName: String {
        let trimmed = label.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? host : trimmed
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.decodeIfPresent(String.self, forKey: .host) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        urls = try c.decodeIfPresent([String].self, forKey: .urls) ?? []
        maxKbps = try c.decodeIfPresent(Int.self, forKey: .maxKbps) ?? 0
        authType = try c.decodeIfPresent(String.self, forKey: .authType) ?? CustomIceRequest.authTypeSecret
        hasSecret = try c.decodeIfPresent(Bool.self, forKey: .hasSecret) ?? false
        username = try c.decodeIfPresent(String.self, forKey: .username) ?? ""
        hasPassword = try c.decodeIfPresent(Bool.self, forKey: .hasPassword) ?? false
    }
}

public struct CustomIceResponse: Codable, Equatable, Sendable {
    public var mode: String
    public var stunUrls: [String]
    public var turnNodes: [CustomTurnNodeView]
    public var updatedAt: String

    enum CodingKeys: String, CodingKey {
        case mode
        case stunUrls = "stun_urls"
        case turnNodes = "turn_nodes"
        case updatedAt = "updated_at"
    }

    public init(
        mode: String = CustomIceRequest.modeOff,
        stunUrls: [String] = [],
        turnNodes: [CustomTurnNodeView] = [],
        updatedAt: String = ""
    ) {
        self.mode = mode
        self.stunUrls = stunUrls
        self.turnNodes = turnNodes
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? CustomIceRequest.modeOff
        stunUrls = try c.decodeIfPresent([String].self, forKey: .stunUrls) ?? []
        turnNodes = try c.decodeIfPresent([CustomTurnNodeView].self, forKey: .turnNodes) ?? []
        updatedAt = try c.decodeIfPresent(String.self, forKey: .updatedAt) ?? ""
    }
}

public struct GuestJoinResponse: Codable, Sendable {
    public var deviceId: String
    public var token: String
    public var expiresAt: Int64
    public var target: Device
    public var allowUnattended: Bool

    enum CodingKeys: String, CodingKey {
        case token, target
        case deviceId = "device_id"
        case expiresAt = "expires_at"
        case allowUnattended = "allow_unattended"
    }

    public init(
        deviceId: String,
        token: String,
        expiresAt: Int64 = 0,
        target: Device,
        allowUnattended: Bool = false
    ) {
        self.deviceId = deviceId
        self.token = token
        self.expiresAt = expiresAt
        self.target = target
        self.allowUnattended = allowUnattended
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        deviceId = try c.decodeIfPresent(String.self, forKey: .deviceId) ?? ""
        token = try c.decodeIfPresent(String.self, forKey: .token) ?? ""
        expiresAt = try c.decodeIfPresent(Int64.self, forKey: .expiresAt) ?? 0
        target = try c.decode(Device.self, forKey: .target)
        allowUnattended = try c.decodeIfPresent(Bool.self, forKey: .allowUnattended) ?? false
    }
}

public struct CreateDeviceRequest: Codable, Sendable {
    public var name: String
    public var platform: String
    public var publicKey: String
    public var role: String

    enum CodingKeys: String, CodingKey {
        case name, platform, role
        case publicKey = "public_key"
    }

    public init(name: String, platform: String, publicKey: String, role: String) {
        self.name = name
        self.platform = platform
        self.publicKey = publicKey
        self.role = role
    }
}

public struct ClientHelloPayload: Codable, Sendable {
    public var platform: String
    public var deviceName: String
    public var appVersion: String
    public var capabilities: [String]

    enum CodingKeys: String, CodingKey {
        case platform, capabilities
        case deviceName = "device_name"
        case appVersion = "app_version"
    }

    public init(platform: String, deviceName: String, appVersion: String = "", capabilities: [String]) {
        self.platform = platform
        self.deviceName = deviceName
        self.appVersion = appVersion
        self.capabilities = capabilities
    }
}

public struct Permissions: Codable, Equatable, Sendable {
    public var screen: Bool
    public var mouse: Bool
    public var keyboard: Bool
    public var clipboard: Bool
    public var clipboardFiles: Bool
    public var files: Bool
    public var audioSystem: Bool
    public var audioMic: Bool
    public let terminal: Bool
    public var agentCLI: Bool
    public var portForward: Bool

    enum CodingKeys: String, CodingKey {
        case screen, mouse, keyboard, clipboard, files, terminal
        case clipboardFiles = "clipboard_files"
        case audioSystem = "audio_system"
        case audioMic = "audio_mic"
        case agentCLI = "agent_cli"
        case portForward = "port_forward"
    }

    public init(
        screen: Bool = true,
        mouse: Bool = true,
        keyboard: Bool = true,
        clipboard: Bool = false,
        clipboardFiles: Bool = false,
        files: Bool = false,
        audioSystem: Bool = false,
        audioMic: Bool = false,
        terminal: Bool = false,
        agentCLI: Bool = false,
        portForward: Bool = false
    ) {
        self.screen = screen
        self.mouse = mouse
        self.keyboard = keyboard
        self.clipboard = clipboard
        self.clipboardFiles = clipboardFiles
        self.files = files
        self.audioSystem = audioSystem
        self.audioMic = audioMic
        self.terminal = terminal
        self.agentCLI = agentCLI
        self.portForward = portForward
    }

    public static func agentOnly() -> Permissions {
        Permissions(
            screen: false,
            mouse: false,
            keyboard: false,
            clipboard: false,
            clipboardFiles: false,
            files: false,
            audioSystem: false,
            audioMic: false,
            terminal: false,
            agentCLI: true,
            portForward: false
        )
    }

    public static func shellOnly() -> Permissions {
        Permissions(
            screen: false,
            mouse: false,
            keyboard: false,
            clipboard: true,
            clipboardFiles: false,
            files: false,
            audioSystem: false,
            audioMic: false,
            terminal: true,
            agentCLI: false,
            portForward: false
        )
    }

    public static func filesOnly() -> Permissions {
        Permissions(
            screen: false,
            mouse: false,
            keyboard: false,
            clipboard: false,
            clipboardFiles: false,
            files: true,
            audioSystem: false,
            audioMic: false,
            terminal: false,
            agentCLI: false,
            portForward: false
        )
    }

    public static func portForwardOnly() -> Permissions {
        Permissions(
            screen: false,
            mouse: false,
            keyboard: false,
            clipboard: false,
            clipboardFiles: false,
            files: false,
            audioSystem: false,
            audioMic: false,
            terminal: false,
            agentCLI: false,
            portForward: true
        )
    }

    public static func fullControl() -> Permissions {
        Permissions(
            screen: true,
            mouse: true,
            keyboard: true,
            clipboard: true,
            clipboardFiles: true,
            files: true,
            audioSystem: true,
            audioMic: false,
            terminal: false,
            agentCLI: false,
            portForward: false
        )
    }

    public static func forSessionKind(_ kind: SessionKind) -> Permissions {
        switch kind {
        case .agent:
            return .agentOnly()
        case .files:
            return .filesOnly()
        case .shell:
            return .shellOnly()
        case .portForward:
            return .portForwardOnly()
        case .desktop:
            return .fullControl()
        }
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        screen = try c.decodeIfPresent(Bool.self, forKey: .screen) ?? false
        mouse = try c.decodeIfPresent(Bool.self, forKey: .mouse) ?? false
        keyboard = try c.decodeIfPresent(Bool.self, forKey: .keyboard) ?? false
        clipboard = try c.decodeIfPresent(Bool.self, forKey: .clipboard) ?? false
        clipboardFiles = try c.decodeIfPresent(Bool.self, forKey: .clipboardFiles) ?? false
        files = try c.decodeIfPresent(Bool.self, forKey: .files) ?? false
        audioSystem = try c.decodeIfPresent(Bool.self, forKey: .audioSystem) ?? false
        audioMic = try c.decodeIfPresent(Bool.self, forKey: .audioMic) ?? false
        terminal = try c.decodeIfPresent(Bool.self, forKey: .terminal) ?? false
        agentCLI = try c.decodeIfPresent(Bool.self, forKey: .agentCLI) ?? false
        portForward = try c.decodeIfPresent(Bool.self, forKey: .portForward) ?? false
    }
}

public struct VideoCodecCapabilities: Codable, Equatable, Sendable {
    public var hevc444: Bool
    public var h264High: Bool
    public var fec: Bool
    public var relativeMouse: Bool
    public var gamepad: Bool
    public var hardwareEncoders: [String]

    enum CodingKeys: String, CodingKey {
        case hevc444 = "hevc_444"
        case h264High = "h264_high"
        case fec
        case relativeMouse = "relative_mouse"
        case gamepad
        case hardwareEncoders = "hardware_encoders"
    }

    public init(
        hevc444: Bool = false,
        h264High: Bool = false,
        fec: Bool = false,
        relativeMouse: Bool = false,
        gamepad: Bool = false,
        hardwareEncoders: [String] = []
    ) {
        self.hevc444 = hevc444
        self.h264High = h264High
        self.fec = fec
        self.relativeMouse = relativeMouse
        self.gamepad = gamepad
        self.hardwareEncoders = hardwareEncoders
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hevc444 = try c.decodeIfPresent(Bool.self, forKey: .hevc444) ?? false
        h264High = try c.decodeIfPresent(Bool.self, forKey: .h264High) ?? false
        fec = try c.decodeIfPresent(Bool.self, forKey: .fec) ?? false
        relativeMouse = try c.decodeIfPresent(Bool.self, forKey: .relativeMouse) ?? false
        gamepad = try c.decodeIfPresent(Bool.self, forKey: .gamepad) ?? false
        hardwareEncoders = try c.decodeIfPresent([String].self, forKey: .hardwareEncoders) ?? []
    }
}

public struct SessionRequestPayload: Codable, Sendable {
    public var mode: String
    public var sessionKind: String?
    public var unattended: String?
    public var capabilities: [String]
    public var videoCodecs: [String]?
    public var videoCodec: String?
    public var videoCaps: VideoCodecCapabilities?
    public var transport: String?
    public let turnHost: String?
    public var natType: String?
    public var natPortStep: Int?
    public var requestedPermissions: Permissions?
    public var controllerName: String?
    public var controllerOS: String?
    public var controllerEmail: String?
    public var initialCwd: String?

    enum CodingKeys: String, CodingKey {
        case mode, unattended, capabilities, transport
        case sessionKind = "session_kind"
        case turnHost = "turn_host"
        case videoCodecs = "video_codecs"
        case videoCodec = "video_codec"
        case videoCaps = "video_caps"
        case natType = "nat_type"
        case natPortStep = "nat_port_step"
        case requestedPermissions = "requested_permissions"
        case controllerName = "controller_name"
        case controllerOS = "controller_os"
        case controllerEmail = "controller_email"
        case initialCwd = "initial_cwd"
    }

    public init(
        mode: String,
        sessionKind: String? = nil,
        unattended: String? = nil,
        capabilities: [String],
        videoCodecs: [String]? = nil,
        videoCodec: String? = nil,
        transport: String? = nil,
        turnHost: String? = nil,
        natType: String? = nil,
        natPortStep: Int? = nil,
        requestedPermissions: Permissions? = nil,
        controllerName: String? = nil,
        controllerOS: String? = nil,
        controllerEmail: String? = nil,
        videoCaps: VideoCodecCapabilities? = nil,
        initialCwd: String? = nil
    ) {
        self.mode = mode
        self.sessionKind = sessionKind
        self.unattended = unattended
        self.capabilities = capabilities
        self.videoCodecs = videoCodecs
        self.videoCodec = videoCodec
        self.videoCaps = videoCaps
        self.transport = transport
        self.turnHost = turnHost
        self.natType = natType
        self.natPortStep = natPortStep
        self.requestedPermissions = requestedPermissions
        self.controllerName = controllerName
        self.controllerOS = controllerOS
        self.controllerEmail = controllerEmail
        self.initialCwd = initialCwd
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        sessionKind = try c.decodeIfPresent(String.self, forKey: .sessionKind)
        unattended = try c.decodeIfPresent(String.self, forKey: .unattended)
        capabilities = try c.decodeIfPresent([String].self, forKey: .capabilities) ?? []
        videoCodecs = try c.decodeIfPresent([String].self, forKey: .videoCodecs)
        videoCodec = try c.decodeIfPresent(String.self, forKey: .videoCodec)
        videoCaps = try c.decodeIfPresent(VideoCodecCapabilities.self, forKey: .videoCaps)
        transport = try c.decodeIfPresent(String.self, forKey: .transport)
        turnHost = try c.decodeIfPresent(String.self, forKey: .turnHost)
        natType = try c.decodeIfPresent(String.self, forKey: .natType)
        natPortStep = try c.decodeIfPresent(Int.self, forKey: .natPortStep)
        requestedPermissions = try c.decodeIfPresent(Permissions.self, forKey: .requestedPermissions)
        controllerName = try c.decodeIfPresent(String.self, forKey: .controllerName)
        controllerOS = try c.decodeIfPresent(String.self, forKey: .controllerOS)
        controllerEmail = try c.decodeIfPresent(String.self, forKey: .controllerEmail)
        initialCwd = try c.decodeIfPresent(String.self, forKey: .initialCwd)
    }
}

public struct SessionAcceptPayload: Codable, Sendable {
    public var accepted: Bool
    public var reason: String?
    public var videoCodecs: [String]?
    public var videoCodec: String?
    public var videoCaps: VideoCodecCapabilities?
    public var natType: String?
    public var natPortStep: Int?
    public let headless: Bool
    public let sessionKind: String?
    public let initialCwd: String?

    enum CodingKeys: String, CodingKey {
        case accepted, reason, headless
        case sessionKind = "session_kind"
        case videoCodecs = "video_codecs"
        case videoCodec = "video_codec"
        case videoCaps = "video_caps"
        case natType = "nat_type"
        case natPortStep = "nat_port_step"
        case initialCwd = "initial_cwd"
    }

    public init(
        accepted: Bool,
        reason: String? = nil,
        videoCodecs: [String]? = nil,
        videoCodec: String? = nil,
        natType: String? = nil,
        natPortStep: Int? = nil,
        headless: Bool = false,
        sessionKind: String? = nil,
        videoCaps: VideoCodecCapabilities? = nil,
        initialCwd: String? = nil
    ) {
        self.accepted = accepted
        self.reason = reason
        self.videoCodecs = videoCodecs
        self.videoCodec = videoCodec
        self.videoCaps = videoCaps
        self.natType = natType
        self.natPortStep = natPortStep
        self.headless = headless
        self.sessionKind = sessionKind
        self.initialCwd = initialCwd
    }

    public var isAgentSession: Bool {
        SessionKind.normalize(sessionKind) == .agent
    }

    public var isShellSession: Bool {
        SessionKind.normalize(sessionKind) == .shell
    }

    public var isFilesSession: Bool {
        SessionKind.normalize(sessionKind) == .files
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        accepted = try c.decodeIfPresent(Bool.self, forKey: .accepted) ?? false
        reason = try c.decodeIfPresent(String.self, forKey: .reason)
        videoCodecs = try c.decodeIfPresent([String].self, forKey: .videoCodecs)
        videoCodec = try c.decodeIfPresent(String.self, forKey: .videoCodec)
        videoCaps = try c.decodeIfPresent(VideoCodecCapabilities.self, forKey: .videoCaps)
        natType = try c.decodeIfPresent(String.self, forKey: .natType)
        natPortStep = try c.decodeIfPresent(Int.self, forKey: .natPortStep)
        headless = try c.decodeIfPresent(Bool.self, forKey: .headless) ?? false
        sessionKind = try c.decodeIfPresent(String.self, forKey: .sessionKind)
        initialCwd = try c.decodeIfPresent(String.self, forKey: .initialCwd)
    }
}

public struct SignalPayload: Codable, Sendable {
    public var type: String
    public var sdp: String
    public var fingerprintSignature: String?

    enum CodingKeys: String, CodingKey {
        case type, sdp
        case fingerprintSignature = "fingerprint_signature"
    }

    public init(type: String, sdp: String, fingerprintSignature: String? = nil) {
        self.type = type
        self.sdp = sdp
        self.fingerprintSignature = fingerprintSignature
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        sdp = try c.decodeIfPresent(String.self, forKey: .sdp) ?? ""
        fingerprintSignature = try c.decodeIfPresent(String.self, forKey: .fingerprintSignature)
    }
}

public struct IcePayload: Codable, Sendable {
    public var candidate: String
    public var sdpMid: String?
    public var sdpMLineIndex: Int32

    enum CodingKeys: String, CodingKey {
        case candidate
        case sdpMid = "sdp_mid"
        case sdpMLineIndex = "sdp_mline_index"
    }

    public init(candidate: String, sdpMid: String? = nil, sdpMLineIndex: Int32 = 0) {
        self.candidate = candidate
        self.sdpMid = sdpMid
        self.sdpMLineIndex = sdpMLineIndex
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        candidate = try c.decodeIfPresent(String.self, forKey: .candidate) ?? ""
        sdpMid = try c.decodeIfPresent(String.self, forKey: .sdpMid)
        sdpMLineIndex = try c.decodeIfPresent(Int32.self, forKey: .sdpMLineIndex) ?? 0
    }
}

public struct SessionEndPayload: Codable, Sendable {
    public var reason: String?

    public init(reason: String? = nil) {
        self.reason = reason
    }
}

public struct ErrorPayload: Codable, Sendable {
    public var code: String?
    public var message: String

    enum CodingKeys: String, CodingKey {
        case code, message
    }

    public init(code: String? = nil, message: String) {
        self.code = code
        self.message = message
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        code = try c.decodeIfPresent(String.self, forKey: .code)
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
    }
}

public struct PublicKeyBundle: Codable, Equatable, Sendable {
    public var ed25519: String
    public var x25519: String

    public init(ed25519: String, x25519: String) {
        self.ed25519 = ed25519
        self.x25519 = x25519
    }
}

public struct EncryptedMessage: Codable, Equatable, Sendable {
    public var version: Int
    public var ephemeral: String
    public var nonce: String
    public var ciphertext: String

    public init(version: Int = 1, ephemeral: String, nonce: String, ciphertext: String) {
        self.version = version
        self.ephemeral = ephemeral
        self.nonce = nonce
        self.ciphertext = ciphertext
    }
}

public struct MonitorInfo: Codable, Identifiable, Equatable, Sendable {
    public var id: Int
    public var name: String
    public var width: Int
    public var height: Int
    public var refreshRate: Int?
    public var primary: Bool?

    enum CodingKeys: String, CodingKey {
        case id, name, width, height, primary
        case refreshRate = "refresh_rate"
    }

    public init(id: Int, name: String, width: Int, height: Int, refreshRate: Int? = nil, primary: Bool? = nil) {
        self.id = id
        self.name = name
        self.width = width
        self.height = height
        self.refreshRate = refreshRate
        self.primary = primary
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(Int.self, forKey: .id) ?? 0
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        width = try c.decodeIfPresent(Int.self, forKey: .width) ?? 0
        height = try c.decodeIfPresent(Int.self, forKey: .height) ?? 0
        refreshRate = try c.decodeIfPresent(Int.self, forKey: .refreshRate)
        primary = try c.decodeIfPresent(Bool.self, forKey: .primary)
    }
}

public struct VideoSettings: Codable, Sendable {
    public var fps: Int
    public var width: Int
    public var height: Int
    public var codec: String?
    public var maxBitrateKbps: Int?
    public var hideRemoteCursor: Bool?
    public var forceHideRemoteCursor: Bool?
    public var encoderSpeed: String?
    public var encoderSpeedActive: String?

    enum CodingKeys: String, CodingKey {
        case fps, width, height, codec
        case maxBitrateKbps = "max_bitrate_kbps"
        case hideRemoteCursor = "hide_remote_cursor"
        case forceHideRemoteCursor = "force_hide_remote_cursor"
        case encoderSpeed = "encoder_speed"
        case encoderSpeedActive = "encoder_speed_active"
    }

    public init(
        fps: Int,
        width: Int,
        height: Int,
        codec: String? = nil,
        maxBitrateKbps: Int? = nil,
        hideRemoteCursor: Bool? = nil,
        forceHideRemoteCursor: Bool? = nil,
        encoderSpeed: String? = nil,
        encoderSpeedActive: String? = nil
    ) {
        self.fps = fps
        self.width = width
        self.height = height
        self.codec = codec
        self.maxBitrateKbps = maxBitrateKbps
        self.hideRemoteCursor = hideRemoteCursor
        self.forceHideRemoteCursor = forceHideRemoteCursor
        self.encoderSpeed = encoderSpeed
        self.encoderSpeedActive = encoderSpeedActive
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        fps = try c.decodeIfPresent(Int.self, forKey: .fps) ?? 0
        width = try c.decodeIfPresent(Int.self, forKey: .width) ?? 0
        height = try c.decodeIfPresent(Int.self, forKey: .height) ?? 0
        codec = try c.decodeIfPresent(String.self, forKey: .codec)
        maxBitrateKbps = try c.decodeIfPresent(Int.self, forKey: .maxBitrateKbps)
        hideRemoteCursor = try c.decodeIfPresent(Bool.self, forKey: .hideRemoteCursor)
        forceHideRemoteCursor = try c.decodeIfPresent(Bool.self, forKey: .forceHideRemoteCursor)
        encoderSpeed = try c.decodeIfPresent(String.self, forKey: .encoderSpeed)
        encoderSpeedActive = try c.decodeIfPresent(String.self, forKey: .encoderSpeedActive)
    }
}

public struct ClipboardFileMeta: Codable, Sendable, Equatable {
    public var name: String
    public var size: Int64
    public var isDir: Bool

    enum CodingKeys: String, CodingKey {
        case name, size
        case isDir = "is_dir"
    }

    public init(name: String, size: Int64 = 0, isDir: Bool = false) {
        self.name = name
        self.size = size
        self.isDir = isDir
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        isDir = try c.decodeIfPresent(Bool.self, forKey: .isDir) ?? false
    }
}

public struct HostVideoStats: Codable, Sendable, Equatable {
    public var encoder: String
    public var capture: String
    public var serialized: Bool
    public var targetFps: Int
    public var encodeFps: Double
    public var captureFps: Double
    public var repeatFps: Double
    public var emptyPackets: UInt64
    public var pipeDropped: UInt64
    public var encodeMeanMs: Double
    public var encodeP95Ms: Double
    public var captureMeanMs: Double
    public var bitrateKbps: Int

    enum CodingKeys: String, CodingKey {
        case encoder, capture, serialized
        case targetFps = "target_fps"
        case encodeFps = "encode_fps"
        case captureFps = "capture_fps"
        case repeatFps = "repeat_fps"
        case emptyPackets = "empty_packets"
        case pipeDropped = "pipe_dropped"
        case encodeMeanMs = "encode_mean_ms"
        case encodeP95Ms = "encode_p95_ms"
        case captureMeanMs = "capture_mean_ms"
        case bitrateKbps = "bitrate_kbps"
    }

    public init(
        encoder: String = "",
        capture: String = "",
        serialized: Bool = false,
        targetFps: Int = 0,
        encodeFps: Double = 0,
        captureFps: Double = 0,
        repeatFps: Double = 0,
        emptyPackets: UInt64 = 0,
        pipeDropped: UInt64 = 0,
        encodeMeanMs: Double = 0,
        encodeP95Ms: Double = 0,
        captureMeanMs: Double = 0,
        bitrateKbps: Int = 0
    ) {
        self.encoder = encoder
        self.capture = capture
        self.serialized = serialized
        self.targetFps = targetFps
        self.encodeFps = encodeFps
        self.captureFps = captureFps
        self.repeatFps = repeatFps
        self.emptyPackets = emptyPackets
        self.pipeDropped = pipeDropped
        self.encodeMeanMs = encodeMeanMs
        self.encodeP95Ms = encodeP95Ms
        self.captureMeanMs = captureMeanMs
        self.bitrateKbps = bitrateKbps
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        encoder = try c.decodeIfPresent(String.self, forKey: .encoder) ?? ""
        capture = try c.decodeIfPresent(String.self, forKey: .capture) ?? ""
        serialized = try c.decodeIfPresent(Bool.self, forKey: .serialized) ?? false
        targetFps = try c.decodeIfPresent(Int.self, forKey: .targetFps) ?? 0
        encodeFps = try c.decodeIfPresent(Double.self, forKey: .encodeFps) ?? 0
        captureFps = try c.decodeIfPresent(Double.self, forKey: .captureFps) ?? 0
        repeatFps = try c.decodeIfPresent(Double.self, forKey: .repeatFps) ?? 0
        emptyPackets = try c.decodeIfPresent(UInt64.self, forKey: .emptyPackets) ?? 0
        pipeDropped = try c.decodeIfPresent(UInt64.self, forKey: .pipeDropped) ?? 0
        encodeMeanMs = try c.decodeIfPresent(Double.self, forKey: .encodeMeanMs) ?? 0
        encodeP95Ms = try c.decodeIfPresent(Double.self, forKey: .encodeP95Ms) ?? 0
        captureMeanMs = try c.decodeIfPresent(Double.self, forKey: .captureMeanMs) ?? 0
        bitrateKbps = try c.decodeIfPresent(Int.self, forKey: .bitrateKbps) ?? 0
    }
}

public struct UIWindowInfo: Codable, Sendable {
    public var id: String
    public var title: String
    public var app: String
    public var pid: Int
    public var x: Int
    public var y: Int
    public var width: Int
    public var height: Int
    public var focused: Bool
    public var minimized: Bool

    public init(
        id: String = "",
        title: String = "",
        app: String = "",
        pid: Int = 0,
        x: Int = 0,
        y: Int = 0,
        width: Int = 0,
        height: Int = 0,
        focused: Bool = false,
        minimized: Bool = false
    ) {
        self.id = id
        self.title = title
        self.app = app
        self.pid = pid
        self.x = x
        self.y = y
        self.width = width
        self.height = height
        self.focused = focused
        self.minimized = minimized
    }
}

public struct UITreeNode: Codable, Sendable {
    public var id: String
    public var role: String
    public var name: String
    public var value: String
    public var x: Int
    public var y: Int
    public var width: Int
    public var height: Int
    public var centerX: Int
    public var centerY: Int
    public var enabled: Bool
    public var focused: Bool
    public var depth: Int

    enum CodingKeys: String, CodingKey {
        case id, role, name, value, x, y, width, height, enabled, focused, depth
        case centerX = "center_x"
        case centerY = "center_y"
    }

    public init(
        id: String = "",
        role: String = "",
        name: String = "",
        value: String = "",
        x: Int = 0,
        y: Int = 0,
        width: Int = 0,
        height: Int = 0,
        centerX: Int = 0,
        centerY: Int = 0,
        enabled: Bool = false,
        focused: Bool = false,
        depth: Int = 0
    ) {
        self.id = id
        self.role = role
        self.name = name
        self.value = value
        self.x = x
        self.y = y
        self.width = width
        self.height = height
        self.centerX = centerX
        self.centerY = centerY
        self.enabled = enabled
        self.focused = focused
        self.depth = depth
    }
}

public struct OCRTextBlock: Codable, Sendable {
    public var text: String
    public var x: Int
    public var y: Int
    public var width: Int
    public var height: Int
    public var centerX: Int
    public var centerY: Int
    public var confidence: Double

    enum CodingKeys: String, CodingKey {
        case text, x, y, width, height, confidence
        case centerX = "center_x"
        case centerY = "center_y"
    }

    public init(
        text: String = "",
        x: Int = 0,
        y: Int = 0,
        width: Int = 0,
        height: Int = 0,
        centerX: Int = 0,
        centerY: Int = 0,
        confidence: Double = 0
    ) {
        self.text = text
        self.x = x
        self.y = y
        self.width = width
        self.height = height
        self.centerX = centerX
        self.centerY = centerY
        self.confidence = confidence
    }
}

public struct UIActionResult: Codable, Sendable {
    public var ok: Bool
    public var nodeId: String
    public var action: String
    public var role: String
    public var name: String
    public var value: String
    public var background: Bool
    public var message: String

    enum CodingKeys: String, CodingKey {
        case ok, action, role, name, value, background, message
        case nodeId = "node_id"
    }

    public init(
        ok: Bool = false,
        nodeId: String = "",
        action: String = "",
        role: String = "",
        name: String = "",
        value: String = "",
        background: Bool = false,
        message: String = ""
    ) {
        self.ok = ok
        self.nodeId = nodeId
        self.action = action
        self.role = role
        self.name = name
        self.value = value
        self.background = background
        self.message = message
    }
}

public struct MobileDeviceInfo: Codable, Sendable {
    public var serial: String
    public var state: String
    public var model: String
    public var product: String
    public var device: String
    public var transport: String

    public init(
        serial: String = "",
        state: String = "",
        model: String = "",
        product: String = "",
        device: String = "",
        transport: String = ""
    ) {
        self.serial = serial
        self.state = state
        self.model = model
        self.product = product
        self.device = device
        self.transport = transport
    }
}

public struct ControlMessage: Codable, Sendable {
    public var type: String
    public var monitors: [MonitorInfo]?
    public var monitorId: Int?
    public var enabled: Bool?
    public var locked: Bool?
    public var video: VideoSettings?
    public var videoCaps: VideoCodecCapabilities?
    public var hostVideoStats: HostVideoStats?
    public var transport: String?
    public var relay: Bool?
    public var codec: String?
    public var codecs: [String]?
    public var message: String?
    public var code: String?
    public var fileId: String?
    public var fileName: String?
    public var filePath: String?
    public var fileDone: Bool?
    public var sent: Int64?
    public var total: Int64?
    public var fileCount: Int?
    public var clipboardOfferId: String?
    public var clipboardBatchId: String?
    public var clipboardHash: String?
    public var clipboardFiles: [ClipboardFileMeta]?
    public var cursor: String?
    public var permissions: Permissions?
    public var action: String?
    public var systemActions: [String]?
    public var requestId: String?
    public var maxWidth: Int?
    public var quality: Int?
    public var width: Int?
    public var height: Int?
    public var mimeType: String?
    public var chunkIdx: Int?
    public var chunkCnt: Int?
    public var data: String?
    public var cropX: Int?
    public var cropY: Int?
    public var cropW: Int?
    public var cropH: Int?
    public var drawCursor: Bool?
    public var diffOnly: Bool?
    public var changed: Bool?
    public var changeRatio: Double?
    public var windowId: String?
    public var windowQuery: String?
    public var nodeId: String?
    public var uiAction: String?
    public var uiValue: String?
    public var uiActionResult: UIActionResult?
    public var maxDepth: Int?
    public var maxNodes: Int?
    public var interactiveOnly: Bool?
    public var uiWindows: [UIWindowInfo]?
    public var uiNodes: [UITreeNode]?
    public var ocrLanguage: String?
    public var ocrBlocks: [OCRTextBlock]?
    public var mobileSerial: String?
    public var mobileDevices: [MobileDeviceInfo]?
    public var mobilePayload: String?

    enum CodingKeys: String, CodingKey {
        case type, monitors, enabled, locked, video, transport, relay, codec, codecs, message, code, sent, total, permissions, action, quality, width, height, data, changed
        case monitorId = "monitor_id"
        case videoCaps = "video_caps"
        case hostVideoStats = "host_video_stats"
        case fileId = "file_id"
        case fileName = "file_name"
        case filePath = "file_path"
        case fileDone = "file_done"
        case fileCount = "file_count"
        case clipboardOfferId = "clipboard_offer_id"
        case clipboardBatchId = "clipboard_batch_id"
        case clipboardHash = "clipboard_hash"
        case clipboardFiles = "clipboard_files"
        case cursor
        case systemActions = "system_actions"
        case requestId = "request_id"
        case maxWidth = "max_width"
        case mimeType = "mime_type"
        case chunkIdx = "chunk_idx"
        case chunkCnt = "chunk_cnt"
        case cropX = "crop_x"
        case cropY = "crop_y"
        case cropW = "crop_w"
        case cropH = "crop_h"
        case drawCursor = "draw_cursor"
        case diffOnly = "diff_only"
        case changeRatio = "change_ratio"
        case windowId = "window_id"
        case windowQuery = "window_query"
        case nodeId = "node_id"
        case uiAction = "ui_action"
        case uiValue = "ui_value"
        case uiActionResult = "ui_action_result"
        case maxDepth = "max_depth"
        case maxNodes = "max_nodes"
        case interactiveOnly = "interactive_only"
        case uiWindows = "ui_windows"
        case uiNodes = "ui_nodes"
        case ocrLanguage = "ocr_language"
        case ocrBlocks = "ocr_blocks"
        case mobileSerial = "mobile_serial"
        case mobileDevices = "mobile_devices"
        case mobilePayload = "mobile_payload"
    }

    public init(
        type: String,
        monitors: [MonitorInfo]? = nil,
        monitorId: Int? = nil,
        enabled: Bool? = nil,
        video: VideoSettings? = nil,
        transport: String? = nil,
        relay: Bool? = nil,
        codec: String? = nil,
        codecs: [String]? = nil,
        message: String? = nil,
        code: String? = nil,
        fileId: String? = nil,
        fileName: String? = nil,
        filePath: String? = nil,
        fileDone: Bool? = nil,
        sent: Int64? = nil,
        total: Int64? = nil,
        permissions: Permissions? = nil,
        action: String? = nil,
        systemActions: [String]? = nil,
        locked: Bool? = nil,
        videoCaps: VideoCodecCapabilities? = nil,
        hostVideoStats: HostVideoStats? = nil,
        fileCount: Int? = nil,
        clipboardOfferId: String? = nil,
        clipboardBatchId: String? = nil,
        clipboardHash: String? = nil,
        clipboardFiles: [ClipboardFileMeta]? = nil,
        cursor: String? = nil,
        requestId: String? = nil,
        maxWidth: Int? = nil,
        quality: Int? = nil,
        width: Int? = nil,
        height: Int? = nil,
        mimeType: String? = nil,
        chunkIdx: Int? = nil,
        chunkCnt: Int? = nil,
        data: String? = nil,
        cropX: Int? = nil,
        cropY: Int? = nil,
        cropW: Int? = nil,
        cropH: Int? = nil,
        drawCursor: Bool? = nil,
        diffOnly: Bool? = nil,
        changed: Bool? = nil,
        changeRatio: Double? = nil,
        windowId: String? = nil,
        windowQuery: String? = nil,
        nodeId: String? = nil,
        uiAction: String? = nil,
        uiValue: String? = nil,
        uiActionResult: UIActionResult? = nil,
        maxDepth: Int? = nil,
        maxNodes: Int? = nil,
        interactiveOnly: Bool? = nil,
        uiWindows: [UIWindowInfo]? = nil,
        uiNodes: [UITreeNode]? = nil,
        ocrLanguage: String? = nil,
        ocrBlocks: [OCRTextBlock]? = nil,
        mobileSerial: String? = nil,
        mobileDevices: [MobileDeviceInfo]? = nil,
        mobilePayload: String? = nil
    ) {
        self.type = type
        self.monitors = monitors
        self.monitorId = monitorId
        self.enabled = enabled
        self.locked = locked
        self.video = video
        self.videoCaps = videoCaps
        self.hostVideoStats = hostVideoStats
        self.transport = transport
        self.relay = relay
        self.codec = codec
        self.codecs = codecs
        self.message = message
        self.code = code
        self.fileId = fileId
        self.fileName = fileName
        self.filePath = filePath
        self.fileDone = fileDone
        self.sent = sent
        self.total = total
        self.fileCount = fileCount
        self.clipboardOfferId = clipboardOfferId
        self.clipboardBatchId = clipboardBatchId
        self.clipboardHash = clipboardHash
        self.clipboardFiles = clipboardFiles
        self.permissions = permissions
        self.action = action
        self.systemActions = systemActions
        self.cursor = cursor
        self.requestId = requestId
        self.maxWidth = maxWidth
        self.quality = quality
        self.width = width
        self.height = height
        self.mimeType = mimeType
        self.chunkIdx = chunkIdx
        self.chunkCnt = chunkCnt
        self.data = data
        self.cropX = cropX
        self.cropY = cropY
        self.cropW = cropW
        self.cropH = cropH
        self.drawCursor = drawCursor
        self.diffOnly = diffOnly
        self.changed = changed
        self.changeRatio = changeRatio
        self.windowId = windowId
        self.windowQuery = windowQuery
        self.nodeId = nodeId
        self.uiAction = uiAction
        self.uiValue = uiValue
        self.uiActionResult = uiActionResult
        self.maxDepth = maxDepth
        self.maxNodes = maxNodes
        self.interactiveOnly = interactiveOnly
        self.uiWindows = uiWindows
        self.uiNodes = uiNodes
        self.ocrLanguage = ocrLanguage
        self.ocrBlocks = ocrBlocks
        self.mobileSerial = mobileSerial
        self.mobileDevices = mobileDevices
        self.mobilePayload = mobilePayload
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        monitors = try c.decodeIfPresent([MonitorInfo].self, forKey: .monitors)
        monitorId = try c.decodeIfPresent(Int.self, forKey: .monitorId)
        enabled = try c.decodeIfPresent(Bool.self, forKey: .enabled)
        locked = try c.decodeIfPresent(Bool.self, forKey: .locked)
        video = try c.decodeIfPresent(VideoSettings.self, forKey: .video)
        videoCaps = try c.decodeIfPresent(VideoCodecCapabilities.self, forKey: .videoCaps)
        hostVideoStats = try c.decodeIfPresent(HostVideoStats.self, forKey: .hostVideoStats)
        transport = try c.decodeIfPresent(String.self, forKey: .transport)
        relay = try c.decodeIfPresent(Bool.self, forKey: .relay)
        codec = try c.decodeIfPresent(String.self, forKey: .codec)
        codecs = try c.decodeIfPresent([String].self, forKey: .codecs)
        message = try c.decodeIfPresent(String.self, forKey: .message)
        code = try c.decodeIfPresent(String.self, forKey: .code)
        fileId = try c.decodeIfPresent(String.self, forKey: .fileId)
        fileName = try c.decodeIfPresent(String.self, forKey: .fileName)
        filePath = try c.decodeIfPresent(String.self, forKey: .filePath)
        fileDone = try c.decodeIfPresent(Bool.self, forKey: .fileDone)
        sent = try c.decodeIfPresent(Int64.self, forKey: .sent)
        total = try c.decodeIfPresent(Int64.self, forKey: .total)
        fileCount = try c.decodeIfPresent(Int.self, forKey: .fileCount)
        clipboardOfferId = try c.decodeIfPresent(String.self, forKey: .clipboardOfferId)
        clipboardBatchId = try c.decodeIfPresent(String.self, forKey: .clipboardBatchId)
        clipboardHash = try c.decodeIfPresent(String.self, forKey: .clipboardHash)
        clipboardFiles = try c.decodeIfPresent([ClipboardFileMeta].self, forKey: .clipboardFiles)
        permissions = try c.decodeIfPresent(Permissions.self, forKey: .permissions)
        action = try c.decodeIfPresent(String.self, forKey: .action)
        systemActions = try c.decodeIfPresent([String].self, forKey: .systemActions)
        cursor = try c.decodeIfPresent(String.self, forKey: .cursor)
        requestId = try c.decodeIfPresent(String.self, forKey: .requestId)
        maxWidth = try c.decodeIfPresent(Int.self, forKey: .maxWidth)
        quality = try c.decodeIfPresent(Int.self, forKey: .quality)
        width = try c.decodeIfPresent(Int.self, forKey: .width)
        height = try c.decodeIfPresent(Int.self, forKey: .height)
        mimeType = try c.decodeIfPresent(String.self, forKey: .mimeType)
        chunkIdx = try c.decodeIfPresent(Int.self, forKey: .chunkIdx)
        chunkCnt = try c.decodeIfPresent(Int.self, forKey: .chunkCnt)
        data = try c.decodeIfPresent(String.self, forKey: .data)
        cropX = try c.decodeIfPresent(Int.self, forKey: .cropX)
        cropY = try c.decodeIfPresent(Int.self, forKey: .cropY)
        cropW = try c.decodeIfPresent(Int.self, forKey: .cropW)
        cropH = try c.decodeIfPresent(Int.self, forKey: .cropH)
        drawCursor = try c.decodeIfPresent(Bool.self, forKey: .drawCursor)
        diffOnly = try c.decodeIfPresent(Bool.self, forKey: .diffOnly)
        changed = try c.decodeIfPresent(Bool.self, forKey: .changed)
        changeRatio = try c.decodeIfPresent(Double.self, forKey: .changeRatio)
        windowId = try c.decodeIfPresent(String.self, forKey: .windowId)
        windowQuery = try c.decodeIfPresent(String.self, forKey: .windowQuery)
        nodeId = try c.decodeIfPresent(String.self, forKey: .nodeId)
        uiAction = try c.decodeIfPresent(String.self, forKey: .uiAction)
        uiValue = try c.decodeIfPresent(String.self, forKey: .uiValue)
        uiActionResult = try c.decodeIfPresent(UIActionResult.self, forKey: .uiActionResult)
        maxDepth = try c.decodeIfPresent(Int.self, forKey: .maxDepth)
        maxNodes = try c.decodeIfPresent(Int.self, forKey: .maxNodes)
        interactiveOnly = try c.decodeIfPresent(Bool.self, forKey: .interactiveOnly)
        uiWindows = try c.decodeIfPresent([UIWindowInfo].self, forKey: .uiWindows)
        uiNodes = try c.decodeIfPresent([UITreeNode].self, forKey: .uiNodes)
        ocrLanguage = try c.decodeIfPresent(String.self, forKey: .ocrLanguage)
        ocrBlocks = try c.decodeIfPresent([OCRTextBlock].self, forKey: .ocrBlocks)
        mobileSerial = try c.decodeIfPresent(String.self, forKey: .mobileSerial)
        mobileDevices = try c.decodeIfPresent([MobileDeviceInfo].self, forKey: .mobileDevices)
        mobilePayload = try c.decodeIfPresent(String.self, forKey: .mobilePayload)
    }
}

public struct InputEvent: Codable, Sendable {
    public var type: String
    public var action: String?
    public var x: Double?
    public var y: Double?
    public var button: String?
    public var key: String?
    public var code: Int64?
    public var text: String?
    public var delta: Int?
    public var deltaX: Int?
    public var seq: Int64?

    enum CodingKeys: String, CodingKey {
        case type, action, x, y, button, key, code, text, delta, seq
        case deltaX = "delta_x"
    }

    public init(
        type: String,
        action: String? = nil,
        x: Double? = nil,
        y: Double? = nil,
        button: String? = nil,
        key: String? = nil,
        code: Int64? = nil,
        text: String? = nil,
        delta: Int? = nil,
        deltaX: Int? = nil,
        seq: Int64? = nil
    ) {
        self.type = type
        self.action = action
        self.x = x
        self.y = y
        self.button = button
        self.key = key
        self.code = code
        self.text = text
        self.delta = delta
        self.deltaX = deltaX
        self.seq = seq
    }
}

public struct ShellProfile: Codable, Equatable, Identifiable, Sendable {
    public let id: String
    public let name: String
    public let path: String?
    public let isDefault: Bool?

    enum CodingKeys: String, CodingKey {
        case id, name, path
        case isDefault = "is_default"
    }

    public init(
        id: String,
        name: String,
        path: String? = nil,
        isDefault: Bool? = nil
    ) {
        self.id = id
        self.name = name
        self.path = path
        self.isDefault = isDefault
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path)
        isDefault = try c.decodeIfPresent(Bool.self, forKey: .isDefault)
    }
}

public struct TerminalMessage: Codable, Equatable, Sendable {
    public static let typeOpen = "open"
    public static let typeReady = "ready"
    public static let typeInput = "input"
    public static let typeOutput = "output"
    public static let typeResize = "resize"
    public static let typeClose = "close"
    public static let typeExit = "exit"
    public static let typeError = "error"
    public static let typeShells = Wire.terminalMsgShells
    public static let typeSetDefault = Wire.terminalMsgSetDefault

    public let type: String
    public let data: String?
    public let cols: Int?
    public let rows: Int?
    public let code: Int?
    public let shell: String?
    public let error: String?
    public let requestId: String?
    public let shellId: String?
    public let cwd: String?
    public let defaultShell: String?
    public let shells: [ShellProfile]?
    public let canManageShells: Bool?
    public let errorCode: String?

    enum CodingKeys: String, CodingKey {
        case type, data, cols, rows, code, shell, error, shells, cwd
        case requestId = "request_id"
        case shellId = "shell_id"
        case defaultShell = "default_shell"
        case canManageShells = "can_manage_shells"
        case errorCode = "error_code"
    }

    public init(
        type: String,
        data: String? = nil,
        cols: Int? = nil,
        rows: Int? = nil,
        code: Int? = nil,
        shell: String? = nil,
        error: String? = nil,
        requestId: String? = nil,
        shellId: String? = nil,
        cwd: String? = nil,
        defaultShell: String? = nil,
        shells: [ShellProfile]? = nil,
        canManageShells: Bool? = nil,
        errorCode: String? = nil
    ) {
        self.type = type
        self.data = data
        self.cols = cols
        self.rows = rows
        self.code = code
        self.shell = shell
        self.error = error
        self.requestId = requestId
        self.shellId = shellId
        self.cwd = cwd
        self.defaultShell = defaultShell
        self.shells = shells
        self.canManageShells = canManageShells
        self.errorCode = errorCode
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        data = try c.decodeIfPresent(String.self, forKey: .data)
        cols = try c.decodeIfPresent(Int.self, forKey: .cols)
        rows = try c.decodeIfPresent(Int.self, forKey: .rows)
        code = try c.decodeIfPresent(Int.self, forKey: .code)
        shell = try c.decodeIfPresent(String.self, forKey: .shell)
        error = try c.decodeIfPresent(String.self, forKey: .error)
        requestId = try c.decodeIfPresent(String.self, forKey: .requestId)
        shellId = try c.decodeIfPresent(String.self, forKey: .shellId)
        cwd = try c.decodeIfPresent(String.self, forKey: .cwd)
        defaultShell = try c.decodeIfPresent(String.self, forKey: .defaultShell)
        shells = try c.decodeIfPresent([ShellProfile].self, forKey: .shells)
        canManageShells = try c.decodeIfPresent(Bool.self, forKey: .canManageShells)
        errorCode = try c.decodeIfPresent(String.self, forKey: .errorCode)
    }
}

public enum TerminalError: Error, Equatable, Sendable {
    case invalidBase64
    case payloadTooLarge(maxBytes: Int)
}

public enum TerminalPolicy {
    public static let defaultCols = 100
    public static let defaultRows = 30
    public static let minCols = 20
    public static let maxCols = 300
    public static let minRows = 5
    public static let maxRows = 120
    public static let maxChunkBytes = 64 * 1024

    public static func clampSize(cols: Int, rows: Int) -> (cols: Int, rows: Int) {
        let clampedCols: Int
        if cols <= 0 {
            clampedCols = defaultCols
        } else if cols < minCols {
            clampedCols = minCols
        } else if cols > maxCols {
            clampedCols = maxCols
        } else {
            clampedCols = cols
        }
        let clampedRows: Int
        if rows <= 0 {
            clampedRows = defaultRows
        } else if rows < minRows {
            clampedRows = minRows
        } else if rows > maxRows {
            clampedRows = maxRows
        } else {
            clampedRows = rows
        }
        return (clampedCols, clampedRows)
    }

    public static func encodeData(_ raw: Data) -> String {
        if raw.isEmpty {
            return ""
        }
        return raw.base64EncodedString()
    }

    public static func decodeData(_ encoded: String) throws -> Data {
        if encoded.isEmpty {
            return Data()
        }
        let estimatedDecoded = (encoded.utf8.count / 4) * 3
        if estimatedDecoded > maxChunkBytes + 4 {
            throw TerminalError.payloadTooLarge(maxBytes: maxChunkBytes)
        }
        guard let raw = Data(base64Encoded: encoded) else {
            throw TerminalError.invalidBase64
        }
        if raw.count > maxChunkBytes {
            throw TerminalError.payloadTooLarge(maxBytes: maxChunkBytes)
        }
        return raw
    }
}

// MARK: - Remote Agent CLI Wire Models (matches internal/protocol/agent_cli.go)

public enum AgentPolicy {
    public static let maxMessageBytes = 58 * 1024
    public static let maxPtyChunk = 42 * 1024
    public static let maxEventTextBytes = 40 * 1024
    public static let maxUploadChunk = 32 * 1024
    public static let maxAttachmentBytes: Int64 = 20 * 1024 * 1024
    public static let maxAttachmentsPerRun = 8

    public static func encodeUploadData(_ raw: Data) -> String {
        if raw.isEmpty {
            return ""
        }
        return raw.base64EncodedString()
    }

    public static func encodePtyData(_ raw: Data) -> String {
        if raw.isEmpty {
            return ""
        }
        return raw.base64EncodedString()
    }

    public static func decodePtyData(_ encoded: String) throws -> Data {
        if encoded.isEmpty {
            return Data()
        }
        let estimatedDecoded = (encoded.utf8.count / 4) * 3
        if estimatedDecoded > maxPtyChunk + 4 {
            throw TerminalError.payloadTooLarge(maxBytes: maxPtyChunk)
        }
        guard let raw = Data(base64Encoded: encoded) else {
            throw TerminalError.invalidBase64
        }
        if raw.count > maxPtyChunk {
            throw TerminalError.payloadTooLarge(maxBytes: maxPtyChunk)
        }
        return raw
    }
}

public struct AgentModelOption: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var label: String
    public var description: String
    public var supportedEfforts: [String]
    public var defaultEffort: String

    enum CodingKeys: String, CodingKey {
        case id, label, description
        case supportedEfforts = "supported_efforts"
        case defaultEffort = "default_effort"
    }

    public init(
        id: String = "",
        label: String = "",
        description: String = "",
        supportedEfforts: [String] = [],
        defaultEffort: String = ""
    ) {
        self.id = id
        self.label = label
        self.description = description
        self.supportedEfforts = supportedEfforts
        self.defaultEffort = defaultEffort
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        description = try c.decodeIfPresent(String.self, forKey: .description) ?? ""
        supportedEfforts = try c.decodeIfPresent([String].self, forKey: .supportedEfforts) ?? []
        defaultEffort = try c.decodeIfPresent(String.self, forKey: .defaultEffort) ?? ""
    }
}

public struct AgentSlashCommandInfo: Codable, Identifiable, Equatable, Sendable {
    public var command: String
    public var description: String

    public var id: String { command }

    public init(command: String = "", description: String = "") {
        self.command = command
        self.description = description
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
        description = try c.decodeIfPresent(String.self, forKey: .description) ?? ""
    }
}

public struct AgentDescriptor: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var kind: String
    public var version: String
    public var available: Bool
    public var disabled: Bool
    public var statusReason: String
    public var supportsStream: Bool
    public var supportsPty: Bool
    public var supportsAcp: Bool
    public var supportsImages: Bool
    public var installHint: String
    public var custom: Bool
    public var customMode: String
    public var binaryPath: String
    public var promptArgs: [String]
    public var ptyArgs: [String]
    public var acpArgs: [String]
    public var extraArgs: [String]
    public var modes: [String]
    public var defaultMode: String
    public var models: [AgentModelOption]
    public var defaultModel: String
    public var reasoningEfforts: [String]
    public var defaultEffort: String
    public var slashCommands: [AgentSlashCommandInfo]

    public var isSelectable: Bool { available && !disabled }

    public var effectiveModels: [AgentModelOption] {
        if !models.isEmpty { return models }
        let k = (kind.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? id : kind)
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        switch k {
        case "agy", "antigravity":
            return [
                AgentModelOption(id: "gemini-4-neon", label: "Gemini 4 Neon", supportedEfforts: ["low", "medium", "high", "xhigh"], defaultEffort: "high"),
                AgentModelOption(id: "gemini-4-carbon", label: "Gemini 4 Carbon", supportedEfforts: ["low", "medium", "high"], defaultEffort: "medium"),
                AgentModelOption(id: "gemini-4-hydrogen", label: "Gemini 4 Hydrogen", supportedEfforts: ["low", "medium", "high", "xhigh"], defaultEffort: "high"),
                AgentModelOption(id: "gemini-pro-orchestrator-neon", label: "Orchestrator (Neon)"),
                AgentModelOption(id: "claude-opus-5-5", label: "Claude Opus 5.5", supportedEfforts: ["low", "medium", "high"], defaultEffort: "medium"),
                AgentModelOption(id: "claude-sonnet-5-5", label: "Claude Sonnet 5.5", supportedEfforts: ["low", "medium", "high"], defaultEffort: "medium"),
            ]
        case "codex":
            return [
                AgentModelOption(id: "gpt-5.4", label: "GPT-5.4", supportedEfforts: ["low", "medium", "high", "xhigh"], defaultEffort: "medium"),
                AgentModelOption(id: "gpt-5.3-codex", label: "GPT-5.3 Codex", supportedEfforts: ["low", "medium", "high", "xhigh"], defaultEffort: "medium"),
                AgentModelOption(id: "gpt-5.2-codex", label: "GPT-5.2 Codex", supportedEfforts: ["low", "medium", "high", "xhigh"], defaultEffort: "medium"),
            ]
        case "claude":
            return [
                AgentModelOption(id: "sonnet", label: "Claude Sonnet", supportedEfforts: ["low", "medium", "high", "max"], defaultEffort: "medium"),
                AgentModelOption(id: "opus", label: "Claude Opus", supportedEfforts: ["low", "medium", "high", "max"], defaultEffort: "high"),
                AgentModelOption(id: "haiku", label: "Claude Haiku", supportedEfforts: ["low", "medium", "high"], defaultEffort: "medium"),
            ]
        case "deepseek", "dsh":
            return [
                AgentModelOption(id: "deepseek-reasoner", label: "DeepSeek Reasoner", supportedEfforts: ["none", "low", "medium", "high", "max"], defaultEffort: "high"),
                AgentModelOption(id: "deepseek-chat", label: "DeepSeek Chat", supportedEfforts: ["none", "low", "medium", "high"], defaultEffort: "medium"),
                AgentModelOption(id: "deepseek-v4", label: "DeepSeek V4", supportedEfforts: ["none", "low", "medium", "high", "max"], defaultEffort: "high"),
            ]
        case "grok":
            return [
                AgentModelOption(id: "grok-4.7", label: "Grok 4.7"),
                AgentModelOption(id: "grok-4.6", label: "Grok 4.6"),
                AgentModelOption(id: "grok-4.5", label: "Grok 4.5"),
                AgentModelOption(id: "grok-4.20-reasoning", label: "Grok 4.20 Reasoning"),
                AgentModelOption(id: "grok-code-fast-1", label: "Grok Code Fast"),
            ]
        case "gemini":
            return [
                AgentModelOption(id: "gemini-2.5-pro", label: "Gemini 2.5 Pro"),
                AgentModelOption(id: "gemini-2.5-flash", label: "Gemini 2.5 Flash"),
            ]
        default:
            return []
        }
    }

    public func effectiveEfforts(for modelId: String) -> ([String], String) {
        let list = effectiveModels
        let trimmed = modelId.trimmingCharacters(in: .whitespacesAndNewlines)
        let target = trimmed.isEmpty ? defaultModel.trimmingCharacters(in: .whitespacesAndNewlines) : trimmed
        var efforts = reasoningEfforts
        if efforts.isEmpty && models.isEmpty {
            efforts = list.first(where: { !$0.supportedEfforts.isEmpty })?.supportedEfforts ?? []
        }
        var defEff = defaultEffort.trimmingCharacters(in: .whitespacesAndNewlines)
        if !target.isEmpty,
           let match = list.first(where: { $0.id.caseInsensitiveCompare(target) == .orderedSame }) {
            if !match.supportedEfforts.isEmpty {
                efforts = match.supportedEfforts
            } else if models.isEmpty {
                efforts = []
            }
            let mDef = match.defaultEffort.trimmingCharacters(in: .whitespacesAndNewlines)
            if !mDef.isEmpty {
                defEff = mDef
            }
        }
        return (efforts, defEff)
    }

    enum CodingKeys: String, CodingKey {
        case id, name, kind, version, available, disabled, modes, models, custom
        case statusReason = "status_reason"
        case supportsStream = "supports_stream"
        case supportsPty = "supports_pty"
        case supportsAcp = "supports_acp"
        case supportsImages = "supports_images"
        case installHint = "install_hint"
        case customMode = "custom_mode"
        case binaryPath = "binary_path"
        case promptArgs = "prompt_args"
        case ptyArgs = "pty_args"
        case acpArgs = "acp_args"
        case extraArgs = "extra_args"
        case defaultMode = "default_mode"
        case defaultModel = "default_model"
        case reasoningEfforts = "reasoning_efforts"
        case defaultEffort = "default_effort"
        case slashCommands = "slash_commands"
    }

    public init(
        id: String,
        name: String,
        kind: String = "",
        version: String = "",
        available: Bool = false,
        disabled: Bool = false,
        statusReason: String = "",
        supportsStream: Bool = false,
        supportsPty: Bool = false,
        supportsAcp: Bool = false,
        supportsImages: Bool = false,
        installHint: String = "",
        custom: Bool = false,
        customMode: String = "",
        binaryPath: String = "",
        promptArgs: [String] = [],
        ptyArgs: [String] = [],
        acpArgs: [String] = [],
        extraArgs: [String] = [],
        modes: [String] = [],
        defaultMode: String = "",
        models: [AgentModelOption] = [],
        defaultModel: String = "",
        reasoningEfforts: [String] = [],
        defaultEffort: String = "",
        slashCommands: [AgentSlashCommandInfo] = []
    ) {
        self.id = id
        self.name = name
        self.kind = kind
        self.version = version
        self.available = available
        self.disabled = disabled
        self.statusReason = statusReason
        self.supportsStream = supportsStream
        self.supportsPty = supportsPty
        self.supportsAcp = supportsAcp
        self.supportsImages = supportsImages
        self.installHint = installHint
        self.custom = custom
        self.customMode = customMode
        self.binaryPath = binaryPath
        self.promptArgs = promptArgs
        self.ptyArgs = ptyArgs
        self.acpArgs = acpArgs
        self.extraArgs = extraArgs
        self.modes = modes
        self.defaultMode = defaultMode
        self.models = models
        self.defaultModel = defaultModel
        self.reasoningEfforts = reasoningEfforts
        self.defaultEffort = defaultEffort
        self.slashCommands = slashCommands
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        version = try c.decodeIfPresent(String.self, forKey: .version) ?? ""
        available = try c.decodeIfPresent(Bool.self, forKey: .available) ?? false
        disabled = try c.decodeIfPresent(Bool.self, forKey: .disabled) ?? false
        statusReason = try c.decodeIfPresent(String.self, forKey: .statusReason) ?? ""
        supportsStream = try c.decodeIfPresent(Bool.self, forKey: .supportsStream) ?? false
        supportsPty = try c.decodeIfPresent(Bool.self, forKey: .supportsPty) ?? false
        supportsAcp = try c.decodeIfPresent(Bool.self, forKey: .supportsAcp) ?? false
        supportsImages = try c.decodeIfPresent(Bool.self, forKey: .supportsImages) ?? false
        installHint = try c.decodeIfPresent(String.self, forKey: .installHint) ?? ""
        custom = try c.decodeIfPresent(Bool.self, forKey: .custom) ?? false
        customMode = try c.decodeIfPresent(String.self, forKey: .customMode) ?? ""
        binaryPath = try c.decodeIfPresent(String.self, forKey: .binaryPath) ?? ""
        promptArgs = try c.decodeIfPresent([String].self, forKey: .promptArgs) ?? []
        ptyArgs = try c.decodeIfPresent([String].self, forKey: .ptyArgs) ?? []
        acpArgs = try c.decodeIfPresent([String].self, forKey: .acpArgs) ?? []
        extraArgs = try c.decodeIfPresent([String].self, forKey: .extraArgs) ?? []
        modes = try c.decodeIfPresent([String].self, forKey: .modes) ?? []
        defaultMode = try c.decodeIfPresent(String.self, forKey: .defaultMode) ?? ""
        models = try c.decodeIfPresent([AgentModelOption].self, forKey: .models) ?? []
        defaultModel = try c.decodeIfPresent(String.self, forKey: .defaultModel) ?? ""
        reasoningEfforts = try c.decodeIfPresent([String].self, forKey: .reasoningEfforts) ?? []
        defaultEffort = try c.decodeIfPresent(String.self, forKey: .defaultEffort) ?? ""
        slashCommands = try c.decodeIfPresent([AgentSlashCommandInfo].self, forKey: .slashCommands) ?? []
    }
}

public struct AgentDiscoveredWorkspace: Codable, Identifiable, Equatable, Sendable {
    public var path: String
    public var agentIds: [String]
    public var allowed: Bool
    public var sessionCount: Int
    public var lastUsedAt: Int64

    public var id: String { path }

    enum CodingKeys: String, CodingKey {
        case path, allowed
        case agentIds = "agent_ids"
        case sessionCount = "session_count"
        case lastUsedAt = "last_used_at"
    }

    public init(
        path: String,
        agentIds: [String] = [],
        allowed: Bool = false,
        sessionCount: Int = 0,
        lastUsedAt: Int64 = 0
    ) {
        self.path = path
        self.agentIds = agentIds
        self.allowed = allowed
        self.sessionCount = sessionCount
        self.lastUsedAt = lastUsedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        agentIds = try c.decodeIfPresent([String].self, forKey: .agentIds) ?? []
        allowed = try c.decodeIfPresent(Bool.self, forKey: .allowed) ?? false
        sessionCount = try c.decodeIfPresent(Int.self, forKey: .sessionCount) ?? 0
        lastUsedAt = try c.decodeIfPresent(Int64.self, forKey: .lastUsedAt) ?? 0
    }
}

public struct AgentDirEntry: Codable, Identifiable, Equatable, Sendable {
    public var name: String
    public var path: String
    public var hasChildren: Bool

    public var id: String { path }

    enum CodingKeys: String, CodingKey {
        case name, path
        case hasChildren = "has_children"
    }

    public init(name: String, path: String, hasChildren: Bool = false) {
        self.name = name
        self.path = path
        self.hasChildren = hasChildren
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        hasChildren = try c.decodeIfPresent(Bool.self, forKey: .hasChildren) ?? false
    }
}

public struct AgentHistoryItem: Codable, Identifiable, Equatable, Sendable {
    public var agentId: String
    public var cwd: String
    public var conversationId: String
    public var title: String
    public var updatedAt: Int64
    public var source: String
    public var origin: String
    public var archived: Bool
    public var pinned: Bool

    public var id: String { "\(agentId)|\(cwd)|\(conversationId)" }

    public var effectiveOrigin: String {
        switch origin.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "cli": return "cli"
        case "client": return "client"
        case "deskpeer": return "deskpeer"
        default:
            return source.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "native" ? "cli" : "deskpeer"
        }
    }

    enum CodingKeys: String, CodingKey {
        case cwd, title, source, origin, archived, pinned
        case agentId = "agent_id"
        case conversationId = "conversation_id"
        case updatedAt = "updated_at"
    }

    public init(
        agentId: String,
        cwd: String,
        conversationId: String,
        title: String = "",
        updatedAt: Int64 = 0,
        source: String = "",
        origin: String = "",
        archived: Bool = false,
        pinned: Bool = false
    ) {
        self.agentId = agentId
        self.cwd = cwd
        self.conversationId = conversationId
        self.title = title
        self.updatedAt = updatedAt
        self.source = source
        self.origin = origin
        self.archived = archived
        self.pinned = pinned
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        agentId = try c.decodeIfPresent(String.self, forKey: .agentId) ?? ""
        cwd = try c.decodeIfPresent(String.self, forKey: .cwd) ?? ""
        conversationId = try c.decodeIfPresent(String.self, forKey: .conversationId) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        updatedAt = try c.decodeIfPresent(Int64.self, forKey: .updatedAt) ?? 0
        source = try c.decodeIfPresent(String.self, forKey: .source) ?? ""
        origin = try c.decodeIfPresent(String.self, forKey: .origin) ?? ""
        archived = try c.decodeIfPresent(Bool.self, forKey: .archived) ?? false
        pinned = try c.decodeIfPresent(Bool.self, forKey: .pinned) ?? false
    }
}

public struct AgentHistoryToolItem: Codable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var summary: String
    public var output: String
    public var status: String

    enum CodingKeys: String, CodingKey {
        case id, name, summary, output, status
    }

    public init(id: String = "", name: String, summary: String = "", output: String = "", status: String = "") {
        self.id = id
        self.name = name
        self.summary = summary
        self.output = output
        self.status = status
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
        output = try c.decodeIfPresent(String.self, forKey: .output) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
    }
}

public struct AgentHistoryBlock: Codable, Equatable, Sendable {
    public var kind: String
    public var text: String
    public var toolId: String

    enum CodingKeys: String, CodingKey {
        case kind, text
        case toolId = "tool_id"
    }

    public init(kind: String, text: String = "", toolId: String = "") {
        self.kind = kind
        self.text = text
        self.toolId = toolId
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        toolId = try c.decodeIfPresent(String.self, forKey: .toolId) ?? ""
    }
}

public struct AgentHistoryMessage: Codable, Equatable, Sendable {
    public var role: String
    public var text: String
    public var thinking: String
    public var model: String
    public var timestamp: Int64
    public var tools: [AgentHistoryToolItem]
    public var blocks: [AgentHistoryBlock]
    public var totalTools: Int
    public var inProgress: Bool

    enum CodingKeys: String, CodingKey {
        case role, text, thinking, model, timestamp, tools, blocks
        case totalTools = "total_tools"
        case inProgress = "in_progress"
    }

    public init(
        role: String,
        text: String = "",
        thinking: String = "",
        model: String = "",
        timestamp: Int64 = 0,
        tools: [AgentHistoryToolItem] = [],
        blocks: [AgentHistoryBlock] = [],
        totalTools: Int = 0,
        inProgress: Bool = false
    ) {
        self.role = role
        self.text = text
        self.thinking = thinking
        self.model = model
        self.timestamp = timestamp
        self.tools = tools
        self.blocks = blocks
        self.totalTools = totalTools
        self.inProgress = inProgress
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        role = try c.decodeIfPresent(String.self, forKey: .role) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        thinking = try c.decodeIfPresent(String.self, forKey: .thinking) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        timestamp = try c.decodeIfPresent(Int64.self, forKey: .timestamp) ?? 0
        tools = try c.decodeIfPresent([AgentHistoryToolItem].self, forKey: .tools) ?? []
        blocks = try c.decodeIfPresent([AgentHistoryBlock].self, forKey: .blocks) ?? []
        totalTools = try c.decodeIfPresent(Int.self, forKey: .totalTools) ?? 0
        inProgress = try c.decodeIfPresent(Bool.self, forKey: .inProgress) ?? false
    }
}

public struct AgentManagePayload: Codable, Equatable, Sendable {
    public var agentId: String
    public var name: String
    public var enabled: Bool?
    public var binaryPath: String
    public var customMode: String
    public var promptArgs: [String]
    public var ptyArgs: [String]
    public var acpArgs: [String]
    public var defaultMode: String
    public var defaultModel: String
    public var extraArgs: [String]
    public var allowExternalGuest: Bool?
    public var policyEnabled: Bool?
    public var rootPath: String

    enum CodingKeys: String, CodingKey {
        case name, enabled
        case agentId = "agent_id"
        case binaryPath = "binary_path"
        case customMode = "custom_mode"
        case promptArgs = "prompt_args"
        case ptyArgs = "pty_args"
        case acpArgs = "acp_args"
        case defaultMode = "default_mode"
        case defaultModel = "default_model"
        case extraArgs = "extra_args"
        case allowExternalGuest = "allow_external_guest"
        case policyEnabled = "policy_enabled"
        case rootPath = "root_path"
    }

    public init(
        agentId: String = "",
        name: String = "",
        enabled: Bool? = nil,
        binaryPath: String = "",
        customMode: String = "",
        promptArgs: [String] = [],
        ptyArgs: [String] = [],
        acpArgs: [String] = [],
        defaultMode: String = "",
        defaultModel: String = "",
        extraArgs: [String] = [],
        allowExternalGuest: Bool? = nil,
        policyEnabled: Bool? = nil,
        rootPath: String = ""
    ) {
        self.agentId = agentId
        self.name = name
        self.enabled = enabled
        self.binaryPath = binaryPath
        self.customMode = customMode
        self.promptArgs = promptArgs
        self.ptyArgs = ptyArgs
        self.acpArgs = acpArgs
        self.defaultMode = defaultMode
        self.defaultModel = defaultModel
        self.extraArgs = extraArgs
        self.allowExternalGuest = allowExternalGuest
        self.policyEnabled = policyEnabled
        self.rootPath = rootPath
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        agentId = try c.decodeIfPresent(String.self, forKey: .agentId) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        enabled = try c.decodeIfPresent(Bool.self, forKey: .enabled)
        binaryPath = try c.decodeIfPresent(String.self, forKey: .binaryPath) ?? ""
        customMode = try c.decodeIfPresent(String.self, forKey: .customMode) ?? ""
        promptArgs = try c.decodeIfPresent([String].self, forKey: .promptArgs) ?? []
        ptyArgs = try c.decodeIfPresent([String].self, forKey: .ptyArgs) ?? []
        acpArgs = try c.decodeIfPresent([String].self, forKey: .acpArgs) ?? []
        defaultMode = try c.decodeIfPresent(String.self, forKey: .defaultMode) ?? ""
        defaultModel = try c.decodeIfPresent(String.self, forKey: .defaultModel) ?? ""
        extraArgs = try c.decodeIfPresent([String].self, forKey: .extraArgs) ?? []
        allowExternalGuest = try c.decodeIfPresent(Bool.self, forKey: .allowExternalGuest)
        policyEnabled = try c.decodeIfPresent(Bool.self, forKey: .policyEnabled)
        rootPath = try c.decodeIfPresent(String.self, forKey: .rootPath) ?? ""
    }
}

public struct AgentGitStatus: Codable, Equatable, Sendable {
    public var isGitRepo: Bool
    public var branch: String
    public var headSha: String
    public var branches: [String]
    public var stagedFiles: [String]
    public var modifiedFiles: [String]
    public var untrackedFiles: [String]
    public var ahead: Int
    public var behind: Int
    public var dirty: Bool

    enum CodingKeys: String, CodingKey {
        case branch, branches, ahead, behind, dirty
        case isGitRepo = "is_git_repo"
        case headSha = "head_sha"
        case stagedFiles = "staged_files"
        case modifiedFiles = "modified_files"
        case untrackedFiles = "untracked_files"
    }

    public init(
        isGitRepo: Bool = false,
        branch: String = "",
        headSha: String = "",
        branches: [String] = [],
        stagedFiles: [String] = [],
        modifiedFiles: [String] = [],
        untrackedFiles: [String] = [],
        ahead: Int = 0,
        behind: Int = 0,
        dirty: Bool = false
    ) {
        self.isGitRepo = isGitRepo
        self.branch = branch
        self.headSha = headSha
        self.branches = branches
        self.stagedFiles = stagedFiles
        self.modifiedFiles = modifiedFiles
        self.untrackedFiles = untrackedFiles
        self.ahead = ahead
        self.behind = behind
        self.dirty = dirty
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        isGitRepo = try c.decodeIfPresent(Bool.self, forKey: .isGitRepo) ?? false
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        headSha = try c.decodeIfPresent(String.self, forKey: .headSha) ?? ""
        branches = try c.decodeIfPresent([String].self, forKey: .branches) ?? []
        stagedFiles = try c.decodeIfPresent([String].self, forKey: .stagedFiles) ?? []
        modifiedFiles = try c.decodeIfPresent([String].self, forKey: .modifiedFiles) ?? []
        untrackedFiles = try c.decodeIfPresent([String].self, forKey: .untrackedFiles) ?? []
        ahead = try c.decodeIfPresent(Int.self, forKey: .ahead) ?? 0
        behind = try c.decodeIfPresent(Int.self, forKey: .behind) ?? 0
        dirty = try c.decodeIfPresent(Bool.self, forKey: .dirty) ?? false
    }
}

public struct AgentWorktreeInfo: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var path: String
    public var branch: String
    public var agentId: String
    public var createdAt: Int64
    public var changedFiles: Int
    public var additions: Int
    public var deletions: Int
    public var summary: String

    enum CodingKeys: String, CodingKey {
        case id, path, branch, additions, deletions, summary
        case agentId = "agent_id"
        case createdAt = "created_at"
        case changedFiles = "changed_files"
    }

    public init(
        id: String = "",
        path: String = "",
        branch: String = "",
        agentId: String = "",
        createdAt: Int64 = 0,
        changedFiles: Int = 0,
        additions: Int = 0,
        deletions: Int = 0,
        summary: String = ""
    ) {
        self.id = id
        self.path = path
        self.branch = branch
        self.agentId = agentId
        self.createdAt = createdAt
        self.changedFiles = changedFiles
        self.additions = additions
        self.deletions = deletions
        self.summary = summary
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        agentId = try c.decodeIfPresent(String.self, forKey: .agentId) ?? ""
        createdAt = try c.decodeIfPresent(Int64.self, forKey: .createdAt) ?? 0
        changedFiles = try c.decodeIfPresent(Int.self, forKey: .changedFiles) ?? 0
        additions = try c.decodeIfPresent(Int.self, forKey: .additions) ?? 0
        deletions = try c.decodeIfPresent(Int.self, forKey: .deletions) ?? 0
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
    }
}

public struct AgentArenaEntry: Codable, Identifiable, Equatable, Sendable {
    public var agentId: String
    public var agentName: String
    public var taskId: String
    public var runId: String
    public var worktreePath: String
    public var branch: String
    public var status: String
    public var error: String

    public var id: String { "\(agentId)|\(taskId)|\(runId)" }

    enum CodingKeys: String, CodingKey {
        case branch, status, error
        case agentId = "agent_id"
        case agentName = "agent_name"
        case taskId = "task_id"
        case runId = "run_id"
        case worktreePath = "worktree_path"
    }

    public init(
        agentId: String = "",
        agentName: String = "",
        taskId: String = "",
        runId: String = "",
        worktreePath: String = "",
        branch: String = "",
        status: String = "",
        error: String = ""
    ) {
        self.agentId = agentId
        self.agentName = agentName
        self.taskId = taskId
        self.runId = runId
        self.worktreePath = worktreePath
        self.branch = branch
        self.status = status
        self.error = error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        agentId = try c.decodeIfPresent(String.self, forKey: .agentId) ?? ""
        agentName = try c.decodeIfPresent(String.self, forKey: .agentName) ?? ""
        taskId = try c.decodeIfPresent(String.self, forKey: .taskId) ?? ""
        runId = try c.decodeIfPresent(String.self, forKey: .runId) ?? ""
        worktreePath = try c.decodeIfPresent(String.self, forKey: .worktreePath) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }
}

public struct AgentWorkspaceRuleFile: Codable, Identifiable, Equatable, Sendable {
    public var name: String
    public var relPath: String
    public var size: Int64

    public var id: String { relPath }

    enum CodingKeys: String, CodingKey {
        case name, size
        case relPath = "rel_path"
    }

    public init(name: String = "", relPath: String = "", size: Int64 = 0) {
        self.name = name
        self.relPath = relPath
        self.size = size
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        relPath = try c.decodeIfPresent(String.self, forKey: .relPath) ?? ""
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
    }
}

public struct AgentWorkspaceContext: Codable, Equatable, Sendable {
    public var cwd: String
    public var isGitRepo: Bool
    public var branch: String
    public var headSha: String
    public var dirty: Bool
    public var ruleFiles: [AgentWorkspaceRuleFile]
    public var mcpServerNames: [String]
    public var skills: [String]
    public var slashCommands: [AgentSlashCommandInfo]

    enum CodingKeys: String, CodingKey {
        case cwd, branch, dirty, skills
        case isGitRepo = "is_git_repo"
        case headSha = "head_sha"
        case ruleFiles = "rule_files"
        case mcpServerNames = "mcp_server_names"
        case slashCommands = "slash_commands"
    }

    public init(
        cwd: String = "",
        isGitRepo: Bool = false,
        branch: String = "",
        headSha: String = "",
        dirty: Bool = false,
        ruleFiles: [AgentWorkspaceRuleFile] = [],
        mcpServerNames: [String] = [],
        skills: [String] = [],
        slashCommands: [AgentSlashCommandInfo] = []
    ) {
        self.cwd = cwd
        self.isGitRepo = isGitRepo
        self.branch = branch
        self.headSha = headSha
        self.dirty = dirty
        self.ruleFiles = ruleFiles
        self.mcpServerNames = mcpServerNames
        self.skills = skills
        self.slashCommands = slashCommands
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        cwd = try c.decodeIfPresent(String.self, forKey: .cwd) ?? ""
        isGitRepo = try c.decodeIfPresent(Bool.self, forKey: .isGitRepo) ?? false
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        headSha = try c.decodeIfPresent(String.self, forKey: .headSha) ?? ""
        dirty = try c.decodeIfPresent(Bool.self, forKey: .dirty) ?? false
        ruleFiles = try c.decodeIfPresent([AgentWorkspaceRuleFile].self, forKey: .ruleFiles) ?? []
        mcpServerNames = try c.decodeIfPresent([String].self, forKey: .mcpServerNames) ?? []
        skills = try c.decodeIfPresent([String].self, forKey: .skills) ?? []
        slashCommands = try c.decodeIfPresent([AgentSlashCommandInfo].self, forKey: .slashCommands) ?? []
    }
}

public struct AgentCrewTask: Codable, Identifiable, Equatable, Sendable {
    public var taskId: String
    public var title: String
    public var spec: String
    public var deps: [String]
    public var assignedDispatchId: String
    public var agentId: String
    public var role: String
    public var status: String
    public var progressNote: String
    public var result: String
    public var failureCount: Int
    public var circuitBroken: Bool

    public var id: String { taskId }

    enum CodingKeys: String, CodingKey {
        case title, spec, deps, role, status, result
        case taskId = "task_id"
        case assignedDispatchId = "assigned_dispatch_id"
        case agentId = "agent_id"
        case progressNote = "progress_note"
        case failureCount = "failure_count"
        case circuitBroken = "circuit_broken"
    }

    public init(
        taskId: String = "",
        title: String = "",
        spec: String = "",
        deps: [String] = [],
        assignedDispatchId: String = "",
        agentId: String = "",
        role: String = "",
        status: String = "",
        progressNote: String = "",
        result: String = "",
        failureCount: Int = 0,
        circuitBroken: Bool = false
    ) {
        self.taskId = taskId
        self.title = title
        self.spec = spec
        self.deps = deps
        self.assignedDispatchId = assignedDispatchId
        self.agentId = agentId
        self.role = role
        self.status = status
        self.progressNote = progressNote
        self.result = result
        self.failureCount = failureCount
        self.circuitBroken = circuitBroken
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        taskId = try c.decodeIfPresent(String.self, forKey: .taskId) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        spec = try c.decodeIfPresent(String.self, forKey: .spec) ?? ""
        deps = try c.decodeIfPresent([String].self, forKey: .deps) ?? []
        assignedDispatchId = try c.decodeIfPresent(String.self, forKey: .assignedDispatchId) ?? ""
        agentId = try c.decodeIfPresent(String.self, forKey: .agentId) ?? ""
        role = try c.decodeIfPresent(String.self, forKey: .role) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        progressNote = try c.decodeIfPresent(String.self, forKey: .progressNote) ?? ""
        result = try c.decodeIfPresent(String.self, forKey: .result) ?? ""
        failureCount = try c.decodeIfPresent(Int.self, forKey: .failureCount) ?? 0
        circuitBroken = try c.decodeIfPresent(Bool.self, forKey: .circuitBroken) ?? false
    }
}

public struct AgentCrewWorker: Codable, Identifiable, Equatable, Sendable {
    public var dispatchId: String
    public var taskId: String
    public var backgroundTaskId: String
    public var label: String
    public var role: String
    public var agentId: String
    public var agentName: String
    public var model: String
    public var worktreeMode: String
    public var worktreePath: String
    public var branch: String
    public var lifecycle: String
    public var outcome: String
    public var keepOpen: Bool
    public var changedFiles: Int
    public var additions: Int
    public var deletions: Int
    public var progressNote: String
    public var latestMail: String
    public var startedAt: Int64
    public var updatedAt: Int64
    public var error: String
    public var pendingApproval: AgentApprovalRequest?
    public var pendingQuestion: AgentQuestionRequest?

    public var id: String { dispatchId }

    enum CodingKeys: String, CodingKey {
        case label, role, model, branch, lifecycle, outcome, additions, deletions, error
        case dispatchId = "dispatch_id"
        case taskId = "task_id"
        case backgroundTaskId = "background_task_id"
        case agentId = "agent_id"
        case agentName = "agent_name"
        case worktreeMode = "worktree_mode"
        case worktreePath = "worktree_path"
        case keepOpen = "keep_open"
        case changedFiles = "changed_files"
        case progressNote = "progress_note"
        case latestMail = "latest_mail"
        case startedAt = "started_at"
        case updatedAt = "updated_at"
        case pendingApproval = "pending_approval"
        case pendingQuestion = "pending_question"
    }

    public init(
        dispatchId: String = "",
        taskId: String = "",
        backgroundTaskId: String = "",
        label: String = "",
        role: String = "",
        agentId: String = "",
        agentName: String = "",
        model: String = "",
        worktreeMode: String = "",
        worktreePath: String = "",
        branch: String = "",
        lifecycle: String = "",
        outcome: String = "",
        keepOpen: Bool = false,
        changedFiles: Int = 0,
        additions: Int = 0,
        deletions: Int = 0,
        progressNote: String = "",
        latestMail: String = "",
        startedAt: Int64 = 0,
        updatedAt: Int64 = 0,
        error: String = "",
        pendingApproval: AgentApprovalRequest? = nil,
        pendingQuestion: AgentQuestionRequest? = nil
    ) {
        self.dispatchId = dispatchId
        self.taskId = taskId
        self.backgroundTaskId = backgroundTaskId
        self.label = label
        self.role = role
        self.agentId = agentId
        self.agentName = agentName
        self.model = model
        self.worktreeMode = worktreeMode
        self.worktreePath = worktreePath
        self.branch = branch
        self.lifecycle = lifecycle
        self.outcome = outcome
        self.keepOpen = keepOpen
        self.changedFiles = changedFiles
        self.additions = additions
        self.deletions = deletions
        self.progressNote = progressNote
        self.latestMail = latestMail
        self.startedAt = startedAt
        self.updatedAt = updatedAt
        self.error = error
        self.pendingApproval = pendingApproval
        self.pendingQuestion = pendingQuestion
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        dispatchId = try c.decodeIfPresent(String.self, forKey: .dispatchId) ?? ""
        taskId = try c.decodeIfPresent(String.self, forKey: .taskId) ?? ""
        backgroundTaskId = try c.decodeIfPresent(String.self, forKey: .backgroundTaskId) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        role = try c.decodeIfPresent(String.self, forKey: .role) ?? ""
        agentId = try c.decodeIfPresent(String.self, forKey: .agentId) ?? ""
        agentName = try c.decodeIfPresent(String.self, forKey: .agentName) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        worktreeMode = try c.decodeIfPresent(String.self, forKey: .worktreeMode) ?? ""
        worktreePath = try c.decodeIfPresent(String.self, forKey: .worktreePath) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        lifecycle = try c.decodeIfPresent(String.self, forKey: .lifecycle) ?? ""
        outcome = try c.decodeIfPresent(String.self, forKey: .outcome) ?? ""
        keepOpen = try c.decodeIfPresent(Bool.self, forKey: .keepOpen) ?? false
        changedFiles = try c.decodeIfPresent(Int.self, forKey: .changedFiles) ?? 0
        additions = try c.decodeIfPresent(Int.self, forKey: .additions) ?? 0
        deletions = try c.decodeIfPresent(Int.self, forKey: .deletions) ?? 0
        progressNote = try c.decodeIfPresent(String.self, forKey: .progressNote) ?? ""
        latestMail = try c.decodeIfPresent(String.self, forKey: .latestMail) ?? ""
        startedAt = try c.decodeIfPresent(Int64.self, forKey: .startedAt) ?? 0
        updatedAt = try c.decodeIfPresent(Int64.self, forKey: .updatedAt) ?? 0
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        pendingApproval = try c.decodeIfPresent(AgentApprovalRequest.self, forKey: .pendingApproval)
        pendingQuestion = try c.decodeIfPresent(AgentQuestionRequest.self, forKey: .pendingQuestion)
    }
}

public struct AgentCrewGate: Codable, Identifiable, Equatable, Sendable {
    public var gateId: String
    public var taskId: String
    public var dispatchId: String
    public var workerLabel: String
    public var question: String
    public var options: [String]
    public var status: String
    public var resolution: String
    public var createdAt: Int64

    public var id: String { gateId }

    enum CodingKeys: String, CodingKey {
        case question, options, status, resolution
        case gateId = "gate_id"
        case taskId = "task_id"
        case dispatchId = "dispatch_id"
        case workerLabel = "worker_label"
        case createdAt = "created_at"
    }

    public init(
        gateId: String = "",
        taskId: String = "",
        dispatchId: String = "",
        workerLabel: String = "",
        question: String = "",
        options: [String] = [],
        status: String = "",
        resolution: String = "",
        createdAt: Int64 = 0
    ) {
        self.gateId = gateId
        self.taskId = taskId
        self.dispatchId = dispatchId
        self.workerLabel = workerLabel
        self.question = question
        self.options = options
        self.status = status
        self.resolution = resolution
        self.createdAt = createdAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        gateId = try c.decodeIfPresent(String.self, forKey: .gateId) ?? ""
        taskId = try c.decodeIfPresent(String.self, forKey: .taskId) ?? ""
        dispatchId = try c.decodeIfPresent(String.self, forKey: .dispatchId) ?? ""
        workerLabel = try c.decodeIfPresent(String.self, forKey: .workerLabel) ?? ""
        question = try c.decodeIfPresent(String.self, forKey: .question) ?? ""
        options = try c.decodeIfPresent([String].self, forKey: .options) ?? []
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        resolution = try c.decodeIfPresent(String.self, forKey: .resolution) ?? ""
        createdAt = try c.decodeIfPresent(Int64.self, forKey: .createdAt) ?? 0
    }
}

public struct AgentCrewRunSummary: Codable, Identifiable, Equatable, Sendable {
    public var crewId: String
    public var objective: String
    public var coordinatorId: String
    public var coordinatorName: String
    public var coordinatorTaskId: String
    public var conversationId: String
    public var allowedAgents: [String]
    public var cwd: String
    public var baseRef: String
    public var integrationPath: String
    public var integrationBranch: String
    public var mergeClean: Bool
    public var conflictFiles: [String]
    public var totalChangedFiles: Int
    public var totalAdditions: Int
    public var totalDeletions: Int
    public var checkpointId: String
    public var status: String
    public var statusNote: String
    public var maxParallel: Int
    public var needsYouCount: Int
    public var tasks: [AgentCrewTask]
    public var workers: [AgentCrewWorker]
    public var gates: [AgentCrewGate]
    public var createdAt: Int64
    public var updatedAt: Int64
    public var error: String

    public var id: String { crewId }

    enum CodingKeys: String, CodingKey {
        case objective, cwd, status, tasks, workers, gates, error
        case crewId = "crew_id"
        case coordinatorId = "coordinator_id"
        case coordinatorName = "coordinator_name"
        case coordinatorTaskId = "coordinator_task_id"
        case conversationId = "conversation_id"
        case allowedAgents = "allowed_agents"
        case baseRef = "base_ref"
        case integrationPath = "integration_path"
        case integrationBranch = "integration_branch"
        case mergeClean = "merge_clean"
        case conflictFiles = "conflict_files"
        case totalChangedFiles = "total_changed_files"
        case totalAdditions = "total_additions"
        case totalDeletions = "total_deletions"
        case checkpointId = "checkpoint_id"
        case statusNote = "status_note"
        case maxParallel = "max_parallel"
        case needsYouCount = "needs_you_count"
        case createdAt = "created_at"
        case updatedAt = "updated_at"
    }

    public init(
        crewId: String = "",
        objective: String = "",
        coordinatorId: String = "",
        coordinatorName: String = "",
        coordinatorTaskId: String = "",
        conversationId: String = "",
        allowedAgents: [String] = [],
        cwd: String = "",
        baseRef: String = "",
        integrationPath: String = "",
        integrationBranch: String = "",
        mergeClean: Bool = false,
        conflictFiles: [String] = [],
        totalChangedFiles: Int = 0,
        totalAdditions: Int = 0,
        totalDeletions: Int = 0,
        checkpointId: String = "",
        status: String = "",
        statusNote: String = "",
        maxParallel: Int = 0,
        needsYouCount: Int = 0,
        tasks: [AgentCrewTask] = [],
        workers: [AgentCrewWorker] = [],
        gates: [AgentCrewGate] = [],
        createdAt: Int64 = 0,
        updatedAt: Int64 = 0,
        error: String = ""
    ) {
        self.crewId = crewId
        self.objective = objective
        self.coordinatorId = coordinatorId
        self.coordinatorName = coordinatorName
        self.coordinatorTaskId = coordinatorTaskId
        self.conversationId = conversationId
        self.allowedAgents = allowedAgents
        self.cwd = cwd
        self.baseRef = baseRef
        self.integrationPath = integrationPath
        self.integrationBranch = integrationBranch
        self.mergeClean = mergeClean
        self.conflictFiles = conflictFiles
        self.totalChangedFiles = totalChangedFiles
        self.totalAdditions = totalAdditions
        self.totalDeletions = totalDeletions
        self.checkpointId = checkpointId
        self.status = status
        self.statusNote = statusNote
        self.maxParallel = maxParallel
        self.needsYouCount = needsYouCount
        self.tasks = tasks
        self.workers = workers
        self.gates = gates
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.error = error
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        crewId = try c.decodeIfPresent(String.self, forKey: .crewId) ?? ""
        objective = try c.decodeIfPresent(String.self, forKey: .objective) ?? ""
        coordinatorId = try c.decodeIfPresent(String.self, forKey: .coordinatorId) ?? ""
        coordinatorName = try c.decodeIfPresent(String.self, forKey: .coordinatorName) ?? ""
        coordinatorTaskId = try c.decodeIfPresent(String.self, forKey: .coordinatorTaskId) ?? ""
        conversationId = try c.decodeIfPresent(String.self, forKey: .conversationId) ?? ""
        allowedAgents = try c.decodeIfPresent([String].self, forKey: .allowedAgents) ?? []
        cwd = try c.decodeIfPresent(String.self, forKey: .cwd) ?? ""
        baseRef = try c.decodeIfPresent(String.self, forKey: .baseRef) ?? ""
        integrationPath = try c.decodeIfPresent(String.self, forKey: .integrationPath) ?? ""
        integrationBranch = try c.decodeIfPresent(String.self, forKey: .integrationBranch) ?? ""
        mergeClean = try c.decodeIfPresent(Bool.self, forKey: .mergeClean) ?? false
        conflictFiles = try c.decodeIfPresent([String].self, forKey: .conflictFiles) ?? []
        totalChangedFiles = try c.decodeIfPresent(Int.self, forKey: .totalChangedFiles) ?? 0
        totalAdditions = try c.decodeIfPresent(Int.self, forKey: .totalAdditions) ?? 0
        totalDeletions = try c.decodeIfPresent(Int.self, forKey: .totalDeletions) ?? 0
        checkpointId = try c.decodeIfPresent(String.self, forKey: .checkpointId) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        statusNote = try c.decodeIfPresent(String.self, forKey: .statusNote) ?? ""
        maxParallel = try c.decodeIfPresent(Int.self, forKey: .maxParallel) ?? 0
        needsYouCount = try c.decodeIfPresent(Int.self, forKey: .needsYouCount) ?? 0
        tasks = try c.decodeIfPresent([AgentCrewTask].self, forKey: .tasks) ?? []
        workers = try c.decodeIfPresent([AgentCrewWorker].self, forKey: .workers) ?? []
        gates = try c.decodeIfPresent([AgentCrewGate].self, forKey: .gates) ?? []
        createdAt = try c.decodeIfPresent(Int64.self, forKey: .createdAt) ?? 0
        updatedAt = try c.decodeIfPresent(Int64.self, forKey: .updatedAt) ?? 0
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }
}

public struct AgentCatalog: Codable, Equatable, Sendable {
    public var agents: [AgentDescriptor]
    public var allowedRoots: [String]
    public var defaultAgentId: String
    public var defaultCwd: String
    public var recentSessions: [AgentHistoryItem]
    public var discoveredWorkspaces: [AgentDiscoveredWorkspace]
    public var canManageRoots: Bool
    public var canManageAgents: Bool
    public var allowExternalGuest: Bool
    public var agentEnabled: Bool
    public var defaultApprovalPolicy: String
    public var supportsSnapshot: Bool
    public var supportsTasks: Bool
    public var activeTasks: [AgentTaskSummary]
    public var supportsCrew: Bool
    public var activeCrews: [AgentCrewRunSummary]

    enum CodingKeys: String, CodingKey {
        case agents
        case allowedRoots = "allowed_roots"
        case defaultAgentId = "default_agent_id"
        case defaultCwd = "default_cwd"
        case recentSessions = "recent_sessions"
        case discoveredWorkspaces = "discovered_workspaces"
        case canManageRoots = "can_manage_roots"
        case canManageAgents = "can_manage_agents"
        case allowExternalGuest = "allow_external_guest"
        case agentEnabled = "agent_enabled"
        case defaultApprovalPolicy = "default_approval_policy"
        case supportsSnapshot = "supports_snapshot"
        case supportsTasks = "supports_tasks"
        case activeTasks = "active_tasks"
        case supportsCrew = "supports_crew"
        case activeCrews = "active_crews"
    }

    public init(
        agents: [AgentDescriptor] = [],
        allowedRoots: [String] = [],
        defaultAgentId: String = "",
        defaultCwd: String = "",
        recentSessions: [AgentHistoryItem] = [],
        discoveredWorkspaces: [AgentDiscoveredWorkspace] = [],
        canManageRoots: Bool = false,
        canManageAgents: Bool = false,
        allowExternalGuest: Bool = false,
        agentEnabled: Bool = false,
        defaultApprovalPolicy: String = "",
        supportsSnapshot: Bool = false,
        supportsTasks: Bool = false,
        activeTasks: [AgentTaskSummary] = [],
        supportsCrew: Bool = false,
        activeCrews: [AgentCrewRunSummary] = []
    ) {
        self.agents = agents
        self.allowedRoots = allowedRoots
        self.defaultAgentId = defaultAgentId
        self.defaultCwd = defaultCwd
        self.recentSessions = recentSessions
        self.discoveredWorkspaces = discoveredWorkspaces
        self.canManageRoots = canManageRoots
        self.canManageAgents = canManageAgents
        self.allowExternalGuest = allowExternalGuest
        self.agentEnabled = agentEnabled
        self.defaultApprovalPolicy = defaultApprovalPolicy
        self.supportsSnapshot = supportsSnapshot
        self.supportsTasks = supportsTasks
        self.activeTasks = activeTasks
        self.supportsCrew = supportsCrew
        self.activeCrews = activeCrews
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        agents = try c.decodeIfPresent([AgentDescriptor].self, forKey: .agents) ?? []
        allowedRoots = try c.decodeIfPresent([String].self, forKey: .allowedRoots) ?? []
        defaultAgentId = try c.decodeIfPresent(String.self, forKey: .defaultAgentId) ?? ""
        defaultCwd = try c.decodeIfPresent(String.self, forKey: .defaultCwd) ?? ""
        recentSessions = try c.decodeIfPresent([AgentHistoryItem].self, forKey: .recentSessions) ?? []
        discoveredWorkspaces = try c.decodeIfPresent([AgentDiscoveredWorkspace].self, forKey: .discoveredWorkspaces) ?? []
        canManageRoots = try c.decodeIfPresent(Bool.self, forKey: .canManageRoots) ?? false
        canManageAgents = try c.decodeIfPresent(Bool.self, forKey: .canManageAgents) ?? false
        allowExternalGuest = try c.decodeIfPresent(Bool.self, forKey: .allowExternalGuest) ?? false
        agentEnabled = try c.decodeIfPresent(Bool.self, forKey: .agentEnabled) ?? false
        defaultApprovalPolicy = try c.decodeIfPresent(String.self, forKey: .defaultApprovalPolicy) ?? ""
        supportsSnapshot = try c.decodeIfPresent(Bool.self, forKey: .supportsSnapshot) ?? false
        supportsTasks = try c.decodeIfPresent(Bool.self, forKey: .supportsTasks) ?? false
        activeTasks = try c.decodeIfPresent([AgentTaskSummary].self, forKey: .activeTasks) ?? []
        supportsCrew = try c.decodeIfPresent(Bool.self, forKey: .supportsCrew) ?? false
        activeCrews = try c.decodeIfPresent([AgentCrewRunSummary].self, forKey: .activeCrews) ?? []
    }
}

public struct AgentStreamEvent: Codable, Equatable, Sendable {
    public static let kindSessionInit = "session_init"
    public static let kindThinkingDelta = "thinking_delta"
    public static let kindTextDelta = "text_delta"
    public static let kindToolStart = "tool_start"
    public static let kindToolUpdate = "tool_update"
    public static let kindToolEnd = "tool_end"
    public static let kindStatus = "status"
    public static let kindApprovalRequest = "approval_request"
    public static let kindApprovalResolved = "approval_resolved"
    public static let kindQuestionRequest = "question_request"
    public static let kindQuestionResolved = "question_resolved"
    public static let kindTurnDone = "turn_done"
    public static let kindError = "error"

    public var kind: String
    public var text: String
    public var conversationId: String
    public var model: String
    public var toolId: String
    public var toolName: String
    public var toolSummary: String
    public var toolOutput: String
    public var toolSuccess: Bool?
    public var status: String
    public var durationMs: Int64
    public var inputTokens: Int
    public var outputTokens: Int
    public var exitCode: Int
    public var error: String
    public var seq: Int64
    public var checkpointId: String
    public var changedFiles: Int
    public var additions: Int
    public var deletions: Int
    public var approval: AgentApprovalRequest?
    public var question: AgentQuestionRequest?
    public var artifacts: [AgentArtifact]
    public var escalateHint: AgentEscalateHint?

    enum CodingKeys: String, CodingKey {
        case kind, text, model, status, error, seq, additions, deletions, approval, question, artifacts
        case conversationId = "conversation_id"
        case toolId = "tool_id"
        case toolName = "tool_name"
        case toolSummary = "tool_summary"
        case toolOutput = "tool_output"
        case toolSuccess = "tool_success"
        case durationMs = "duration_ms"
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case exitCode = "exit_code"
        case checkpointId = "checkpoint_id"
        case changedFiles = "changed_files"
        case escalateHint = "escalate_hint"
    }

    public init(
        kind: String,
        text: String = "",
        conversationId: String = "",
        model: String = "",
        toolId: String = "",
        toolName: String = "",
        toolSummary: String = "",
        toolOutput: String = "",
        toolSuccess: Bool? = nil,
        status: String = "",
        durationMs: Int64 = 0,
        inputTokens: Int = 0,
        outputTokens: Int = 0,
        exitCode: Int = 0,
        error: String = "",
        seq: Int64 = 0,
        checkpointId: String = "",
        changedFiles: Int = 0,
        additions: Int = 0,
        deletions: Int = 0,
        approval: AgentApprovalRequest? = nil,
        question: AgentQuestionRequest? = nil,
        artifacts: [AgentArtifact] = [],
        escalateHint: AgentEscalateHint? = nil
    ) {
        self.kind = kind
        self.text = text
        self.conversationId = conversationId
        self.model = model
        self.toolId = toolId
        self.toolName = toolName
        self.toolSummary = toolSummary
        self.toolOutput = toolOutput
        self.toolSuccess = toolSuccess
        self.status = status
        self.durationMs = durationMs
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.exitCode = exitCode
        self.error = error
        self.seq = seq
        self.checkpointId = checkpointId
        self.changedFiles = changedFiles
        self.additions = additions
        self.deletions = deletions
        self.approval = approval
        self.question = question
        self.artifacts = artifacts
        self.escalateHint = escalateHint
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        text = try c.decodeIfPresent(String.self, forKey: .text) ?? ""
        conversationId = try c.decodeIfPresent(String.self, forKey: .conversationId) ?? ""
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? ""
        toolId = try c.decodeIfPresent(String.self, forKey: .toolId) ?? ""
        toolName = try c.decodeIfPresent(String.self, forKey: .toolName) ?? ""
        toolSummary = try c.decodeIfPresent(String.self, forKey: .toolSummary) ?? ""
        toolOutput = try c.decodeIfPresent(String.self, forKey: .toolOutput) ?? ""
        toolSuccess = try c.decodeIfPresent(Bool.self, forKey: .toolSuccess)
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        durationMs = try c.decodeIfPresent(Int64.self, forKey: .durationMs) ?? 0
        inputTokens = try c.decodeIfPresent(Int.self, forKey: .inputTokens) ?? 0
        outputTokens = try c.decodeIfPresent(Int.self, forKey: .outputTokens) ?? 0
        exitCode = try c.decodeIfPresent(Int.self, forKey: .exitCode) ?? 0
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        seq = try c.decodeIfPresent(Int64.self, forKey: .seq) ?? 0
        checkpointId = try c.decodeIfPresent(String.self, forKey: .checkpointId) ?? ""
        changedFiles = try c.decodeIfPresent(Int.self, forKey: .changedFiles) ?? 0
        additions = try c.decodeIfPresent(Int.self, forKey: .additions) ?? 0
        deletions = try c.decodeIfPresent(Int.self, forKey: .deletions) ?? 0
        approval = try c.decodeIfPresent(AgentApprovalRequest.self, forKey: .approval)
        question = try c.decodeIfPresent(AgentQuestionRequest.self, forKey: .question)
        artifacts = try c.decodeIfPresent([AgentArtifact].self, forKey: .artifacts) ?? []
        escalateHint = try c.decodeIfPresent(AgentEscalateHint.self, forKey: .escalateHint)
    }
}

public struct AgentAttachment: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var mimeType: String
    public var size: Int64
    public var isImage: Bool
    public var relPath: String

    enum CodingKeys: String, CodingKey {
        case id, name, size
        case mimeType = "mime_type"
        case isImage = "is_image"
        case relPath = "rel_path"
    }

    public init(
        id: String = "",
        name: String = "",
        mimeType: String = "",
        size: Int64 = 0,
        isImage: Bool = false,
        relPath: String = ""
    ) {
        self.id = id
        self.name = name
        self.mimeType = mimeType
        self.size = size
        self.isImage = isImage
        self.relPath = relPath
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        mimeType = try c.decodeIfPresent(String.self, forKey: .mimeType) ?? ""
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        isImage = try c.decodeIfPresent(Bool.self, forKey: .isImage) ?? false
        relPath = try c.decodeIfPresent(String.self, forKey: .relPath) ?? ""
    }
}

public struct AgentHostRoot: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var label: String
    public var path: String
    public var kind: String

    public init(id: String = "", label: String = "", path: String = "", kind: String = "") {
        self.id = id
        self.label = label
        self.path = path
        self.kind = kind
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
    }
}

public struct AgentHostEntry: Codable, Equatable, Sendable, Identifiable {
    public var id: String { path }
    public var name: String
    public var path: String
    public var isDir: Bool
    public var size: Int64
    public var modTime: Int64
    public var isImage: Bool
    public var hidden: Bool

    enum CodingKeys: String, CodingKey {
        case name, path, size, hidden
        case isDir = "is_dir"
        case modTime = "mod_time"
        case isImage = "is_image"
    }

    public init(
        name: String = "",
        path: String = "",
        isDir: Bool = false,
        size: Int64 = 0,
        modTime: Int64 = 0,
        isImage: Bool = false,
        hidden: Bool = false
    ) {
        self.name = name
        self.path = path
        self.isDir = isDir
        self.size = size
        self.modTime = modTime
        self.isImage = isImage
        self.hidden = hidden
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        isDir = try c.decodeIfPresent(Bool.self, forKey: .isDir) ?? false
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        modTime = try c.decodeIfPresent(Int64.self, forKey: .modTime) ?? 0
        isImage = try c.decodeIfPresent(Bool.self, forKey: .isImage) ?? false
        hidden = try c.decodeIfPresent(Bool.self, forKey: .hidden) ?? false
    }
}

public struct AgentMessage: Codable, Equatable, Sendable {
    public static let typeCatalog = "catalog"
    public static let typeAddRoot = "add_root"
    public static let typeListDirs = "list_dirs"
    public static let typeDirs = "dirs"
    public static let typeRun = "run"
    public static let typeCancel = "cancel"
    public static let typeEvent = "event"
    public static let typeHistoryList = "history_list"
    public static let typeHistory = "history"
    public static let typeHistoryLoad = "history_load"
    public static let typeHistoryMessages = "history_messages"
    public static let typePtyOpen = "pty_open"
    public static let typePtyReady = "pty_ready"
    public static let typePtyInput = "pty_input"
    public static let typePtyOutput = "pty_output"
    public static let typePtyResize = "pty_resize"
    public static let typePtyClose = "pty_close"
    public static let typePtyExit = "pty_exit"
    public static let typeUploadStart = "upload_start"
    public static let typeUploadChunk = "upload_chunk"
    public static let typeUploadFinish = "upload_finish"
    public static let typeUploadAck = "upload_ack"
    public static let typeUploadCancel = "upload_cancel"
    public static let typeGitDiff = "git_diff"
    public static let typeGitDiffResult = "git_diff_result"
    public static let typeGitRevertFile = "git_revert_file"
    public static let typeGitRevertResult = "git_revert_result"
    public static let typeReadFile = "read_file"
    public static let typeFilePreview = "file_preview"
    public static let typeSearchFiles = "search_files"
    public static let typeSearchFilesResult = "search_files_result"
    public static let typeHostSnapshot = "host_snapshot"
    public static let typeDownloadArtifact = "download_artifact"
    public static let typeArtifactMeta = "artifact_meta"
    public static let typeArtifactChunk = "artifact_chunk"
    public static let typeArtifactDone = "artifact_done"
    public static let typeApprovalDecision = "approval_decision"
    public static let typeQuestionAnswer = "question_answer"
    public static let typeRollbackCheckpoint = "rollback_checkpoint"
    public static let typeRollbackResult = "rollback_result"
    public static let typeTaskList = "task_list"
    public static let typeTaskListResult = "task_list_result"
    public static let typeTaskSubscribe = "task_subscribe"
    public static let typeTaskSubscribed = "task_subscribed"
    public static let typeTaskCancel = "task_cancel"
    public static let typeTaskDelete = "task_delete"
    public static let typeTaskUpdate = "task_update"
    public static let typeHandoff = "agent_handoff"
    public static let typeHandoffResult = "agent_handoff_result"
    public static let typeCrossReview = "agent_cross_review"
    public static let typeReviewResult = "review_result"
    public static let typeHostBrowse = "host_browse"
    public static let typeHostBrowseResult = "host_browse_result"
    public static let typeAttachHostFile = "attach_host_file"
    public static let typeManageAgent = "manage_agent"
    public static let typeManageAgentResult = "manage_agent_result"
    public static let typeGitStatus = "git_status"
    public static let typeGitStatusResult = "git_status_result"
    public static let typeGitStage = "git_stage"
    public static let typeGitCommit = "git_commit"
    public static let typeGitCheckout = "git_checkout"
    public static let typeGitActionResult = "git_action_result"
    public static let typeArenaRun = "arena_run"
    public static let typeArenaResult = "arena_result"
    public static let typeWorktreeList = "worktree_list"
    public static let typeWorktreeListResult = "worktree_list_result"
    public static let typeWorktreeApply = "worktree_apply"
    public static let typeWorktreeRemove = "worktree_remove"
    public static let typeWorktreeActionResult = "worktree_action_result"
    public static let typeWorkspaceContext = "workspace_context"
    public static let typeWorkspaceContextResult = "workspace_context_result"
    public static let typeSessionMetaUpdate = "session_meta_update"
    public static let typeSessionMetaResult = "session_meta_result"
    public static let typeCrewStart = "crew_start"
    public static let typeCrewAction = "crew_action"
    public static let typeCrewSend = "crew_send"
    public static let typeCrewGateResolve = "crew_gate_resolve"
    public static let typeCrewSnapshot = "crew_snapshot"
    public static let typeCrewList = "crew_list"
    public static let typeCrewListResult = "crew_list_result"
    public static let typeError = "error"

    public var type: String
    public var requestId: String?
    public var runId: String?
    public var agentId: String?
    public var cwd: String?
    public var prompt: String?
    public var conversationId: String?
    public var mode: String?
    public var model: String?
    public var reasoningEffort: String?
    public var refresh: Bool?
    public var catalog: AgentCatalog?
    public var dirs: [AgentDirEntry]?
    public var event: AgentStreamEvent?
    public var sessions: [AgentHistoryItem]?
    public var messages: [AgentHistoryMessage]?
    public var hasMore: Bool?
    public var totalMessages: Int?
    public var inProgress: Bool?
    public var data: String?
    public var cols: Int?
    public var rows: Int?
    public var exitCode: Int?
    public var uploadId: String?
    public var fileName: String?
    public var mimeType: String?
    public var size: Int64?
    public var offset: Int64?
    public var sha256: String?
    public var attachment: AgentAttachment?
    public var attachmentIds: [String]?
    public var taskId: String?
    public var seq: Int64?
    public var sinceSeq: Int64?
    public var replay: Bool?
    public var path: String?
    public var parentPath: String?
    public var query: String?
    public var startLine: Int?
    public var maxLines: Int?
    public var limit: Int?
    public var monitorId: Int?
    public var maxWidth: Int?
    public var checkpointId: String?
    public var approvalPolicy: String?
    public var approvalId: String?
    public var decision: String?
    public var optionId: String?
    public var questionId: String?
    public var answers: [AgentQuestionAnswerItem]?
    public var cancelled: Bool?
    public var artifactId: String?
    public var sourceTaskId: String?
    public var sourceAgentId: String?
    public var ok: Bool?
    public var message: String?
    public var truncated: Bool?
    public var lastSeq: Int64?
    public var gitDiff: AgentGitDiff?
    public var filePreview: AgentFilePreview?
    public var files: [AgentFileMatch]?
    public var hostRoots: [AgentHostRoot]?
    public var hostEntries: [AgentHostEntry]?
    public var artifact: AgentArtifact?
    public var tasks: [AgentTaskSummary]?
    public var task: AgentTaskSummary?
    public var review: AgentReviewResult?
    public var restoredFiles: [String]?
    public var removedFiles: [String]?
    public var useWorktree: Bool?
    public var agentIds: [String]?
    public var manageAction: String?
    public var managePayload: AgentManagePayload?
    public var branch: String?
    public var createBranch: Bool?
    public var staged: Bool?
    public var commitMessage: String?
    public var commitSha: String?
    public var gitStatus: AgentGitStatus?
    public var worktreePath: String?
    public var worktrees: [AgentWorktreeInfo]?
    public var arenaId: String?
    public var arenaEntries: [AgentArenaEntry]?
    public var workspaceContext: AgentWorkspaceContext?
    public var pinned: Bool?
    public var deleted: Bool?
    public var title: String?
    public var error: String?
    public var errorCode: String?
    public var crewId: String?
    public var dispatchId: String?
    public var gateId: String?
    public var crewAction: String?
    public var allowedAgents: [String]?
    public var maxParallel: Int?
    public var interrupt: Bool?
    public var crew: AgentCrewRunSummary?
    public var crews: [AgentCrewRunSummary]?

    enum CodingKeys: String, CodingKey {
        case type, cwd, prompt, mode, model, refresh, catalog, dirs, event, sessions, messages, data, cols, rows, size, offset, sha256, attachment, replay, path, query, limit, decision, answers, cancelled, ok, message, truncated, files, artifact, tasks, task, review, error, branch, staged, worktrees, pinned, deleted, title, interrupt, crew, crews
        case reasoningEffort = "reasoning_effort"
        case hasMore = "has_more"
        case totalMessages = "total_messages"
        case inProgress = "in_progress"
        case requestId = "request_id"
        case runId = "run_id"
        case agentId = "agent_id"
        case conversationId = "conversation_id"
        case exitCode = "exit_code"
        case uploadId = "upload_id"
        case fileName = "file_name"
        case mimeType = "mime_type"
        case attachmentIds = "attachment_ids"
        case taskId = "task_id"
        case seq
        case sinceSeq = "since_seq"
        case startLine = "start_line"
        case maxLines = "max_lines"
        case monitorId = "monitor_id"
        case maxWidth = "max_width"
        case checkpointId = "checkpoint_id"
        case approvalPolicy = "approval_policy"
        case approvalId = "approval_id"
        case optionId = "option_id"
        case questionId = "question_id"
        case artifactId = "artifact_id"
        case sourceTaskId = "source_task_id"
        case sourceAgentId = "source_agent_id"
        case lastSeq = "last_seq"
        case gitDiff = "git_diff"
        case filePreview = "file_preview"
        case parentPath = "parent_path"
        case hostRoots = "host_roots"
        case hostEntries = "host_entries"
        case restoredFiles = "restored_files"
        case removedFiles = "removed_files"
        case useWorktree = "use_worktree"
        case agentIds = "agent_ids"
        case manageAction = "manage_action"
        case managePayload = "manage_payload"
        case createBranch = "create_branch"
        case commitMessage = "commit_message"
        case commitSha = "commit_sha"
        case gitStatus = "git_status"
        case worktreePath = "worktree_path"
        case arenaId = "arena_id"
        case arenaEntries = "arena_entries"
        case workspaceContext = "workspace_context"
        case errorCode = "error_code"
        case crewId = "crew_id"
        case dispatchId = "dispatch_id"
        case gateId = "gate_id"
        case crewAction = "crew_action"
        case allowedAgents = "allowed_agents"
        case maxParallel = "max_parallel"
    }

    public init(
        type: String,
        requestId: String? = nil,
        runId: String? = nil,
        agentId: String? = nil,
        cwd: String? = nil,
        prompt: String? = nil,
        conversationId: String? = nil,
        mode: String? = nil,
        model: String? = nil,
        reasoningEffort: String? = nil,
        refresh: Bool? = nil,
        catalog: AgentCatalog? = nil,
        dirs: [AgentDirEntry]? = nil,
        event: AgentStreamEvent? = nil,
        sessions: [AgentHistoryItem]? = nil,
        messages: [AgentHistoryMessage]? = nil,
        hasMore: Bool? = nil,
        totalMessages: Int? = nil,
        inProgress: Bool? = nil,
        data: String? = nil,
        cols: Int? = nil,
        rows: Int? = nil,
        exitCode: Int? = nil,
        uploadId: String? = nil,
        fileName: String? = nil,
        mimeType: String? = nil,
        size: Int64? = nil,
        offset: Int64? = nil,
        sha256: String? = nil,
        attachment: AgentAttachment? = nil,
        attachmentIds: [String]? = nil,
        taskId: String? = nil,
        seq: Int64? = nil,
        sinceSeq: Int64? = nil,
        replay: Bool? = nil,
        path: String? = nil,
        parentPath: String? = nil,
        query: String? = nil,
        startLine: Int? = nil,
        maxLines: Int? = nil,
        limit: Int? = nil,
        monitorId: Int? = nil,
        maxWidth: Int? = nil,
        checkpointId: String? = nil,
        approvalPolicy: String? = nil,
        approvalId: String? = nil,
        decision: String? = nil,
        optionId: String? = nil,
        questionId: String? = nil,
        answers: [AgentQuestionAnswerItem]? = nil,
        cancelled: Bool? = nil,
        artifactId: String? = nil,
        sourceTaskId: String? = nil,
        sourceAgentId: String? = nil,
        ok: Bool? = nil,
        message: String? = nil,
        truncated: Bool? = nil,
        lastSeq: Int64? = nil,
        gitDiff: AgentGitDiff? = nil,
        filePreview: AgentFilePreview? = nil,
        files: [AgentFileMatch]? = nil,
        hostRoots: [AgentHostRoot]? = nil,
        hostEntries: [AgentHostEntry]? = nil,
        artifact: AgentArtifact? = nil,
        tasks: [AgentTaskSummary]? = nil,
        task: AgentTaskSummary? = nil,
        review: AgentReviewResult? = nil,
        restoredFiles: [String]? = nil,
        removedFiles: [String]? = nil,
        useWorktree: Bool? = nil,
        agentIds: [String]? = nil,
        manageAction: String? = nil,
        managePayload: AgentManagePayload? = nil,
        branch: String? = nil,
        createBranch: Bool? = nil,
        staged: Bool? = nil,
        commitMessage: String? = nil,
        commitSha: String? = nil,
        gitStatus: AgentGitStatus? = nil,
        worktreePath: String? = nil,
        worktrees: [AgentWorktreeInfo]? = nil,
        arenaId: String? = nil,
        arenaEntries: [AgentArenaEntry]? = nil,
        workspaceContext: AgentWorkspaceContext? = nil,
        pinned: Bool? = nil,
        deleted: Bool? = nil,
        title: String? = nil,
        error: String? = nil,
        errorCode: String? = nil,
        crewId: String? = nil,
        dispatchId: String? = nil,
        gateId: String? = nil,
        crewAction: String? = nil,
        allowedAgents: [String]? = nil,
        maxParallel: Int? = nil,
        interrupt: Bool? = nil,
        crew: AgentCrewRunSummary? = nil,
        crews: [AgentCrewRunSummary]? = nil
    ) {
        self.type = type
        self.requestId = requestId
        self.runId = runId
        self.agentId = agentId
        self.cwd = cwd
        self.prompt = prompt
        self.conversationId = conversationId
        self.mode = mode
        self.model = model
        self.reasoningEffort = reasoningEffort
        self.refresh = refresh
        self.catalog = catalog
        self.dirs = dirs
        self.event = event
        self.sessions = sessions
        self.messages = messages
        self.hasMore = hasMore
        self.totalMessages = totalMessages
        self.inProgress = inProgress
        self.data = data
        self.cols = cols
        self.rows = rows
        self.exitCode = exitCode
        self.uploadId = uploadId
        self.fileName = fileName
        self.mimeType = mimeType
        self.size = size
        self.offset = offset
        self.sha256 = sha256
        self.attachment = attachment
        self.attachmentIds = attachmentIds
        self.taskId = taskId
        self.seq = seq
        self.sinceSeq = sinceSeq
        self.replay = replay
        self.path = path
        self.parentPath = parentPath
        self.query = query
        self.startLine = startLine
        self.maxLines = maxLines
        self.limit = limit
        self.monitorId = monitorId
        self.maxWidth = maxWidth
        self.checkpointId = checkpointId
        self.approvalPolicy = approvalPolicy
        self.approvalId = approvalId
        self.decision = decision
        self.optionId = optionId
        self.questionId = questionId
        self.answers = answers
        self.cancelled = cancelled
        self.artifactId = artifactId
        self.sourceTaskId = sourceTaskId
        self.sourceAgentId = sourceAgentId
        self.ok = ok
        self.message = message
        self.truncated = truncated
        self.lastSeq = lastSeq
        self.gitDiff = gitDiff
        self.filePreview = filePreview
        self.files = files
        self.hostRoots = hostRoots
        self.hostEntries = hostEntries
        self.artifact = artifact
        self.tasks = tasks
        self.task = task
        self.review = review
        self.restoredFiles = restoredFiles
        self.removedFiles = removedFiles
        self.useWorktree = useWorktree
        self.agentIds = agentIds
        self.manageAction = manageAction
        self.managePayload = managePayload
        self.branch = branch
        self.createBranch = createBranch
        self.staged = staged
        self.commitMessage = commitMessage
        self.commitSha = commitSha
        self.gitStatus = gitStatus
        self.worktreePath = worktreePath
        self.worktrees = worktrees
        self.arenaId = arenaId
        self.arenaEntries = arenaEntries
        self.workspaceContext = workspaceContext
        self.pinned = pinned
        self.deleted = deleted
        self.title = title
        self.error = error
        self.errorCode = errorCode
        self.crewId = crewId
        self.dispatchId = dispatchId
        self.gateId = gateId
        self.crewAction = crewAction
        self.allowedAgents = allowedAgents
        self.maxParallel = maxParallel
        self.interrupt = interrupt
        self.crew = crew
        self.crews = crews
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        requestId = try c.decodeIfPresent(String.self, forKey: .requestId)
        runId = try c.decodeIfPresent(String.self, forKey: .runId)
        agentId = try c.decodeIfPresent(String.self, forKey: .agentId)
        cwd = try c.decodeIfPresent(String.self, forKey: .cwd)
        prompt = try c.decodeIfPresent(String.self, forKey: .prompt)
        conversationId = try c.decodeIfPresent(String.self, forKey: .conversationId)
        mode = try c.decodeIfPresent(String.self, forKey: .mode)
        model = try c.decodeIfPresent(String.self, forKey: .model)
        reasoningEffort = try c.decodeIfPresent(String.self, forKey: .reasoningEffort)
        refresh = try c.decodeIfPresent(Bool.self, forKey: .refresh)
        catalog = try c.decodeIfPresent(AgentCatalog.self, forKey: .catalog)
        dirs = try c.decodeIfPresent([AgentDirEntry].self, forKey: .dirs)
        event = try c.decodeIfPresent(AgentStreamEvent.self, forKey: .event)
        sessions = try c.decodeIfPresent([AgentHistoryItem].self, forKey: .sessions)
        messages = try c.decodeIfPresent([AgentHistoryMessage].self, forKey: .messages)
        hasMore = try c.decodeIfPresent(Bool.self, forKey: .hasMore)
        totalMessages = try c.decodeIfPresent(Int.self, forKey: .totalMessages)
        inProgress = try c.decodeIfPresent(Bool.self, forKey: .inProgress)
        data = try c.decodeIfPresent(String.self, forKey: .data)
        cols = try c.decodeIfPresent(Int.self, forKey: .cols)
        rows = try c.decodeIfPresent(Int.self, forKey: .rows)
        exitCode = try c.decodeIfPresent(Int.self, forKey: .exitCode)
        uploadId = try c.decodeIfPresent(String.self, forKey: .uploadId)
        fileName = try c.decodeIfPresent(String.self, forKey: .fileName)
        mimeType = try c.decodeIfPresent(String.self, forKey: .mimeType)
        size = try c.decodeIfPresent(Int64.self, forKey: .size)
        offset = try c.decodeIfPresent(Int64.self, forKey: .offset)
        sha256 = try c.decodeIfPresent(String.self, forKey: .sha256)
        attachment = try c.decodeIfPresent(AgentAttachment.self, forKey: .attachment)
        attachmentIds = try c.decodeIfPresent([String].self, forKey: .attachmentIds)
        taskId = try c.decodeIfPresent(String.self, forKey: .taskId)
        seq = try c.decodeIfPresent(Int64.self, forKey: .seq)
        sinceSeq = try c.decodeIfPresent(Int64.self, forKey: .sinceSeq)
        replay = try c.decodeIfPresent(Bool.self, forKey: .replay)
        path = try c.decodeIfPresent(String.self, forKey: .path)
        parentPath = try c.decodeIfPresent(String.self, forKey: .parentPath)
        query = try c.decodeIfPresent(String.self, forKey: .query)
        startLine = try c.decodeIfPresent(Int.self, forKey: .startLine)
        maxLines = try c.decodeIfPresent(Int.self, forKey: .maxLines)
        limit = try c.decodeIfPresent(Int.self, forKey: .limit)
        monitorId = try c.decodeIfPresent(Int.self, forKey: .monitorId)
        maxWidth = try c.decodeIfPresent(Int.self, forKey: .maxWidth)
        checkpointId = try c.decodeIfPresent(String.self, forKey: .checkpointId)
        approvalPolicy = try c.decodeIfPresent(String.self, forKey: .approvalPolicy)
        approvalId = try c.decodeIfPresent(String.self, forKey: .approvalId)
        decision = try c.decodeIfPresent(String.self, forKey: .decision)
        optionId = try c.decodeIfPresent(String.self, forKey: .optionId)
        questionId = try c.decodeIfPresent(String.self, forKey: .questionId)
        answers = try c.decodeIfPresent([AgentQuestionAnswerItem].self, forKey: .answers)
        cancelled = try c.decodeIfPresent(Bool.self, forKey: .cancelled)
        artifactId = try c.decodeIfPresent(String.self, forKey: .artifactId)
        sourceTaskId = try c.decodeIfPresent(String.self, forKey: .sourceTaskId)
        sourceAgentId = try c.decodeIfPresent(String.self, forKey: .sourceAgentId)
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok)
        message = try c.decodeIfPresent(String.self, forKey: .message)
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated)
        lastSeq = try c.decodeIfPresent(Int64.self, forKey: .lastSeq)
        gitDiff = try c.decodeIfPresent(AgentGitDiff.self, forKey: .gitDiff)
        filePreview = try c.decodeIfPresent(AgentFilePreview.self, forKey: .filePreview)
        files = try c.decodeIfPresent([AgentFileMatch].self, forKey: .files)
        hostRoots = try c.decodeIfPresent([AgentHostRoot].self, forKey: .hostRoots)
        hostEntries = try c.decodeIfPresent([AgentHostEntry].self, forKey: .hostEntries)
        artifact = try c.decodeIfPresent(AgentArtifact.self, forKey: .artifact)
        tasks = try c.decodeIfPresent([AgentTaskSummary].self, forKey: .tasks)
        task = try c.decodeIfPresent(AgentTaskSummary.self, forKey: .task)
        review = try c.decodeIfPresent(AgentReviewResult.self, forKey: .review)
        restoredFiles = try c.decodeIfPresent([String].self, forKey: .restoredFiles)
        removedFiles = try c.decodeIfPresent([String].self, forKey: .removedFiles)
        useWorktree = try c.decodeIfPresent(Bool.self, forKey: .useWorktree)
        agentIds = try c.decodeIfPresent([String].self, forKey: .agentIds)
        manageAction = try c.decodeIfPresent(String.self, forKey: .manageAction)
        managePayload = try c.decodeIfPresent(AgentManagePayload.self, forKey: .managePayload)
        branch = try c.decodeIfPresent(String.self, forKey: .branch)
        createBranch = try c.decodeIfPresent(Bool.self, forKey: .createBranch)
        staged = try c.decodeIfPresent(Bool.self, forKey: .staged)
        commitMessage = try c.decodeIfPresent(String.self, forKey: .commitMessage)
        commitSha = try c.decodeIfPresent(String.self, forKey: .commitSha)
        gitStatus = try c.decodeIfPresent(AgentGitStatus.self, forKey: .gitStatus)
        worktreePath = try c.decodeIfPresent(String.self, forKey: .worktreePath)
        worktrees = try c.decodeIfPresent([AgentWorktreeInfo].self, forKey: .worktrees)
        arenaId = try c.decodeIfPresent(String.self, forKey: .arenaId)
        arenaEntries = try c.decodeIfPresent([AgentArenaEntry].self, forKey: .arenaEntries)
        workspaceContext = try c.decodeIfPresent(AgentWorkspaceContext.self, forKey: .workspaceContext)
        pinned = try c.decodeIfPresent(Bool.self, forKey: .pinned)
        deleted = try c.decodeIfPresent(Bool.self, forKey: .deleted)
        title = try c.decodeIfPresent(String.self, forKey: .title)
        error = try c.decodeIfPresent(String.self, forKey: .error)
        errorCode = try c.decodeIfPresent(String.self, forKey: .errorCode)
        crewId = try c.decodeIfPresent(String.self, forKey: .crewId)
        dispatchId = try c.decodeIfPresent(String.self, forKey: .dispatchId)
        gateId = try c.decodeIfPresent(String.self, forKey: .gateId)
        crewAction = try c.decodeIfPresent(String.self, forKey: .crewAction)
        allowedAgents = try c.decodeIfPresent([String].self, forKey: .allowedAgents)
        maxParallel = try c.decodeIfPresent(Int.self, forKey: .maxParallel)
        interrupt = try c.decodeIfPresent(Bool.self, forKey: .interrupt)
        crew = try c.decodeIfPresent(AgentCrewRunSummary.self, forKey: .crew)
        crews = try c.decodeIfPresent([AgentCrewRunSummary].self, forKey: .crews)
    }
}
