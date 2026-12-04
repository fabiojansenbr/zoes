import Foundation
import Testing
import Wire
@testable import Client

@Suite("Cloud sign-in")
struct CloudSignInTests {
    @Test("the S256 challenge of RFC 7636's example verifier is the RFC's")
    func rfcChallenge() {
        #expect(PKCE(verifier: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk").challenge == "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
    }

    @Test("a new verifier is 43 base64url characters, as is its challenge, and no two are alike")
    func newVerifier() {
        let a = PKCE.make()
        let alphabet = Set("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_")
        #expect(a.verifier.count == 43 && a.verifier.allSatisfy(alphabet.contains))
        #expect(a.challenge.count == 43 && a.challenge.allSatisfy(alphabet.contains))
        #expect(a.verifier != PKCE.make().verifier)
    }

    @Test("the sign-in link names the provider, kind phone, the device name and the challenge, escaped")
    func signInURL() throws {
        let api = CloudAPI(base: URL(string: "https://api.example.test")!)
        let url = api.signInURL(.google, deviceName: "Mingo's iPhone + iPad & co", challenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
        #expect(url.absoluteString.hasPrefix("https://api.example.test/auth/google?"))
        #expect(url.query(percentEncoded: true) == "kind=phone&name=Mingo%27s%20iPhone%20%2B%20iPad%20%26%20co&challenge=E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
        let items = try #require(URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems)
        #expect(items.first { $0.name == "name" }?.value == "Mingo's iPhone + iPad & co")
        #expect(api.signInURL(.apple, deviceName: "x", challenge: "c").path() == "/auth/apple")
        #expect(api.signInURL(.github, deviceName: "x", challenge: "c").path() == "/auth/github")
    }

    @Test("the app's Info.plist names the api, and a build that names none talks to production")
    func bundledAPI() {
        #expect(CloudAPI.bundled(["ZoesAPI": "https://api-dev.zoes.app"]).base.absoluteString == "https://api-dev.zoes.app")
        #expect(CloudAPI.bundled(["ZoesAPI": ""]) == .production)
        #expect(CloudAPI.bundled(nil) == .production)
    }

    @Test("a session is kept apart for each api, so a Debug build never sends production's refresh token to the dev api")
    func sessionPerAPI() {
        let dev = CloudAPI(base: URL(string: "https://api-dev.zoes.app")!)
        #expect(KeychainCloudSession.account(for: .production) == "session")
        #expect(KeychainCloudSession.account(for: dev) != KeychainCloudSession.account(for: .production))
    }

    @Test("Debug builds talk to the dev api and Release builds to production")
    func buildConfigurations() throws {
        let ios = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let spec = try String(contentsOf: ios.appending(path: "project.yml"), encoding: .utf8)
        #expect(spec.firstMatch(of: /Debug:\s*\n\s*ZOES_API:\s*(\S+)/)?.1 == "https://api-dev.zoes.app")
        #expect(spec.firstMatch(of: /Release:\s*\n\s*ZOES_API:\s*(\S+)/)?.1 == "https://api.zoes.app")
        let plist = try PropertyListSerialization.propertyList(from: Data(contentsOf: ios.appending(path: "App/Info.plist")), format: nil) as? [String: Any]
        #expect(plist?["ZoesAPI"] as? String == "$(ZOES_API)")
    }

    @Test("Debug registers zoes-dev and Release zoes, and both keep anywhere")
    func urlSchemes() throws {
        let ios = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let spec = try String(contentsOf: ios.appending(path: "project.yml"), encoding: .utf8)
        #expect(spec.firstMatch(of: /Debug:\s*\n(?:\s*ZOES_\w+:.*\n)*?\s*ZOES_URL_SCHEME:\s*(\S+)/)?.1 == "zoes-dev")
        #expect(spec.firstMatch(of: /Release:\s*\n(?:\s*ZOES_\w+:.*\n)*?\s*ZOES_URL_SCHEME:\s*(\S+)/)?.1 == "zoes")
        let plist = try #require(PropertyListSerialization.propertyList(from: Data(contentsOf: ios.appending(path: "App/Info.plist")), format: nil) as? [String: Any])
        #expect(plist["ZoesScheme"] as? String == "$(ZOES_URL_SCHEME)")
        let types = try #require(plist["CFBundleURLTypes"] as? [[String: Any]])
        #expect(types.flatMap { $0["CFBundleURLSchemes"] as? [String] ?? [] } == ["anywhere", "$(ZOES_URL_SCHEME)"])
    }

    @Test("the device name loses control and bidi characters and spaces at its ends, keeps to 100 units, and is never empty")
    func deviceName() {
        #expect(CloudAPI.deviceName("  Mingo\u{202E}'s\n iPhone\u{0007} ") == "Mingo's iPhone")
        #expect(CloudAPI.deviceName(String(repeating: "é", count: 150)).utf16.count == 100)
        #expect(CloudAPI.deviceName(String(repeating: "😀", count: 60)).utf16.count == 100)
        #expect(CloudAPI.deviceName("\u{2066}\u{0000} ") == "iPhone")
    }

    @Test("only zoes://auth with a code is a sign-in's callback")
    func callback() {
        let api = CloudAPI.production
        #expect(api.code(fromCallback: URL(string: "zoes://auth?code=abc123")!) == "abc123")
        #expect(api.code(fromCallback: URL(string: "zoes://auth?code=")!) == nil)
        #expect(api.code(fromCallback: URL(string: "zoes://pair?code=abc")!) == nil)
        #expect(api.code(fromCallback: URL(string: "https://auth?code=abc")!) == nil)
        #expect(api.code(fromCallback: URL(string: "zoes://auth?error=denied")!) == nil)
    }

    @Test("a build takes the callback of the scheme it registered and refuses the other app's")
    func callbackPerScheme() {
        let dev = CloudAPI.bundled(["ZoesAPI": "https://api-dev.zoes.app", "ZoesScheme": "zoes-dev"])
        #expect(dev.callbackScheme == "zoes-dev")
        #expect(dev.code(fromCallback: URL(string: "zoes-dev://auth?code=abc123")!) == "abc123")
        #expect(dev.code(fromCallback: URL(string: "zoes://auth?code=abc123")!) == nil)
        #expect(CloudAPI.production.code(fromCallback: URL(string: "zoes-dev://auth?code=abc123")!) == nil)
    }

    @Test("the Info.plist's scheme is one the api redirects to, else zoes")
    func bundledScheme() {
        #expect(CloudAPI.bundled(["ZoesScheme": "zoes"]).callbackScheme == "zoes")
        #expect(CloudAPI.bundled(["ZoesScheme": "zoes-dev"]).callbackScheme == "zoes-dev")
        for info in [["ZoesScheme": ""], ["ZoesScheme": "$(ZOES_URL_SCHEME)"], ["ZoesScheme": "anywhere"], ["ZoesScheme": "https"], ["ZoesScheme": "ZOES-DEV"]] as [[String: Any]] {
            #expect(CloudAPI.bundled(info).callbackScheme == "zoes")
        }
        #expect(CloudAPI.bundled(nil).callbackScheme == "zoes")
    }
}

enum Pin {
    static let cert0 =
        "MIIBOzCB4qADAgECAgEBMAoGCCqGSM49BAMCMBIxEDAOBgNVBAMTB3BvY2tldGQwIBcNNzAwMTAxMDAwMDAwWhgPMjEwMDAxMDEwMDAwMDBaMBIxEDAOBgNVBAMTB3BvY2tldGQwWTATBgcqhkjOPQIBBggqhkjOPQMBBwNCAARfMr8QHOnur0QrzA3mjC6Poh81BZ3RGlVxl0EQdYeSY83sewhEiQNYNcFJIx0eRlSE9942qZHEMow2YvXyHrkyoycwJTAOBgNVHQ8BAf8EBAMCB4AwEwYDVR0lBAwwCgYIKwYBBQUHAwEwCgYIKoZIzj0EAwIDSAAwRQIhAP+GGpCRnW7QSKPa9B+qk6EqsCh1q4AeQx0hBkIBKHaZAiBSgeeiF3Ce10gNAR/uJe5Bag5MtJBQdgJq8IeqJ/iSqg=="
    static let spki0 = "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEXzK/EBzp7q9EK8wN5owuj6IfNQWd0RpVcZdBEHWHkmPN7HsIRIkDWDXBSSMdHkZUhPfeNqmRxDKMNmL18h65Mg=="
    static let spki1 = "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEv0TEa9gD9e3hIGKjIl5Mpce7xT0ziQV3FECxAFtsyOzPe4hw810TtY5e3lX/abYhcc/qyZK9F3gpy72v/xYopQ=="
}

@Suite("SPKI pin")
struct SPKIPinTests {
    @Test("a certificate's SPKI is read from its DER, and matches its own key's pin only")
    func matches() throws {
        let der = try #require(Data(base64Encoded: Pin.cert0))
        #expect(SPKIPin.publicKeyInfo(certificate: der)?.base64EncodedString() == Pin.spki0)
        #expect(SPKIPin.matches(certificate: der, pin: Pin.spki0))
        #expect(!SPKIPin.matches(certificate: der, pin: Pin.spki1))
    }

