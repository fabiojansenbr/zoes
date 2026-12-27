import DesignSystem
import Stores
import SwiftUI
import Wire

@MainActor
struct MergeBar: View {
    let store: GitHubStore
    let model: TreePullRequest
    let pr: PullRequest
    let offline: Bool
    let cleanup: WorktreeCleanup?
    @Binding var deleteAfter: Bool
    @Binding var method: MergeMethod
    /// What the agent says while it resolves a conflict sent to it.
    let resolving: String?
    let merged: () -> Void

    @State private var merging = false

    var body: some View {
        PrBottomBar {
            VStack(alignment: .leading, spacing: 10) {
                if let status { MergeStatusLine(status: status) }
                HStack(spacing: Space.s) { action }
                if cleanup != nil, !pr.draft { deleteToggle }
            }
        }
        .confirmationDialog("Merge #\(pr.number) into \(pr.base)?", isPresented: $merging, titleVisibility: .visible) {
            let chosen = method
            Button(chosen.label) {
                Task {
                    await store.merge(model.tree, method: chosen)
                    if model.pr?.state == "MERGED" {
                        Haptics.success()
                        merged()
                    } else {
                        Haptics.warning()
                    }
                }
            }
        } message: {
            Text(deleteAfter && cleanup != nil ? "The branch stays; then the worktree is deleted." : "The branch stays.")
        }
    }

    @ViewBuilder
    private var action: some View {
        if pr.draft {
            Button {
                Haptics.tap()
                Task { await store.markReady(model.tree) }
            } label: {
                Text(model.busy ?? "Ready for review")
            }
            .buttonStyle(.action(.primary, fullWidth: true))
            .disabled(model.busy != nil || offline)
        } else if model.merging {
            HStack(spacing: Space.s) {
                GradientSpinner(size: 14)
                Text(model.busy ?? "")
            }
            .font(.system(size: 17, weight: .semibold))
            .foregroundStyle(Palette.textInverse.color)
            .frame(maxWidth: .infinity, minHeight: 44)
            .background(Palette.text.color, in: RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
            .accessibilityElement(children: .combine)
        } else {
            let ready = pr.gate == .ready && model.busy == nil && !offline
            HStack(spacing: 0) {
                Button { merging = true } label: {
                    HStack(spacing: Space.s) {
                        Icon.branch.image(size: 16)
                        Text(method.label)
                    }
                    .padding(.horizontal, Space.l)
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .disabled(!ready)
                Menu {
                    ForEach(MergeMethod.allCases, id: \.self) { choice in MenuChoice(choice.label, picked: choice == method) { method = choice } }
                } label: {
                    Icon.chevronDown.image(size: 14)
                        .frame(width: 48, height: 44)
                        .background(Palette.textInverse.color.opacity(0.12))
                        .overlay(alignment: .leading) { Palette.textInverse.color.opacity(0.2).frame(width: Border.width) }
                        .contentShape(Rectangle())
                }
                .opensMenu()
                .accessibilityLabel("Merge method")
                .accessibilityValue(method.label)
            }
            .buttonStyle(.plain)
            .font(.system(size: 17, weight: .semibold))
            .lineLimit(1)
            .foregroundStyle(Palette.textInverse.color)
            .background(Palette.text.color)
            .clipShape(RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
            .opacity(ready ? 1 : 0.45)
        }
    }

    private var status: PullRequestText.MergeStatus? {
        model.merging || pr.draft ? nil : PullRequestText.mergeStatus(pr, failure: model.mergeError, resolving: resolving)
    }

    private var deleteToggle: some View {
        Toggle(isOn: $deleteAfter) {
            Text("Delete the worktree after merging").textStyle(.meta).foregroundStyle(Palette.text2.color)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .hitTarget()
                .onTapGesture { deleteAfter.toggle() }
        }
        .toggleStyle(.switch)
        .tint(Palette.greenBar.color)
        .disabled(model.merging)
    }
}
