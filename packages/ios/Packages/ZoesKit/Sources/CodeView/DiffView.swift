import DesignSystem
import DiffModel
import Highlight
import SwiftUI

/// A diff's rows, unified or side by side: add and delete tints, changed words, line numbers, and the unchanged lines
/// folded away between them. Unwrapped it scrolls both ways; wrapped (unified only) it fits the width. Only
/// blocks of rows on screen are built, each drawn in one go, and each colours itself off the main actor.
@MainActor
public struct DiffView: View {
    let document: DiffDocument
    let sideBySide: Bool
    let wrap: Bool
    let scrollTo: Int?
    let onHunk: ((Int) -> Void)?
    let onAsk: ((CodeQuote) -> Void)?
    let picking: Binding<Bool>?
    @State private var shown: Shown?
    @State private var pick: LinePick?
    @State private var handle = HandleDrag()
    @State private var mark: Mark?
    @State private var shownTarget: Int?
    @State private var scrollX: CGFloat = 0
    @Environment(\.colorScheme) private var scheme
    @ScaledMetric(relativeTo: .footnote) private var rowHeight = CodeStyle.diffRowHeight
    @ScaledMetric(relativeTo: .footnote) private var size = CodeStyle.diffSize
    @ScaledMetric(relativeTo: .footnote) private var numberSize = CodeStyle.numberSize

    /// The document on screen with its colours, and its rows when wrapped, replaced together so a changed diff keeps
    /// its scroll view and place while its rows are cut.
    private struct Shown {
        let document: DiffDocument
        let spans: DiffSpans
        let hunks: [Int: Bool]
        /// The side-by-side rows, a fold taking two as in `CodeRows`.
        let pairs: [SplitRow]
        let oneSided: Bool
        var wrapped: (columns: Int, rows: CodeRows)?
    }

    private struct LayoutKey: Equatable {
        let document: DocumentKey?
        let columns: Int?
    }

    /// `scrollTo` is an index into the document's lines, brought near the top. `onHunk` gets the index of
    /// the hunk header whose folded lines were tapped. `onAsk` adds Ask in Chat to picked lines. `picked` starts with those lines picked, and `picking` follows
    /// whether any are, so a screen can swap its own bottom bar for the pick bar.
    public init(
        _ document: DiffDocument, sideBySide: Bool = false, wrap: Bool = false, scrollTo: Int? = nil, onHunk: ((Int) -> Void)? = nil,
        onAsk: ((CodeQuote) -> Void)? = nil, picked: ClosedRange<Int>? = nil, picking: Binding<Bool>? = nil
    ) {
        self.document = document
        self.sideBySide = sideBySide
        self.wrap = wrap
        self.scrollTo = scrollTo
        self.onHunk = onHunk
        self.onAsk = onAsk
        self.picking = picking
        _pick = State(initialValue: picked.map { range in
            var pick = LinePick(range.lowerBound)
            _ = pick.drag(to: range.upperBound)
            return pick
        })
    }

    private var wraps: Bool { wrap && !sideBySide }

