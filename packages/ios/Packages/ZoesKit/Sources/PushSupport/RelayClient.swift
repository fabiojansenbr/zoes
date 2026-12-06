import Foundation
import Wire

/// What a relay handle pushes as.
public enum RelayKind: String, Codable, Sendable {
    /// Alerts the Notification Service Extension opens.
    case alert
    /// Updates and ends of one Live Activity.
    case activity
    /// Push-to-start of a Live Activity.
    case start
}

/// The APNs environment a token was minted in: development for Xcode builds, production for TestFlight and the App Store.
public enum PushEnv: String, Codable, Sendable {
    case development
    case production

    /// The environment a provisioning profile grants, from its `aps-environment` entitlement; nil when it grants none.
    /// The profile is a signed envelope around a plain property list.
    public init?(profile: Data) {
        guard let start = profile.range(of: Data("<?xml".utf8)), let end = profile.range(of: Data("</plist>".utf8), in: start.lowerBound..<profile.endIndex),
            let plist = try? PropertyListSerialization.propertyList(from: profile[start.lowerBound..<end.upperBound], format: nil) as? [String: Any],
            let entitlements = plist["Entitlements"] as? [String: Any], let env = entitlements["aps-environment"] as? String
        else { return nil }
        self.init(rawValue: env)
    }
}

extension Data {
    /// An APNs token as the relay takes it.
    public var hex: String { map { String(format: "%02x", $0) }.joined() }
}

/// The relay's `/v1/register`: seals a token into a handle only the relay can open.
public struct RelayClient: Sendable {
    public static let production = URL(string: "https://push.zoes.app")!
    public static let defaultBase = bundled(Bundle.main.infoDictionary)

    /// The relay the app's `ZoesPushRelay` Info.plist key names, set per build configuration in `project.yml`; production when it names none.
    public static func bundled(_ info: [String: Any]?) -> URL {
        guard let base = (info?["ZoesPushRelay"] as? String).flatMap(URL.init(string:)), base.scheme == "https" else { return production }
        return base
    }

    public enum Failure: Error, Hashable, Sendable {
        case refused(status: Int, reason: String?)
        case unreadable
    }

    public let base: URL
    /// The app's bundle id, which the relay checks against the apps it serves and sends this app's pushes to; the Zoes Dev app has its own.
    public let bundle: String?
    let session: URLSession

    public init(base: URL = RelayClient.defaultBase, bundle: String? = Bundle.main.bundleIdentifier, session: URLSession = .shared) {
        self.base = base
        self.bundle = bundle
        self.session = session
    }

    public func register(token: String, kind: RelayKind, env: PushEnv) async throws -> PushHandle {
        var request = URLRequest(url: base.appendingPathComponent("v1/register"))
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        var fields = ["token": token, "kind": kind.rawValue, "env": env.rawValue]
        fields["bundle"] = bundle
        request.httpBody = try JSONEncoder().encode(fields)
        request.timeoutInterval = 15
        let (data, response) = try await session.data(for: request)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard status == 200 else {
            let reason = (try? JSONDecoder().decode([String: String].self, from: data))?["reason"]
            throw Failure.refused(status: status, reason: reason)
        }
        guard let handle = try? JSONDecoder().decode(PushHandle.self, from: data) else { throw Failure.unreadable }
        return handle
    }
}

/// Handles already sealed for a token, so registering with several Macs asks the relay once.
public struct HandleCache: Sendable {
    struct Key: Hashable, Sendable {
        let token: String
        let kind: RelayKind
        let env: PushEnv
    }

    /// A handle this close to expiring is sealed anew.
    public static let renewWithin: TimeInterval = 7 * 24 * 3600

    var handles: [Key: PushHandle] = [:]

    public init() {}

    public func handle(token: String, kind: RelayKind, env: PushEnv, now: Date) -> PushHandle? {
        guard let h = handles[Key(token: token, kind: kind, env: env)], Double(h.expiresAt) - now.timeIntervalSince1970 > Self.renewWithin else { return nil }
        return h
    }

    public mutating func keep(_ handle: PushHandle, token: String, kind: RelayKind, env: PushEnv) {
        handles[Key(token: token, kind: kind, env: env)] = handle
    }
}
