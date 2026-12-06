import DesignSystem
import Domain
import Foundation
import Stores
import SwiftUI
import Wire

/// A file of a commit, opened as that commit's diff.
struct CommitFileRoute: Hashable {
    let tree: String
    let sha: String
    let path: String
    let siblings: [String]
}

/// One commit: its message, author and time, and the files it changed.
@MainActor
struct CommitScreen: View {
    let host: HostModel
    let tree: String
    let sha: String
    @State private var detail: CommitDetail?
    @State private var error: String?

    init(host: HostModel, tree: String, sha: String) {
        self.host = host
        self.tree = tree
        self.sha = sha
        _detail = State(initialValue: host.git.cachedCommit(sha))
    }

    var body: some View {
        Group {
            if let detail {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        Text(detail.subject).font(TextStyle.title.font).foregroundStyle(Palette.text.color).padding(.top, Space.s)
                        if let body = detail.body {
                            Text(body).font(Typography.body).foregroundStyle(Palette.text2.color).textSelection(.enabled).padding(.top, Space.s)
                        }
                        author(detail).padding(.top, 10)
                        Text("\(detail.files.count) file\(detail.files.count == 1 ? "" : "s")")
                            .font(Typography.groupHeader).foregroundStyle(Palette.text2.color)
                            .padding(.top, Space.xl).padding(.horizontal, Space.xs).padding(.bottom, Space.s)
                        files(detail)
                    }
                    .padding(.horizontal, Space.l)
                    .padding(.bottom, Space.xl)
                }
            } else if let error {
                EmptyPane("Couldn't load the commit", systemImage: "exclamationmark.triangle", detail: error)
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .screenBackground()
        .navigationTitle(GitText.short(sha))
        #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
        #endif
        .toolbar {
            ToolbarItem(placement: .principal) {
                Text(GitText.short(sha)).font(.system(size: 15, weight: .medium, design: .monospaced)).foregroundStyle(Palette.text.color)
            }
            copyButton
        }
        .navigationDestination(for: CommitFileRoute.self) { r in
            DiffScreen(host: host, tree: r.tree, path: r.path, at: .commit(rev: r.sha), files: .list(r.siblings))
        }
        .task {
            guard detail == nil else { return }
            do {
                detail = try await host.git.commit(tree, sha: sha)
            } catch {
                self.error = ErrorText.describe(error, mac: host.name)
            }
        }
    }

    /// Without the system's capsule around it, which would make the 36pt circle a 44pt one.
    @ToolbarContentBuilder
    private var copyButton: some ToolbarContent {
        #if os(iOS) && compiler(>=6.2)
            if #available(iOS 26, *) {
                ToolbarItem(placement: .primaryAction) { copy }.sharedBackgroundVisibility(.hidden)
            } else {
                ToolbarItem(placement: .primaryAction) { copy }
            }
        #else
            ToolbarItem(placement: .primaryAction) { copy }
        #endif
    }

    private var copy: some View {
        CircleButton(.copy, label: "Copy commit \(GitText.short(sha))") {
            Pasteboard.copy(detail?.sha ?? sha)
            Haptics.success()
        }
    }

    private func author(_ detail: CommitDetail) -> some View {
        HStack(spacing: 6) {
            if let agent = AgentName.allCases.first(where: { AgentName.full($0.rawValue)?.caseInsensitiveCompare(detail.author) == .orderedSame }) {
                AgentTile(agent.rawValue, size: 16)
            }
            Text(detail.author)
            Text("·")
            Text(GitText.when(detail.at, now: .now))
        }
        .font(Typography.meta)
        .foregroundStyle(Palette.text2.color)
    }

    private func files(_ detail: CommitDetail) -> some View {
        let paths = detail.files.map(\.path)
        return LazyVStack(spacing: 0) {
            ForEach(detail.files, id: \.path) { f in
                NavigationLink(value: CommitFileRoute(tree: tree, sha: detail.sha, path: f.path, siblings: paths)) {
                    HStack(spacing: 0) {
                        FileRow(
                            path: f.path, oldPath: f.oldPath, status: f.status, added: f.added, removed: f.removed, binary: f.added == nil && f.status != .deleted)
                        Image(systemName: "chevron.right").font(.system(size: 12, weight: .regular)).foregroundStyle(Palette.text3.color).padding(.trailing, Space.m)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .overlay(alignment: .top) {
                    if f.path != detail.files.first?.path { RowSeparator() }
                }
            }
        }
        .clipShape(RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
        .cardBackground()
    }
}
