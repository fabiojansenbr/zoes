import Testing

@testable import ChatModel

private func shown(_ text: String) -> [Bubble.Block] { Bubble.blocks(text) }

@Test("a bubble shows a skill and a file as chips, a link as a link, and code without its backticks")
func aBubbleShowsChipsLinksAndCode() {
    let s = Bubble.segments("/review-pr focus on @src/connect.ts and github.com/acme/ferry/issues/212 with `WalletTimeout`")
    #expect(
        s == [
            .init("/review-pr", .command), .init(" focus on ", .plain), .init("connect.ts", .mention(path: "src/connect.ts")), .init(" and ", .plain),
            .init("github.com/acme/ferry/issues/212", .link(url: "https://github.com/acme/ferry/issues/212")), .init(" with ", .plain),
            .init("WalletTimeout", .code),
        ])
}

@Test("a file name or an email is no link, but an address with a scheme, a www or a path is")
func aFileNameOrAnEmailIsNoLink() {
    func links(_ text: String) -> [String] {
        Bubble.spans(text).compactMap { if case .link(let url) = $0.kind { url } else { nil } }
    }
    #expect(links("fix parser.rs and notes.md, mail a@b.com").isEmpty)
    #expect(links("see src/utils.rs").isEmpty)
    #expect(links("go to https://x.io/a?b=1, then www.apple.com or github.com/a/b.") == ["https://x.io/a?b=1", "https://www.apple.com", "https://github.com/a/b"])
    #expect(links("ftp://x.com/a mailto:a@b.co").isEmpty)
}

@Test("a mention or code swallows the link it holds, and code the chip it holds")
func aMentionOrCodeSwallowsWhatItHolds() {
    #expect(Bubble.segments("@github.com/a/b").map(\.kind) == [.mention(path: "github.com/a/b")])
    #expect(Bubble.segments("`see github.com/a/b`").map(\.kind) == [.code])
    #expect(Bubble.segments("`x /review @a.rs`").map(\.kind) == [.code])
    #expect(Bubble.segments("a ` b").map(\.kind) == [.plain], "a lone backtick is text")
    #expect(Bubble.segments("``").map(\.kind) == [.plain], "empty backticks are text")
    #expect(Bubble.segments("a `x\ny` b").map(\.kind) == [.plain], "code stays on a line")
}

@Test("lines starting with a quote mark make a block of their own, a bar's worth")
func linesStartingWithAQuoteMarkMakeABlockOfTheirOwn() {
    let blocks = shown("check it\n> Retries stop after 3\n> and show `WalletTimeout`\nKeep it short")
    #expect(blocks.map(\.kind) == [.text, .quote, .text])
    #expect(blocks[0].segments == [.init("check it", .plain)])
    #expect(blocks[1].segments == [.init("Retries stop after 3\nand show ", .plain), .init("WalletTimeout", .code)])
    #expect(blocks[2].segments == [.init("Keep it short", .plain)])
}

@Test("a blank line beside a quote is the gap between blocks")
func aBlankLineBesideAQuoteIsTheGapBetweenBlocks() {
    #expect(shown("a\n\n> q\n\nb").map(\.segments) == [[.init("a", .plain)], [.init("q", .plain)], [.init("b", .plain)]])
    #expect(shown("a\n\nb").map(\.segments) == [[.init("a\n\nb", .plain)]])
    #expect(shown("").isEmpty)
}

@Test("a quote mark needs the space after it, and is no quote mid-line")
func aQuoteMarkNeedsTheSpaceAfterIt() {
    #expect(shown(">tight").map(\.kind) == [.text])
    #expect(shown("a > b").map(\.kind) == [.text])
    #expect(Bubble.quoteLines("x\n> y\n>z\n> w") == [2..<5, 9..<12])
}

@Test("chips and links inside a quote show as they do outside")
func chipsAndLinksInsideAQuoteShowAsTheyDoOutside() {
    #expect(shown("> use /review on @a.rs")[0].segments.map(\.kind) == [.plain, .command, .plain, .mention(path: "a.rs")])
}

@Test("spans give each chip, link and code in the raw text by UTF-8 offset")
func spansGiveEachMarkByUtf8Offset() {
    let text = "é /go `x` ok"
    #expect(Bubble.spans(text) == [.init(3..<6, .command), .init(7..<10, .code)])
}

@Test("a backspace right after the space a pick leaves takes the chip whole, one still being typed a letter")
func aBackspaceAfterTheSpaceAPickLeavesTakesTheChipWhole() {
    #expect(Bubble.chipBeforeSpace("/review-pr ", cursor: 11) == 0..<11)
    #expect(Bubble.chipBeforeSpace("look at @src/a.rs  now", cursor: 18) == 8..<18)
    #expect(Bubble.chipBeforeSpace("/rev", cursor: 4) == nil, "no space yet: the name is still typed")
    #expect(Bubble.chipBeforeSpace("/review-pr x", cursor: 12) == nil)
    #expect(Bubble.chipBeforeSpace("hello ", cursor: 6) == nil, "a word is no chip")
    #expect(Bubble.chipBeforeSpace("a `b` ", cursor: 6) == nil, "code is deleted a letter at a time")
}

@Test("a backspace that takes the space after a chip takes the chip with it, and leaves the caret where it stood")
func aBackspaceAfterAChipTakesTheChip() {
    func after(_ old: String, _ new: String, _ caret: Int?) -> String? {
        Bubble.backspaced(from: old, to: new, caret: caret).map { "\($0.text)|\($0.cursor)" }
    }
    #expect(after("/review-pr ", "/review-pr", 11) == "|0")
    #expect(after("look at @src/a.rs now", "look at @src/a.rsnow", 18) == "look at now|8")
    #expect(after("/review-pr x", "/review-pr ", 12) == nil, "a letter typed after it goes alone")
    #expect(after("/rev", "/re", 4) == nil, "a name still being typed goes a letter at a time")
    #expect(after("/review-pr ", "/review-pr  ", 11) == nil, "typing is no backspace")
    #expect(after("/review-pr ok", "ok", 13) == nil, "a cut of more than one letter is the user's own")
    #expect(after("/review-pr  ", "/review-pr ", 12) == nil, "a second space goes alone")
    #expect(after("@file next", "@filenext", nil) == nil, "cutting a selected space leaves the chip")
    #expect(after("@file next", "@filenext", 10) == nil, "a deletion away from the caret is no backspace")
    #expect(after("@file  next", "@file next", 6) == nil, "a forward delete of the space after the caret leaves the chip")
}
