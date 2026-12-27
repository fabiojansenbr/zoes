import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

/// Without `canChooseSource` (workspace.v1) only a new branch off the default base can be made.
@MainActor
struct WorktreeFields: View {
    @Binding var draft: NewSessionDraft
    let branches: BranchList?
    var branchError: String?
    var retryBranches: () -> Void = {}
    let canChooseSource: Bool
    let taken: Set<String>

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if canChooseSource {
                label("From")
                Picker("From", selection: Binding(get: { kind }, set: pick)) {
                    Text("New Branch").tag("new")
                    Text("Branch").tag("branch")
                    Text("Pull Request").tag("pr")
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                Color.clear.frame(height: Space.xl)
            }
            switch draft.source {
            case .new:
                label("Name")
                FieldBox(text: $draft.name, prompt: namePlaceholder, mono: true)
                if canChooseSource {
                    Color.clear.frame(height: Space.m)
                    NavigationLink {
                        BranchPicker(title: "Base", branches: branches, error: branchError, retry: retryBranches, allowDefault: true, selection: $draft.base)
                    } label: {
                        pushRow("Base", value: draft.base ?? "Default")
                    }
                    .buttonStyle(.plain)
                }
            case .branch(let branch):
                NavigationLink {
                    BranchPicker(title: "Branch", branches: openable, error: branchError, retry: retryBranches, allowDefault: false, selection: Binding(
                        get: { branch.isEmpty ? nil : branch }, set: { draft.source = .branch($0 ?? "") }))
                } label: {
                    pushRow("Branch", value: branch.isEmpty ? "Choose" : branch)
                }
                .buttonStyle(.plain)
            case .pr(let typed):
                label("Number or link")
                FieldBox(text: Binding(get: { typed }, set: { draft.source = .pr($0) }), prompt: "Number or link", mono: true)
            }
        }
    }

    private func label(_ text: String) -> some View {
        Text(text).font(Typography.groupHeader).foregroundStyle(Palette.text2.color).padding(EdgeInsets(top: 0, leading: Space.xs, bottom: Space.s, trailing: 0))
    }

    private func pushRow(_ title: String, value: String) -> some View {
        GroupRow(title, leading: { Icon.branch.image(size: 18).foregroundStyle(Palette.text2.color).frame(width: 20) }, trailing: { RowValue(value) })
            .cardBackground()
    }

    private var openable: BranchList? {
        branches.map { list in
            let open = Set(WorktreeName.openable(remote: list.remote.map(\.name)))
            return BranchList(current: list.current, local: list.local, remote: list.remote.filter { open.contains($0.name) })
        }
    }

    private var namePlaceholder: String {
        draft.prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || draft.base != nil
            ? draft.worktreeName(taken: taken) : "Named from your prompt"
    }

    private var kind: String {
        switch draft.source {
        case .new: "new"
        case .branch: "branch"
        case .pr: "pr"
        }
    }

    private func pick(_ id: String) {
        switch id {
        case "branch": draft.source = .branch("")
        case "pr": draft.source = .pr("")
        default: draft.source = .new
        }
    }
}

@MainActor
private struct FieldBox: View {
    @Binding var text: String
    let prompt: String
    let mono: Bool
    @FocusState private var focused: Bool

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.card, style: .continuous)
        TextField(prompt, text: $text, prompt: Text(prompt).foregroundStyle(Palette.text3.color))
            .textFieldStyle(.plain)
            .font(.system(size: mono ? 14 : 15, weight: mono ? .medium : .regular, design: mono ? .monospaced : .default))
            .foregroundStyle(Palette.text.color)
            .tint(Palette.accent.color)
            .focused($focused)
            .plainEntry()
            .padding(.horizontal, Space.m)
            .frame(height: 44)
            .background(Palette.surface.color, in: shape)
            .overlay(shape.strokeBorder((focused ? Palette.text : Palette.line).color, lineWidth: Border.width))
            .overlay(shape.inset(by: -1.5).strokeBorder(Palette.fill.color, lineWidth: focused ? 3 : 0))
    }
}

extension View {
    /// A field for names, branches and links: no capitals, no corrections.
    func plainEntry() -> some View {
        #if os(iOS)
            textInputAutocapitalization(.never).autocorrectionDisabled()
        #else
            autocorrectionDisabled()
        #endif
    }
}
