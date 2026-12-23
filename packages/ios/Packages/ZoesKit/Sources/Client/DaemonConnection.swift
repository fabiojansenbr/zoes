import Foundation
import Network
import Security
import Wire

/// One WebSocket to one Mac's pocketd. It says hello, correlates replies to requests by id, and redials with backoff
/// until the Mac refuses this phone or `stop()` is called. Runs on its own serial queue, which Network's callbacks share.
public actor DaemonConnection {
    public struct Config: Sendable {
        public var host: String
        public var token: String?
        public var clientId: String
        public var caps: [String]
        public var helloTimeout: Duration
        public var requestTimeout: Duration
        public var backoff: Backoff
        /// How long an online link may stay quiet before it is pinged. pocketd pings every 20 s.
        public var pingAfter: Duration
        /// How long a ping waits for anything to come back before the link counts as lost.
        public var pongTimeout: Duration
        public var direct: Direct?
        /// Dialed before `host` while this phone is on one of its subnets; each `hello.ok` replaces it.
        public var lan: LanRoute?
        /// How long a local-network address gets to answer hello: a few milliseconds when it's there at all.
        public var lanTimeout: Duration
        public var subnets: @Sendable () -> [Subnet]

        public init(
            host: String, token: String?, clientId: String, caps: [String] = Caps.phone, helloTimeout: Duration = .seconds(10),
            requestTimeout: Duration = .seconds(20), backoff: Backoff = Backoff(), pingAfter: Duration = .seconds(25),
            pongTimeout: Duration = .seconds(10), direct: Direct? = nil, lan: LanRoute? = nil, lanTimeout: Duration = .seconds(2),
            subnets: @escaping @Sendable () -> [Subnet] = Subnet.local
        ) {
            self.host = host
            self.token = token
            self.clientId = clientId
            self.caps = caps
            self.helloTimeout = helloTimeout
            self.requestTimeout = requestTimeout
            self.backoff = backoff
            self.pingAfter = pingAfter
            self.pongTimeout = pongTimeout
            self.direct = direct
            self.lan = lan
            self.lanTimeout = lanTimeout
            self.subnets = subnets
        }
    }

    public struct Direct: Sendable {
        public var route: DirectRoute
        /// A token for the machine, reused until its refresh time. `CloudError.signedOut` or `.unknownMachine` ends the link.
        public var token: @Sendable () async throws -> AccessToken
        /// The machine as the `api` lists it now; nil if it's gone.
        public var refetch: @Sendable () async -> DirectRoute?

        public init(
            route: DirectRoute, token: @escaping @Sendable () async throws -> AccessToken, refetch: @escaping @Sendable () async -> DirectRoute?
        ) {
            self.route = route
            self.token = token
            self.refetch = refetch
        }
    }

    public nonisolated let events: AsyncStream<ConnectionEvent>
    public nonisolated let config: Config

    public nonisolated var unownedExecutor: UnownedSerialExecutor { queue.asUnownedSerialExecutor() }

    private enum State {
        case idle
        case connecting
        case online(HelloOk)
        case stopped
    }

    private struct Pending {
        let continuation: CheckedContinuation<ServerMessage, any Error>
        var timeout: Task<Void, Never>
        /// Bytes received since the timer was armed.
        var arriving: NWConnection.PendingDataTransferReport?
        var extended = 0
    }

    /// A request whose timer fires while bytes still arrive gets the timer again this many times.
    private static let maxExtensions = 2

    private let queue = DispatchSerialQueue(label: "dev.mingo.anywhere.connection")
    private let continuation: AsyncStream<ConnectionEvent>.Continuation
    private var state = State.idle
    private var connection: NWConnection?
    /// Bumped on every dial, so callbacks from an older socket are ignored.
    private var generation = 0
    private var backoff: Backoff
    private var retry: Task<Void, Never>?
    private var helloTimer: Task<Void, Never>?
    private var pending: [String: Pending] = [:]
    /// Requests that timed out or were cancelled; their late replies are dropped, not reported.
    private var abandoned: Set<String> = []
    private var lastId = 0
    private let helloId = "hello"
    /// The last error code before hello.ok, which says why the Mac is about to close.
    private var refusal: ErrorCode?
    /// A receive is waiting on the socket, and will report how it closed.
    private var receiving = false
    /// When the socket last brought anything: a frame or a pong.
    private var heard = ContinuousClock.now
    private var watchdog: Task<Void, Never>?
    /// A ping is waiting for the link to answer.
    private var checking = false
    /// Bytes received since the ping went: a reply still arriving holds the pong back, as pocketd writes it whole first.
    private var arriving: NWConnection.PendingDataTransferReport?
    private var path: NWPathMonitor?
    private var interfaces: Set<String>?
    private var route: DirectRoute?
    private var lan: LanRoute?
    private var dialedLan = false
    private var wrongKeyGeneration: Int?
    private var dialedWith: AccessToken?
    private var refresher: Task<Void, Never>?

    public init(config: Config) {
        self.config = config
        backoff = config.backoff
        route = config.direct?.route
        lan = config.lan
        (events, continuation) = AsyncStream.makeStream(of: ConnectionEvent.self, bufferingPolicy: .unbounded)
    }

    public var isOnline: Bool {
        if case .online = state { true } else { false }
    }

    public var hello: HelloOk? {
        if case .online(let ok) = state { ok } else { nil }
    }

    public func start() {
        guard case .idle = state else { return }
        let monitor = NWPathMonitor()
        monitor.pathUpdateHandler = { [weak self] path in
            self?.assumeIsolated { $0.pathChanged(path) }
        }
        monitor.start(queue: queue)
        path = monitor
        dial()
    }

    /// Pings an online link and counts it lost if nothing comes back in time: a socket can die without a close.
    public func verify() {
        guard isOnline, !checking, let connection else { return }
        checking = true
        arriving = connection.startDataTransferReport()
        let generation = generation
        let sent = ContinuousClock.now
        let metadata = NWProtocolWebSocket.Metadata(opcode: .ping)
        metadata.setPongHandler(queue) { [weak self] error in
            guard error == nil else { return }
            self?.assumeIsolated { $0.ponged(generation) }
        }
        let context = NWConnection.ContentContext(identifier: "ping", metadata: [metadata])
        connection.send(content: nil, contentContext: context, isComplete: true, completion: .idempotent)
        Task { [weak self, limit = config.pongTimeout] in
            try? await Task.sleep(for: limit)
            await self?.checked(generation, sent: sent)
        }
    }

    private func ponged(_ generation: Int) {
        guard generation == self.generation else { return }
        heard = .now
    }

    private func checked(_ generation: Int, sent: ContinuousClock.Instant) {
        guard generation == self.generation, let report = arriving else { return }
        arriving = nil
        guard heard < sent else {
            checking = false
            return
        }
        report.collect(queue: queue) { [weak self] report in
            let received = report.pathReports.contains { $0.receivedApplicationByteCount > 0 }
            self?.assumeIsolated { $0.collected(generation, received: received) }
        }
    }

    private func collected(_ generation: Int, received: Bool) {
        guard generation == self.generation else { return }
        checking = false
        if received { heard = .now } else { lost(closeCode: nil) }
    }

    /// Wakes when the link may have been quiet for `pingAfter`, and pings it if it has.
    private func watch(_ generation: Int) {
        watchdog = Task { [weak self, wait = config.pingAfter] in
            var wait = wait
            while !Task.isCancelled {
                try? await Task.sleep(for: wait)
                guard let next = await self?.quietLeft(generation) else { return }
                wait = next
            }
        }
    }

    private func quietLeft(_ generation: Int) -> Duration? {
        guard generation == self.generation, isOnline else { return nil }
        let quiet = ContinuousClock.now - heard
        guard quiet >= config.pingAfter else { return config.pingAfter - quiet }
        verify()
        return config.pingAfter
    }

    /// A new network may have left an online socket half-open, or brought back a Mac that was out of reach.
    private func pathChanged(_ path: NWPath) {
        let now = Set(path.availableInterfaces.map(\.name))
        defer { interfaces = now }
        revive(Revival.onPath(online: isOnline, satisfied: path.status == .satisfied, interfacesChanged: interfaces.map { $0 != now } ?? false))
    }

    /// The app is back in front after `away`: a socket that sat through a long background is presumed dead.
    public func foregrounded(after away: Duration) {
        revive(Revival.onForeground(online: isOnline, away: away))
    }

    private func revive(_ revival: Revival) {
        switch revival {
        case .none: break
        case .verify: verify()
        case .reconnect: reconnectNow()
        case .redial: redialNow()
        }
    }

    private func redialNow() {
        guard isOnline else { return }
        drop(graceful: false)
        failPending(.closed)
        continuation.yield(.closed(.retrying(seconds: 0)))
        backoff.reset()
        dial()
    }

    /// Dials now instead of waiting out the backoff: the app came to the front or the network changed.
    public func reconnectNow() {
        switch state {
        case .stopped, .online: return
        case .connecting where retry == nil: return
        case .idle, .connecting:
            backoff.reset()
            dial()
        }
    }

    /// Closes for good; the stream ends after `.closed(.stopped)`.
    public func stop() {
        guard !isStopped else { return }
        state = .stopped
        drop()
        path?.cancel()
        failPending(.closed)
        continuation.yield(.closed(.stopped))
        continuation.finish()
    }

    /// Sends a request and waits for its reply. A reply of `error` throws `DaemonError.server`.
    /// Interim replies (launch progress) go to `events`; the request waits for the one after them.
    public func request(_ message: ClientMessage, timeout: Duration? = nil) async throws -> ServerMessage {
        guard isOnline else { throw DaemonError.offline }
        let id = nextId()
        try write(ClientFrame(id: id, message))
        let limit = timeout ?? config.requestTimeout
        let arriving = connection?.startDataTransferReport()
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                pending[id] = Pending(continuation: continuation, timeout: timer(id, limit), arriving: arriving)
            }
        } onCancel: {
            Task { await self.abandon(id, .cancelled) }
        }
    }

    private func timer(_ id: String, _ limit: Duration) -> Task<Void, Never> {
        Task { [weak self] in
            try? await Task.sleep(for: limit)
            await self?.expired(id, limit)
        }
    }

    /// A big reply crawling in over a slow link outlasts the timer, so bytes on the socket since it was armed buy another round.
    private func expired(_ id: String, _ limit: Duration) {
        guard var waiting = pending[id] else { return }
        guard waiting.extended < Self.maxExtensions, let report = waiting.arriving else { return abandon(id, .timedOut) }
        waiting.arriving = nil
        pending[id] = waiting
        report.collect(queue: queue) { [weak self] report in
            let received = report.pathReports.contains { $0.receivedApplicationByteCount > 0 }
            self?.assumeIsolated { $0.extend(id, limit, received: received) }
        }
    }

    private func extend(_ id: String, _ limit: Duration, received: Bool) {
        guard var waiting = pending[id] else { return }
        guard received, let connection else { return abandon(id, .timedOut) }
        waiting.extended += 1
        waiting.arriving = connection.startDataTransferReport()
        waiting.timeout = timer(id, limit)
        pending[id] = waiting
    }

    /// Sends without waiting; any reply arrives on `events`. Returns the message's id.
    @discardableResult
    public func send(_ message: ClientMessage) throws -> String {
        guard isOnline else { throw DaemonError.offline }
        let id = nextId()
        try write(ClientFrame(id: id, message))
        return id
    }

    /// Answers a request pocketd sent, under its id; pocketd acks it.
    public func reply(to id: String, _ message: ClientMessage) throws {
        guard isOnline else { throw DaemonError.offline }
        try write(ClientFrame(id: id, message))
    }

    private var isStopped: Bool {
        if case .stopped = state { true } else { false }
    }

    private func nextId() -> String {
        lastId += 1
        return "c\(lastId)"
    }

    private func dial() {
        drop()
        dialedLan = false
        if let direct = config.direct { return dialDirect(direct) }
        if let lan, let address = lan.current(on: config.subnets()), let url = URL(string: "wss://\(address)") {
            dialedLan = true
            let generation = begin(timeout: config.lanTimeout)
            return open(url, pinnedTLS(lan.pin, generation), headers: [], generation)
        }
        guard let url = DaemonEndpoint.url(host: config.host) else {
            continuation.yield(.closed(.updatePhone))
            state = .stopped
            continuation.finish()
            return
        }
        let generation = begin()
        open(url, url.scheme == "wss" ? .tls : .tcp, headers: [], generation)
    }

    private func begin(timeout: Duration? = nil) -> Int {
        generation += 1
        let generation = generation
        state = .connecting
        refusal = nil
        wrongKeyGeneration = nil
        dialedWith = nil
        helloTimer = Task { [weak self, limit = timeout ?? config.helloTimeout] in
            try? await Task.sleep(for: limit)
            await self?.helloTimedOut(generation)
        }
        return generation
    }

    private func open(_ url: URL, _ parameters: NWParameters, headers: [(name: String, value: String)], _ generation: Int) {
        let ws = NWProtocolWebSocket.Options()
        ws.autoReplyPing = true
        ws.maximumMessageSize = 64 << 20
        ws.setAdditionalHeaders(headers)
        parameters.defaultProtocolStack.applicationProtocols.insert(ws, at: 0)
        let connection = NWConnection(to: .url(url), using: parameters)
        self.connection = connection
        connection.stateUpdateHandler = { [weak self] state in
            self?.assumeIsolated { $0.changed(state, generation) }
        }
        connection.start(queue: queue)
    }

    private func dialDirect(_ direct: Direct) {
        let generation = begin()
        guard let route, let address = route.current, let url = URL(string: "wss://\(address)") else { return lost(closeCode: nil) }
        let pin = route.pin
        Task { [weak self] in
            do {
                let token = try await direct.token()
                await self?.openDirect(url, pin: pin, token: token, generation)
            } catch CloudError.signedOut, CloudError.unknownMachine {
                await self?.endIfCurrent(generation)
            } catch {
                await self?.lostIfCurrent(generation)
            }
        }
    }

    private func openDirect(_ url: URL, pin: String, token: AccessToken, _ generation: Int) {
        guard generation == self.generation, case .connecting = state else { return }
        dialedWith = token
        open(url, pinnedTLS(pin, generation), headers: [(name: "Authorization", value: "Bearer \(token.value)")], generation)
    }

    private func pinnedTLS(_ pin: String, _ generation: Int) -> NWParameters {
        let tls = NWProtocolTLS.Options()
        sec_protocol_options_set_min_tls_protocol_version(tls.securityProtocolOptions, .TLSv13)
        sec_protocol_options_set_verify_block(
            tls.securityProtocolOptions,
            { [weak self] _, trust, complete in
                let pinned = Self.pinned(trust, pin)
                if !pinned { self?.assumeIsolated { $0.refusedKey(generation) } }
                complete(pinned)
            }, queue)
        return NWParameters(tls: tls)
    }

    /// The leaf certificate's key is the machine's: its self-signed certificate has no chain to check.
    private nonisolated static func pinned(_ trust: sec_trust_t, _ pin: String) -> Bool {
        let trust = sec_trust_copy_ref(trust).takeRetainedValue()
        guard let leaf = (SecTrustCopyCertificateChain(trust) as? [SecCertificate])?.first else { return false }
        return SPKIPin.matches(certificate: SecCertificateCopyData(leaf) as Data, pin: pin)
    }

    private func refusedKey(_ generation: Int) {
        if generation == self.generation { wrongKeyGeneration = generation }
    }

    private func endIfCurrent(_ generation: Int) {
        guard generation == self.generation else { return }
        finish(.stopped)
    }

    private func lostIfCurrent(_ generation: Int) {
        guard generation == self.generation, case .connecting = state else { return }
        lost(closeCode: nil)
    }

    private func refetchRoute() async {
        guard let fresh = await config.direct?.refetch() else { return }
        route?.refetched(addresses: fresh.addresses, pin: fresh.pin)
    }

    private func keepFresh(_ token: AccessToken) {
        guard let direct = config.direct else { return }
        refresher = Task { [weak self] in
            await Self.renew(token, now: { Date() }, sleep: { try await Task.sleep(for: .seconds($0)) }) { [weak self] in
                let fresh = try await direct.token()
                guard let self else { throw CancellationError() }
                _ = try await self.request(.cloudToken(.init(token: fresh.value)))
                return fresh
            }
        }
    }

    static func renew(
        _ token: AccessToken, retry: TimeInterval = 5, now: @Sendable () -> Date, sleep: @Sendable (TimeInterval) async throws -> Void,
        renew: @Sendable () async throws -> AccessToken
    ) async {
        var current = token
        var wait = current.refreshAt.timeIntervalSince(now()) + 1
        while true {
            do { try await sleep(max(wait, 1)) } catch { return }
            do {
                current = try await renew()
                wait = current.refreshAt.timeIntervalSince(now()) + 1
            } catch {
                guard now().addingTimeInterval(retry) < current.expires else { return }
                wait = retry
            }
        }
    }

    private func changed(_ state: NWConnection.State, _ generation: Int) {
        guard generation == self.generation else { return }
        switch state {
        case .ready:
            let caps = Self.helloCaps(config.caps, direct: config.direct != nil)
            let hello = ClientMessage.Hello(token: config.token, clientId: config.clientId, caps: caps)
            try? write(ClientFrame(id: helloId, .hello(hello)))
            receive(generation)
        case .failed, .cancelled:
            guard receiving else { return lost(closeCode: nil) }
            // The armed receive completes next with the close frame's code, if one came; let it decide.
            queue.asyncAfter(deadline: .now() + 0.1) { [weak self] in
                self?.assumeIsolated { $0.lostUnlessSettled(generation) }
            }
        case .waiting:
            // No route yet (offline, VPN down): count it as a drop so backoff paces the redials.
            lost(closeCode: nil)
        default:
            break
        }
    }

    private func lostUnlessSettled(_ generation: Int) {
        guard generation == self.generation else { return }
        lost(closeCode: nil)
    }

    private func receive(_ generation: Int) {
        receiving = true
        connection?.receiveMessage { [weak self] content, context, _, error in
            self?.assumeIsolated { $0.received(content, context, error, generation) }
        }
    }

    private func received(_ content: Data?, _ context: NWConnection.ContentContext?, _ error: NWError?, _ generation: Int) {
        guard generation == self.generation else { return }
        receiving = false
        heard = .now
        let metadata = context?.protocolMetadata(definition: NWProtocolWebSocket.definition) as? NWProtocolWebSocket.Metadata
        if error != nil, metadata?.opcode != .close {
            lost(closeCode: nil)
            return
        }
        switch metadata?.opcode {
        case .text?:
            if let content { text(content) }
        case .binary?:
            if let content, let frame = try? TerminalFrame(parsing: content) {
                continuation.yield(.terminal(frame))
            }
        case .close?:
            let reason = content.flatMap { String(data: $0, encoding: .utf8) }.flatMap { $0.isEmpty ? nil : ErrorCode(rawValue: $0) }
            if refusal == nil { refusal = reason }
            lost(closeCode: metadata.map { Self.code($0.closeCode) })
            return
        default:
            break
        }
        guard generation == self.generation, connection != nil else { return }
        receive(generation)
    }

    private func text(_ data: Data) {
        guard let frame = try? ServerFrame.decode(data) else {
            if !isOnline { finish(.updateMac) }
            return
        }
        guard isOnline else { return preHello(frame) }
        if let id = frame.id {
            if let waiting = pending[id], !frame.message.isInterim {
                pending[id] = nil
                waiting.timeout.cancel()
                if case .error(let error) = frame.message {
                    waiting.continuation.resume(throwing: DaemonError.server(error))
                } else {
                    waiting.continuation.resume(returning: frame.message)
                }
                return
            }
            if abandoned.contains(id) {
                if !frame.message.isInterim { abandoned.remove(id) }
                return
            }
            if case .error(var refused) = frame.message {
                refused.replyTo = id
                continuation.yield(.message(.error(refused)))
                return
            }
            if case .browserRequest(let request) = frame.message {
                continuation.yield(.browser(id: id, request))
                return
            }
        }
        continuation.yield(.message(frame.message))
    }

    /// Before hello.ok, only the hello's answer counts: a refusal, or an old Mac that can't read the hello.
    private func preHello(_ frame: ServerFrame) {
        switch frame.message {
        case .helloOk(let ok):
            if ok.serverTooOld { return finish(.updateMac) }
            helloTimer?.cancel()
            state = .online(ok)
            backoff.reset()
            heard = .now
            watch(generation)
            route?.connected()
            lan = LanRoute(addresses: ok.lan, pin: ok.pin)
            if let dialedWith { keepFresh(dialedWith) }
            continuation.yield(.connected(ok))
        case .error(let error):
            if let code = error.code {
                refusal = code
                if let end = CloseOutcome.final(closeCode: nil, errorCode: code, direct: config.direct != nil) { finish(end) }
            } else if error.message == malformedMessage {
                finish(.updateMac)
            }
        default:
            break
        }
    }

    private func helloTimedOut(_ generation: Int) {
        guard generation == self.generation, case .connecting = state else { return }
        lost(closeCode: nil)
    }

    static func helloCaps(_ caps: [String], direct: Bool) -> [String] {
        direct ? caps.filter { $0 != Caps.push } + [Caps.cloud] : caps
    }

    private func lost(closeCode: Int?) {
        guard !isStopped else { return }
        if let end = CloseOutcome.final(closeCode: closeCode, errorCode: refusal, direct: config.direct != nil) { return finish(end) }
        var step = DirectRoute.Step.backoff
        if !isOnline, var route {
            step = route.failed(wrongKeyGeneration == generation ? .wrongKey : .dropped)
            self.route = route
        }
        if !isOnline, dialedLan {
            lan?.failed()
            step = .next
        } else {
            lan?.restart()
        }
        drop(graceful: false)
        failPending(.closed)
        state = .idle
        let delay = step == .backoff || step == .backoffAndRefetch ? backoff.next() : 0
        let refetch = step == .refetch || step == .backoffAndRefetch
        continuation.yield(.closed(.retrying(seconds: delay)))
        state = .connecting
        retry = Task { [weak self] in
            try? await Task.sleep(for: .seconds(delay))
            guard !Task.isCancelled else { return }
            if refetch { await self?.refetchRoute() }
            guard !Task.isCancelled else { return }
            await self?.redial()
        }
    }

    private func redial() {
        guard case .connecting = state else { return }
        retry = nil
        dial()
    }

    /// The Mac refused this phone for good: no more redials.
    private func finish(_ outcome: CloseOutcome) {
        guard !isStopped else { return }
        state = .stopped
        drop()
        path?.cancel()
        failPending(.closed)
        continuation.yield(.closed(outcome))
        continuation.finish()
    }

    /// `graceful: false` skips the close frame: its send may never complete on a half-open socket.
    private func drop(graceful: Bool = true) {
        retry?.cancel()
        retry = nil
        helloTimer?.cancel()
        helloTimer = nil
        watchdog?.cancel()
        watchdog = nil
        refresher?.cancel()
        refresher = nil
        checking = false
        arriving = nil
        generation += 1
        receiving = false
        guard let connection else { return }
        self.connection = nil
        connection.stateUpdateHandler = nil
        guard graceful else { return connection.cancel() }
        let metadata = NWProtocolWebSocket.Metadata(opcode: .close)
        metadata.closeCode = .protocolCode(.normalClosure)
        let context = NWConnection.ContentContext(identifier: "close", metadata: [metadata])
        connection.send(content: nil, contentContext: context, isComplete: true, completion: .contentProcessed { _ in connection.cancel() })
    }

    private func failPending(_ error: DaemonError) {
        let waiting = pending
        pending = [:]
        abandoned = []
        for (_, p) in waiting {
            p.timeout.cancel()
            p.continuation.resume(throwing: error)
        }
    }

    private func abandon(_ id: String, _ error: DaemonError) {
        guard let p = pending.removeValue(forKey: id) else { return }
        p.timeout.cancel()
        abandoned.insert(id)
        p.continuation.resume(throwing: error)
        if error == .timedOut { verify() }
    }

    private func write(_ frame: ClientFrame) throws {
        guard let connection else { throw DaemonError.offline }
        let data: Data
        do { data = try frame.encoded() } catch { throw DaemonError.encoding("\(error)") }
        let metadata = NWProtocolWebSocket.Metadata(opcode: .text)
        let context = NWConnection.ContentContext(identifier: "text", metadata: [metadata])
        connection.send(content: data, contentContext: context, isComplete: true, completion: .idempotent)
    }

    private static func code(_ code: NWProtocolWebSocket.CloseCode) -> Int {
        switch code {
        case .protocolCode(let c): Int(c.rawValue)
        case .applicationCode(let c): Int(c)
        case .privateCode(let c): Int(c)
        @unknown default: 0
        }
    }
}
