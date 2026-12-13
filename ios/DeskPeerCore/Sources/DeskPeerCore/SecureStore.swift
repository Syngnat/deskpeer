import Foundation
import Security

public struct StoredSession: Codable, Equatable, Sendable {
    public var refreshToken: String
    public var user: User
    public var controllerDeviceId: String?

    public init(refreshToken: String, user: User, controllerDeviceId: String? = nil) {
        self.refreshToken = refreshToken
        self.user = user
        self.controllerDeviceId = controllerDeviceId
    }
}

public protocol SecureStoreProtocol: Sendable {
    func serverUrl(defaultURL: String) -> String
    func setServerUrl(_ url: String)
    func lastEmail() -> String
    func setLastEmail(_ email: String)
    func loadSession() -> StoredSession?
    func saveSession(_ session: StoredSession)
    func setControllerDeviceId(_ deviceId: String)
    func clearAuth()
    func loadOrCreateIdentity() -> GeneratedIdentity
    func loadRecentCodes() -> [String]
    func pushRecentCode(_ code: String)
    func preferredCodec(defaultCodec: String) -> String
    func setPreferredCodec(_ codec: String)
    func encoderSpeed() -> String
    func setEncoderSpeed(_ speed: String)
    func decoderMode(defaultMode: DecoderMode) -> DecoderMode
    func setDecoderMode(_ mode: DecoderMode)
    func colorMode(defaultMode: String) -> String
    func setColorMode(_ mode: String)
    func themePreset(defaultPreset: String) -> String
    func setThemePreset(_ preset: String)
    func defaultTurn() -> Bool
    func setDefaultTurn(_ enabled: Bool)
    func preferredTurnNode() -> String
    func setPreferredTurnNode(_ host: String)
    func trackpadSensitivity() -> Double
    func setTrackpadSensitivity(_ value: Double)
    func hapticFeedback() -> Bool
    func setHapticFeedback(_ enabled: Bool)
    func defaultPointerMode() -> String
    func setDefaultPointerMode(_ mode: String)
    func loadUpdateProxy() -> UpdateProxyConfig
    func saveUpdateProxy(_ config: UpdateProxyConfig)
    func loadUpdateSourceMode() -> UpdateSourceMode
    func saveUpdateSourceMode(_ mode: UpdateSourceMode)
}

public final class InMemorySecureStore: SecureStoreProtocol, @unchecked Sendable {
    private let lock = NSLock()
    private var serverURLValue: String?
    private var lastEmailValue: String = ""
    private var sessionValue: StoredSession?
    private var identityValue: GeneratedIdentity?
    private var recentCodesValue: [String] = []
    private var codecValue: String?
    private var encoderSpeedValue: String = ""
    private var decoderModeValue: DecoderMode?
    private var colorModeValue: String?
    private var themePresetValue: String?
    private var turnValue: Bool = false
    private var preferredTurnNodeValue: String = ""
    private var sensitivityValue: Double = 1.0
    private var hapticValue: Bool = true
    private var defaultPointerModeValue: String = "direct_touch"
    private var updateProxyValue: UpdateProxyConfig = .default
    private var updateSourceModeValue: UpdateSourceMode = .auto

    public init(identity: GeneratedIdentity? = nil) {
        self.identityValue = identity
    }

    public func serverUrl(defaultURL: String) -> String {
        lock.lock(); defer { lock.unlock() }
        return serverURLValue?.trimmingCharacters(in: .whitespacesAndNewlines).nonEmptyOrNil ?? defaultURL
    }

    public func setServerUrl(_ url: String) {
        lock.lock(); defer { lock.unlock() }
        serverURLValue = url
    }

    public func lastEmail() -> String {
        lock.lock(); defer { lock.unlock() }
        return lastEmailValue
    }

    public func setLastEmail(_ email: String) {
        lock.lock(); defer { lock.unlock() }
        lastEmailValue = email
    }

    public func loadSession() -> StoredSession? {
        lock.lock(); defer { lock.unlock() }
        return sessionValue
    }

    public func saveSession(_ session: StoredSession) {
        lock.lock(); defer { lock.unlock() }
        sessionValue = session
    }

    public func setControllerDeviceId(_ deviceId: String) {
        lock.lock(); defer { lock.unlock() }
        guard var current = sessionValue else { return }
        current.controllerDeviceId = deviceId
        sessionValue = current
    }

    public func clearAuth() {
        lock.lock(); defer { lock.unlock() }
        sessionValue = nil
    }

