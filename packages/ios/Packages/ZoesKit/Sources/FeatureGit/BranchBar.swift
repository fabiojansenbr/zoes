import DesignSystem
import Domain
import Stores
import SwiftUI

/// The branch, which opens History, and what there is to pull and push.
@MainActor
struct BranchBar: View {
    let store: GitStore
    let changes: TreeChanges
    let head: GitHead
    let mac: String
    @State private var forcing = false
    @Environment(\.isEnabled) private var isEnabled

    var body: some View {
        let force = GitText.forcePush(head)
        let pull = GitText.pull(head)
        let push = GitText.push(head)
        HStack(spacing: Space.s) {
            NavigationLink(value: Route.history(mac: mac, tree: changes.tree)) {
                HStack(spacing: 10) {
                    (head.detached ? Icon.draft : Icon.branch).image(size: 18).foregroundStyle(Palette.text2.color)
                    Text(GitText.branchName(head)).foregroundStyle(Palette.text.color).lineLimit(1).truncationMode(.middle)
                    Spacer(minLength: 0)
                }
                .frame(maxHeight: .infinity)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint("Opens History")
            if let pull { button(pull, "arrow.down") { run { await store.pull(changes.tree) } } }
            if let push {
                button(push, "arrow.up") {
                    if force != nil { forcing = true } else { run { await store.push(changes.tree) } }
                }
                .confirmationDialog(force?.title ?? "", isPresented: $forcing, titleVisibility: .visible) {
                    Button("Force Push", role: .destructive) { run { await store.push(changes.tree, lease: true) } }
                } message: {
                    Text(force?.message ?? "")
                }
            }
            if pull == nil, push == nil, head.upstream != nil {
                Text("Up to date").foregroundStyle(Palette.text3.color).padding(.trailing, Space.m)
            }
        }
        .font(TextStyle.groupHeader.weight(.medium).font)
        .disabled(changes.busy != nil)
        .padding(.leading, Space.l)
        .padding(.trailing, 6)
        .frame(height: 52)
        .glass(in: Capsule())
    }

    private func button(_ title: String, _ symbol: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: Space.xs) {
                Image(systemName: symbol).font(.system(size: 13, weight: .semibold))
                Text(title).font(TextStyle.groupHeader.font.monospacedDigit()).lineLimit(1)
            }
            .foregroundStyle(Palette.text.color)
            .padding(.horizontal, Space.m)
            .frame(height: 40)
            .background(Palette.fill.color, in: Capsule())
            .padding(.vertical, 2)
            .contentShape(Capsule())
        }
        .buttonStyle(.pressable)
        .fixedSize()
        .opacity(isEnabled && changes.busy == nil ? 1 : 0.4)
    }

    private func run(_ work: @escaping @MainActor () async -> Bool) {
        Haptics.tap()
        Task {
            if await work() { Haptics.success() } else { Haptics.warning() }
        }
    }
}