    @Test("a pin that isn't base64, an empty pin, and a cut or padded certificate never match")
    func refuses() throws {
        let der = try #require(Data(base64Encoded: Pin.cert0))
        #expect(!SPKIPin.matches(certificate: der, pin: "not base64!"))
        #expect(!SPKIPin.matches(certificate: der, pin: ""))
        #expect(!SPKIPin.matches(certificate: der.prefix(200), pin: Pin.spki0))
        #expect(!SPKIPin.matches(certificate: der + [0], pin: Pin.spki0))
        #expect(!SPKIPin.matches(certificate: Data(), pin: Pin.spki0))
        #expect(!SPKIPin.matches(certificate: Data(base64Encoded: Pin.spki0)!, pin: Pin.spki0))
    }
}

@Suite("Direct route")
struct DirectRouteTests {
    @Test("addresses keep the api's order, once each, and only well-formed ip:port")
    func order() {
        let route = DirectRoute(addresses: ["100.64.0.2:4518", "bad", "192.168.1.5:4518", "100.64.0.2:4518", "[fd7a:115c:a1e0::1]:4518"], pin: "k")
        #expect(route.addresses == ["100.64.0.2:4518", "192.168.1.5:4518", "[fd7a:115c:a1e0::1]:4518"])
        #expect(route.current == "100.64.0.2:4518")
    }

