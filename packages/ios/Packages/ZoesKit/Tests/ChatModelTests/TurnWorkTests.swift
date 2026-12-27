import Testing
import Wire

@testable import ChatModel

private func msg(_ id: String, at: Int = 0) -> Message { Message(id: id, at: at, text: id) }
private func call(_ id: String, _ kind: ToolKind, _ status: CallStatus = .ok) -> Block { .tool(Call(id: id, name: "", kind: kind, status: status)) }
private func edit(_ id: String) -> Block { call(id, .edit(path: "a.ts", diff: nil)) }
private func turn(_ seq: Int, _ blocks: [Block], ended: Bool = true) -> Turn {
    Turn(id: "i\(seq)", prompt: msg("i\(seq)"), blocks: blocks, end: ended ? .done(durationMs: 1000, usage: nil) : nil)
}
private func kept(_ seq: Int, files: Int = 1, end: String = "e") -> CheckpointTurn {
    CheckpointTurn(itemSeq: seq, top: "/w", start: "s\(seq)", end: end.isEmpty ? "" : "\(end)\(seq)", files: files, added: seq, removed: 0)
}
private func work(_ t: Transcript, _ ref: TurnRef?, _ turns: [CheckpointTurn] = []) -> TurnWork? {
    ref.flatMap { TurnWork(t, $0, checkpoints: Checkpoints(turns)) }
}

@Test("a turn's details stay on that turn as later ones come")
func detailsStayOnTheirTurn() {
    var t = Transcript(turns: [turn(1, [edit("c1")])])
    let ref = TurnRef(t, holding: 0)
    t.turns.append(turn(5, [edit("c2"), edit("c3")]))
    let first = work(t, ref, [kept(1), kept(5)])
    #expect(first?.steps.compactMap(\.block.call?.id) == ["c1"])
    #expect(first?.changes == .ready(TurnChange(files: 1, added: 1, removed: 0, tree: "/w", range: "s1..e1", number: 1)))
}

@Test("a turn whose start comes in with an older page is still the one open")
func detailsSurviveAnOlderPage() {
    let partial = Transcript(turns: [Turn(id: "i7", prompt: nil, blocks: [edit("c2")], end: .done(durationMs: 1, usage: nil)), turn(9, [edit("c3")])])
    let ref = TurnRef(partial, holding: 0)
    let whole = Transcript(turns: [turn(1, [edit("c0")]), turn(5, [edit("c1"), edit("c2")]), turn(9, [edit("c3")])])
    #expect(work(whole, ref, [kept(1), kept(5), kept(9)])?.steps.compactMap(\.block.call?.id) == ["c1", "c2"])
    #expect(work(Transcript(turns: [turn(1, [edit("c0")])]), ref) == nil, "a rewind took it")
}

@Test("a steer's work belongs to the turn it was sent into")
func steersCountIntoTheirTurn() {
    let t = Transcript(turns: [turn(1, [edit("c1")], ended: false), turn(3, [call("c2", .shell(command: "ls"))])])
    let ref = TurnRef(t, holding: 1)
    #expect(ref?.turn == "i1")
    #expect(work(t, ref, [kept(1)])?.steps.compactMap(\.block.call?.id) == ["c1", "c2"])
}

@Test("changes are never another turn's: they wait for their checkpoint, or say it is missing")
func changesWithoutACheckpoint() {
    let live = Transcript(turns: [turn(1, [edit("c1")], ended: false)])
    #expect(work(live, TurnRef(live, holding: 0))?.changes == .pending)
    let done = Transcript(turns: [turn(1, [edit("c1")]), turn(5, [edit("c2")])])
    #expect(work(done, TurnRef(done, holding: 0), [kept(5)])?.changes == .missing)
    #expect(work(done, TurnRef(done, holding: 0), [kept(1, end: "")])?.changes == .pending)
    #expect(work(done, TurnRef(done, holding: 0), [kept(1, files: 0)])?.changes == TurnWork.Changes.none, "its edits came to nothing")
}

@Test("a turn that only talked has no details, one that only ran commands has activity alone")
func detailsOnlyWhereThereIsSomething() {
    let t = Transcript(turns: [turn(1, [.text(msg("a"))]), turn(3, [call("c1", .shell(command: "ls"))])])
    #expect(work(t, TurnRef(t, holding: 0))?.hasDetails == false)
    let ran = work(t, TurnRef(t, holding: 1))
    #expect(ran?.hasDetails == true && ran?.changes == TurnWork.Changes.none)
}

@Test("a page the agent wrote shows in the chat and still counts as an edit of its turn")
func aWrittenPageIsAnEdit() {
    let t = Transcript(turns: [turn(1, [call("c1", .write(path: "index.html", diff: nil))])])
    let wrote = work(t, TurnRef(t, holding: 0))
    #expect(wrote?.steps.compactMap(\.block.call?.id) == ["c1"])
    #expect(wrote?.changes == .missing)
}
