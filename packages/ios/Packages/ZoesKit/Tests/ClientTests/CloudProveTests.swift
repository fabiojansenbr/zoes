import Foundation
import Testing
import Wire
@testable import Client

/// End to end, run by a proof script: ZOES_PROVE_API is the `api` under `wrangler dev` with a stub GitHub, and
/// ZOES_PROVE_HOST the hostId of a scratch pocketd signed in to the stub's one account. Prints no token.
@Suite("Cloud end to end", .serialized, .enabled(if: ProcessInfo.processInfo.environment["ZOES_PROVE_API"] != nil))
struct CloudProveTests {
    let api = CloudAPI(base: URL(string: ProcessInfo.processInfo.environment["ZOES_PROVE_API"] ?? "http://127.0.0.1:9")!)
    let hostId = ProcessInfo.processInfo.environment["ZOES_PROVE_HOST"] ?? ""

    @Test("a phone signs in through the stub provider, lists the machine, and reaches its TLS port pinned to its key")
    func signInAndConnect() async throws {
        let pkce = PKCE.make()
        let code = try #require(await Self.follow(api.signInURL(.github, deviceName: "Proof iPhone", challenge: pkce.challenge)))
        print("ok   the sign-in came back to zoes://auth with a code")
        let session = try await CloudClient(api: api).exchange(code: code, verifier: pkce.verifier)
        print("ok   the code exchanged for a refresh token and device \(session.deviceId)")
        let tokens = CloudTokens(client: CloudClient(api: api), session: session)
        let client = tokens.client

        let apiToken = try await tokens.token(for: CloudTokens.apiAudience)
        let claims = try Self.claims(apiToken.value)
        #expect(claims["kind"] as? String == "phone")
        print("ok   the api token says kind \(claims["kind"] ?? "")")

        let machines = try await tokens.withAPI { try await client.machines(access: $0) }
        let machine = try #require(machines.first { $0.hostId == hostId })
        #expect(!machine.addresses.isEmpty)
        print("ok   GET /machines lists the scratch pocketd with \(machine.addresses.count) address(es)")

        let minted = Counter()
        let connection = DaemonConnection(
            config: .init(
                host: machine.addresses[0], token: nil, clientId: session.clientId,
                direct: .init(
                    route: DirectRoute(addresses: machine.addresses, pin: machine.publicKey),
                    token: {
                        _ = minted.next()
                        return try await tokens.token(for: machine.hostId)
                    },
                    refetch: { nil })))
        let hello = try #require(await Self.connected(connection))
        #expect(hello.hostId == machine.hostId)
        #expect(hello.scopes?.contains("owner") == false)
        #expect(hello.has(Caps.cloud))
        print("ok   hello.ok over TLS pinned to the api's key: hostId matches, scopes \(hello.scopes ?? [])")

        try await Task.sleep(for: .seconds(1.1))
        let later = CloudTokens(client: client, session: session, now: { Date().addingTimeInterval(841) })
        let fresh = try await later.token(for: machine.hostId)
        _ = try await connection.request(.cloudToken(.init(token: fresh.value)))
        print("ok   cloud.token with a fresh token was taken on the open link")
        await connection.stop()

        let refetched = Counter()
        let wrong = DaemonConnection(
            config: .init(
                host: machine.addresses[0], token: nil, clientId: session.clientId, backoff: Backoff(first: 0.1, cap: 0.2),
                direct: .init(
                    route: DirectRoute(addresses: machine.addresses, pin: Pin.spki1),
                    token: { try await tokens.token(for: machine.hostId) },
                    refetch: {
                        _ = refetched.next()
                        return DirectRoute(addresses: machine.addresses, pin: Pin.spki1)
                    })))
        #expect(await Self.connected(wrong, within: .seconds(4)) == nil)
        #expect(refetched.next() >= 2)
        print("ok   a pin of another key never connects, and the machine was fetched again")
        await wrong.stop()

        _ = try await tokens.withAPI { try await client.revoke(device: session.deviceId, access: $0) }
        await #expect(throws: CloudError.signedOut) { try await CloudTokens(client: client, session: session).token(for: "api") }
        print("ok   signing out revokes the refresh token at once")
    }

    /// Follows the api's and the stub's redirects by hand until one leaves http(s), as ASWebAuthenticationSession would.
    static func follow(_ start: URL) async -> String? {
        let session = URLSession(configuration: .ephemeral, delegate: NoRedirects(), delegateQueue: nil)
        var next = start
        for _ in 0..<6 {
            var request = URLRequest(url: next)
            request.setValue("application/json", forHTTPHeaderField: "Accept")
            guard let (_, response) = try? await session.data(for: request), let http = response as? HTTPURLResponse,
                let location = http.value(forHTTPHeaderField: "Location"), let target = URL(string: location, relativeTo: next)?.absoluteURL
            else { return nil }
            if target.scheme == CloudAPI.callbackScheme { return CloudAPI.code(fromCallback: target) }
            next = target
        }
        return nil
    }

    static func connected(_ connection: DaemonConnection, within limit: Duration = .seconds(15)) async -> HelloOk? {
        await connection.start()
        return await withTaskGroup(of: HelloOk?.self) { group in
            group.addTask {
                for await event in connection.events { if case .connected(let ok) = event { return ok } }
                return nil
            }
            group.addTask {
                try? await Task.sleep(for: limit)
                return nil
            }
            let first = await group.next() ?? nil
            group.cancelAll()
            return first
        }
    }

    static func claims(_ jwt: String) throws -> [String: Any] {
        var part = String(jwt.split(separator: ".")[1]).replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        while part.count % 4 != 0 { part += "=" }
        return try JSONSerialization.jsonObject(with: Data(base64Encoded: part) ?? Data()) as? [String: Any] ?? [:]
    }
}

final class NoRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse, newRequest: URLRequest) async
        -> URLRequest?
    { nil }
}
