import DesignSystem
import Domain
import Stores
import SwiftUI

/// What one chat turn changed, from its start checkpoint to its end, read-only as a compare is: the chip under a turn's
/// answer opens it. `range` is `start..end`, which `git.compare` and `git.diff` read straight, with no merge-base.
@MainActor
struct TurnScreen: View {
    let host: HostModel
    let tree: String
    let range: String
    /// "Turn 3".
    let title: String
    /// The agent whose chat opened it, which takes quotes from its diffs.
    let chat: String?
    let open: ((Route) -> Void)?

    var body: some View {
        CompareList(host: host, tree: tree, against: range, turn: title)
            .screenBackground()
            .toolbar {
                ToolbarItem(placement: .principal) { GitTitle(title, branch: nil) }
            }
            .navigationTitle(title)
            #if os(iOS)
                .navigationBarTitleDisplayMode(.inline)
            #endif
            .navigationDestination(for: CompareFileRoute.self) { r in
                DiffScreen(host: host, tree: r.tree, path: r.path, at: .base(rev: r.against), files: .compare(against: r.against), chat: chat, open: open)
            }
    }
}
