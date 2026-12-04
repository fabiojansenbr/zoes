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
    public private(set) var relay = RelayUsage(used: 0)
    public private(set) var profile: CloudProfile?
    /// The machine whose route is being changed on the `api`.
    public private(set) var choosing: String?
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

    public static func preview(machines: [CloudMachine]?, profile: CloudProfile? = nil) -> CloudAccount {
        let account = CloudAccount(
            api: CloudAPI(base: URL(string: "http://127.0.0.1:9")!),
            store: MemoryCloudSession(machines.map { _ in CloudSession(refreshToken: "preview", deviceId: "preview", clientId: "preview") }))
        account.machines = machines ?? []
        account.relay = RelayUsage(used: account.machines.count { $0.route == .relay })
        account.profile = profile
        account.awaitingList = false
        return account
    }

    /// The scheme this build registered, which the sign-in page ends at.
    public var callbackScheme: String { client.api.callbackScheme }

    public var clientId: String? { tokens?.session.clientId }

    public func begin(_ provider: CloudProvider, deviceName: String) -> URL {
        let pkce = PKCE.make()
        pending = pkce
        state = .signingIn
        failure = nil
        return client.api.signInURL(provider, deviceName: deviceName, challenge: pkce.challenge)
    }

    /// Signs in through `authenticate`, which opens the sign-in page and returns the callback it ends at; a page the user
    /// closes leaves this signed out.
    public func signIn(_ provider: CloudProvider, deviceName: String, authenticate: (URL) async throws -> URL) async {
        let url = begin(provider, deviceName: deviceName)
        do { await finish(try await authenticate(url)) } catch { cancelled() }
    }

    public func finish(_ callback: URL) async {
        guard let pkce = pending, let code = client.api.code(fromCallback: callback) else { return cancelled() }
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
            let who = try? await tokens.withAPI { try await client.profile(access: $0) }
            guard newest else { return }
            failure = nil
            if let who { profile = who }
            apply(listed)
        } catch CloudError.signedOut {
            if tokens === self.tokens { signedOut() }
        } catch {
            if newest { failure = "Couldn't reach Zoes Cloud." }
        }
    }

    private func apply(_ list: CloudMachines) {
        relay = list.relay
        guard list.machines != machines else { return }
        machines = list.machines
        onMachines?(list.machines)
    }

    public enum RouteResult: Hashable, Sendable {
        case done
        /// Both relay slots are held; the prompt says which, and why the user is asked.
        case full(RelayFullPrompt)
        case failed
    }

    /// Sets how the account reaches `machine`, on every device. `relay` with `from` moves that machine's slot here. Asking
    /// for a slot the account hasn't got free, or the `api` finding none, answers `.full` for the user to choose.
    public func choose(_ route: CloudRoute, for machine: CloudMachine, from: String? = nil) async -> RouteResult {
        guard let tokens, choosing == nil else { return .failed }
        let held = relayHolders
        if route == .relay, from == nil, machine.route != .relay, relay.isFull {
            return .full(RelayFullPrompt(machine: machine, known: held.map(\.hostId), holders: held))
        }
        choosing = machine.hostId
        defer { choosing = nil }
        let client = client
        do {
            let list = try await tokens.withAPI { try await client.route(route, for: machine.hostId, from: from, access: $0) }
            guard tokens === self.tokens else { return .failed }
            refreshes += 1
            awaitingList = false
            failure = nil
            apply(list)
            return .done
        } catch CloudError.relayFull(let ids) {
            await refresh()
            let holders = ids.compactMap { id in machines.first { $0.hostId == id } }
            return .full(RelayFullPrompt(machine: machine, known: held.map(\.hostId), holders: holders))
        } catch CloudError.signedOut {
            if tokens === self.tokens { signedOut() }
            return .failed
        } catch {
            failure = "Couldn't change how it's reached."
            return .failed
        }
    }

    public var relayHolders: [CloudMachine] { machines.filter { $0.route == .relay } }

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
        relay = RelayUsage(used: 0)
        profile = nil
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
