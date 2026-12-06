import ChatModel
import Client
import Fixtures
import Foundation
import Loopback
import Testing
import Wire
@testable import Stores

// A measurement, run with `SLOWLINK=1 swift test --filter SlowLinkMeasure`: opens a chat over a loopback socket whose
// replies arrive after a 150 ms one-way delay at a capped bandwidth, and prints how long until rows show.
private let history: [TimelineItem] = {
    var page = Sample.chatPerf(items: 2000)
    for i in page.indices {
        guard case .tool(var call) = page[i].body else { continue }
        call.output = String((0..<2048 / 48 + 1).map { "   Compiling crate-\(i)-\($0) v0.1.0 (/dev/zoes)\n" }.joined().prefix(2048))
        page[i].body = .tool(call)
    }
    return page
}()

private func reply(limit: Int?, before: Int?) -> AgentTimeline {
    let upTo = before.map { $0 - 1 } ?? history.count
    let slice = Array(history.filter { $0.seq <= upTo }.suffix(limit ?? 200))
    return .init(agentId: "a1", epoch: 1, items: slice, hasOlder: (slice.first?.seq ?? 1) > 1, maxSeq: history.count)
}

private final class Log: @unchecked Sendable {
    let lock = NSLock()
    var limits: [Int] = []
    var bytes: [Int] = []
}

@Suite("Slow link measure", .serialized, .enabled(if: ProcessInfo.processInfo.environment["SLOWLINK"] != nil))
@MainActor
struct SlowLinkMeasure {
    @Test(arguments: [1_000_000, 256_000, 128_000])
    func open(bps: Int) async throws {
        let log = Log()
        let server = try await TestServer { peer, frame in
            switch frame.message {
            case .hello: peer.send(ServerFrame(id: frame.id, .helloOk(Sample.hello)))
            case .agentTimeline(let t):
                let f = ServerFrame(id: frame.id, .agentTimeline(reply(limit: t.limit, before: t.beforeSeq)))
                let size = (try? f.encoded().count) ?? 0
                log.lock.withLock { log.limits.append(t.limit ?? -1); log.bytes.append(size) }
                let ms = max(1, size * 8 * 1000 / bps)
                DispatchQueue.global().asyncAfter(deadline: .now() + 0.15) {
                    peer.sendSlowly(f, pieces: max(1, ms / 50), over: .milliseconds(ms))
                }
            default: break
            }
        }
        defer { server.stop() }
        let connection = DaemonConnection(config: .init(host: server.host, token: "t", clientId: "c"))
        await connection.start()
        defer { Task { await connection.stop() } }
        for _ in 0..<200 where await !connection.isOnline { try await Task.sleep(for: .milliseconds(5)) }
        let c = ChatStore(agentId: "a1", connection: connection)
        c.seed(AgentSummary(id: "a1", terminalId: "t", title: "a1", cwd: "/w", provider: "claude", status: .idle, attached: true,
                            epoch: 1, maxSeq: history.count, createdAt: 0, updatedAt: 0), requests: [], hello: Sample.hello)
        let start = ContinuousClock.now
        c.appear()
        defer { c.disappear() }
        var shown: Duration?
        while ContinuousClock.now - start < .seconds(45) {
            if !c.session.ids.isEmpty { shown = ContinuousClock.now - start; break }
            try await Task.sleep(for: .milliseconds(10))
        }
        let first = log.lock.withLock { (log.limits.first ?? 0, log.bytes.first ?? 0) }
        let ms = shown.map { Int($0.components.seconds * 1000 + $0.components.attoseconds / 1_000_000_000_000_000) }
        print("SLOWLINK|\(bps / 1000) kbps|first page limit \(first.0), \(first.1 / 1024) KB|rows shown after \(ms.map { "\($0) ms" } ?? "never (45 s)")")
    }

    @Test func reopen() async throws {
        let bps = 256_000
        let server = try await TestServer { peer, frame in
            switch frame.message {
            case .hello: peer.send(ServerFrame(id: frame.id, .helloOk(Sample.hello)))
            case .agentTimeline(let t):
                let f = ServerFrame(id: frame.id, .agentTimeline(reply(limit: t.limit, before: t.beforeSeq)))
                let size = (try? f.encoded().count) ?? 0
                let ms = max(1, size * 8 * 1000 / bps)
                DispatchQueue.global().asyncAfter(deadline: .now() + 0.15) {
                    peer.sendSlowly(f, pieces: max(1, ms / 50), over: .milliseconds(ms))
                }
            default: break
            }
        }
        defer { server.stop() }
        let connection = DaemonConnection(config: .init(host: server.host, token: "t", clientId: "c"))
        let host = HostModel(credentials: Credentials(host: server.host, deviceToken: "t", deviceId: "d", macName: "Mac", clientId: "c"),
                             connection: connection)
        host.start()
        defer { host.stop() }
        for _ in 0..<400 where host.hello == nil { try await Task.sleep(for: .milliseconds(5)) }
        func rows(_ c: ChatStore, within: Duration) async throws -> Int? {
            let start = ContinuousClock.now
            while ContinuousClock.now - start < within {
                if !c.session.ids.isEmpty {
                    let d = ContinuousClock.now - start
                    return Int(d.components.seconds * 1000 + d.components.attoseconds / 1_000_000_000_000_000)
                }
                try await Task.sleep(for: .milliseconds(5))
            }
            return nil
        }
        let first = host.chat("a1")
        first.appear()
        let cold = try await rows(first, within: .seconds(45))
        try await Task.sleep(for: .seconds(1))
        first.disappear()
        host.keepChats([])
        let again = host.chat("a1")
        again.appear()
        let warm = try await rows(again, within: .seconds(45))
        again.disappear()
        print("SLOWLINK|reopen at 256 kbps|first open \(cold.map { "\($0) ms" } ?? "never")|reopen \(warm.map { "\($0) ms" } ?? "never")|same store \(first === again)")
    }
}
