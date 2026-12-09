import Testing
import Wire
@testable import ChatModel

private func turn(_ seq: Int, files: Int = 1, end: String? = nil) -> CheckpointTurn {
    CheckpointTurn(itemSeq: seq, top: "/w", start: "s\(seq)", end: end ?? "e\(seq)", files: files, added: 2, removed: 1)
}

@Suite("Checkpoints")
struct CheckpointsTests {
    @Test("a list and its updates keep the turns in order, and a rewind drops those from its prompt on")
    func bookkeeping() {
        var c = Checkpoints([turn(9), turn(4)])
        c.update(turn(12))
        c.update(turn(9, files: 3))
        c.update(turn(6))
        #expect(c.turns.map(\.itemSeq) == [4, 6, 9, 12])
        #expect(c.turn(9)?.files == 3)
        c.cut(from: 9)
        #expect(c.turns.map(\.itemSeq) == [4, 6])
        c.replace([turn(20)])
        #expect(c.turns.map(\.itemSeq) == [20])
    }

    @Test("a prompt's item id names its seq")
    func promptSeqs() {
        #expect(promptSeq("i42") == 42)
        #expect(promptSeq("x42") == nil)
        #expect(promptSeq("i") == nil)
    }

    @Test("only a prompt that started a kept turn offers Edit from here")
    func editable() {
        let c = Checkpoints([turn(4)])
        #expect(c.editable("i4") == 4)
        #expect(c.editable("i5") == nil)
        #expect(c.editable("u4") == nil)
    }

    @Test("a turn shows what it changed once its end is captured and it changed a file")
    func changed() {
        let c = Checkpoints([turn(4, files: 7), turn(9, end: ""), turn(12, files: 0), turn(15, files: 1)])
        #expect(c.changed("i4") == TurnChange(files: 7, added: 2, removed: 1, tree: "/w", range: "s4..e4", number: 1))
        #expect(c.changed("i4")?.count == "7 files")
        #expect(c.changed("i15")?.title == "Turn 4", "numbered among the chat's turns, those that changed nothing too")
        #expect(c.changed("i15")?.count == "1 file")
        #expect(c.changed("i9") == nil)
        #expect(c.changed("i12") == nil)
        #expect(c.changed("i99") == nil)
        #expect(turn(4).range == "s4..e4")
        #expect(turn(4, end: "").range == nil)
    }

    @Test("the sheet says what goes back and warns of others' work")
    func summary() {
        let p = RewindPreview(agentId: "a1", itemSeq: 9, paths: ["a.go", "b.go"], edited: ["a.go"], others: ["b.go"], commits: 2)
        #expect(p.summary == [
            "With files, 2 files this chat changed go back to how they were before this message.",
            "Files this chat didn't change are left as they are.",
            "Changed since by you or another tool, and overwritten: a.go.",
            "Also changed since by another chat: b.go.",
            "2 commits made after this message stay; their changes come back as uncommitted.",
        ])
        let branch = RewindPreview(agentId: "a1", itemSeq: 9, files: false, reason: "The branch changed from main to fix since this message")
        #expect(branch.summary == ["The branch changed from main to fix since this message. Files can't go back, but the chat can."])
        let many = RewindPreview(agentId: "a1", itemSeq: 9, paths: (0..<5).map { "f\($0)" }, edited: (0..<5).map { "f\($0)" })
        #expect(many.summary[2].hasSuffix("f0, f1, f2 and 2 more."))
    }

    @Test("the sheet names a lone file, says when no file goes back, and names files too large to keep")
    func summaryEdges() {
        let one = RewindPreview(agentId: "a1", itemSeq: 9, paths: ["a.go"], skipped: ["build/out.bin"], commits: 1)
        #expect(one.summary == [
            "With files, a.go goes back to how it was before this message.",
            "Files this chat didn't change are left as they are.",
            "1 commit made after this message stays; its changes come back as uncommitted.",
            "Too large to keep, so left as they are: build/out.bin.",
        ])
        let none = RewindPreview(agentId: "a1", itemSeq: 9)
        #expect(none.summary.first == "No file changed from this message on, so only the chat goes back.")
        let dotted = RewindPreview(agentId: "a1", itemSeq: 9, files: false, reason: "The branch changed.")
        #expect(dotted.summary == ["The branch changed. Files can't go back, but the chat can."])
    }
}