    @Test("each address is tried in turn, then the backoff, then the first again")
    func turns() {
        var route = DirectRoute(addresses: ["a:1", "b:1", "c:1"], pin: "k")
        var dialed = [route.current]
        var steps: [DirectRoute.Step] = []
        for _ in 0..<4 {
            steps.append(route.failed(.dropped))
            dialed.append(route.current)
        }
        #expect(dialed == ["a:1", "b:1", "c:1", "a:1", "b:1"])
        #expect(steps == [.next, .next, .backoff, .next])
    }

    @Test("a link that came up dials the first address again next time")
    func connected() {
        var route = DirectRoute(addresses: ["a:1", "b:1"], pin: "k")
        _ = route.failed(.dropped)
        route.connected()
        #expect(route.current == "a:1")
    }

    @Test("a wrong key fetches the machine once, then skips that address for the round")
    func wrongKey() {
        var route = DirectRoute(addresses: ["a:1", "b:1"], pin: "old")
        #expect(route.failed(.wrongKey) == .refetch)
        route.refetched(addresses: ["a:1", "b:1"], pin: "new")
        #expect(route.pin == "new")
        #expect(route.current == "a:1")
        #expect(route.failed(.wrongKey) == .next)
        #expect(route.current == "b:1")
        #expect(route.failed(.dropped) == .backoff)
        #expect(route.current == "a:1")
        #expect(route.failed(.wrongKey) == .refetch)
    }