    public func loadOrCreateIdentity() -> GeneratedIdentity {
        lock.lock(); defer { lock.unlock() }
        if let existing = identityValue, SecureMessageCrypto.isValidIdentity(existing) { return existing }
        let created = SecureMessageCrypto.generateIdentity()
        identityValue = created
        return created
    }

    public func loadRecentCodes() -> [String] {
        lock.lock(); defer { lock.unlock() }
        return recentCodesValue
    }

    public func pushRecentCode(_ code: String) {
        lock.lock(); defer { lock.unlock() }
        let clean = RemoteCodeFormatter.normalize(code)
        guard clean.count == 9 else { return }
        recentCodesValue = ([clean] + recentCodesValue.filter { $0 != clean }).prefix(8).map { $0 }
    }

    public func preferredCodec(defaultCodec: String) -> String {
        lock.lock(); defer { lock.unlock() }
        return codecValue ?? defaultCodec
    }

    public func setPreferredCodec(_ codec: String) {
        lock.lock(); defer { lock.unlock() }
        codecValue = codec
    }

    public func encoderSpeed() -> String {
        lock.lock(); defer { lock.unlock() }
        return encoderSpeedValue
    }

    public func setEncoderSpeed(_ speed: String) {
        lock.lock(); defer { lock.unlock() }
        encoderSpeedValue = speed
    }

    public func decoderMode(defaultMode: DecoderMode) -> DecoderMode {
        lock.lock(); defer { lock.unlock() }
        return decoderModeValue ?? defaultMode
    }

    public func setDecoderMode(_ mode: DecoderMode) {
        lock.lock(); defer { lock.unlock() }
        decoderModeValue = mode
    }

    public func colorMode(defaultMode: String) -> String {
        lock.lock(); defer { lock.unlock() }
        return colorModeValue ?? defaultMode
    }

    public func setColorMode(_ mode: String) {
        lock.lock(); defer { lock.unlock() }
        colorModeValue = mode
    }

    public func themePreset(defaultPreset: String) -> String {
        lock.lock(); defer { lock.unlock() }
        return themePresetValue ?? defaultPreset
    }

    public func setThemePreset(_ preset: String) {
        lock.lock(); defer { lock.unlock() }
        themePresetValue = preset
    }

    public func defaultTurn() -> Bool {
        lock.lock(); defer { lock.unlock() }
        return turnValue
    }

    public func setDefaultTurn(_ enabled: Bool) {
        lock.lock(); defer { lock.unlock() }
        turnValue = enabled
    }

    public func preferredTurnNode() -> String {
        lock.lock(); defer { lock.unlock() }
        return preferredTurnNodeValue
    }

    public func setPreferredTurnNode(_ host: String) {
        lock.lock(); defer { lock.unlock() }
        preferredTurnNodeValue = TurnNodeSelector.normalizeHost(host)
    }

    public func trackpadSensitivity() -> Double {
        lock.lock(); defer { lock.unlock() }
        return min(max(sensitivityValue, 0.5), 2.5)
    }

    public func setTrackpadSensitivity(_ value: Double) {
        lock.lock(); defer { lock.unlock() }
        sensitivityValue = value.isFinite ? min(max(value, 0.5), 2.5) : 1.0
    }

    public func hapticFeedback() -> Bool {
        lock.lock(); defer { lock.unlock() }
        return hapticValue
    }

    public func setHapticFeedback(_ enabled: Bool) {
        lock.lock(); defer { lock.unlock() }
        hapticValue = enabled
    }

    public func defaultPointerMode() -> String {
        lock.lock(); defer { lock.unlock() }
        return defaultPointerModeValue
    }

    public func setDefaultPointerMode(_ mode: String) {
        lock.lock(); defer { lock.unlock() }
        defaultPointerModeValue = mode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "virtual_mouse"
            ? "virtual_mouse" : "direct_touch"
    }

    public func loadUpdateProxy() -> UpdateProxyConfig {
        lock.lock(); defer { lock.unlock() }
        return updateProxyValue.normalized()
    }

    public func saveUpdateProxy(_ config: UpdateProxyConfig) {
        lock.lock(); defer { lock.unlock() }
        updateProxyValue = config.normalized()
    }

    public func loadUpdateSourceMode() -> UpdateSourceMode {
        lock.lock(); defer { lock.unlock() }
        return updateSourceModeValue
    }

    public func saveUpdateSourceMode(_ mode: UpdateSourceMode) {
        lock.lock(); defer { lock.unlock() }
        updateSourceModeValue = mode
    }
}