    public var body: some View {
        let _ = BodyCount.hit("DiffView")
        GeometryReader { geo in
            let columns = wraps ? CodeStyle.diffColumns(width: geo.size.width, digits: document.gutterDigits, size: size, numberSize: numberSize) : nil
            // The scroll view comes with its rows: one that starts empty centres its content, and keeps that offset
            // when the rows land, opening a long diff mid-way and off its left edge.
            Group {
                if let shown, let rows = rows(shown) {
                    content(shown, rows: rows, width: geo.size.width)
                } else {
                    Color.clear
                }
            }
            .task(id: LayoutKey(document: shown.map { DocumentKey($0.document) }, columns: columns)) { await layOut(columns) }
        }
        .background(Palette.bg.color)
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if let pick, let lines = shown?.document.lines, let quote = CodeQuote.diff(lines, pick: pick.lines) {
                let copy = lines[pick.lines].filter { $0.kind != .hunk }.map(\.text).joined(separator: "\n")
                PickBar(quote: quote, copyText: copy, ask: onAsk) { self.pick = nil }
            }
        }
        .task(id: DocumentKey(document)) { await load() }
        .onChange(of: pick != nil) { _, picked in picking?.wrappedValue = picked }
        .task(id: TargetKey(target: scrollTo, shown: shown.map { DocumentKey($0.document) }, ready: shown.flatMap(rows) != nil)) { showTarget() }
    }

    /// The rows drawn: pairs side by side, lines unwrapped, or the lines cut to the width; nil while those are cut.
    private func rows(_ shown: Shown) -> CodeRows? {
        if sideBySide { return CodeRows(lineCount: shown.pairs.count) }
        guard wrap else { return CodeRows(lineCount: shown.document.lines.count, hunks: shown.hunks) }
        return shown.wrapped?.rows
    }

    private func content(_ shown: Shown, rows: CodeRows, width: CGFloat) -> some View {
        let document = shown.document
        let column = max(
            width / 2,
            CodeStyle.codeX(digits: document.gutterDigits, size: numberSize) + CGFloat(min(document.widest, CodeStyle.maxChars) + 2) * DrawnText.advance(size))
        let picked = pick?.lines
        return ScrollViewReader { proxy in
            ScrollView(wraps ? .vertical : [.vertical, .horizontal]) {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(0..<DrawnRows.blocks(rows.count), id: \.self) { b in
                        DiffBlock(
                            lines: document.lines, pairs: shown.pairs, digits: document.gutterDigits, rows: DrawnRows.range(b, count: rows.count),
                            layout: sideBySide ? nil : rows, wrap: wraps, sideBySide: sideBySide, column: column, minWidth: width,
                            scrollX: scrollX, rowHeight: rowHeight, spans: shown.spans, dark: scheme == .dark, ground: Palette.bg, oneSided: shown.oneSided, picked: picked,
                            handles: sideBySide ? nil : pick.map { handle.rows($0, in: rows) }, mark: mark,
                            actions: actions(document.lines, rows: rows))
                    }
                }
                .padding(.top, Space.s)
                .padding(.bottom, Space.l)
                .reportsScrollX(in: "diff")
            }
            .coordinateSpace(name: "diff")
            .onPreferenceChange(ScrollX.self) { x in MainActor.assumeIsolated { scrollX = x } }
            .defaultScrollAnchor(.topLeading)
            .task(id: mark) {
                guard let mark else { return }
                proxy.scrollTo(mark.row / DrawnRows.block, anchor: .topLeading)
                // The row's block is built only once scrolled to; its marker can't be reached before.
                try? await Task.sleep(for: .milliseconds(40))
                proxy.scrollTo(Mark.id, anchor: UnitPoint(x: 0, y: 0.2))
            }
        }
    }

    private func actions(_ lines: [UnifiedLine], rows: CodeRows) -> DiffActions {
        DiffActions(
            tapped: { i in
                guard let i else { return pick = nil }
                if lines[i].kind == .hunk { return onHunk?(i) ?? () }
                Haptics.tap()
                pick = LinePick.tapped(i, pick, in: lines)
            },
            pressed: { i in
                guard lines[i].kind != .hunk else { return }
                pick = LinePick(i)
                Haptics.tap()
            },
            dragged: { i in _ = pick?.drag(to: i) { LinePick.sameHunk(lines, $0, $1) } },
            handleMoved: { edge, by in handle.move(edge, by: by, pick: &pick, rows: rows) { LinePick.sameHunk(lines, $0, $1) } },
            handleEnded: { handle.end() })
    }

    private nonisolated static func cut(_ document: DiffDocument, columns: Int) async -> CodeRows {
        await Task.detached(priority: .userInitiated) {
            CodeRows(document.lines.map { $0.kind == .hunk ? "" : $0.text }, columns: columns, limit: nil, hunks: hunks(document), hangs: true)
        }.value
    }

    /// Each hunk header, and whether unchanged lines are folded away above it.
    nonisolated static func hunks(_ document: DiffDocument) -> [Int: Bool] {
        var out: [Int: Bool] = [:]
        for (i, line) in document.lines.enumerated() where line.kind == .hunk { out[i] = DiffRows.hidden(above: i, in: document.lines) != nil }
        return out
    }

    /// A new or deleted file: every line is the same change, so a tint behind each says nothing its number's colour doesn't.
    nonisolated static func oneSided(_ lines: [UnifiedLine]) -> Bool {
        !lines.contains { $0.kind == .context } && Set(lines.map(\.kind)).subtracting([.hunk]).count == 1
    }

    nonisolated static func pairs(_ document: DiffDocument) -> [SplitRow] {
        let hunks = hunks(document)
        return document.pairs.flatMap { pair in
            guard let folds = pair.left.flatMap({ hunks[$0] }) else { return [pair] }
            return folds ? [pair, pair] : []
        }
    }

    private func load() async {
        let document = document
        var wrapped: (columns: Int, rows: CodeRows)?
        if wraps, let columns = shown?.wrapped?.columns { wrapped = (columns, await Self.cut(document, columns: columns)) }
        guard !Task.isCancelled else { return }
        if shown != nil { pick = nil }
        shown = Shown(document: document, spans: DiffSpans(document.lines, language: document.language), hunks: Self.hunks(document), pairs: Self.pairs(document), oneSided: Self.oneSided(document.lines), wrapped: wrapped)
    }

    private func layOut(_ columns: Int?) async {
        guard let columns, let document = shown?.document, shown?.wrapped?.columns != columns else { return }
        let rows = await Self.cut(document, columns: columns)
        if !Task.isCancelled, shown.map({ DocumentKey($0.document) }) == DocumentKey(document) { shown?.wrapped = (columns, rows) }
    }

    private func showTarget() {
        guard let shown, let rows = rows(shown), let scrollTo = Self.target(scrollTo, shown: shown.document, document: document, done: shownTarget)
        else { return }
        shownTarget = scrollTo
        let row = sideBySide ? shown.pairs.firstIndex { $0.left == scrollTo || $0.right == scrollTo } ?? 0 : rows.first(of: scrollTo)
        mark = Mark(row: row, x: 0, serial: (mark?.serial ?? 0) + 1)
    }

    /// The line `scrollTo` brings into view, once: only when the document it indexes is the one on screen, as a new
    /// target can come with a new document before its rows are swapped in.
    nonisolated static func target(_ scrollTo: Int?, shown: DiffDocument, document: DiffDocument, done: Int?) -> Int? {
        guard let scrollTo, scrollTo != done, DocumentKey(shown) == DocumentKey(document), shown.lines.indices.contains(scrollTo) else { return nil }
        return scrollTo
    }

    private struct TargetKey: Equatable {
        let target: Int?
        let shown: DocumentKey?
        let ready: Bool
    }

    /// A new document gets new colours; the same one keeps them across redraws.
    private struct DocumentKey: Equatable {
        let path: String
        let count: Int
        let added: Int
        let removed: Int
        let first: String?
        let last: String?
        init(_ d: DiffDocument) {
            path = d.path
            count = d.lines.count
            added = d.added
            removed = d.removed
            first = d.lines.first?.text
            last = d.lines.last?.text
        }
    }
}

