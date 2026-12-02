import Foundation

public enum CloudError: Error, Hashable, Sendable {
    /// The `api` no longer knows this phone's refresh token: the account signed it out.
    case signedOut
    /// The `api` refused an access token; a fresh one may pass.
    case tokenRefused
    /// The account doesn't own that `hostId` (any more).
    case unknownMachine
    case refused(status: Int, code: String)
    case unreachable(String)

    /// What an answer from the `api` means. `/token` refuses a revoked device with 401 `invalid_grant`, and the other
    /// routes refuse a token with 401 `invalid_token`.
    static func of(status: Int, code: String, minting: Bool) -> CloudError {
        switch (status, minting) {
        case (401, true): .signedOut
        case (403, true): .unknownMachine
        case (401, false): .tokenRefused
        default: .refused(status: status, code: code)
        }
    }
}

/// What this phone keeps of its account: its refresh token, its device id, and the client id it says hello with.
public struct CloudSession: Codable, Hashable, Sendable, CustomStringConvertible {
    public var refreshToken: String
    public var deviceId: String
    public var clientId: String

    public init(refreshToken: String, deviceId: String, clientId: String) {
        self.refreshToken = refreshToken
        self.deviceId = deviceId
        self.clientId = clientId
    }

    /// Never the token, so a stray print can't log it.
    public var description: String { "CloudSession(device: \(deviceId))" }
}

/// A machine of the account, as `GET /machines` lists it.
public struct CloudMachine: Codable, Hashable, Sendable, Identifiable {
    public var hostId: String
    public var name: String
    /// Base64 DER SubjectPublicKeyInfo of the machine key.
    public var publicKey: String
    /// `ip:port` of its TLS port, in the order to try.
    public var addresses: [String]

    public var id: String { hostId }

    public init(hostId: String, name: String, publicKey: String, addresses: [String]) {
        self.hostId = hostId
        self.name = name
        self.publicKey = publicKey
        self.addresses = addresses
    }

    enum CodingKeys: String, CodingKey {
        case hostId = "host_id"
        case name
        case publicKey = "public_key"
        case addresses
    }

    /// The machines to show beside the Macs paired by QR code: each `hostId` once, and none a paired Mac already is.
    public static func unpaired(_ machines: [CloudMachine], paired: Set<String>) -> [CloudMachine] {
        var seen = paired
        return machines.filter { seen.insert($0.hostId).inserted }
    }
}

/// An access token and when to stop using it: a minute before it expires, so a token handed out is never about to lapse.
public struct AccessToken: Hashable, Sendable, CustomStringConvertible {
    public static let margin: TimeInterval = 60

    public let value: String
    public let expires: Date

    public init(value: String, expires: Date) {
        self.value = value
        self.expires = expires
    }

    /// Timed from `expires_in` on this phone's clock rather than the token's `exp`, so a skewed clock can't keep a stale one.
    public init(value: String, expiresIn: TimeInterval, receivedAt: Date) {
        self.init(value: value, expires: receivedAt.addingTimeInterval(expiresIn))
    }

    public var refreshAt: Date { expires.addingTimeInterval(-Self.margin) }

    public func usable(at now: Date) -> Bool { now < refreshAt }

    public var description: String { "AccessToken(expires: \(expires))" }
}

/// The `api`'s routes the phone calls.
public struct CloudClient: Sendable {
    public let api: CloudAPI
    private let session: URLSession

    public init(api: CloudAPI, session: URLSession = .shared) {
        self.api = api
        self.session = session
    }

    private struct Exchanged: Decodable {
        let refresh_token: String
        let device_id: String
    }

    private struct Minted: Decodable {
        let access_token: String
        let expires_in: TimeInterval
    }

    private struct Machines: Decodable {
        let machines: [CloudMachine]
    }

    /// `POST /auth/exchange`: the sign-in's one-time code and its PKCE verifier for this phone's refresh token.
    public func exchange(code: String, verifier: String) async throws -> CloudSession {
        let got: Exchanged = try await call("POST", "auth/exchange", body: ["code": code, "code_verifier": verifier])
        return CloudSession(refreshToken: got.refresh_token, deviceId: got.device_id, clientId: Credentials.newClientId())
    }