public final class KeychainSecureStore: SecureStoreProtocol, @unchecked Sendable {
    private let service: String
    private let defaults: UserDefaults
    private let lock = NSLock()

    private enum Keys {
        static let serverURL = "deskpeer.server_url"
        static let lastEmail = "deskpeer.last_email"
        static let recentCodes = "deskpeer.recent_codes"
        static let preferredCodec = "deskpeer.preferred_codec"
        static let encoderSpeed = "deskpeer.encoder_speed"
        static let decoderMode = "deskpeer.decoder_mode"
        static let colorMode = "deskpeer.color_mode"
        static let themePreset = "deskpeer.theme_preset"
        static let defaultTurn = "deskpeer.default_turn"
        static let preferredTurnNode = "deskpeer.preferred_turn_node"
        static let trackpadSensitivity = "deskpeer.trackpad_sensitivity"
        static let hapticFeedback = "deskpeer.haptic_feedback"
        static let defaultPointerMode = "deskpeer.default_pointer_mode"
        static let updateSourceMode = "deskpeer.update_source_mode"
        static let sessionAccount = "session.v1"
        static let identityAccount = "identity.v1"
    }

    public init(service: String = "top.syngnat.deskpeer.ios", defaults: UserDefaults = .standard) {
        self.service = service
        self.defaults = defaults
    }

    public func serverUrl(defaultURL: String) -> String {
        defaults.string(forKey: Keys.serverURL)?.trimmingCharacters(in: .whitespacesAndNewlines).nonEmptyOrNil ?? defaultURL
    }

    public func setServerUrl(_ url: String) {
        defaults.set(url, forKey: Keys.serverURL)
    }

    public func lastEmail() -> String {
        defaults.string(forKey: Keys.lastEmail) ?? ""
    }

    public func setLastEmail(_ email: String) {
        defaults.set(email, forKey: Keys.lastEmail)
    }

    public func loadSession() -> StoredSession? {
        lock.lock(); defer { lock.unlock() }
        guard let data = readKeychain(account: Keys.sessionAccount) else { return nil }
        return try? Wire.decoder.decode(StoredSession.self, from: data)
    }

    public func saveSession(_ session: StoredSession) {
        lock.lock(); defer { lock.unlock() }
        guard let data = try? Wire.encoder.encode(session) else { return }
        writeKeychain(account: Keys.sessionAccount, data: data)
    }

    public func setControllerDeviceId(_ deviceId: String) {
        lock.lock(); defer { lock.unlock() }
        guard let data = readKeychain(account: Keys.sessionAccount),
              var current = try? Wire.decoder.decode(StoredSession.self, from: data) else {
            return
        }
        current.controllerDeviceId = deviceId
        if let updated = try? Wire.encoder.encode(current) {
            writeKeychain(account: Keys.sessionAccount, data: updated)
        }
    }

    public func clearAuth() {
        lock.lock(); defer { lock.unlock() }
        deleteKeychain(account: Keys.sessionAccount)
    }

    public func loadOrCreateIdentity() -> GeneratedIdentity {
        lock.lock(); defer { lock.unlock() }
        if let data = readKeychain(account: Keys.identityAccount),
           let existing = try? Wire.decoder.decode(GeneratedIdentity.self, from: data),
           SecureMessageCrypto.isValidIdentity(existing) {
            return existing
        }
        let created = SecureMessageCrypto.generateIdentity()
        if let encoded = try? Wire.encoder.encode(created) {
            writeKeychain(account: Keys.identityAccount, data: encoded)
        }
        return created
    }

    public func loadRecentCodes() -> [String] {
        defaults.stringArray(forKey: Keys.recentCodes) ?? []
    }

    public func pushRecentCode(_ code: String) {
        let clean = RemoteCodeFormatter.normalize(code)
        guard clean.count == 9 else { return }
        let updated = ([clean] + loadRecentCodes().filter { $0 != clean }).prefix(8)
        defaults.set(Array(updated), forKey: Keys.recentCodes)
    }

    public func preferredCodec(defaultCodec: String) -> String {
        defaults.string(forKey: Keys.preferredCodec) ?? defaultCodec
    }

    public func setPreferredCodec(_ codec: String) {
        defaults.set(codec, forKey: Keys.preferredCodec)
    }

    public func encoderSpeed() -> String {
        defaults.string(forKey: Keys.encoderSpeed) ?? ""
    }

    public func setEncoderSpeed(_ speed: String) {
        defaults.set(speed, forKey: Keys.encoderSpeed)
    }

