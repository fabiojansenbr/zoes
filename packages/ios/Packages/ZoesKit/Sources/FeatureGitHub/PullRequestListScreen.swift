import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

/// A project's PRs, one per worktree that has one, as the Mac last heard from gh.
@MainActor
struct PullRequestListScreen: View {
    let store: GitHubStore
    let mac: String
    var macName = ErrorText.unnamedMac
    let project: String
    var projectName = ""
    var load = true

    @State private var error: String?

    var body: some View {
        let items = store.lists[project]
        let problem = store.listProblems[project]
        Group {
            if let items, !items.isEmpty {
                ScrollView {
                    VStack(spacing: Space.m) {
                        if let problem { problemBanner(problem) }
                        GroupCard(items, id: \.tree) { item in
                            NavigationLink(value: Route.pullRequest(mac: mac, tree: item.tree)) { PullRequestRow(item: item) }.buttonStyle(.plain)
                        }
                    }
                    .padding(.horizontal, Space.l)
                    .padding(.top, Space.s)
                }
                .screenBackground()
                .refreshable { await reload() }
            } else if let problem {
                Pullable(refresh: reload) { GhProblemView(problem: problem, mac: macName) { Task { await reload() } } }
            } else if items != nil {
                Pullable(refresh: reload) {
                    PrEmpty(title: "No pull requests", detail: "No worktree of this project has an open pull request.")
                }
            } else if let error {
                Pullable(refresh: reload) {
                    PrEmpty(title: "Couldn't load pull requests", mood: .stuck, detail: error, actionTitle: "Try Again") { Task { await reload() } }
                }
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity).screenBackground()
            }
        }
        .inlineTitle("Pull Requests", subtitle: projectName)
        .task(id: project) { if load { await reload() } }
    }

    private func problemBanner(_ problem: GhState) -> some View {
        let (title, _) = GhProblemView.text(problem, mac: macName)
        return Banner("\(title) · this list isn't kept fresh", leading: .icon(.offline), actionTitle: "Check Again") { Task { await reload() } }
    }

    private func reload() async {
        do {
            try await store.recheckList(project)
            error = nil
        } catch {
            self.error = store.describe(error)
        }
    }
}
