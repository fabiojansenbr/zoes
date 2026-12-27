import CoreGraphics
import Testing
@testable import DesignSystem

@Suite("Composer lines")
struct ComposerLinesTests {
    /// A draft of `beside` lines between the buttons, and `above` lines over them.
    private func lines(beside: Int, above: Int) -> ComposerLines {
        func height(_ rows: Int) -> CGFloat { 20.3 + CGFloat(rows - 1) * 23 }
        return ComposerLines(one: height(1), two: height(2), beside: height(beside), above: height(above))
    }

    @Test("one line stands between the buttons, and a second puts the text over them")
    func secondLineStacks() {
        #expect(!lines(beside: 1, above: 1).stacks)
        #expect(lines(beside: 2, above: 2).stacks)
    }

    @Test("a draft that wraps between the buttons stays over them, though it fits one line there")
    func wrappedDraftStaysStacked() {
        let lines = lines(beside: 2, above: 1)
        #expect(lines.stacks)
        #expect(lines.rows == 1)
    }

    @Test("on a short screen a long draft stays between the buttons, and can't expand")
    func shortScreenKeepsOneRow() {
        var lines = lines(beside: 6, above: 5)
        lines.short = true
        #expect(!lines.stacks)
        #expect(!lines.offersExpand)
        #expect(lines.rows == 6)
    }

    @Test("the composer offers to expand from the fourth line it shows")
    func fourthLineOffersExpand() {
        #expect(!lines(beside: 3, above: 3).offersExpand)
        #expect(!lines(beside: 4, above: 3).offersExpand)
        #expect(lines(beside: 4, above: 4).offersExpand)
    }

    @Test("the editor grows a line at a time up to its most rows, then scrolls")
    func heightStopsAtMostRows() {
        #expect(abs(lines(beside: 3, above: 3).height(maxRows: 5) - 66.3) < 0.001)
        #expect(lines(beside: 9, above: 9).height(maxRows: 5) == lines(beside: 5, above: 5).height(maxRows: 5))
    }

    @Test("an expanded editor shows the whole lines that fit it")
    func expandedFitsWholeLines() {
        let lines = lines(beside: 6, above: 6)
        #expect(lines.fitting(lines.height(maxRows: 5)) == 5)
        #expect(lines.fitting(20.3 + 23 * 9.5) == 10)
    }

    @Test("an unmeasured draft is one line")
    func unmeasuredIsOneLine() {
        #expect(!ComposerLines().stacks)
        #expect(!ComposerLines().offersExpand)
        #expect(ComposerLines().fitting(100) == 1)
    }
}
