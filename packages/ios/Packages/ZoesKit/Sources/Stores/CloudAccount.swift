import Client
import Foundation
import Observation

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
    public private(set) var awaitingList: Bool
    public private(set) var failure: String?
    public private(set) var signingOut = false

    @ObservationIgnored public let client: CloudClient
    @ObservationIgnored private let store: any CloudSessionStore
    @ObservationIgnored private var tokens: CloudTokens?
    @ObservationIgnored private var pending: PKCE?
    @ObservationIgnored private var refreshes = 0
    @ObservationIgnored var onMachines: (@MainActor ([CloudMachine]) -> Void)?

    public init(api: CloudAPI = .production, store: any CloudSessionStore, session: URLSession = .shared) {
        let client = CloudClient(api: api, session: session)
        self.client = client
        self.store = store
        let saved = store.load()
        tokens = saved.map { CloudTokens(client: client, session: $0) }
        state = saved == nil ? .signedOut : .signedIn
        awaitingList = saved != nil
    }

    public static func preview(machines: [CloudMachine]?) -> CloudAccount {
        let account = CloudAccount(
            api: CloudAPI(base: URL(string: "http://127.0.0.1:9")!),
            store: MemoryCloudSession(machines.map { _ in CloudSession(refreshToken: "preview", deviceId: "preview", clientId: "preview") }))
        account.machines = machines ?? []
        account.awaitingList = false
        return account
    }

    public var clientId: String? { tokens?.session.clientId }

    public func begin(_ provider: CloudProvider, deviceName: String) -> URL {
        let pkce = PKCE.make()
        pending = pkce
        state = .signingIn
        failure = nil
        return client.api.signInURL(provider, deviceName: deviceName, challenge: pkce.challenge)
    }

    public func finish(_ callback: URL) async {
        guard let pkce = pending, let code = CloudAPI.code(fromCallback: callback) else { return cancelled() }
        let session = try? await client.exchange(code: code, verifier: pkce.verifier)
        guard pending?.verifier == pkce.verifier else { return }
        pending = nil
        guard let session, (try? store.save(session)) != nil else {
            failure = "Couldn't sign in. Try again."
            state = .signedOut
            return
        }
        tokens = CloudTokens(client: client, session: session)
        state = .signedIn
        await refresh()
    }

    public func cancelled() {
        pending = nil
        if state == .signingIn { state = .signedOut }
    }

    public func refresh() async {
        guard let tokens else { return }
        refreshes += 1
        let generation = refreshes
        var newest: Bool { tokens === self.tokens && generation == refreshes }
        defer { if newest { awaitingList = false } }
        let client = client
        do {
            let listed = try await tokens.withAPI { try await client.machines(access: $0) }
            guard newest else { return }
            failure = nil
            guard listed != machines else { return }
            machines = listed
            onMachines?(listed)
        } catch CloudError.signedOut {
            if tokens === self.tokens { signedOut() }
        } catch {
            if newest { failure = "Couldn't reach Zoes Cloud." }
        }
    }

    /// Signs this phone out on the `api`, then forgets it here whether or not the `api` answered. Until the Keychain
    /// lets go of the token, it stays signed in with a failure.
    public func signOut() async {
        guard let tokens, !signingOut else { return }
        signingOut = true
        defer { signingOut = false }
        let client = client
        let device = tokens.session.deviceId
        try? await tokens.withAPI { try await client.revoke(device: device, access: $0) }
        guard tokens === self.tokens else { return }
        signedOut()
    }

    private func signedOut() {
        awaitingList = false
        do { try store.clear() } catch { return failure = "Couldn't sign out. Try again." }
        tokens = nil
        state = .signedOut
        machines = []
        onMachines?([])
    }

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
            if tokens === self.tokens { signedOut() }
            throw CloudError.signedOut
        } catch CloudError.unknownMachine {
            if tokens === self.tokens { await refresh() }
            throw CloudError.unknownMachine
        }
    }

    private func refetch(_ hostId: String) async -> DirectRoute? {
        await refresh()
        return machines.first { $0.hostId == hostId }.map { DirectRoute(addresses: $0.addresses, pin: $0.publicKey) }
    }
}
