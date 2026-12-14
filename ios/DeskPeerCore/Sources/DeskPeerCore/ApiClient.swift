import Foundation

public struct ApiException: Error, LocalizedError, Equatable, Sendable {
    public let status: Int
    public let code: String
    public let message: String
    public let retryAfterSec: Int?

    public init(status: Int, code: String, message: String, retryAfterSec: Int? = nil) {
        self.status = status
        self.code = code
        self.message = message
        self.retryAfterSec = retryAfterSec
    }

    public var errorDescription: String? {
        message
    }
}

public struct GuestSession: Equatable, Sendable {
    public let deviceId: String
    public let token: String
    public let target: Device
    public let code: String
    public let expiresAt: Int64
    public let allowUnattended: Bool

    public init(
        deviceId: String,
        token: String,
        target: Device,
        code: String = "",
        expiresAt: Int64 = 0,
        allowUnattended: Bool = false
    ) {
        self.deviceId = deviceId
        self.token = token
        self.target = target
        self.code = code
        self.expiresAt = expiresAt
        self.allowUnattended = allowUnattended
    }

    public func isValid(forCode rawCode: String, nowSeconds: Int64 = Wire.nowSeconds()) -> Bool {
        guard !token.isEmpty, !deviceId.isEmpty else { return false }
        let storedCode = RemoteCodeFormatter.normalize(code)
        let incomingCode = RemoteCodeFormatter.normalize(rawCode)
        if !storedCode.isEmpty && !incomingCode.isEmpty && storedCode != incomingCode {
            return false
        }
        if expiresAt > 0 && nowSeconds >= expiresAt - 15 {
            return false
        }
        return true
    }
}

public struct HealthPingResult: Equatable, Sendable {
    public let rttMs: Int
    public let edgePop: String?

    public init(rttMs: Int, edgePop: String? = nil) {
        self.rttMs = rttMs
        self.edgePop = edgePop
    }
}