/// What a diff's rows do when touched, each given the line (an index into the document's lines) under the finger.
struct DiffActions {
    let tapped: (Int?) -> Void
    let pressed: (Int) -> Void
    let dragged: (Int) -> Void
    let handleMoved: (LinePick.Edge, Int) -> Void
    let handleEnded: () -> Void
}

/// A block of a diff's rows, unified or as side-by-side pairs, drawn in one `Canvas`.
@MainActor
struct DiffBlock: View {
    let lines: [UnifiedLine]
    var pairs: [SplitRow] = []
    let digits: Int
    /// Rows of `layout`, or of `pairs` side by side, or else of `lines`.
    let rows: Range<Int>
    /// A unified diff's rows when they aren't one per line.
    var layout: CodeRows?
    var wrap = false
    var sideBySide = false
    var column: CGFloat = 0
    /// As wide as its widest row, at least this; without it the block takes the width it's offered and clips.
    let minWidth: CGFloat?
    /// How far the scroll view has moved right; the block draws only the screen's width from there.
    var scrollX: CGFloat = 0
    let rowHeight: CGFloat
    let spans: DiffSpans
    let dark: Bool
    var ground = Palette.surface
    var oneSided = false
    var picked: ClosedRange<Int>?
    var handles: (top: Int, bottom: Int)?
    var mark: Mark?
    var actions: DiffActions?
    @ScaledMetric(relativeTo: .footnote) private var size = CodeStyle.diffSize
    @ScaledMetric(relativeTo: .footnote) private var numberSize = CodeStyle.numberSize
    @Environment(\.accessibilityDifferentiateWithoutColor) private var signs