    public func decoderMode(defaultMode: DecoderMode) -> DecoderMode {
        DecoderMode.fromPref(defaults.string(forKey: Keys.decoderMode) ?? defaultMode.rawValue)
    }

    public func setDecoderMode(_ mode: DecoderMode) {
        defaults.set(mode.rawValue, forKey: Keys.decoderMode)
    }

    public func colorMode(defaultMode: String) -> String {
        defaults.string(forKey: Keys.colorMode) ?? defaultMode
    }

    public func setColorMode(_ mode: String) {
        defaults.set(mode, forKey: Keys.colorMode)
    }

    public func themePreset(defaultPreset: String) -> String {
        defaults.string(forKey: Keys.themePreset) ?? defaultPreset
    }

    public func setThemePreset(_ preset: String) {
        defaults.set(preset, forKey: Keys.themePreset)
    }

    public func defaultTurn() -> Bool {
        defaults.bool(forKey: Keys.defaultTurn)
    }

    public func setDefaultTurn(_ enabled: Bool) {
        defaults.set(enabled, forKey: Keys.defaultTurn)
    }

    public func preferredTurnNode() -> String {
        TurnNodeSelector.normalizeHost(defaults.string(forKey: Keys.preferredTurnNode))
    }

    public func setPreferredTurnNode(_ host: String) {
        defaults.set(TurnNodeSelector.normalizeHost(host), forKey: Keys.preferredTurnNode)
    }

    public func trackpadSensitivity() -> Double {
        guard defaults.object(forKey: Keys.trackpadSensitivity) != nil else { return 1.0 }
        let raw = defaults.double(forKey: Keys.trackpadSensitivity)
        return raw.isFinite ? min(max(raw, 0.5), 2.5) : 1.0
    }

    public func setTrackpadSensitivity(_ value: Double) {
        let clamped = value.isFinite ? min(max(value, 0.5), 2.5) : 1.0
        defaults.set(clamped, forKey: Keys.trackpadSensitivity)
    }

    public func hapticFeedback() -> Bool {
        guard defaults.object(forKey: Keys.hapticFeedback) != nil else { return true }
        return defaults.bool(forKey: Keys.hapticFeedback)
    }

    public func setHapticFeedback(_ enabled: Bool) {
        defaults.set(enabled, forKey: Keys.hapticFeedback)
    }

    public func defaultPointerMode() -> String {
        let raw = defaults.string(forKey: Keys.defaultPointerMode)?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return raw == "virtual_mouse" ? "virtual_mouse" : "direct_touch"
    }

    public func setDefaultPointerMode(_ mode: String) {
        let normalized = mode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "virtual_mouse"
            ? "virtual_mouse" : "direct_touch"
        defaults.set(normalized, forKey: Keys.defaultPointerMode)
    }

    public func loadUpdateProxy() -> UpdateProxyConfig {
        lock.lock(); defer { lock.unlock() }
        guard let data = readKeychain(account: "update_proxy_v1"),
              let decoded = try? JSONDecoder().decode(UpdateProxyConfig.self, from: data) else {
            return .default
        }
        return decoded.normalized()
    }

    public func saveUpdateProxy(_ config: UpdateProxyConfig) {
        lock.lock(); defer { lock.unlock() }
        let norm = config.normalized()
        if let data = try? JSONEncoder().encode(norm) {
            writeKeychain(account: "update_proxy_v1", data: data)
        }
    }

    public func loadUpdateSourceMode() -> UpdateSourceMode {
        UpdateSourceMode.fromWire(defaults.string(forKey: Keys.updateSourceMode))
    }

    public func saveUpdateSourceMode(_ mode: UpdateSourceMode) {
        defaults.set(mode.rawValue, forKey: Keys.updateSourceMode)
    }

    private func readKeychain(account: String) -> Data? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne,
        ]
        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        guard status == errSecSuccess else { return nil }
        return item as? Data
    }

    private func writeKeychain(account: String, data: Data) {
        let baseQuery: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
        let attributes: [String: Any] = [
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        ]
        let status = SecItemUpdate(baseQuery as CFDictionary, attributes as CFDictionary)
        if status == errSecItemNotFound {
            var addQuery = baseQuery
            addQuery[kSecValueData as String] = data
            addQuery[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
            _ = SecItemAdd(addQuery as CFDictionary, nil)
        }
    }

    private func deleteKeychain(account: String) {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
        _ = SecItemDelete(query as CFDictionary)
    }
}

private extension String {
    var nonEmptyOrNil: String? {
        isEmpty ? nil : self
    }
}