public actor ApiClient {
    public static let defaultServerURL = "https://43.139.148.5"

    private let secureStore: SecureStoreProtocol
    private let session: URLSession
    private var baseURL: String
    private var accessToken: String?
    private var refreshToken: String?
    private var accessExpiresAtMs: Int64 = 0
    private var guestSession: GuestSession?
    private var authEpoch: Int64 = 0
    private var inFlightRefresh: Task<User?, Error>?

    public init(secureStore: SecureStoreProtocol, defaultServerURL: String = ApiClient.defaultServerURL, urlSession: URLSession? = nil) {
        self.secureStore = secureStore
        if let urlSession {
            self.session = urlSession
        } else {
            let cfg = URLSessionConfiguration.default
            cfg.timeoutIntervalForRequest = 12
            cfg.timeoutIntervalForResource = 20
            self.session = URLSession(configuration: cfg)
        }
        let stored = secureStore.serverUrl(defaultURL: defaultServerURL)
        if Self.isLegacyDefaultServerURL(stored) {
            secureStore.setServerUrl("")
        }
        self.baseURL = (try? Self.resolveBaseURL(stored, defaultServerURL: defaultServerURL)) ?? defaultServerURL
    }

    public func currentBaseUrl() -> String { baseURL }
    public func currentUser() -> User? { secureStore.loadSession()?.user }
    public func currentControllerId() -> String? { secureStore.loadSession()?.controllerDeviceId }
    public func hasGuestSession() -> Bool { guestSession != nil }
    public func guestTarget() -> Device? { guestSession?.target }

    public func reusableGuestTarget(
        forCode code: String,
        requireUnattended: Bool = false,
        nowSeconds: Int64 = Wire.nowSeconds()
    ) -> Device? {
        let normalized = RemoteCodeFormatter.normalize(code)
        guard let session = guestSession,
              session.isValid(forCode: normalized, nowSeconds: nowSeconds) else {
            return nil
        }
        if requireUnattended && !session.allowUnattended {
            return nil
        }
        return session.target
    }

    public func configure(baseUrl: String) throws {
        let normalized = try Self.resolveBaseURL(baseUrl, defaultServerURL: Self.defaultServerURL)
        self.baseURL = normalized
        secureStore.setServerUrl(Self.editableServerURL(normalized))
    }

    public func saveControllerId(_ deviceId: String) {
        secureStore.setControllerDeviceId(deviceId)
    }

    public func clearGuest() {
        guestSession = nil
    }

    public func login(email: String, password: String) async throws -> User {
        let resp: AuthResponse = try await request(
            method: "POST",
            path: "/api/v1/auth/login",
            body: ["email": email.trimmingCharacters(in: .whitespacesAndNewlines), "password": password],
            authenticated: false
        )
        applyAuth(resp)
        secureStore.setLastEmail(resp.user.email)
        return resp.user
    }

    public func fetchAuthCapabilities() async throws -> AuthCapabilitiesResponse {
        try await request(
            method: "GET",
            path: "/api/v1/auth/capabilities",
            body: EmptyBody?.none,
            authenticated: false,
            allowRefresh: false
        )
    }

    public func requestRegistrationCode(email: String, locale: String) async throws -> PasswordResetRequestResponse {
        try await request(
            method: "POST",
            path: "/api/v1/auth/register/request-code",
            body: PasswordResetRequestBody(
                email: email.trimmingCharacters(in: .whitespacesAndNewlines),
                locale: locale.trimmingCharacters(in: .whitespacesAndNewlines)
            ),
            authenticated: false,
            allowRefresh: false
        )
    }

    public func register(email: String, password: String, code: String = "") async throws -> User {
        var payload: [String: String] = [
            "email": email.trimmingCharacters(in: .whitespacesAndNewlines),
            "password": password,
        ]
        let trimmedCode = code.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedCode.isEmpty {
            payload["code"] = trimmedCode
        }
        let resp: AuthResponse = try await request(
            method: "POST",
            path: "/api/v1/auth/register",
            body: payload,
            authenticated: false
        )
        applyAuth(resp)
        secureStore.setLastEmail(resp.user.email)
        return resp.user
    }

    public func requestPasswordReset(email: String, locale: String) async throws -> PasswordResetRequestResponse {
        try await request(
            method: "POST",
            path: "/api/v1/auth/password-reset/request",
            body: PasswordResetRequestBody(
                email: email.trimmingCharacters(in: .whitespacesAndNewlines),
                locale: locale.trimmingCharacters(in: .whitespacesAndNewlines)
            ),
            authenticated: false,
            allowRefresh: false
        )
    }

    public func confirmPasswordReset(email: String, code: String, newPassword: String) async throws {
        let _: EmptyResponse = try await request(
            method: "POST",
            path: "/api/v1/auth/password-reset/confirm",
            body: PasswordResetConfirmBody(
                email: email.trimmingCharacters(in: .whitespacesAndNewlines),
                code: code.trimmingCharacters(in: .whitespacesAndNewlines),
                newPassword: newPassword
            ),
            authenticated: false,
            allowRefresh: false
        )
    }

    public func changePassword(currentPassword: String, newPassword: String) async throws -> User {
        let resp: ChangePasswordResponse = try await request(
            method: "POST",
            path: "/api/v1/auth/change-password",
            body: ChangePasswordBody(currentPassword: currentPassword, newPassword: newPassword),
            authenticated: true
        )
        applyAuth(resp.toAuthResponse())
        secureStore.setLastEmail(resp.user.email)
        return resp.user
    }

    public func restoreAccount() async throws -> User? {
        if refreshToken == nil {
            refreshToken = secureStore.loadSession()?.refreshToken
        }
        guard refreshToken != nil else { return nil }
        if hasFreshAccessToken() {
            return secureStore.loadSession()?.user
        }
        return try await refreshLocked()
    }

    public func logout() async {
        let token = refreshToken ?? secureStore.loadSession()?.refreshToken
        clearAccount()
        if let token {
            let _: EmptyResponse? = try? await request(
                method: "POST",
                path: "/api/v1/auth/logout",
                body: ["refresh_token": token],
                authenticated: false,
                allowRefresh: false
            )
        }
    }

    public func listDevices() async throws -> [Device] {
        let resp: DeviceListResponse = try await request(
            method: "GET",
            path: "/api/v1/devices",
            body: EmptyBody?.none,
            authenticated: true
        )
        return resp.devices
    }

    public func getDevice(id: String) async throws -> Device {
        try await request(
            method: "GET",
            path: "/api/v1/devices/\(id)",
            body: EmptyBody?.none,
            authenticated: true
        )
    }

    public func createControllerDevice(name: String, platform: String = "ios", publicKey: String) async throws -> Device {
        try await request(
            method: "POST",
            path: "/api/v1/devices",
            body: CreateDeviceRequest(name: name, platform: platform, publicKey: publicKey, role: "controller"),
            authenticated: true
        )
    }

    public func updateDevice(id: String, patch: DevicePatch) async throws -> Device {
        try await request(
            method: "PATCH",
            path: "/api/v1/devices/\(id)",
            body: patch,
            authenticated: true
        )
    }

    public func wakeDevice(id: String, body: WakeDeviceRequest = WakeDeviceRequest()) async throws -> WakeDeviceResponse {
        let encodedId = id.trimmingCharacters(in: .whitespacesAndNewlines)
            .addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        return try await request(
            method: "POST",
            path: "/api/v1/devices/\(encodedId)/wake",
            body: body,
            authenticated: true
        )
    }

    public func triggerDeviceUpdate(id: String, targetVersion: String = "") async throws -> RemoteUpdateDeviceResult {
        let encodedId = id.trimmingCharacters(in: .whitespacesAndNewlines)
            .addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        return try await request(
            method: "POST",
            path: "/api/v1/devices/\(encodedId)/update",
            body: RemoteUpdateDeviceRequest(targetVersion: targetVersion.trimmingCharacters(in: .whitespacesAndNewlines)),
            authenticated: true
        )
    }

    public func triggerUpdateAllDevices(targetVersion: String = "") async throws -> RemoteUpdateAllResponse {
        try await request(
            method: "POST",
            path: "/api/v1/devices/update-all",
            body: RemoteUpdateAllRequest(targetVersion: targetVersion.trimmingCharacters(in: .whitespacesAndNewlines)),
            authenticated: true
        )
    }

    public func ice() async throws -> IceCredentials {
        try await request(
            method: "GET",
            path: guestSession != nil ? "/api/v1/guest/ice" : "/api/v1/ice",
            body: EmptyBody?.none,
            authenticated: true,
            useGuest: guestSession != nil
        )
    }

    public func getCustomIce() async throws -> CustomIceResponse {
        do {
            return try await self.request(
                method: "GET",
                path: "/api/v1/ice/custom",
                body: EmptyBody?.none,
                authenticated: true
            )
        } catch let error as ApiException where error.status == 404 {
            return CustomIceResponse(mode: CustomIceRequest.modeOff)
        }
    }

    public func updateCustomIce(_ request: CustomIceRequest) async throws -> CustomIceResponse {
        try await self.request(
            method: "PUT",
            path: "/api/v1/ice/custom",
            body: request,
            authenticated: true
        )
    }

    public func deleteCustomIce() async throws -> CustomIceResponse {
        try await self.request(
            method: "DELETE",
            path: "/api/v1/ice/custom",
            body: EmptyBody?.none,
            authenticated: true
        )
    }

    public func joinGuest(code: String) async throws -> GuestJoinResponse {
        let normalized = RemoteCodeFormatter.normalize(code)
        let resp: GuestJoinResponse = try await request(
            method: "POST",
            path: "/api/v1/guest/join",
            body: ["code": normalized],
            authenticated: false
        )
        guestSession = GuestSession(
            deviceId: resp.deviceId,
            token: resp.token,
            target: resp.target,
            code: normalized,
            expiresAt: resp.expiresAt,
            allowUnattended: resp.allowUnattended
        )
        return resp
    }

    public static func parseCloudflareRayPop(_ cfRay: String?) -> String? {
        let trimmed = cfRay?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard !trimmed.isEmpty,
              let idx = trimmed.lastIndex(of: "-") else {
            return nil
        }
        let after = trimmed.index(after: idx)
        guard after < trimmed.endIndex else { return nil }
        let pop = trimmed[after...].trimmingCharacters(in: .whitespacesAndNewlines).uppercased()
        guard pop.count == 3,
              pop.unicodeScalars.allSatisfy({ $0.value >= 65 && $0.value <= 90 }) else {
            return nil
        }
        return pop
    }

    public static func selectWarmPingResult(first: HealthPingResult, warmSamples: [HealthPingResult]) -> HealthPingResult {
        guard !warmSamples.isEmpty else { return first }
        let bestRtt = warmSamples.map(\.rttMs).min() ?? first.rttMs
        let pop = warmSamples.last(where: { !($0.edgePop ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty })?.edgePop ?? first.edgePop
        return HealthPingResult(rttMs: bestRtt, edgePop: pop)
    }

    public static func formatRttBadge(rttMs: Int, edgePop: String?) -> String {
        let pop = edgePop?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return pop.isEmpty ? "\(rttMs) ms" : "\(rttMs) ms · \(pop)"
    }

    private func pingHealthOnce() async throws -> HealthPingResult {
        guard let url = URL(string: baseURL + "/healthz") else {
            throw ApiException(status: 400, code: "invalid_url", message: "Invalid request URL")
        }
        var req = URLRequest(url: url)
        req.httpMethod = "GET"
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        let start = DispatchTime.now().uptimeNanoseconds
        let (data, urlResp) = try await session.data(for: req)
        guard let http = urlResp as? HTTPURLResponse else {
            throw ApiException(status: 0, code: "network_error", message: "Invalid HTTP response")
        }
        guard (200...299).contains(http.statusCode) else {
            throw parseError(status: http.statusCode, data: data)
        }
        let _: [String: String] = try Wire.decoder.decode([String: String].self, from: data)
        let elapsedMs = Int((DispatchTime.now().uptimeNanoseconds - start) / 1_000_000)
        return HealthPingResult(
            rttMs: max(1, elapsedMs),
            edgePop: Self.parseCloudflareRayPop(http.value(forHTTPHeaderField: "CF-Ray"))
        )
    }

    public func pingHealthInfo(warmUp: Bool = true, samples: Int = 1) async throws -> HealthPingResult {
        let first = try await pingHealthOnce()
        if !warmUp || samples <= 0 || first.rttMs >= 3000 {
            return first
        }
        var warmResults: [HealthPingResult] = []
        for _ in 0..<samples {
            if Task.isCancelled { break }
            if let sample = try? await pingHealthOnce() {
                warmResults.append(sample)
            }
        }
        return Self.selectWarmPingResult(first: first, warmSamples: warmResults)
    }

    public func pingHealth() async throws -> Int {
        try await pingHealthInfo(warmUp: true, samples: 1).rttMs
    }

    public func getPreferences() async throws -> PreferencesResponse {
        try await request(
            method: "GET",
            path: "/api/v1/account/preferences",
            body: EmptyBody?.none,
            authenticated: true
        )
    }

    private struct MobilePreferencesUpdateBody: Encodable {
        let themePreset: String
        let colorMode: String
        let language: String
        let defaultCodec: String
        let bitrateCapMbps: Int
        let defaultTurn: Bool
        let defaultAllowClipboard: Bool
        let defaultAllowFiles: Bool

        enum CodingKeys: String, CodingKey {
            case themePreset = "theme_preset"
            case colorMode = "color_mode"
            case language
            case defaultCodec = "default_codec"
            case bitrateCapMbps = "bitrate_cap_mbps"
            case defaultTurn = "default_turn"
            case defaultAllowClipboard = "default_allow_clipboard"
            case defaultAllowFiles = "default_allow_files"
        }
    }

    public func updatePreferences(_ prefs: AccountPreferences) async throws -> PreferencesResponse {
        let body = MobilePreferencesUpdateBody(
            themePreset: prefs.themePreset,
            colorMode: prefs.colorMode,
            language: prefs.language,
            defaultCodec: prefs.defaultCodec,
            bitrateCapMbps: prefs.bitrateCapMbps,
            defaultTurn: prefs.defaultTurn,
            defaultAllowClipboard: prefs.defaultAllowClipboard,
            defaultAllowFiles: prefs.defaultAllowFiles
        )
        return try await request(
            method: "PUT",
            path: "/api/v1/account/preferences",
            body: body,
            authenticated: true
        )
    }

    public static func extractQrSessionId(_ qrIdOrUri: String) -> String? {
        let raw = qrIdOrUri.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !raw.isEmpty else { return nil }
        let candidate: String
        if let url = URL(string: raw),
           let comp = URLComponents(url: url, resolvingAgainstBaseURL: false),
           let idVal = comp.queryItems?.first(where: { $0.name == "id" })?.value {
            candidate = idVal.trimmingCharacters(in: .whitespacesAndNewlines)
        } else if raw.contains("id=") {
            candidate = raw.components(separatedBy: "id=").last?.components(separatedBy: "&").first?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        } else {
            candidate = raw
        }
        return Self.isValidQrId(candidate) ? candidate : nil
    }

    public func approveQrAuth(qrIdOrUri: String) async throws -> QrApproveResponse {
        guard let qrId = Self.extractQrSessionId(qrIdOrUri) else {
            throw ApiException(status: 400, code: "invalid_qr_id", message: "Invalid QR session ID")
        }
        let encoded = qrId.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? qrId
        return try await request(
            method: "POST",
            path: "/api/v1/auth/qr/\(encoded)/approve",
            body: [String: String](),
            authenticated: true
        )
    }

    public func signalToken() async throws -> String {
        if let guest = guestSession { return guest.token }
        try await ensureAccountAccess()
        guard let token = accessToken else {
            throw ApiException(status: 401, code: "unauthorized", message: "missing access token")
        }
        return token
    }

    public func forceRefreshSignalToken() async throws -> String {
        if let guest = guestSession { return guest.token }
        accessToken = nil
        accessExpiresAtMs = 0
        _ = try await refreshLocked()
        guard let token = accessToken else {
            throw ApiException(status: 401, code: "unauthorized", message: "missing access token")
        }
        return token
    }

    public func signalUrl() throws -> URL {
        guard var comps = URLComponents(string: baseURL) else {
            throw ApiException(status: 400, code: "invalid_url", message: "Invalid server URL")
        }
        if comps.scheme?.lowercased() == "https" {
            comps.scheme = "wss"
        } else if comps.scheme?.lowercased() == "http" {
            comps.scheme = "ws"
        }
        comps.path = guestSession != nil ? "/ws/guest" : "/ws"
        comps.query = nil
        comps.fragment = nil
        guard let url = comps.url else {
            throw ApiException(status: 400, code: "invalid_url", message: "Invalid WebSocket URL")
        }
        return url
    }

    public func signalDeviceId() throws -> String {
        if let guest = guestSession { return guest.deviceId }
        if let id = secureStore.loadSession()?.controllerDeviceId { return id }
        throw ApiException(status: 409, code: "controller_missing", message: "controller device is not ready")
    }

    private static func trimServerURL(_ raw: String) -> String {
        var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        while s.hasSuffix("/") {
            s.removeLast()
        }
        return s
    }

    private static let legacyDefaultServerURLs: [String] = [
        "https://signal.syngnat.top:8443",
        "https://signal.syngnat.top",
        "https://signal-direct.syngnat.top:8443",
        "https://signal-direct.syngnat.top",
    ]

    public static func isLegacyDefaultServerURL(_ raw: String) -> Bool {
        let trimmed = trimServerURL(raw)
        return legacyDefaultServerURLs.contains { trimmed.caseInsensitiveCompare($0) == .orderedSame }
    }

    public static func isDefaultServerURL(_ raw: String, defaultServerURL: String = ApiClient.defaultServerURL) -> Bool {
        let trimmed = trimServerURL(raw)
        let def = trimServerURL(defaultServerURL)
        return trimmed.isEmpty ||
            trimmed.caseInsensitiveCompare(def) == .orderedSame ||
            isLegacyDefaultServerURL(trimmed)
    }

    public static func editableServerURL(_ raw: String, defaultServerURL: String = ApiClient.defaultServerURL) -> String {
        let trimmed = trimServerURL(raw)
        return isDefaultServerURL(trimmed, defaultServerURL: defaultServerURL) ? "" : trimmed
    }

    public static func resolveBaseURL(_ raw: String, defaultServerURL: String = ApiClient.defaultServerURL) throws -> String {
        if isDefaultServerURL(raw, defaultServerURL: defaultServerURL) {
            return try validateAndNormalizeBaseURL(defaultServerURL)
        }
        return try validateAndNormalizeBaseURL(raw)
    }

    public static func validateAndNormalizeBaseURL(_ raw: String) throws -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, let url = URL(string: trimmed),
              let scheme = url.scheme?.lowercased(),
              let host = url.host?.lowercased(), !host.isEmpty else {
            throw ApiException(status: 400, code: "invalid_server_url", message: "Invalid server URL")
        }
        let isLocal = host == "127.0.0.1" || host == "localhost" || host == "::1" || host == "[::1]"
        if scheme != "https" && !(scheme == "http" && isLocal) {
            throw ApiException(status: 400, code: "insecure_server_url", message: "HTTPS is required for non-local signaling servers")
        }
        var result = trimmed
        while result.hasSuffix("/") {
            result.removeLast()
        }
        return result
    }

    private static func isValidQrId(_ id: String) -> Bool {
        let regex = try? NSRegularExpression(pattern: "^[A-Za-z0-9._-]{4,128}$")
        let range = NSRange(location: 0, length: id.utf16.count)
        return regex?.firstMatch(in: id, range: range) != nil
    }

    private func applyAuth(_ response: AuthResponse) {
        authEpoch += 1
        accessToken = response.accessToken
        refreshToken = response.refreshToken
        accessExpiresAtMs = nowMs() + response.expiresIn * 1000
        guestSession = nil
        let existing = secureStore.loadSession()
        let controllerId = existing?.user.id == response.user.id ? existing?.controllerDeviceId : nil
        secureStore.saveSession(StoredSession(refreshToken: response.refreshToken, user: response.user, controllerDeviceId: controllerId))
    }

    private func clearAccount() {
        authEpoch += 1
        inFlightRefresh?.cancel()
        inFlightRefresh = nil
        accessToken = nil
        refreshToken = nil
        accessExpiresAtMs = 0
        guestSession = nil
        secureStore.clearAuth()
    }

    private func hasFreshAccessToken() -> Bool {
        guard let token = accessToken, !token.isEmpty else { return false }
        return accessExpiresAtMs > nowMs() + 60_000
    }

    private func ensureAccountAccess() async throws {
        if hasFreshAccessToken() { return }
        _ = try await refreshLocked()
    }

    private func refreshLocked() async throws -> User? {
        if let active = inFlightRefresh {
            return try await active.value
        }
        let epoch = authEpoch
        guard let token = refreshToken ?? secureStore.loadSession()?.refreshToken else {
            throw ApiException(status: 401, code: "invalid_refresh_token", message: "session expired")
        }
        let task = Task<User?, Error> {
            let response: AuthResponse
            do {
                response = try await self.request(
                    method: "POST",
                    path: "/api/v1/auth/refresh",
                    body: ["refresh_token": token],
                    authenticated: false,
                    allowRefresh: false
                )
            } catch let error as ApiException {
                if error.status == 401 && epoch == self.authEpoch {
                    self.clearAccount()
                }
                throw error
            }
            guard epoch == self.authEpoch else {
                throw ApiException(status: 401, code: "session_changed", message: "session changed")
            }
            self.accessToken = response.accessToken
            self.refreshToken = response.refreshToken
            self.accessExpiresAtMs = self.nowMs() + response.expiresIn * 1000
            let controllerId = self.secureStore.loadSession()?.controllerDeviceId
            self.secureStore.saveSession(StoredSession(refreshToken: response.refreshToken, user: response.user, controllerDeviceId: controllerId))
            return response.user
        }
        inFlightRefresh = task
        defer {
            inFlightRefresh = nil
        }
        return try await task.value
    }

    private func request<Body: Encodable, Resp: Decodable>(
        method: String,
        path: String,
        body: Body?,
        authenticated: Bool,
        allowRefresh: Bool = true,
        useGuest: Bool = false
    ) async throws -> Resp {
        var refreshed = false
        while true {
            let guest = useGuest ? guestSession : nil
            if authenticated && guest == nil {
                try await ensureAccountAccess()
            }
            let token: String? = !authenticated ? nil : (guest?.token ?? accessToken)
            guard let url = URL(string: baseURL + path) else {
                throw ApiException(status: 400, code: "invalid_url", message: "Invalid request URL")
            }
            var req = URLRequest(url: url)
            req.httpMethod = method
            req.setValue("application/json", forHTTPHeaderField: "Accept")
            if let token {
                req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
            }
            if let body {
                req.httpBody = try Wire.encoder.encode(body)
                req.setValue("application/json; charset=utf-8", forHTTPHeaderField: "Content-Type")
            }

            let (data, urlResp) = try await session.data(for: req)
            guard let http = urlResp as? HTTPURLResponse else {
                throw ApiException(status: 0, code: "network_error", message: "Invalid HTTP response")
            }
            let retryAfterHeader = http.value(forHTTPHeaderField: "Retry-After")
            if http.statusCode == 401 && authenticated && guest == nil && allowRefresh && !refreshed {
                let parsed = Self.parseApiError(status: http.statusCode, data: data, retryAfterHeader: retryAfterHeader)
                if parsed.code != "invalid_current_password" {
                    refreshed = true
                    _ = try await refreshLocked()
                    continue
                }
                throw parsed
            }
            guard (200...299).contains(http.statusCode) else {
                throw Self.parseApiError(status: http.statusCode, data: data, retryAfterHeader: retryAfterHeader)
            }
            if Resp.self == EmptyResponse.self {
                return EmptyResponse() as! Resp
            }
            return try Wire.decoder.decode(Resp.self, from: data)
        }
    }

    private func parseError(status: Int, data: Data, retryAfterHeader: String? = nil) -> ApiException {
        Self.parseApiError(status: status, data: data, retryAfterHeader: retryAfterHeader)
    }

    public static func parseApiError(status: Int, data: Data, retryAfterHeader: String? = nil) -> ApiException {
        let headerRetry: Int? = {
            guard let raw = retryAfterHeader?.trimmingCharacters(in: .whitespacesAndNewlines),
                  let val = Int(raw), val > 0 else {
                return nil
            }
            return val
        }()
        if let decoded = try? Wire.decoder.decode(ServerErrorWrapper.self, from: data) {
            let bodyRetry = decoded.retryAfterSec.flatMap { $0 > 0 ? $0 : nil }
            let retrySec = bodyRetry ?? headerRetry
            if let err = decoded.error {
                return ApiException(status: status, code: err.code ?? "http_\(status)", message: err.message, retryAfterSec: retrySec)
            }
            if let msg = decoded.message, !msg.isEmpty {
                return ApiException(status: status, code: decoded.code ?? "http_\(status)", message: msg, retryAfterSec: retrySec)
            }
        }
        let fallback = String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        return ApiException(status: status, code: "http_\(status)", message: fallback.isEmpty ? "HTTP \(status)" : fallback, retryAfterSec: headerRetry)
    }

    private func nowMs() -> Int64 {
        Int64(Date().timeIntervalSince1970 * 1000.0)
    }
}

private struct EmptyBody: Encodable {}
private struct EmptyResponse: Decodable {}
private struct ServerErrorWrapper: Decodable {
    let error: ErrorPayload?
    let code: String?
    let message: String?
    let retryAfterSec: Int?

    enum CodingKeys: String, CodingKey {
        case error, code, message
        case retryAfterSec = "retry_after_sec"
    }
}
