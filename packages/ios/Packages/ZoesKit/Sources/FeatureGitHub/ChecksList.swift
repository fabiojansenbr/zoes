import DesignSystem
import SwiftUI
import Wire

/// Each check of the PR, the failed ones first.
@MainActor
struct ChecksList: View {
    let pr: PullRequest

    var body: some View {
        GroupCard(Array(PullRequestText.orderedChecks(pr).enumerated()), id: \.offset) { CheckRow(run: $0.element) }
    }
}
