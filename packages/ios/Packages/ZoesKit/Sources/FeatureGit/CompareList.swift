import DesignSystem
import Stores
import SwiftUI
import Wire

/// A file of a compare, opened as its diff against the ref.
struct CompareFileRoute: Hashable {
    let tree: String
    let against: String
    let path: String
}

/// What a tree committed since it left `against`, read-only: no swipes, no composer, no staging. Rows are a lazy stack,
/// loading the next page near the end.
@MainActor
struct CompareList: View {
    let host: HostModel
    let tree: String
    let against: String
    @Binding var collapsed: Bool
    /// `against` names nothing; the screen falls back to the base.
    var missing: () -> Void = {}
    @ScaledMetric(relativeTo: .body) private var rowHeight: CGFloat = GitMetrics.flatRow

    var body: some View {
        let store = host.git
        let compare = store.compare(tree, against: against)
        let rev = store.changes(tree).head?.rev
        ScrollView {
            if let totals = compare.totals, !compare.files.isEmpty {
                LazyVStack(spacing: 0) {
                    ChangesTitle(title: "vs \(against)", files: totals.files, added: totals.added, removed: totals.removed).padding(.bottom, Space.m)
                    ForEach(compare.files, id: \.path) { f in
                        NavigationLink(value: CompareFileRoute(tree: tree, against: against, path: f.path)) {
                            FlatFileRow(
                                path: f.path, status: f.status,
                                added: f.added, removed: f.removed, binary: f.added == nil && f.status != .deleted)
                                .padding(.trailing, FlatRow.margin)
                                .frame(maxHeight: .infinity)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(RowPress())
                        .frame(height: rowHeight)
                        .overlay(alignment: .top) { if f.path != compare.files.first?.path { RowSeparator(inset: GitMetrics.textInset) } }
                    }
                    if compare.nextCursor != nil {
                        ProgressView().frame(maxWidth: .infinity).padding(.vertical, Space.l)
                            .onAppear { Task { await store.loadCompare(tree, against: against, more: true) } }
                    }
                }
                .padding(.bottom, Space.xl)
            }
        }
        .overlay {
            if compare.missing {
                EmptyPane("Can't find \(against)", systemImage: "questionmark.folder", detail: "No branch or commit has that name.")
            } else if compare.totals == nil, let error = compare.error {
                EmptyPane("Couldn't compare with \(against)", systemImage: "exclamationmark.triangle", detail: error) {
                    Task { await store.loadCompare(tree, against: against) }
                }
            } else if compare.totals == nil {
                VStack(spacing: Space.s) {
                    ProgressView()
                    Text("Comparing…").foregroundStyle(Palette.text3.color)
                }
            } else if compare.files.isEmpty {
                EmptyPane("No differences with \(against)", systemImage: "checkmark.circle")
            }
        }
        .collapsesTitle($collapsed)
        .refreshable { await store.loadCompare(tree, against: against) }
        .task(id: CompareLoad(against: against, rev: rev)) {
            await store.loadCompare(tree, against: against)
            if compare.missing { missing() }
        }
    }

    private struct CompareLoad: Equatable {
        let against: String
        let rev: String?
    }
}
