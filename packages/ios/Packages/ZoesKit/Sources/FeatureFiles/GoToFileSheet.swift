import DesignSystem
import Domain
import Stores
import SwiftUI

/// Fuzzy go-to-file over the tree's tracked and untracked files; changed files lead an empty query.
@MainActor
struct GoToFileSheet: View {
    @State var search: FileSearch
    let pick: (String) -> Void
    @FocusState private var focused: Bool

    var body: some View {
        VStack(spacing: 0) {
            Grabber().padding(.top, 6)
            field.padding(EdgeInsets(top: Space.m, leading: Space.l, bottom: 0, trailing: Space.l))
            results
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .presentationDetents([.large])
        .presentationDragIndicator(.hidden)
        .presentationCornerRadius(Radius.sheet)
        .presentationBackground(Palette.sheet.color)
        .task { search.start() }
        .onAppear { focused = true }
    }

    private var field: some View {
        HStack(spacing: 10) {
            Image(systemName: "magnifyingglass").font(.system(size: 14, weight: .medium)).foregroundStyle(Palette.text3.color)
            TextField("File name", text: $search.query)
                .textFieldStyle(.plain)
                .font(.system(size: 15, design: .monospaced))
                .focused($focused)
                .autocorrectionDisabled()
                .onSubmit { if let first = search.results.first { pick(first) } }
            #if os(iOS)
                .textInputAutocapitalization(.never)
            #endif
            if !search.query.isEmpty {
                Button { search.query = "" } label: { Image(systemName: "xmark").font(.system(size: 12, weight: .medium)).foregroundStyle(Palette.text3.color).hitTarget() }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Clear")
            }
        }
        .padding(.leading, Space.m)
        .padding(.trailing, Space.xs)
        .frame(height: 44)
        .background(Palette.surface.color, in: RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: Radius.card, style: .continuous).strokeBorder((focused ? Palette.text : Palette.line).color, lineWidth: Border.width))
        .background(RoundedRectangle(cornerRadius: Radius.card + 3, style: .continuous).fill(Palette.fill.color).padding(-3).opacity(focused ? 1 : 0))
    }

    @ViewBuilder
    private var results: some View {
        if search.results.isEmpty, !search.searching {
            Group {
                if let failure = search.failure {
                    EmptyState("Can't search", mood: .stuck, detail: failure)
                } else if search.query.isEmpty {
                    EmptyState("No files")
                } else {
                    EmptyState("No results for \u{201C}\(search.query)\u{201D}", detail: "Check the spelling, or try a shorter name.")
                }
            }
            .frame(maxHeight: .infinity)
        } else {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    SectionHeader(search.query.isEmpty ? "Files" : "Best matches")
                    GroupCard(search.results, id: \.self) { path in
                        Button { pick(path) } label: { SearchHitRow(hit: SearchHit(path: path, query: search.query)).equatable() }
                            .buttonStyle(.plain)
                    }
                }
                .padding(EdgeInsets(top: Space.l, leading: Space.l, bottom: Space.l, trailing: Space.l))
            }
            .scrollDismissesKeyboard(.immediately)
            .overlay(alignment: .top) {
                if search.searching { ProgressView().controlSize(.small).padding(.top, Space.xs) }
            }
        }
    }
}

@MainActor
struct SearchHitRow: View, Equatable {
    let hit: SearchHit

    var body: some View {
        HStack(spacing: Space.m) {
            FileTypeIcon(hit.name, size: 20)
            VStack(alignment: .leading, spacing: 2) {
                Text(Self.marked(hit.name, hit.marked, base: Palette.text2, marking: Palette.text, marked: .system(size: 17, weight: .bold)))
                    .font(.system(size: 17))
                    .lineLimit(1)
                if !hit.folder.isEmpty {
                    Text(Self.marked(hit.folder + "/", hit.folderMarked, base: Palette.text3, marking: Palette.text, marked: .system(size: 12, weight: .semibold, design: .monospaced)))
                        .font(Typography.branch)
                        .lineLimit(1)
                        .truncationMode(.head)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, Space.m)
        .padding(.vertical, Space.s)
        .frame(minHeight: RowHeight.double, alignment: .leading)
        .contentShape(Rectangle())
    }

    static func marked(_ text: String, _ marked: [Int], base: Token, marking: Token, marked font: Font) -> AttributedString {
        var out = AttributedString()
        let marked = Set(marked)
        for (i, c) in text.enumerated() {
            var piece = AttributedString(String(c))
            if marked.contains(i) {
                piece.foregroundColor = marking.color
                piece.font = font
                piece.underlineStyle = Text.LineStyle(pattern: .solid, color: Palette.accent.color)
            } else {
                piece.foregroundColor = base.color
            }
            out += piece
        }
        return out
    }
}
