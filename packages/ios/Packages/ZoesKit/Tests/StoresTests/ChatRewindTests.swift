import ChatModel
import Client
import Fixtures
import Foundation
import Loopback
import Testing
import Wire
@testable import Stores

private func agent() -> AgentSummary {
    AgentSummary(id: "a1", terminalId: "t-a1", title: "a1", cwd: "/w", provider: "claude", status: .idle, attached: true,
                 epoch: 1, maxSeq: 0, createdAt: 0, updatedAt: 0, chatOnly: true)
}

private func turn(_ seq: Int, files: Int = 1) -> CheckpointTurn {
    CheckpointTurn(itemSeq: seq, top: "/w", start: "s\(seq)", end: "e\(seq)", files: files, added: 3, removed: 1)
}

private func page() -> ServerMessage {
    let items = [
        TimelineItem(id: "i4", seq: 4, ts: 4000, body: .user(text: "Port the lanes")),
        TimelineItem(id: "i5", seq: 5, ts: 5000, body: .assistant(text: "Done")),
        TimelineItem(id: "i9", seq: 9, ts: 9000, body: .user(text: "Now add tests")),
    ]
    return .agentTimeline(.init(agentId: "a1", epoch: 1, items: items, hasOlder: false, maxSeq: 9))
}

private func preview(files: Bool = true) -> RewindPreview {
    RewindPreview(agentId: "a1", itemSeq: 9, paths: ["a.go"], files: files, reason: files ? nil : "The branch changed")
}

@MainActor
private func chat(hello: HelloOk = Sample.hello) -> ChatStore {
    let c = ChatStore(agentId: "a1")
    c.seed(agent(), requests: [], hello: hello)
    return c
}

@MainActor
private func chat(on server: TestServer) async throws -> (ChatStore, DaemonConnection) {
    let connection = DaemonConnection(config: .init(host: server.host, token: "t", clientId: "c"))
    await connection.start()
    for _ in 0..<200 where await !connection.isOnline { try await Task.sleep(for: .milliseconds(5)) }
    let c = ChatStore(agentId: "a1", connection: connection)
    c.seed(agent(), requests: [], hello: Sample.hello)
    return (c, connection)
}

@MainActor
private func until(_ done: () -> Bool) async throws {
    for _ in 0..<400 where !done() { try await Task.sleep(for: .milliseconds(5)) }
}

private func asked(_ server: TestServer) -> [ClientMessage] {
    server.received.map(\.message).filter { $0.type.hasPrefix("checkpoint.") }
}

@Suite("Chat rewind")
@MainActor
struct ChatRewindTests {
    @Test("a chat keeps its own turns from the list and each update, and leaves another chat's alone")
    func turns() {
        let c = chat()
        #expect(c.apply(.checkpointList(.init(agentId: "a1", turns: [turn(9), turn(4)]))))
        #expect(c.apply(.checkpointUpdate(.init(agentId: "a1", turn: turn(12)))))
        #expect(!c.apply(.checkpointUpdate(.init(agentId: "a2", turn: turn(20)))))
        #expect(c.checkpoints.turns.map(\.itemSeq) == [4, 9, 12])
    }

    @Test("a rewind drops the turns from its prompt on and puts the prompt under what's typed")
    func rewoundRestores() {
        let c = chat()
        _ = c.apply(.checkpointList(.init(agentId: "a1", turns: [turn(4), turn(9), turn(12)])))
        c.draft.text = "half a thought"
        c.rewound(CheckpointRewound(agentId: "a1", prompt: "Now add tests"), at: 9)
        #expect(c.checkpoints.turns.map(\.itemSeq) == [4])
        #expect(c.draft.text == "half a thought\n\nNow add tests")
        c.draft = .init()
        c.rewound(CheckpointRewound(agentId: "a1", prompt: "Port the lanes"), at: 4)
        #expect(c.draft.text == "Port the lanes")
        #expect(c.checkpoints.turns.isEmpty)
    }

    @Test("a prompt offers Edit from here only from a pocketd that keeps checkpoints, to a phone that may drive")
    func rewinds() {
        #expect(chat().rewinds)
        var old = Sample.hello
        old.caps = old.caps?.filter { $0 != Caps.checkpoint }
        #expect(!chat(hello: old).rewinds)
        var watching = Sample.hello
        watching.scopes = [.observe]
        #expect(!chat(hello: watching).rewinds)
    }

    @Test("the turns are asked for once a connection while the chat is on screen")
    func asksOnce() async throws {
        let server = try await TestServer { peer, frame in
            switch frame.message {
            case .hello: peer.send(ServerFrame(id: frame.id, .helloOk(Sample.hello)))
            case .agentTimeline: peer.send(ServerFrame(id: frame.id, page()))
            case .checkpointList: peer.send(ServerFrame(id: frame.id, .checkpointList(.init(agentId: "a1", turns: [turn(4)]))))
            default: break
            }
        }
        defer { server.stop() }
        let (c, connection) = try await chat(on: server)
        defer { Task { await connection.stop() } }
        c.appear()
        try await until { !c.checkpoints.turns.isEmpty }
        c.disappear()
        c.appear()
        try await until { server.received.filter { $0.message.type == "agent.timeline" }.count == 2 }
        #expect(asked(server).count == 1)
        c.connected(Sample.hello)
        try await until { asked(server).count == 2 }
        #expect(asked(server) == [.checkpointList(.init(agentId: "a1")), .checkpointList(.init(agentId: "a1"))])
    }