    var body: some View {
        let _ = BodyCount.hit("DiffBlock")
        let texts = DiffTexts(spans: spans, digits: digits, signs: signs, dark: dark, size: size, numberSize: numberSize)
        let cells = rows.map { sideBySide ? pair(pairs[$0], texts) : unified($0, texts) }
        let width = minWidth.map { min in
            sideBySide ? column * 2 + 1 : wrap ? min : cells.reduce(min) { w, row in max(w, row.last.map { $0.inset + ($0.text?.width ?? 0) + Space.m } ?? 0) }
        }
        let drawn = DrawnRows(rows: cells, rowHeight: rowHeight, width: width, window: wrap ? nil : minWidth.map { (scrollX, $0) })
            .overlay(alignment: .topLeading) { pinnedGutter(texts) }
        Group {
            if let actions {
                drawn
                    .overlay(alignment: .topLeading) { ZStack(alignment: .topLeading) { overlay(actions) } }
                    .contentShape(Rectangle())
                    .onTapGesture(coordinateSpace: .local) { actions.tapped(line(at: $0)) }
                    .onLinePress(began: { if let i = line(at: $0) { actions.pressed(i) } }, moved: { if let i = line(at: $0) { actions.dragged(i) } }, ended: {})
            } else {
                drawn
            }
        }
        .onAppear { shown.forEach(spans.need) }
        .accessibilityElement(children: .contain)
        .accessibilityChildren {
            ForEach(shown, id: \.self) { i in
                if lines[i].kind == .hunk {
                    Button(FoldRow.title(hidden(i))) { actions?.tapped(i) }
                } else {
                    Text(DiffRow.spoken(lines[i]))
                }
            }
        }
    }

    private func index(_ row: Int) -> (line: Int, part: Range<Int>?) {
        layout.map { ($0[row].line, $0[row].range) } ?? (row, nil)
    }

    /// The line under `point`: a side-by-side half's own, or the unified row's.
    private func line(at point: CGPoint) -> Int? {
        let count = sideBySide ? pairs.count : layout?.count ?? lines.count
        let row = (rows.lowerBound + Int((point.y / rowHeight).rounded(.down))).clamped(to: 0...max(count - 1, 0))
        guard sideBySide else { return index(row).line }
        let pair = pairs[row]
        if let left = pair.left, lines[left].kind == .hunk { return left }
        return point.x < column ? pair.left : pair.right
    }

    private func y(_ row: Int) -> CGFloat { CGFloat(row - rows.lowerBound) * rowHeight }

