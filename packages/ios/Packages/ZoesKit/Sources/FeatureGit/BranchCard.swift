import DesignSystem
import Domain
import Stores
import SwiftUI

@MainActor
struct BranchCard: View {
    let store: GitStore
    let changes: TreeChanges
    let head: GitHead
    let mac: String
    @State private var forcing = false

    var body: some View {
        let force = GitText.forcePush(head)
        HStack(spacing: 10) {
            NavigationLink(value: Route.history(mac: mac, tree: changes.tree)) {
                HStack(spacing: 10) {
                    (head.detached ? Icon.draft : Icon.branch).image(size: 16).foregroundStyle(Palette.text2.color)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(GitText.branchName(head)).font(.system(size: 14, weight: .medium, design: .monospaced)).foregroundStyle(Palette.text.color)
                            .lineLimit(1).truncationMode(.middle)
                        if let distance = GitText.distance(head) {
                            Text(distance).font(Typography.meta).foregroundStyle(Palette.text2.color).lineLimit(1)
                        }
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint("Opens History")
            if let pull = GitText.pull(head) {
                Button(GitText.plain(pull)) { run { await store.pull(changes.tree) } }
                    .buttonStyle(.action(.secondary, size: .small))
                    .accessibilityLabel(pull)
            }
            if let push = GitText.push(head) {
                Button(GitText.plain(push)) {
                    if force != nil { forcing = true } else { run { await store.push(changes.tree) } }
                }
                .buttonStyle(.action(.secondary, size: .small))
                .accessibilityLabel(push)
                .confirmationDialog(force?.title ?? "", isPresented: $forcing, titleVisibility: .visible) {
                    Button("Force Push", role: .destructive) { run { await store.push(changes.tree, lease: true) } }
                } message: {
                    Text(force?.message ?? "")
                }
            }
        }
        .disabled(changes.busy != nil)
        .padding(.horizontal, Space.m)
        .frame(minHeight: RowHeight.double)
        .cardBackground()
    }

    private func run(_ work: @escaping @MainActor () async -> Bool) {
        Haptics.tap()
        Task {
            if await work() { Haptics.success() } else { Haptics.warning() }
        }
    }
}