    @Test("turns that don't load say so, and load on a retry")
    func retriesTurns() async throws {
        let server = try await TestServer { peer, frame in
            switch frame.message {
            case .hello: peer.send(ServerFrame(id: frame.id, .helloOk(Sample.hello)))
            case .agentTimeline: peer.send(ServerFrame(id: frame.id, page()))
            case .checkpointList: peer.send(ServerFrame(id: frame.id, .error(.init(message: "no", code: "internal"))))
            default: break
            }
        }
        defer { server.stop() }
        let (c, connection) = try await chat(on: server)
        defer { Task { await connection.stop() } }
        #expect(c.checkpointLoad == .loading)
        c.appear()
        try await until { c.checkpointLoad == .failed }
        #expect(c.checkpointLoad == .failed)
        c.loadCheckpoints()
        #expect(c.checkpointLoad == .loading)
        try await until { asked(server).count == 2 }
        _ = c.apply(.checkpointList(.init(agentId: "a1", turns: [turn(4)])))
        #expect(c.checkpointLoad == .done)
    }

    @Test("Edit from here asks what a rewind would do, and the confirmed rewind brings the prompt back to the composer")
    func editFromHere() async throws {
        let server = try await TestServer { peer, frame in
            switch frame.message {
            case .hello: peer.send(ServerFrame(id: frame.id, .helloOk(Sample.hello)))
            case .agentTimeline: peer.send(ServerFrame(id: frame.id, page()))
            case .checkpointList: peer.send(ServerFrame(id: frame.id, .checkpointList(.init(agentId: "a1", turns: [turn(4), turn(9)]))))
            case .checkpointPreview: peer.send(ServerFrame(id: frame.id, .checkpointPreview(preview())))
            case .checkpointRewind:
                peer.send(ServerFrame(id: frame.id, .checkpointRewind(.init(agentId: "a1", prompt: "Now add tests", restored: ["a.go"]))))
            default: break
            }
        }
        defer { server.stop() }
        let (c, connection) = try await chat(on: server)
        defer { Task { await connection.stop() } }
        c.appear()
        try await until { c.checkpoints.turns.count == 2 }
        c.editFrom(9)
        try await until { c.rewinding != nil }
        #expect(c.rewinding == preview())
        c.draft.text = "first"
        c.rewind(preview(), files: true)
        #expect(c.rewinding == nil)
        try await until { c.draft.text != "first" }
        #expect(c.draft.text == "first\n\nNow add tests")
        #expect(c.checkpoints.turns.map(\.itemSeq) == [4])
        #expect(Array(asked(server).dropFirst()) == [
            .checkpointPreview(.init(agentId: "a1", itemSeq: 9)), .checkpointRewind(.init(agentId: "a1", itemSeq: 9, files: true)),
        ])
    }

    @Test("a refused preview or rewind says why under the composer and leaves the chat as it was")
    func refused() async throws {
        let server = try await TestServer { peer, frame in
            switch frame.message {
            case .hello: peer.send(ServerFrame(id: frame.id, .helloOk(Sample.hello)))
            case .agentTimeline: peer.send(ServerFrame(id: frame.id, page()))
            case .checkpointList: peer.send(ServerFrame(id: frame.id, .checkpointList(.init(agentId: "a1", turns: [turn(4), turn(9)]))))
            case .checkpointPreview: peer.send(ServerFrame(id: frame.id, .error(ServerError(message: "No turn starts at that message"))))
            case .checkpointRewind: peer.send(ServerFrame(id: frame.id, .error(ServerError(message: "The session is starting"))))
            default: break
            }
        }
        defer { server.stop() }
        let (c, connection) = try await chat(on: server)
        defer { Task { await connection.stop() } }
        c.appear()
        try await until { c.checkpoints.turns.count == 2 }
        c.editFrom(9)
        try await until { c.notice != nil }
        #expect(c.notice == "No turn starts at that message")
        #expect(c.rewinding == nil)
        c.rewind(preview(files: false), files: false)
        try await until { c.notice == "The session is starting" }
        #expect(c.notice == "The session is starting")
        #expect(c.checkpoints.turns.count == 2)
        #expect(c.draft.isEmpty)
    }

    @Test("Edit from here asks nothing for a prompt without a kept turn")
    func noTurn() {
        let c = chat()
        _ = c.apply(.checkpointList(.init(agentId: "a1", turns: [turn(4)])))
        c.editFrom(9)
        #expect(c.rewinding == nil)
        #expect(c.notice == nil)
    }
}
