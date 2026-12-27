import DesignSystem
import SwiftUI
import Wire

/// The card's own header drawn as bars, so the title down to the branch land where their bars were.
@MainActor
struct PullRequestSkeleton: View {
    let branch: String?

    var body: some View {
        ScrollView {
            PrHeader(pr: Self.standIn, branch: branch, target: .none, now: 3600, markReady: nil)
                .redacted(reason: .placeholder)
                .grayscale(1)
                .shimmer()
                .padding(.horizontal, Space.l)
                .padding(.top, 6)
        }
        .scrollDisabled(true)
        .allowsHitTesting(false)
        .screenBackground()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Loading pull request")
    }

    /// The words only set how long the bars are.
    private static let standIn = PullRequest(
        number: 100, title: "Pull request title", url: "https://github.com/owner/repo/pull/100", state: "OPEN", draft: false, base: "main", head: "",
        checks: Checks(passed: 0, failed: 0, pending: 0), runs: [], reviews: [], requested: [], gate: .checking, threads: [],
        body: "What the pull request changes and why it does so, in a sentence or two that wrap onto a second line.",
        author: "author", createdAt: 1, additions: 100, deletions: 10)
}