    @Test("a machine with no address has nothing to dial and backs off")
    func empty() {
        var route = DirectRoute(addresses: [], pin: "k")
        #expect(route.current == nil)
        #expect(route.failed(.dropped) == .backoff)
    }
}

@Suite("Cloud machines and tokens")
struct CloudMachineTests {
    @Test("GET /machines decodes host_id, name, public_key and addresses")
    func decodes() throws {
        let json = #"{"host_id":"h1","device_id":"d","name":"Studio","public_key":"pk","addresses":["100.64.0.2:4518"],"updated_at":"2026-12-02T00:00:00Z"}"#
        let m = try JSONDecoder().decode(CloudMachine.self, from: Data(json.utf8))
        #expect(m == CloudMachine(hostId: "h1", name: "Studio", publicKey: "pk", addresses: ["100.64.0.2:4518"]))
    }

    @Test("GET /machines decodes os, last_seen_at and route, with or without fractional seconds, and a route the app doesn't know is none")
    func decodesRoutes() throws {
        func machine(_ extra: String) throws -> CloudMachine {
            let json = #"{"host_id":"h1","device_id":"d","name":"Studio","public_key":"pk","addresses":[],"updated_at":"2026-12-02T00:00:00Z",\#(extra)}"#
            return try JSONDecoder().decode(CloudMachine.self, from: Data(json.utf8))
        }
        let a = try machine(#""os":"macOS 15.1","last_seen_at":"2026-12-02T10:00:00.250Z","route":"relay""#)
        #expect(a.os == "macOS 15.1" && a.route == .relay)
        #expect(a.lastSeenAt == Date(timeIntervalSince1970: 1_796_205_600.25))
        #expect(try machine(#""os":null,"last_seen_at":"2026-12-02T10:00:00Z","route":null"#).lastSeenAt == Date(timeIntervalSince1970: 1_796_205_600))
        #expect(try machine(#""route":"carrier-pigeon""#).route == nil)
        #expect(try machine(#""route":"network""#).route == .network)
    }

    @Test("a list without relay usage counts the machines on the relay against a limit of 2")
    func relayUsage() throws {
        let one = #"{"host_id":"h\#(1)","device_id":"d","name":"A","public_key":"","addresses":[],"route":"relay"}"#
        let list = try JSONDecoder().decode(CloudMachines.self, from: Data(#"{"machines":[\#(one)]}"#.utf8))
        #expect(list.relay == RelayUsage(used: 1, limit: 2))
        let told = try JSONDecoder().decode(CloudMachines.self, from: Data(#"{"machines":[],"relay":{"used":2,"limit":3}}"#.utf8))
        #expect(told.relay == RelayUsage(used: 2, limit: 3) && !told.relay.isFull)
    }

    @Test("what dialing a machine depends on leaves out its route, os and last seen")
    func target() {
        let a = CloudMachine(hostId: "a", name: "A", publicKey: "k", addresses: ["x:1"], os: "macOS 15", lastSeenAt: Date(), route: .network)
        var b = a
        b.os = "macOS 16"
        b.lastSeenAt = nil
        b.route = .relay
        #expect(a != b && a.target == b.target)
        b.addresses = ["y:1"]
        #expect(a.target != b.target)
    }

    @Test("the avatar's initials are the first letters of the login's words, or its first two")
    func initials() {
        #expect(CloudProfile(login: "lena-okafor", provider: "github").initials == "LO")
        #expect(CloudProfile(login: "lena", provider: "github").initials == "LE")
        #expect(CloudProfile(login: "a", provider: "github").initials == "A")
        #expect(CloudProfile(login: "x", provider: "github").providerTitle == "GitHub")
    }

    @Test("a machine a QR-paired Mac already is, or one listed twice, shows once, keyed by hostId")
    func dedupe() {
        let a = CloudMachine(hostId: "a", name: "A", publicKey: "", addresses: [])
        let b = CloudMachine(hostId: "b", name: "B", publicKey: "", addresses: [])
        let a2 = CloudMachine(hostId: "a", name: "A again", publicKey: "", addresses: [])
        #expect(CloudMachine.unpaired([a, b, a2], paired: []) == [a, b])
        #expect(CloudMachine.unpaired([a, b], paired: ["a"]) == [b])
    }

    @Test("an access token is used until a minute before it expires, timed on this phone's clock")
    func schedule() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        let token = AccessToken(value: "v", expiresIn: 900, receivedAt: t0)
        #expect(token.expires == t0.addingTimeInterval(900))
        #expect(token.refreshAt == t0.addingTimeInterval(840))
        #expect(token.usable(at: t0.addingTimeInterval(839)))
        #expect(!token.usable(at: t0.addingTimeInterval(840)))
    }

    @Test("api answers map to signed out, a refused token, an unknown machine or a plain refusal")
    func errors() {
        #expect(CloudError.of(status: 401, code: "invalid_grant", minting: true) == .signedOut)
        #expect(CloudError.of(status: 403, code: "unknown_audience", minting: true) == .unknownMachine)
        #expect(CloudError.of(status: 401, code: "invalid_token", minting: false) == .tokenRefused)
        #expect(CloudError.of(status: 400, code: "invalid_grant", minting: false) == .refused(status: 400, code: "invalid_grant"))
        #expect(CloudError.of(status: 503, code: "", minting: true) == .refused(status: 503, code: ""))
    }

    @Test("neither a session nor a token prints its secret")
    func redacted() {
        let session = CloudSession(refreshToken: "secret-refresh", deviceId: "d1", clientId: "c")
        #expect(!"\(session)".contains("secret"))
        #expect(!"\(AccessToken(value: "secret-access", expires: .distantFuture))".contains("secret"))
    }
}

final class StubAPI: URLProtocol, @unchecked Sendable {
    nonisolated(unsafe) static var answer: (@Sendable (URLRequest) -> (Int, String))?
    nonisolated(unsafe) static var requests: [String] = []
    static let lock = NSLock()

    static func session(_ answer: @escaping @Sendable (URLRequest) -> (Int, String)) -> URLSession {
        lock.withLock {
            Self.answer = answer
            requests = []
        }
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [StubAPI.self]
        return URLSession(configuration: config)
    }

    static var seen: [String] { lock.withLock { requests } }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let (status, body) = Self.lock.withLock {
            Self.requests.append("\(request.httpMethod ?? "") \(request.url?.path() ?? "")")
            return Self.answer?(request) ?? (500, "")
        }
        let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: ["Content-Type": "application/json"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

final class Clock: @unchecked Sendable {
    private let lock = NSLock()
    private var t = Date(timeIntervalSince1970: 1_000)
    var now: Date { lock.withLock { t } }
    func advance(_ s: TimeInterval) { lock.withLock { t += s } }
}

@Suite("Cloud tokens", .serialized)
struct CloudTokensTests {
    let session = CloudSession(refreshToken: "r", deviceId: "d1", clientId: "c")
    let api = CloudAPI(base: URL(string: "https://api.example.test")!)

    @Test("a token is minted once per audience and again only once its refresh time has come")
    func caches() async throws {
        let http = StubAPI.session { _ in (200, #"{"access_token":"a.b.c","token_type":"Bearer","expires_in":900}"#) }
        let clock = Clock()
        let tokens = CloudTokens(client: CloudClient(api: api, session: http), session: session, now: { clock.now })
        _ = try await tokens.token(for: "h1")
        _ = try await tokens.token(for: "h1")
        _ = try await tokens.token(for: "api")
        #expect(StubAPI.seen == ["POST /token", "POST /token"])
        clock.advance(839)
        _ = try await tokens.token(for: "h1")
        #expect(StubAPI.seen.count == 2)
        clock.advance(1)
        _ = try await tokens.token(for: "h1")
        #expect(StubAPI.seen.count == 3)
    }

    @Test("a refused refresh is signed out, and a host the account lost is an unknown machine")
    func refusals() async {
        let http = StubAPI.session { request in
            String(data: request.httpBodyStream.map(readAll) ?? Data(), encoding: .utf8)!.contains("gone")
                ? (403, #"{"error":"unknown_audience"}"#) : (401, #"{"error":"invalid_grant"}"#)
        }
        let tokens = CloudTokens(client: CloudClient(api: api, session: http), session: session)
        await #expect(throws: CloudError.signedOut) { try await tokens.token(for: "api") }
        await #expect(throws: CloudError.unknownMachine) { try await tokens.token(for: "gone") }
    }

    @Test("a refused api token is minted again once, and refused twice means signed out")
    func retriesOnce() async throws {
        let refusals = Counter()
        let http = StubAPI.session { request in
            if request.url?.path() == "/token" { return (200, #"{"access_token":"a.b.c","expires_in":900}"#) }
            return refusals.next() <= 1 ? (401, #"{"error":"invalid_token"}"#) : (200, #"{"machines":[]}"#)
        }
        let tokens = CloudTokens(client: CloudClient(api: api, session: http), session: session)
        let client = tokens.client
        #expect(try await tokens.withAPI { try await client.machines(access: $0) }.machines == [])
        #expect(StubAPI.seen == ["POST /token", "GET /machines", "POST /token", "GET /machines"])

        let always = StubAPI.session { request in
            request.url?.path() == "/token" ? (200, #"{"access_token":"a.b.c","expires_in":900}"#) : (401, #"{"error":"invalid_token"}"#)
        }
        let refused = CloudTokens(client: CloudClient(api: api, session: always), session: session)
        let other = refused.client
        await #expect(throws: CloudError.signedOut) { try await refused.withAPI { try await other.machines(access: $0) } }
    }

    @Test("choosing a route PUTs it, with the machine to move the slot from, and a full relay names its holders")
    func route() async throws {
        let http = StubAPI.session { request in
            if request.url?.path() == "/token" { return (200, #"{"access_token":"a.b.c","expires_in":900}"#) }
            let body = String(data: request.httpBodyStream.map(readAll) ?? Data(), encoding: .utf8) ?? ""
            if body.contains(#""from":"gone""#) { return (409, #"{"error":"relay_full","relay":["h2","h3"]}"#) }
            if body.contains(#""route":"relay""#) { return (200, #"{"machines":[],"relay":{"used":1,"limit":2}}"#) }
            return (404, #"{"error":"not_found"}"#)
        }
        let client = CloudClient(api: api, session: http)
        #expect(try await client.route(.relay, for: "h1", from: "h2", access: "t").relay == RelayUsage(used: 1))
        #expect(StubAPI.seen == ["PUT /machines/h1/route"])
        await #expect(throws: CloudError.relayFull(holders: ["h2", "h3"])) { try await client.route(.relay, for: "h1", from: "gone", access: "t") }
        await #expect(throws: CloudError.refused(status: 404, code: "not_found")) { try await client.route(.network, for: "h1", access: "t") }
    }

    @Test("GET /account decodes the login and provider")
    func profile() async throws {
        let http = StubAPI.session { _ in (200, #"{"login":"lena-okafor","provider":"github","created_at":"2026-12-02T00:00:00Z"}"#) }
        let got = try await CloudClient(api: api, session: http).profile(access: "t")
        #expect(got == CloudProfile(login: "lena-okafor", provider: "github"))
        #expect(StubAPI.seen == ["GET /account"])
    }

    @Test("signing out sends DELETE /devices/<this phone> with an api token")
    func revoke() async throws {
        let http = StubAPI.session { request in
            if request.url?.path() == "/token" { return (200, #"{"access_token":"a.b.c","expires_in":900}"#) }
            return request.value(forHTTPHeaderField: "Authorization") == "Bearer a.b.c" ? (204, "") : (401, "")
        }
        let tokens = CloudTokens(client: CloudClient(api: api, session: http), session: session)
        let client = tokens.client
        try await tokens.withAPI { try await client.revoke(device: "d1", access: $0) }
        #expect(StubAPI.seen == ["POST /token", "DELETE /devices/d1"])
    }

    @Test("the exchange posts the code and verifier and keeps the refresh token and device id")
    func exchange() async throws {
        let http = StubAPI.session { request in
            let body = String(data: request.httpBodyStream.map(readAll) ?? Data(), encoding: .utf8) ?? ""
            return body.contains(#""code_verifier":"v""#) && body.contains(#""code":"c1""#)
                ? (200, #"{"refresh_token":"r1","device_id":"d9"}"#) : (400, #"{"error":"invalid_grant"}"#)
        }
        let got = try await CloudClient(api: api, session: http).exchange(code: "c1", verifier: "v")
        #expect(got.refreshToken == "r1" && got.deviceId == "d9" && got.clientId.hasPrefix("ios-"))
        await #expect(throws: CloudError.refused(status: 400, code: "invalid_grant")) {
            try await CloudClient(api: api, session: http).exchange(code: "c1", verifier: "wrong")
        }
    }
}

final class Counter: @unchecked Sendable {
    private let lock = NSLock()
    private var n = 0
    func next() -> Int { lock.withLock { n += 1; return n } }
}

private func readAll(_ stream: InputStream) -> Data {
    stream.open()
    defer { stream.close() }
    var data = Data()
    var buffer = [UInt8](repeating: 0, count: 4096)
    while stream.hasBytesAvailable {
        let n = stream.read(&buffer, maxLength: buffer.count)
        if n <= 0 { break }
        data.append(buffer, count: n)
    }
    return data
}

final class Attempts: @unchecked Sendable {
    private let lock = NSLock()
    private var at: [TimeInterval] = []
    var times: [TimeInterval] { lock.withLock { at } }
    func add(_ t: TimeInterval) -> Int { lock.withLock { at.append(t); return at.count } }
}

@Suite("A cloud link's token")
struct RenewTests {
    @Test("a renewal that fails is tried again before the token expires, and the next token is renewed on time")
    func retries() async {
        let clock = Clock()
        let start = clock.now
        let attempts = Attempts()
        await DaemonConnection.renew(
            AccessToken(value: "t0", expiresIn: 900, receivedAt: start), now: { clock.now },
            sleep: {
                if clock.now.timeIntervalSince(start) > 2000 { throw CancellationError() }
                clock.advance($0)
            }
        ) {
            let n = attempts.add(clock.now.timeIntervalSince(start))
            if n == 1 { throw CloudError.unreachable("down") }
            return AccessToken(value: "t\(n)", expiresIn: 900, receivedAt: clock.now)
        }
        #expect(attempts.times == [841, 846, 1687, 2528])
    }

    @Test("renewals that keep failing stop once the token has expired")
    func givesUp() async {
        let clock = Clock()
        let start = clock.now
        let attempts = Attempts()
        await DaemonConnection.renew(
            AccessToken(value: "t0", expiresIn: 900, receivedAt: start), now: { clock.now },
            sleep: {
                if clock.now.timeIntervalSince(start) > 2000 { throw CancellationError() }
                clock.advance($0)
            }
        ) {
            _ = attempts.add(clock.now.timeIntervalSince(start))
            throw CloudError.unreachable("down")
        }
        #expect(attempts.times == Array(stride(from: 841.0, through: 896, by: 5)))
    }
}

@Suite("A cloud link's addresses and caps")
struct CloudLinkTests {
    @Test("a round that fails without a key mismatch fetches the machine again, at most once every 30 seconds")
    func staleAddresses() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        var route = DirectRoute(addresses: ["a:1", "b:1"], pin: "k", fetchedAt: t0)
        #expect(route.failed(.dropped, at: t0 + 1) == .next)
        #expect(route.failed(.dropped, at: t0 + 2) == .backoff)
        #expect(route.failed(.dropped, at: t0 + 31) == .next)
        #expect(route.failed(.dropped, at: t0 + 32) == .backoffAndRefetch)
        #expect(route.failed(.dropped, at: t0 + 40) == .next)
        #expect(route.failed(.dropped, at: t0 + 41) == .backoff)
        #expect(route.failed(.dropped, at: t0 + 62) == .next)
        #expect(route.failed(.dropped, at: t0 + 63) == .backoffAndRefetch)
    }

    @Test("a cloud link's hello leaves out push, which pocketd's TLS port refuses, and asks for cloud.v1")
    func cloudHelloCaps() {
        let direct = DaemonConnection.helloCaps(Caps.phone, direct: true)
        #expect(!direct.contains(Caps.push))
        #expect(direct.contains(Caps.cloud))
        #expect(DaemonConnection.helloCaps(Caps.phone, direct: false) == Caps.phone)
    }
}
