import Foundation

public enum CloudError: Error, Hashable, Sendable {
    /// The `api` no longer knows this phone's refresh token: the account signed it out.
    case signedOut
    /// The `api` refused an access token; a fresh one may pass.
    case tokenRefused
    /// The account doesn't own that `hostId` (any more).
    case unknownMachine
    /// Both relay slots are held, by these machines' `hostId`s.
    case relayFull(holders: [String])
    case refused(status: Int, code: String)
    case unreachable(String)

    static func of(status: Int, code: String, minting: Bool, holders: [String] = []) -> CloudError {
        switch (status, minting) {
        case (401, true): .signedOut
        case (403, true): .unknownMachine
        case (401, false): .tokenRefused
        case (409, false) where code == "relay_full": .relayFull(holders: holders)
        default: .refused(status: status, code: code)
        }
    }
}

public struct CloudSession: Codable, Hashable, Sendable, CustomStringConvertible {
    public var refreshToken: String
    public var deviceId: String
    public var clientId: String

    public init(refreshToken: String, deviceId: String, clientId: String) {
        self.refreshToken = refreshToken
        self.deviceId = deviceId
        self.clientId = clientId
    }

    public var description: String { "CloudSession(device: \(deviceId))" }
}

/// How the account reaches a machine; a machine the account hasn't chosen for has none.
public enum CloudRoute: String, Codable, Hashable, Sendable {
    case network
    case relay
}

public struct RelayUsage: Codable, Hashable, Sendable {
    public static let defaultLimit = 2

    public var used: Int
    public var limit: Int

    public init(used: Int, limit: Int = RelayUsage.defaultLimit) {
        self.used = used
        self.limit = limit
    }

    public var isFull: Bool { used >= limit }
}

public struct CloudMachine: Codable, Hashable, Sendable, Identifiable {
    public var hostId: String
    public var name: String
    /// Base64 DER SubjectPublicKeyInfo of the machine key.
    public var publicKey: String
    /// `ip:port` of its TLS port, in the order to try.
    public var addresses: [String]
    /// "macOS 15.1", as the machine reported it.
    public var os: String?
    public var lastSeenAt: Date?
    public var route: CloudRoute?

    public var id: String { hostId }

    public init(
        hostId: String, name: String, publicKey: String, addresses: [String], os: String? = nil, lastSeenAt: Date? = nil, route: CloudRoute? = nil
    ) {
        self.hostId = hostId
        self.name = name
        self.publicKey = publicKey
        self.addresses = addresses
        self.os = os
        self.lastSeenAt = lastSeenAt
        self.route = route
    }

    enum CodingKeys: String, CodingKey {
        case hostId = "host_id"
        case name
        case publicKey = "public_key"
        case addresses
        case os
        case lastSeenAt = "last_seen_at"
        case route
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostId = try c.decode(String.self, forKey: .hostId)
        name = try c.decode(String.self, forKey: .name)
        publicKey = try c.decode(String.self, forKey: .publicKey)
        addresses = try c.decode([String].self, forKey: .addresses)
        os = try c.decodeIfPresent(String.self, forKey: .os)
        lastSeenAt = (try? c.decodeIfPresent(String.self, forKey: .lastSeenAt)).flatMap { $0 }.flatMap(Self.date)
        route = (try? c.decodeIfPresent(CloudRoute.self, forKey: .route)).flatMap { $0 }
    }

    /// What dialing a machine depends on: a change to anything else leaves its link alone.
    public struct Target: Hashable, Sendable {
        public var hostId: String
        public var name: String
        public var publicKey: String
        public var addresses: [String]
    }

    public var target: Target { Target(hostId: hostId, name: name, publicKey: publicKey, addresses: addresses) }

    /// A machine with no route isn't dialled until the account chooses one; `relay` is dialled directly until the relay carries traffic.
    public var dialled: Bool { route != nil }

    public static func unpaired(_ machines: [CloudMachine], paired: Set<String>) -> [CloudMachine] {
        var seen = paired
        return machines.filter { seen.insert($0.hostId).inserted }
    }

    /// The api's timestamps are ISO 8601, with or without fractional seconds.
    static func date(_ text: String) -> Date? {
        let whole = Date.ISO8601FormatStyle()
        let fractional = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        return (try? fractional.parse(text)) ?? (try? whole.parse(text))
    }
}

/// `GET /machines`, and what `PUT /machines/:hostId/route` answers.
public struct CloudMachines: Decodable, Hashable, Sendable {
    public var machines: [CloudMachine]
    public var relay: RelayUsage