    @ViewBuilder
    private func overlay(_ actions: DiffActions) -> some View {
        if let mark, rows.contains(mark.row) {
            Color.clear.frame(width: 1, height: rowHeight).offset(y: y(mark.row)).id(Mark.id)
        }
        ForEach(rows.filter(startsFold), id: \.self) { row in
            FoldRow(count: hidden(lineIndex(row)), gutter: gutterWidth)
                .frame(width: minWidth, height: rowHeight * 2)
                .offset(x: scrollX, y: y(row))
                // The rows take its taps: a button would catch those on the line beside it too.
                .allowsHitTesting(false)
        }
        if let handles {
            PickHandles(handles: handles, range: rows, x: codeX, rowHeight: rowHeight, moved: actions.handleMoved, ended: actions.handleEnded)
        }
    }

    /// The lines this block shows, in order, each once.
    private var shown: [Int] {
        if sideBySide { return rows.flatMap { r in [pairs[r].left, pairs[r].right].compactMap { $0 } } }
        var out: [Int] = []
        for r in rows where out.last != index(r).line { out.append(index(r).line) }
        return out
    }

    private func lineIndex(_ row: Int) -> Int { sideBySide ? pairs[row].left ?? pairs[row].right ?? 0 : index(row).line }

    /// The first of a fold's two rows.
    private func startsFold(_ row: Int) -> Bool {
        let i = lineIndex(row)
        return lines[i].kind == .hunk && (row == 0 || lineIndex(row - 1) != i)
    }

    private func hidden(_ hunk: Int) -> Int { DiffRows.hidden(above: hunk, in: lines)?.count ?? 0 }

    private func isPicked(_ i: Int) -> Bool { picked?.contains(i) == true && lines[i].kind != .hunk }

    private func unified(_ row: Int, _ texts: DiffTexts) -> [Cell] {
        let (i, part) = index(row)
        let line = lines[i]
        guard line.kind != .hunk else { return [] }
        return cells(i, .one, texts, part: part, indent: layout?[row].indent ?? 0)
    }

    private func cells(_ i: Int, _ gutter: CodeStyle.Gutter, _ texts: DiffTexts, part: Range<Int>? = nil, indent: Int = 0, x: CGFloat = 0, width: CGFloat? = nil) -> [Cell] {
        self.gutter(i, gutter, texts, first: (part?.lowerBound ?? 0) == 0, x: x, width: width)
            + [Cell(x: x, width: width, text: texts.row(lines[i], part: part), inset: codeX + CGFloat(indent) * DrawnText.advance(size))]
    }

    /// The row's tints and its number, blank on a wrapped line's later rows.
    private func gutter(_ i: Int, _ gutter: CodeStyle.Gutter, _ texts: DiffTexts, first: Bool, x: CGFloat = 0, width: CGFloat? = nil) -> [Cell] {
        let line = lines[i]
        var out: [Cell] = []
        if !oneSided, let fill = DiffRow.fill(line.kind) {
            out.append(Cell(x: x, width: width, fill: DrawnText.cgColor(fill.row.rgba(dark: dark))))
            out.append(Cell(x: x, width: gutterWidth, fill: DrawnText.cgColor(fill.gutter.rgba(dark: dark))))
        }
        if isPicked(i) {
            out.append(Cell(x: x, width: width, fill: DrawnText.cgColor(CodeStyle.pickFill.rgba(dark: dark))))
            out.append(Cell(x: x, width: 3, fill: DrawnText.cgColor(Palette.accent.rgba(dark: dark))))
        }
        if first { out.append(Cell(x: x, width: gutterWidth, text: texts.number(line, gutter), inset: Space.m)) }
        return out
    }

    private var gutterWidth: CGFloat { CodeStyle.gutterWidth(digits: digits, size: numberSize) }
    private var codeX: CGFloat { CodeStyle.codeX(digits: digits, size: numberSize) }

