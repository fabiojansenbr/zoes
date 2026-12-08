import Foundation
import Testing
@testable import Wire

private func golden(_ side: String, _ name: String) throws -> Data { try Golden.data(side, name) }

@Suite("Checkpoint messages")
struct CheckpointTests {
    @Test("a chat's turns decode with their counts, a running one without its end")
    func list() throws {
        guard case .checkpointList(let list) = try ServerFrame.decode(golden("server", "checkpoint_list.json")).message else {
            return #expect(Bool(false), "a checkpoint.list")
        }
        #expect(list.agentId == "a1")
        #expect(list.turns.map(\.itemSeq) == [4, 9])
        #expect(list.turns[0] == CheckpointTurn(itemSeq: 4, top: "/w", start: "4b825dc6", end: "9f1c2e0a", files: 3, added: 120, removed: 34, at: 1))
        #expect(list.turns[1].status == .partial && list.turns[1].end.isEmpty)
        guard case .checkpointList(let empty) = try ServerFrame.decode(golden("server", "checkpoint_list_empty.json")).message else {
            return #expect(Bool(false), "an empty checkpoint.list")
        }
        #expect(empty.turns.isEmpty)
    }

    @Test("a turn's update is a push, without an id")
    func update() throws {
        let frame = try ServerFrame.decode(golden("server", "checkpoint_update.json"))
        #expect(frame.id == nil)
        guard case .checkpointUpdate(let update) = frame.message else { return #expect(Bool(false), "a checkpoint.update") }
        #expect(update.agentId == "a1")
        #expect(update.turn.itemSeq == 9 && update.turn.end == "1a2b3c4d" && update.turn.added == 2)
    }

    @Test("a preview says what goes back and what it warns of, and why files can't when they can't")
    func preview() throws {
        guard case .checkpointPreview(let p) = try ServerFrame.decode(golden("server", "checkpoint_preview.json")).message else {
            return #expect(Bool(false), "a checkpoint.preview")
        }
        #expect(p == RewindPreview(agentId: "a1", itemSeq: 9, paths: ["a.go", "b.go"], edited: ["a.go"], skipped: ["build/out.bin"], commits: 2))
        guard case .checkpointPreview(let branch) = try ServerFrame.decode(golden("server", "checkpoint_preview_branch.json")).message else {
            return #expect(Bool(false), "a checkpoint.preview")
        }
        #expect(!branch.files)
        #expect(branch.reason == "The branch changed from main to fix since this message")
    }

    @Test("a rewind's answer carries the prompt it took back and the files it put back")
    func rewound() throws {
        let frame = try ServerFrame.decode(golden("server", "checkpoint_rewind.json"))
        #expect(frame.id == "c5")
        guard case .checkpointRewind(let r) = frame.message else { return #expect(Bool(false), "a checkpoint.rewind") }
        #expect(r == CheckpointRewound(agentId: "a1", prompt: "Now add tests", restored: ["a.go"], removed: ["b.go"]))
    }

    @Test("the phone asks for turns, previews and rewinds as pocketd's goldens read")
    func asks() throws {
        let sent: [(ClientFrame, String)] = [
            (ClientFrame(id: "c1", .checkpointList(.init(agentId: "a1"))), "checkpoint_list.json"),
            (ClientFrame(id: "c3", .checkpointPreview(.init(agentId: "a1", itemSeq: 9))), "checkpoint_preview.json"),
            (ClientFrame(id: "c5", .checkpointRewind(.init(agentId: "a1", itemSeq: 9, files: true))), "checkpoint_rewind.json"),
            (ClientFrame(id: "c6", .checkpointRewind(.init(agentId: "a1", itemSeq: 9))), "checkpoint_rewind_chat.json"),
        ]
        for (frame, name) in sent {
            #expect(try Golden.json(frame.encoded()) == Golden.json(golden("client", name)), "\(name)")
        }
    }

    @Test("the phone offers checkpoints in its hello")
    func cap() {
        #expect(Caps.phone.contains("checkpoint.v1"))
    }
}
