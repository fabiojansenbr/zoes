import Client
import Foundation
import Observation

/// This phone's Zoes Cloud account: whether it's signed in, and the account's machines.
@MainActor
@Observable
public final class CloudAccount {
    public enum State: Hashable, Sendable {
        case signedOut
        case signingIn
        case signedIn
    }

    public private(set) var state: State
    public private(set) var machines: [CloudMachine] = []
    /// Why the last sign-in or refresh failed.
    public private(set) var failure: String?

    @ObservationIgnored public let client: CloudClient
    @ObservationIgnored private let store: any CloudSessionStore
    @ObservationIgnored private var tokens: CloudTokens?
    @ObservationIgnored private var pending: PKCE?
    /// Told the machines whenever they change, signing out included.
    @ObservationIgnored var onMachines: (@MainActor ([CloudMachine]) -> Void)?

    public init(api: CloudAPI = .production, store: any CloudSessionStore, session: URLSession = .shared) {
        let client = CloudClient(api: api, session: session)
        self.client = client
        self.store = store
        let saved = store.load()
        tokens = saved.map { CloudTokens(client: client, session: $0) }
        state = saved == nil ? .signedOut : .signedIn
    }

    /// An account that never calls the `api`, for the gallery.
    public static func preview(machines: [CloudMachine]?) -> CloudAccount {
        let account = CloudAccount(
            api: CloudAPI(base: URL(string: "http://127.0.0.1:9")!),
            store: MemoryCloudSession(machines.map { _ in CloudSession(refreshToken: "preview", deviceId: "preview", clientId: "preview") }))
        account.machines = machines ?? []
        return account
    }

    /// The id this phone says hello with on a cloud machine.
    public var clientId: String? { tokens?.session.clientId }

    /// The link to open in a browser session for `provider`; `finish` takes the `zoes://auth` it lands on.
    public func begin(_ provider: CloudProvider, deviceName: String) -> URL {
        let pkce = PKCE.make()
        pending = pkce
        state = .signingIn
        failure = nil
        return client.api.signInURL(provider, deviceName: deviceName, challenge: pkce.challenge)
    }

    public func finish(_ callback: URL) async {
        guard let pkce = pending, let code = CloudAPI.code(fromCallback: callback) else { return cancelled() }
        pending = nil
        do {
            let session = try await client.exchange(code: code, verifier: pkce.verifier)
            try store.save(session)
            tokens = CloudTokens(client: client, session: session)
            state = .signedIn
            await refresh()
        } catch {
            failure = "Couldn't sign in. Try again."
            state = .signedOut
        }
    }

    /// The browser session closed without a callback.
    public func cancelled() {
        pending = nil
        if state == .signingIn { state = .signedOut }
    }

    public func refresh() async {
        guard let tokens else { return }
        let client = client
        do {
            let listed = try await tokens.withAPI { try await client.machines(access: $0) }
            failure = nil
            guard listed != machines else { return }
            machines = listed
            onMachines?(listed)
        } catch CloudError.signedOut {
            signedOut()
        } catch {
            failure = "Couldn't reach Zoes Cloud."
        }
    }

    /// Signs this phone out on the `api`, then forgets it here whether or not the `api` answered.
    public func signOut() async {
        if let tokens {
            let client = client
            let device = tokens.session.deviceId
            try? await tokens.withAPI { try await client.revoke(device: device, access: $0) }
        }
        signedOut()
    }

    private func signedOut() {
        try? store.clear()
        tokens = nil
        state = .signedOut
        machines = []
        onMachines?([])
    }

    /// How a connection reaches `machine`: its addresses and key, tokens minted for it, and the list fetched again.
    func direct(_ machine: CloudMachine) -> DaemonConnection.Direct {
        let hostId = machine.hostId
        return DaemonConnection.Direct(
            route: DirectRoute(addresses: machine.addresses, pin: machine.publicKey),
            token: { [weak self] in
                guard let self else { throw CloudError.signedOut }
                return try await self.token(for: hostId)
            },
            refetch: { [weak self] in await self?.refetch(hostId) })
    }

    private func token(for hostId: String) async throws -> AccessToken {
        guard let tokens else { throw CloudError.signedOut }
        do {
            return try await tokens.token(for: hostId)
        } catch CloudError.signedOut {
            signedOut()
            throw CloudError.signedOut
        } catch CloudError.unknownMachine {
            await refresh()
            throw CloudError.unknownMachine
        }
    }

    private func refetch(_ hostId: String) async -> DirectRoute? {
        await refresh()
        return machines.first { $0.hostId == hostId }.map { DirectRoute(addresses: $0.addresses, pin: $0.publicKey) }
    }
}
