import Testing
import Wire
@testable import ChatModel

private func words(_ n: Int) -> String { String(repeating: "word ", count: n) }

@Test("a chunk landing at once shows word by word within a second and a half")
func aChunkShowsWordByWord() {
    let text = words(128)
    var r = Reveal.shown(0, 0)
    r.arrive(text.utf8.count, 0)
    #expect(r.cut(text, 0) == 0)
    let half = r.cut(text, 0.7)
    #expect((300..<340).contains(half))
    #expect(String(text.utf8.dropFirst(half - 4).prefix(4))! == "word")
    #expect(r.cut(text, 1.4) == text.utf8.count)
}

@Test("a few words still take the quickest reveal")
func aFewWordsTakeTheQuickest() {
    let text = words(2)
    var r = Reveal.shown(0, 0)
    r.arrive(text.utf8.count, 0)
    #expect(r.cut(text, 0.1) == 4)
    #expect(r.cut(text, 0.3) == text.utf8.count)
}

@Test("text arriving mid reveal carries on from what shows")
func textArrivingMidReveal() {
    let text = words(128)
    var r = Reveal.shown(0, 0)
    r.arrive(320, 0)
    let before = r.cut(text, 0.5)
    r.arrive(text.utf8.count, 0.5)
    #expect(r.cut(text, 0.5) == before)
    #expect(r.cut(text, 1.9) == text.utf8.count)
}

@Test("a reveal moves until its last word has faded in")
func aRevealMovesUntilFaded() {
    var r = Reveal.shown(0, 0)
    #expect(!r.moving(Reveal.fade))
    r.arrive(10, 0)
    #expect(r.moving(0.3 + Reveal.fade - 0.001))
    #expect(!r.moving(0.3 + Reveal.fade))
}

@Test("text already there or rewritten shows at once")
func textAlreadyThereShowsAtOnce() {
    let text = "héllo wörld, ünïcode"
    #expect(Reveal.shown(text.utf8.count, 0).cut(text, 0) == text.utf8.count)
    var r = Reveal.shown(0, 0)
    r.arrive(text.utf8.count, 0)
    r.arrive(5, 0.01)
    #expect(r.cut(String(text.utf8.prefix(5))!, 0.01) == 5)
}

@Test("a cut inside a wide character still ends on a word")
func aCutInsideAWideCharacter() {
    let text = "héllo wörld"
    var r = Reveal.shown(0, 0)
    r.arrive(text.utf8.count, 0)
    for n in 0...300 {
        let cut = r.cut(text, Double(n) / 1000)
        #expect([0, 6, text.utf8.count].contains(cut), "\(n)ms: \(cut)")
    }
}

@Test("a later block of a message shows only once the reveal reaches it")
func aLaterBlockShowsOnceReached() {
    let first = words(64)
    let second = words(64)
    var r = Reveal.shown(0, 0)
    r.arrive((first + second).utf8.count, 0)
    #expect(r.cut(second, from: first.utf8.count, 0.5) == 0)
    let part = r.cut(second, from: first.utf8.count, 0.9)
    #expect(part > 0 && part < second.utf8.count)
    #expect(r.cut(second, from: first.utf8.count, 1.4) == second.utf8.count)
}

@Test("the jump pill shows past 320px and hides at two")
func theJumpPillShows() {
    #expect(!jumpVisibility(wasShown: false, distance: 320))
    #expect(jumpVisibility(wasShown: false, distance: 321))
    #expect(jumpVisibility(wasShown: true, distance: 100))
    #expect(!jumpVisibility(wasShown: true, distance: 2))
}

@Test("a block that ended before the reveal began shows whole for all of it")
func aBlockBeforeTheRevealIsWhole() {
    let first = words(10)
    var r = Reveal.shown(first.utf8.count, 0)
    r.arrive(first.utf8.count + 40, 0)
    #expect(!r.reaches(before: first.utf8.count))
    #expect(r.cut(first, 0) == first.utf8.count)
    #expect(r.reaches(before: first.utf8.count + 1))
}

@Test("a sent prompt is held by the room its reply doesn't yet fill")
func aSentPromptIsHeldByTheRoomLeft() {
    #expect(PromptHold.room(viewport: 800, below: 100) == 800 - ListPadding.bottom - 100)
    #expect(PromptHold.room(viewport: 800, below: 900) == 0)
}

@Test("the held prompt is the last sent, but for steers into its turn")
func theHeldPromptSkipsSteers() {
    let rows: [Row] = [.prompt(turn: 0), .text(turn: 0, block: 0, range: 0..<4), .prompt(turn: 1), .fold(turn: 1), .pending(0)]
    #expect(PromptHold.row(rows, steers: 0) == 4)
    #expect(PromptHold.row(rows, steers: 1) == 2)
    #expect(PromptHold.row([.fold(turn: 0)], steers: 0) == nil)
}

@Test("the rest of a turn waits for its prompt to land, then fades up")
func theRestWaitsForThePrompt() {
    #expect(PromptEntrance.prompt(0) == (0, 0))
    #expect(PromptEntrance.rest(PromptEntrance.rise - 0.01) == 0)
    #expect(PromptEntrance.prompt(PromptEntrance.rise) == (1, 1))
    #expect(PromptEntrance.rest(PromptEntrance.duration) == 1)
}
