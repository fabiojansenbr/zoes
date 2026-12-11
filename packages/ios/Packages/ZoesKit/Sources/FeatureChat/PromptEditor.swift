import ChatModel
import DesignSystem
import SwiftUI

/// The composer's text as its bubble will show it: skills and files as chips, links underlined, code in mono, quote lines
/// dimmed. Only attributes change, so `text` stays the plain draft that's sent. `caret` is the insertion point in UTF-8
/// bytes; setting it moves the caret.
@available(iOS 26, macOS 26, *)
@MainActor
struct PromptEditor: View {
    @Binding var text: String
    @Binding var caret: Int?
    @State private var shown = AttributedString()
    @State private var selection = AttributedTextSelection()
    /// The text as last styled and its insertion point then, nil while a range is selected: what an edit started from.
    @State private var before: (text: String, point: Int?) = ("", nil)
    /// The text view's own margin above and below the text.
    static let inset: CGFloat = 8
    /// The text view's own margin left of the text, where the caret sits in an empty draft.
    static let lead: CGFloat = 5

    var body: some View {
        TextEditor(text: $shown, selection: $selection)
            .scrollContentBackground(.hidden)
            .onAppear { load(text) }
            .onChange(of: shown) { _, new in
                let plain = String(new.characters)
                // The editor rewrites attributes as it goes, so act on a text change only, or the two never settle.
                guard plain != before.text else { return }
                if let (cut, at) = Bubble.backspaced(from: before.text, to: plain, caret: before.point) {
                    load(cut, at: at)
                    text = cut
                    return
                }
                if plain != text { text = plain }
                before = (plain, Self.point(selection, in: new))
                // Restyled in place: replacing the whole string loses track of the caret, which then jumps to the end.
                shown.transform(updating: &selection) { Self.style(&$0) }
            }
            .onChange(of: text) { _, new in
                if String(shown.characters) != new { load(new) }
            }
            .onChange(of: selection) { _, new in
                let at = Self.offset(new, in: shown)
                if at != caret { caret = at }
                // An edit moves the selection too; only a move alone is where the next edit starts.
                if String(shown.characters) == before.text { before.point = Self.point(new, in: shown) }
            }
            .onChange(of: caret) { _, new in
                guard let new, new != Self.offset(selection, in: shown) else { return }
                selection = AttributedTextSelection(insertionPoint: Self.index(new, in: shown))
            }
    }

    private func load(_ plain: String, at: Int? = nil) {
        let point = min(at ?? caret ?? plain.utf8.count, plain.utf8.count)
        before = (plain, point)
        shown = Self.styled(AttributedString(plain))
        selection = AttributedTextSelection(insertionPoint: Self.index(point, in: shown))
        if at != nil { caret = point }
    }

    private typealias Scope = AttributeScopes.SwiftUIAttributes

    static func styled(_ s: AttributedString) -> AttributedString {
        var out = s
        style(&out)
        return out
    }

    /// Sets `out`'s attributes for its text, leaving the characters alone.
    static func style(_ out: inout AttributedString) {
        let plain = String(out.characters)
        let all = out.startIndex..<out.endIndex
        out[all][Scope.FontAttribute.self] = ChatFont.bubble
        out[all].lineHeight = .exact(points: BubbleBody.lineHeight)
        out[all][Scope.ForegroundColorAttribute.self] = Palette.text.color
        out[all][Scope.BackgroundColorAttribute.self] = nil
        out[all][Scope.UnderlineStyleAttribute.self] = nil
        func range(_ r: Range<Int>) -> Range<AttributedString.Index> { index(r.lowerBound, in: out)..<index(r.upperBound, in: out) }
        for line in Bubble.quoteLines(plain) {
            out[range(line)][Scope.ForegroundColorAttribute.self] = Palette.text2.color
            out[range(line.lowerBound..<line.lowerBound + Bubble.quoteMark)][Scope.ForegroundColorAttribute.self] = Palette.text3.color
        }
        for span in Bubble.spans(plain) {
            let r = range(span.range)
            switch span.kind {
            case .command, .mention:
                out[r][Scope.FontAttribute.self] = .system(size: PromptStyle.chipSize, weight: .medium, design: .monospaced)
                out[r][Scope.ForegroundColorAttribute.self] = Palette.accent.color
                out[r][Scope.BackgroundColorAttribute.self] = Palette.accentBackground.color
            case .code:
                out[r][Scope.FontAttribute.self] = .system(size: PromptStyle.codeSize, design: .monospaced)
                out[r][Scope.BackgroundColorAttribute.self] = Palette.text.color.opacity(PromptStyle.codeOpacity)
            case .link:
                out[r][Scope.ForegroundColorAttribute.self] = Palette.accent.color
                out[r][Scope.UnderlineStyleAttribute.self] = .single
            case .plain:
                break
            }
        }
    }

    private static func index(_ offset: Int, in s: AttributedString) -> AttributedString.Index {
        s.utf8.index(s.utf8.startIndex, offsetBy: min(offset, s.utf8.count))
    }

    private static func point(_ selection: AttributedTextSelection, in s: AttributedString) -> Int? {
        guard case .insertionPoint(let at) = selection.indices(in: s) else { return nil }
        return s.utf8.distance(from: s.utf8.startIndex, to: at)
    }

    private static func offset(_ selection: AttributedTextSelection, in s: AttributedString) -> Int? {
        let end: AttributedString.Index? = switch selection.indices(in: s) {
        case .insertionPoint(let at): at
        case .ranges(let ranges): ranges.ranges.last?.upperBound
        }
        return end.map { s.utf8.distance(from: s.utf8.startIndex, to: $0) }
    }
}
