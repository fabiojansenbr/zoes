import CryptoKit
import Foundation

/// A PKCE pair (RFC 7636, S256): the app keeps the verifier and sends the challenge.
public struct PKCE: Hashable, Sendable {
    public let verifier: String

    public init(verifier: String) {
        self.verifier = verifier
    }

    /// 32 random bytes, so the verifier is 43 base64url characters.
    public static func make() -> PKCE {
        var rng = SystemRandomNumberGenerator()
        return PKCE(verifier: Data((0..<32).map { _ in UInt8.random(in: .min ... .max, using: &rng) }).base64URL)
    }

    public var challenge: String { Data(SHA256.hash(data: Data(verifier.utf8))).base64URL }
}

public enum CloudProvider: String, CaseIterable, Hashable, Sendable {
    case apple, google, github

    public var title: String {
        switch self {
        case .apple: "Apple"
        case .google: "Google"
        case .github: "GitHub"
        }
    }
}

public struct CloudAPI: Hashable, Sendable {
    public static let production = CloudAPI(base: URL(string: "https://app.zoes.app")!)
    /// The schemes an `api` redirects an app sign-in to: the release app's and the Zoes Dev app's.
    static let callbackSchemes: Set = ["zoes", "zoes-dev"]

    public let base: URL
    /// The scheme the `api` redirects to, as `<scheme>://auth?code=…`, and nowhere else; the one this build registered.
    public let callbackScheme: String

    /// The api and callback scheme the app's `ZoesAPI` and `ZoesScheme` Info.plist keys name, set per build configuration in `project.yml`.
    public static func bundled(_ info: [String: Any]?) -> CloudAPI {
        let scheme = (info?["ZoesScheme"] as? String).flatMap { callbackSchemes.contains($0) ? $0 : nil } ?? production.callbackScheme
        guard let base = (info?["ZoesAPI"] as? String).flatMap(URL.init(string:)), base.scheme == "https" else {
            return CloudAPI(base: production.base, callbackScheme: scheme)
        }
        return CloudAPI(base: base, callbackScheme: scheme)
    }

    public init(base: URL, callbackScheme: String = "zoes") {
        self.base = base
        self.callbackScheme = callbackScheme
    }

    public func url(_ path: String) -> URL {
        base.appending(path: path)
    }

    public func signInURL(_ provider: CloudProvider, deviceName: String, challenge: String) -> URL {
        var parts = URLComponents(url: url("auth/\(provider.rawValue)"), resolvingAgainstBaseURL: false)!
        let query = [("kind", "phone"), ("name", Self.deviceName(deviceName)), ("challenge", challenge)]
        parts.percentEncodedQuery = query.map { "\($0)=\(Self.escape($1))" }.joined(separator: "&")
        return parts.url!
    }

    public func code(fromCallback url: URL) -> String? {
        guard url.scheme == callbackScheme, url.host() == "auth",
            let code = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?.first(where: { $0.name == "code" })?.value,
            !code.isEmpty
        else { return nil }
        return code
    }

    /// The name the `api` accepts: no control or bidi characters, trimmed, at most 100 UTF-16 units.
    public static func deviceName(_ raw: String) -> String {
        let banned: Set<Unicode.Scalar> = Set(["\u{061C}", "\u{200E}", "\u{200F}", "\u{2028}", "\u{2029}"])
            .union((0x202A...0x202E).compactMap(Unicode.Scalar.init)).union((0x2066...0x2069).compactMap(Unicode.Scalar.init))
        var scalars = String.UnicodeScalarView()
        scalars.append(contentsOf: raw.unicodeScalars.filter { $0.properties.generalCategory != .control && !banned.contains($0) })
        var name = String(scalars).trimmingCharacters(in: .whitespacesAndNewlines)
        while name.utf16.count > 100 { name.removeLast() }
        name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        return name.isEmpty ? "iPhone" : name
    }

    /// Everything but RFC 3986's unreserved characters, so `+` and `&` in a name reach the `api` as written.
    private static func escape(_ value: String) -> String {
        value.addingPercentEncoding(withAllowedCharacters: CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~"))!
    }
}

extension Data {
    var base64URL: String {
        base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}
