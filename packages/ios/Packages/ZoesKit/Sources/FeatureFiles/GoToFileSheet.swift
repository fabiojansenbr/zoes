import DesignSystem
import Domain
import Stores
import SwiftUI

/// Fuzzy go-to-file over the tree's tracked and untracked files; changed files lead an empty query.
@MainActor
struct GoToFileSheet: View {
    @State var search: FileSearch
    let pick: (String) -> Void
    @State private var searching = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            results
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .screenBackground()
                .navigationTitle("Go to file")
                #if os(iOS)
                    .navigationBarTitleDisplayMode(.inline)
                #endif
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Close", systemImage: "xmark") { dismiss() }
                    }
                }
                .searchable(text: $search.query, isPresented: $searching, prompt: "File name")
                .autocorrectionDisabled()
                #if os(iOS)
                    .textInputAutocapitalization(.never)
                #endif
                .onSubmit(of: .search) { if let first = search.results.first { pick(first) } }
        }
        .task { search.start() }
        .onAppear { searching = true }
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
