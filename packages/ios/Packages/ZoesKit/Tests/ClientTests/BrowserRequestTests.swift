import Foundation
import Loopback
import Testing
import Wire
@testable import Client

@Suite("Browser requests on the connection")
struct BrowserRequestTests {
    @Test("a browser request arrives with its id, and the reply goes back under that id")
    func carriesTheId() async throws {
        let request = BrowserRequest(agentId: "a1", tool: "browser_snapshot", deadline: 1)
        let server = try await TestServer { peer, frame in
            guard case .hello = frame.message else { return }
            peer.send(ServerFrame(id: frame.id, .helloOk(helloOk)))
            peer.send(ServerFrame(id: "QZ7", .browserRequest(request)))
        }
        defer { server.stop() }
        let connection = DaemonConnection(config: .init(host: server.host, token: "t", clientId: "c"))
        await connection.start()
        defer { Task { await connection.stop() } }
        var got: (String, BrowserRequest)?
        for await event in connection.events {
            if case .browser(let id, let request) = event {
                got = (id, request)
                break
            }
        }
        #expect(got?.0 == "QZ7" && got?.1 == request)
        try await connection.reply(to: "QZ7", .browserResult(.init(.error("nope"))))
        let replies = { server.received.filter { if case .browserResult = $0.message { true } else { false } } }
        for _ in 0..<200 where replies().isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        #expect(replies().map(\.id) == ["QZ7"])
    }
}