    /// `POST /token` for `api` or a `hostId` the account owns.
    public func token(refresh: String, audience: String, now: Date) async throws -> AccessToken {
        let got: Minted = try await call("POST", "token", body: ["refresh_token": refresh, "audience": audience], minting: true)
        return AccessToken(value: got.access_token, expiresIn: got.expires_in, receivedAt: now)
    }

    public func machines(access: String) async throws -> [CloudMachine] {
        let got: Machines = try await call("GET", "machines", access: access)
        return got.machines
    }

    /// `DELETE /devices/<id>`: signs that device out at once.
    public func revoke(device: String, access: String) async throws {
        let _: Empty = try await call("DELETE", "devices/\(device)", access: access)
    }

    private struct Empty: Decodable {}

    private func call<T: Decodable>(_ method: String, _ path: String, body: [String: String]? = nil, access: String? = nil, minting: Bool = false)
        async throws -> T
    {
        var request = URLRequest(url: api.url(path), timeoutInterval: 20)
        request.httpMethod = method
        if let body {
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try JSONEncoder().encode(body)
        }
        if let access { request.setValue("Bearer \(access)", forHTTPHeaderField: "Authorization") }
        let data: Data
        let response: URLResponse
        do { (data, response) = try await session.data(for: request) } catch { throw CloudError.unreachable(error.localizedDescription) }
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            let code = (try? JSONDecoder().decode([String: String].self, from: data))?["error"] ?? ""
            throw CloudError.of(status: status, code: code, minting: minting)
        }
        if status == 204, T.self == Empty.self { return Empty() as! T }
        do { return try JSONDecoder().decode(T.self, from: data) } catch { throw CloudError.refused(status: status, code: "malformed") }
    }
}

/// Access tokens for one signed-in phone, each reused until its `refreshAt`.
public actor CloudTokens {
    public static let apiAudience = "api"

    public nonisolated let client: CloudClient
    public nonisolated let session: CloudSession
    private let now: @Sendable () -> Date
    private var cache: [String: AccessToken] = [:]

    public init(client: CloudClient, session: CloudSession, now: @escaping @Sendable () -> Date = { Date() }) {
        self.client = client
        self.session = session
        self.now = now
    }

    public func token(for audience: String) async throws -> AccessToken {
        if let cached = cache[audience], cached.usable(at: now()) { return cached }
        let fresh = try await client.token(refresh: session.refreshToken, audience: audience, now: now())
        cache[audience] = fresh
        return fresh
    }

    /// Calls the `api` with an `api` token, and once more with a fresh one if it is refused. Refused twice, or a refused
    /// refresh, means the account signed this phone out.
    public func withAPI<T: Sendable>(_ call: @Sendable (String) async throws -> T) async throws -> T {
        do {
            return try await call(token(for: Self.apiAudience).value)
        } catch CloudError.tokenRefused {
            cache[Self.apiAudience] = nil
            do { return try await call(token(for: Self.apiAudience).value) } catch CloudError.tokenRefused { throw CloudError.signedOut }
        }
    }
}

/// Where the phone keeps its `CloudSession`: the Keychain in the app, memory in tests and the gallery.
public protocol CloudSessionStore: Sendable {
    func load() -> CloudSession?
    func save(_ session: CloudSession) throws
    func clear() throws
}

/// One Keychain item, this device only, never synced.
public struct KeychainCloudSession: CloudSessionStore {
    public static let service = "dev.mingo.anywhere.cloud"
    private static let account = "session"

    public let keychain: Keychain

    public init(keychain: Keychain = Keychain(service: KeychainCloudSession.service)) {
        self.keychain = keychain
    }

    public func load() -> CloudSession? {
        (try? keychain.data(for: Self.account)).flatMap { $0 }.flatMap { try? JSONDecoder().decode(CloudSession.self, from: $0) }
    }

    public func save(_ session: CloudSession) throws {
        try keychain.set(JSONEncoder().encode(session), for: Self.account)
    }

    public func clear() throws {
        try keychain.remove(Self.account)
    }
}

public final class MemoryCloudSession: CloudSessionStore, @unchecked Sendable {
    private let lock = NSLock()
    private var session: CloudSession?

    public init(_ session: CloudSession? = nil) {
        self.session = session
    }

    public func load() -> CloudSession? { lock.withLock { session } }
    public func save(_ session: CloudSession) throws { lock.withLock { self.session = session } }
    public func clear() throws { lock.withLock { session = nil } }
}