    public init(machines: [CloudMachine], relay: RelayUsage) {
        self.machines = machines
        self.relay = relay
    }

    enum CodingKeys: String, CodingKey { case machines, relay }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        machines = try c.decode([CloudMachine].self, forKey: .machines)
        relay = try c.decodeIfPresent(RelayUsage.self, forKey: .relay) ?? RelayUsage(used: machines.count { $0.route == .relay })
    }
}

/// `GET /account`.
public struct CloudProfile: Decodable, Hashable, Sendable {
    public var login: String
    public var provider: String

    public init(login: String, provider: String) {
        self.login = login
        self.provider = provider
    }

    public var providerTitle: String { CloudProvider(rawValue: provider)?.title ?? provider.capitalized }

    /// Up to two letters for the avatar: the first of each word of the login, else its first two.
    public var initials: String {
        let words = login.split { !$0.isLetter && !$0.isNumber }
        let letters = words.count > 1 ? words.prefix(2).compactMap(\.first) : Array(login.filter { $0.isLetter || $0.isNumber }.prefix(2))
        return String(letters).uppercased()
    }
}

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

    private struct Failure: Decodable {
        let error: String?
        let relay: [String]?
    }

    public func exchange(code: String, verifier: String) async throws -> CloudSession {
        let got: Exchanged = try await call("POST", "auth/exchange", body: ["code": code, "code_verifier": verifier])
        return CloudSession(refreshToken: got.refresh_token, deviceId: got.device_id, clientId: Credentials.newClientId())
    }

    public func token(refresh: String, audience: String, now: Date) async throws -> AccessToken {
        let got: Minted = try await call("POST", "token", body: ["refresh_token": refresh, "audience": audience], minting: true)
        return AccessToken(value: got.access_token, expiresIn: got.expires_in, receivedAt: now)
    }

    public func machines(access: String) async throws -> CloudMachines {
        try await call("GET", "machines", access: access)
    }

    public func profile(access: String) async throws -> CloudProfile {
        try await call("GET", "account", access: access)
    }

    /// With `from`, moves that machine's relay slot to `hostId`. A full relay is `CloudError.relayFull`.
    public func route(_ route: CloudRoute, for hostId: String, from: String? = nil, access: String) async throws -> CloudMachines {
        var body = ["route": route.rawValue]
        if let from { body["from"] = from }
        return try await call("PUT", "machines/\(hostId)/route", body: body, access: access)
    }

    public func revoke(device: String, access: String) async throws {
        _ = try await send("DELETE", "devices/\(device)", access: access)
    }

    private func call<T: Decodable>(_ method: String, _ path: String, body: [String: String]? = nil, access: String? = nil, minting: Bool = false)
        async throws -> T
    {
        let (data, status) = try await send(method, path, body: body, access: access, minting: minting)
        do { return try JSONDecoder().decode(T.self, from: data) } catch { throw CloudError.refused(status: status, code: "malformed") }
    }

    private func send(_ method: String, _ path: String, body: [String: String]? = nil, access: String? = nil, minting: Bool = false)
        async throws -> (Data, Int)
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
            let failure = try? JSONDecoder().decode(Failure.self, from: data)
            throw CloudError.of(status: status, code: failure?.error ?? "", minting: minting, holders: failure?.relay ?? [])
        }
        return (data, status)
    }
}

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

public protocol CloudSessionStore: Sendable {
    func load() -> CloudSession?
    func save(_ session: CloudSession) throws
    func clear() throws
}

public struct KeychainCloudSession: CloudSessionStore {
    public static let service = "dev.mingo.anywhere.cloud"

    public let keychain: Keychain
    private let account: String

    public init(api: CloudAPI = .production, keychain: Keychain = Keychain(service: KeychainCloudSession.service)) {
        self.keychain = keychain
        account = Self.account(for: api)
    }

    /// Debug and Release builds share a bundle id and so this keychain, but a refresh token works only on the api that issued it.
    static func account(for api: CloudAPI) -> String {
        api == .production ? "session" : "session \(api.base.absoluteString)"
    }

    public func load() -> CloudSession? {
        (try? keychain.data(for: account)).flatMap { $0 }.flatMap { try? JSONDecoder().decode(CloudSession.self, from: $0) }
    }

    public func save(_ session: CloudSession) throws {
        try keychain.set(JSONEncoder().encode(session), for: account)
    }

    public func clear() throws {
        try keychain.remove(account)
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