    /// A unified diff's numbers, kept at the left edge once the code scrolls sideways; side by side, the right half's
    /// numbers sit mid-row, so neither half's are kept.
    @ViewBuilder
    private func pinnedGutter(_ texts: DiffTexts) -> some View {
        if !sideBySide, !wrap, scrollX > 0 {
            PinnedGutter(
                rows: rows.map { row in
                    let i = index(row).line
                    return lines[i].kind == .hunk ? [] : gutter(i, .one, texts, first: true)
                }, rowHeight: rowHeight, width: codeX, x: scrollX, ground: DrawnText.cgColor(ground.rgba(dark: dark)))
        }
    }

    private func pair(_ pair: SplitRow, _ texts: DiffTexts) -> [Cell] {
        if let i = pair.left, lines[i].kind == .hunk { return [] }
        func half(_ index: Int?, _ side: CodeStyle.Gutter, x: CGFloat) -> [Cell] {
            guard let index else { return [Cell(x: x, width: column, fill: DrawnText.cgColor(Palette.fill2.rgba(dark: dark)))] }
            return cells(index, side, texts, x: x, width: column)
        }
        return half(pair.left, .old, x: 0) + [Cell(x: column, width: 1, fill: DrawnText.cgColor(Palette.line.rgba(dark: dark)))]
            + half(pair.right, .new, x: column + 1)
    }
}

/// The unchanged lines folded away between two changes; a tap shows them.
@MainActor
private struct FoldRow: View {
    let count: Int
    let gutter: CGFloat

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: "arrow.up.and.line.horizontal.and.arrow.down").font(.system(size: 13)).frame(width: gutter)
            Text(Self.title(count)).font(TextStyle.footnote.weight(.medium).font).lineLimit(1).fixedSize()
            Palette.line.color.frame(height: Border.width)
        }
        .foregroundStyle(Palette.text3.color)
        .padding(.trailing, FlatRow.margin)
    }

    nonisolated static func title(_ count: Int) -> String { "\(count.formatted()) unchanged line\(count == 1 ? "" : "s")" }
}

/// A diff's drawn rows, from the cache `DiffSpans` keeps, plain until their colours land.
@MainActor
private struct DiffTexts {
    let spans: DiffSpans
    let digits: Int
    let signs: Bool
    let dark: Bool
    let size: CGFloat
    let numberSize: CGFloat

    func row(_ line: UnifiedLine, part: Range<Int>? = nil) -> DrawnText {
        spans.texts.text(DiffRowKey(row: line.id, part: part, dark: dark, size: size), coloured: spans.coloured(line.id)) {
            DrawnText(CodeStyle.diffRow(line, spans: spans.spans(line.id), dark: dark, part: part), size: size, color: Palette.text.rgba(dark: dark))
        }
    }

    func number(_ line: UnifiedLine, _ gutter: CodeStyle.Gutter) -> DrawnText {
        spans.texts.text(DiffRowKey(row: line.id, number: gutter, signs: signs, dark: dark, size: numberSize), coloured: true) {
            DrawnText(
                CodeStyle.diffNumber(line, gutter: gutter, digits: digits, signs: signs, dark: dark), size: numberSize, color: Palette.text3.rgba(dark: dark))
        }
    }
}

/// How a diff row reads and what it's filled with, the number column a shade stronger.
enum DiffRow {
    nonisolated static func spoken(_ line: UnifiedLine) -> String {
        let cut = line.cut ? ", cut" : ""
        return switch line.kind {
        case .hunk: line.text
        case .added: "Added line \(line.new ?? 0): \(line.text)\(cut)"
        case .deleted: "Deleted line \(line.old ?? 0): \(line.text)\(cut)"
        case .context: "Line \(line.new ?? 0): \(line.text)\(cut)"
        }
    }

    nonisolated static func fill(_ kind: UnifiedLine.Kind) -> (row: Token, gutter: Token)? {
        switch kind {
        case .added: (CodeStyle.addFill, CodeStyle.addGutter)
        case .deleted: (CodeStyle.delFill, CodeStyle.delGutter)
        case .hunk, .context: nil
        }
    }
}
