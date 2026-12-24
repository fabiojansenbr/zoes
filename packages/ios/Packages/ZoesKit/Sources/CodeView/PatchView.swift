import DesignSystem
import DiffModel
import SwiftUI

/// One file's changes in a list of files: as tall as its rows, for the list to scroll. A tap picks a line and a long
/// press drags out more; a tap on folded lines asks for them.
@MainActor
public struct PatchView: View {
    let document: DiffDocument
    let width: CGFloat
    let wrap: Bool
    @Binding var pick: LinePick?
    let onHunk: (Int) -> Void
    @State private var cache = Cache()
    @State private var scrollX: CGFloat = 0
    @Environment(\.colorScheme) private var scheme
    @ScaledMetric(relativeTo: .footnote) private var rowHeight = CodeStyle.diffRowHeight
    @ScaledMetric(relativeTo: .footnote) private var size = CodeStyle.diffSize
    @ScaledMetric(relativeTo: .footnote) private var numberSize = CodeStyle.numberSize

    /// The rows and colours last cut, kept while neither the document nor the width changes.
    private final class Cache {
        var key: Key?
        var rows = CodeRows(lineCount: 0)
        var spans: DiffSpans?
        var oneSided = false
    }

    private struct Key: Equatable {
        let document: DiffDocument
        let columns: Int?
    }

    public init(_ document: DiffDocument, width: CGFloat, wrap: Bool, pick: Binding<LinePick?>, onHunk: @escaping (Int) -> Void) {
        self.document = document
        self.width = width
        self.wrap = wrap
        _pick = pick
        self.onHunk = onHunk
    }

    public var body: some View {
        let (rows, spans) = cut()
        ScrollView(.horizontal) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(0..<DrawnRows.blocks(rows.count), id: \.self) { b in
                    DiffBlock(
                        lines: document.lines, digits: document.gutterDigits, rows: DrawnRows.range(b, count: rows.count), layout: rows,
                        wrap: wrap, minWidth: width, scrollX: scrollX, rowHeight: rowHeight, spans: spans, dark: scheme == .dark, oneSided: cache.oneSided, picked: pick?.lines,
                        actions: actions)
                }
            }
            .reportsScrollX(in: "patch")
        }
        .coordinateSpace(name: "patch")
        .onPreferenceChange(ScrollX.self) { x in MainActor.assumeIsolated { scrollX = x } }
        .scrollDisabled(wrap)
        .scrollIndicators(.never)
    }

    private var actions: DiffActions {
        let lines = document.lines
        return DiffActions(
            tapped: { i in
                guard let i else { return }
                Haptics.tap()
                if lines[i].kind == .hunk {
                    onHunk(i)
                } else {
                    pick = LinePick.tapped(i, pick, in: lines)
                }
            },
            pressed: { i in
                guard lines[i].kind != .hunk else { return }
                pick = LinePick(i)
                Haptics.tap()
            },
            dragged: { i in _ = pick?.drag(to: i) { LinePick.sameHunk(lines, $0, $1) } },
            handleMoved: { _, _ in }, handleEnded: {})
    }

    private func cut() -> (CodeRows, DiffSpans) {
        let columns = wrap ? CodeStyle.diffColumns(width: width, digits: document.gutterDigits, size: size, numberSize: numberSize) : nil
        let key = Key(document: document, columns: columns)
        if cache.key == key, let spans = cache.spans { return (cache.rows, spans) }
        let hunks = DiffView.hunks(document)
        let rows =
            columns.map { CodeRows(document.lines.map { $0.kind == .hunk ? "" : $0.text }, columns: $0, limit: nil, hunks: hunks, hangs: true) }
            ?? CodeRows(lineCount: document.lines.count, hunks: hunks)
        let spans = cache.key?.document == document ? cache.spans ?? DiffSpans(document.lines, language: document.language) : DiffSpans(document.lines, language: document.language)
        cache.key = key
        cache.rows = rows
        cache.spans = spans
        cache.oneSided = DiffView.oneSided(document.lines)
        return (rows, spans)
    }
}
