import DesignSystem
import DiffModel
import Highlight
import SwiftUI

public enum CodeStyle {
    static let font = Typography.code
    /// The longest a line is drawn; the Mac cuts at 1024 characters already.
    public static let maxChars = 1024
    /// Points a reader can add to or take from the Dynamic Type size of code.
    public static let textSizes = -4...8

    static let match = Token.fixed(0xE8912D47)
    static let addFill = Token(0xEDF8F0FF, 0x14291BFF)
    static let delFill = Token(0xFDF0EEFF, 0x321A19FF)
    static let addGutter = Token(0xD8F0DFFF, 0x1A3A25FF)
    static let delGutter = Token(0xFADBD8FF, 0x472322FF)
    static let addWord = Token(0xB5E6C4FF, 0x28683FFF)
    static let delWord = Token(0xF9C6C1FF, 0x7D3530FF)
    static let pickFill = Token(0x5546D926, 0x9A91FA26)
    static let size: CGFloat = 12
    static let diffSize: CGFloat = 13
    static let diffRowHeight: CGFloat = 23
    static let numberSize: CGFloat = 11
    static let currentMatch = Token.fixed(0xE8912DFF)

    /// Kinds the design has no colour for read as plain text or borrow the nearest.
    nonisolated static func syntax(_ kind: TokenKind) -> Token? {
        switch kind {
        case .plain, .property: nil
        case .keyword, .preproc: Palette.syntaxKeyword
        case .string: Palette.syntaxString
        case .comment: Palette.syntaxComment
        case .number: Palette.syntaxNumber
        case .type, .attribute: Palette.syntaxType
        case .title, .function, .url: Palette.syntaxFunction
        }
    }

    /// A line number right-aligned in `digits` columns of the monospaced font, and the gap after it.
    nonisolated static func number(_ n: Int?, digits: Int, dark: Bool, into runs: inout LineRuns) {
        let s = n.map(String.init) ?? ""
        runs.append(String(repeating: " ", count: max(digits - s.count, 0)) + s + " ", rgba: Palette.text3.rgba(dark: dark))
    }

    /// Where a source row's code starts in its string: after the gutter, when there is one.
    nonisolated static func codeStart(digits: Int?) -> Int { digits.map { $0 + 2 } ?? 0 }

    /// A source row: its number (blank on a wrapped line's later rows), then its coloured code, or only `part` of it,
    /// and an ellipsis when the line goes on past what's drawn.
    nonisolated static func codeRow(
        _ text: String, number: Int?, digits: Int?, spans: [HighlightSpan], dark: Bool, part: Range<Int>? = nil, cut: Bool = false
    ) -> LineRuns {
        var runs = LineRuns()
        if let digits {
            self.number(number, digits: digits, dark: dark, into: &runs)
            runs.append(" ")
        }
        runs.code(text, spans: spans, dark: dark, part: part)
        if cut { runs.append(" …", rgba: Palette.text3.rgba(dark: dark)) }
        return runs
    }

    /// Which number a diff row's gutter shows: one side's in a side-by-side half, or in a unified diff `one`, the new
    /// line's, or the old one's for a deletion.
    public enum Gutter: Hashable, Sendable {
        case old, new, one
    }

    /// The number column's width, with `size` the number's font size.
    static func gutterWidth(digits: Int, size: CGFloat) -> CGFloat {
        Space.m * 2 + CGFloat(digits) * DrawnText.advance(size)
    }

    /// Where a diff row's code starts across the row.
    static func codeX(digits: Int, size: CGFloat) -> CGFloat { gutterWidth(digits: digits, size: size) + 10 }

    /// How many characters of code fit a wrapped diff's row.
    static func diffColumns(width: CGFloat, digits: Int, size: CGFloat, numberSize: CGFloat) -> Int {
        max(Int((width - codeX(digits: digits, size: numberSize) - Space.m) / DrawnText.advance(size)), 8)
    }

    /// A diff row's coloured code with changed words tinted, and an ellipsis when the Mac cut the line. With `part`, that
    /// piece of a wrapped line.
    public nonisolated static func diffRow(_ line: UnifiedLine, spans: [HighlightSpan], dark: Bool, part: Range<Int>? = nil) -> LineRuns {
        var runs = LineRuns()
        let word: Token? =
            switch line.kind {
            case .added: addWord
            case .deleted: delWord
            default: nil
            }
        runs.code(line.text, spans: spans, words: line.words, word: word?.rgba(dark: dark), dark: dark, part: part)
        if line.cut, (part?.upperBound ?? .max) >= line.text.utf16.count { runs.append(" …", rgba: Palette.text3.rgba(dark: dark)) }
        return runs
    }

    /// A diff row's number, right-aligned in `digits` columns, and its sign for readers who can't go by colour.
    nonisolated static func diffNumber(_ line: UnifiedLine, gutter: Gutter, digits: Int, signs: Bool, dark: Bool) -> LineRuns {
        let n =
            switch gutter {
            case .old: line.old
            case .new: line.new
            case .one: line.new ?? line.old
            }
        let s = n.map(String.init) ?? ""
        var runs = LineRuns()
        runs.append(String(repeating: " ", count: max(digits - s.count, 0)) + s + (signs ? sign(line.kind) : ""), rgba: signColor(line.kind).rgba(dark: dark))
        return runs
    }

    nonisolated static func sign(_ kind: UnifiedLine.Kind) -> String {
        switch kind {
        case .added: "+"
        case .deleted: "−"
        default: " "
        }
    }

    nonisolated static func signColor(_ kind: UnifiedLine.Kind) -> Token {
        switch kind {
        case .added: Palette.green
        case .deleted: Palette.red
        default: Palette.text3
        }
    }
}
