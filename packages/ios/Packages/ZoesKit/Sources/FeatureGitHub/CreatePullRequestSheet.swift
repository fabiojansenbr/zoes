import DesignSystem
import Stores
import SwiftUI
import Wire

@MainActor
struct CreatePullRequestSheet: View {
    let store: GitHubStore
    let model: TreePullRequest
    let newPr: NewPr
    let branches: (@MainActor () async throws -> BranchList)?
    /// Creating waits for the Mac.
    let offline: Bool

    @State private var title: String
    @State private var bodyText: String
    /// Nil opens it into the repository's default branch.
    @State private var base: String?
    @State private var error: String?
    @AppStorage("github.draft") private var draft = false
    @Environment(\.dismiss) private var dismiss

    init(store: GitHubStore, tree: String, newPr: NewPr, branches: (@MainActor () async throws -> BranchList)? = nil, offline: Bool = false) {
        self.store = store
        model = store.pullRequest(tree)
        self.newPr = newPr
        self.branches = branches
        self.offline = offline
        let filled = PullRequestText.fromCommits(newPr.commits)
        _title = State(initialValue: filled.title)
        _bodyText = State(initialValue: filled.body)
        _base = State(initialValue: newPr.base.map(PullRequestText.baseBranch))
    }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                SheetHeader("New pull request", cancel: { dismiss() })
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        SectionHeader("Title")
                        TextField("Title", text: $title)
                            .textFieldStyle(.plain)
                            .font(Typography.body)
                            .padding(.horizontal, Space.m)
                            .frame(height: 44)
                            .cardBackground()
                        TextField("What this changes, and why", text: $bodyText, axis: .vertical)
                            .textFieldStyle(.plain)
                            .font(Typography.body)
                            .padding(Space.m)
                            .frame(maxWidth: .infinity, minHeight: 120, alignment: .topLeading)
                            .cardBackground()
                            .padding(.top, Space.l)
                        options.padding(.top, Space.xl)
                        Text("Pushes the branch first.").textStyle(.meta).foregroundStyle(Palette.text2.color).padding(EdgeInsets(top: Space.s, leading: Space.xs, bottom: 0, trailing: 0))
                    }
                    .padding(.horizontal, Space.l)
                    .padding(.top, Space.s)
                }
                .scrollDismissesKeyboard(.interactively)
                footer
            }
            .background(Palette.sheet.color)
            .hidesNavigationBar()
        }
        .presentationBackground(Palette.sheet.color)
        .presentationCornerRadius(Radius.sheet)
        .presentationDragIndicator(.hidden)
        .interactiveDismissDisabled(model.busy != nil)
    }

    private var options: some View {
        GroupCard(["draft", "base"], id: \.self) { row in
            if row == "draft" {
                GroupRow("Draft", leading: { RowIcon(.draft) }, trailing: {
                    Toggle("Draft", isOn: $draft).labelsHidden().tint(Palette.greenBar.color)
                })
            } else {
                NavigationLink {
                    BasePicker(branches: branches, mac: store.macName, selection: $base)
                } label: {
                    GroupRow("Base", leading: { RowIcon(.branch) }, trailing: {
                        HStack(spacing: Space.s) {
                            Text(base ?? "Default").font(.system(size: 14, design: .monospaced)).foregroundStyle(Palette.text2.color)
                            Image(systemName: "chevron.right").font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.text3.color)
                        }
                    })
                }
                .buttonStyle(.plain)
            }
        }
    }

    private var footer: some View {
        VStack(spacing: Space.s) {
            if let error { Text(error).textStyle(.meta).foregroundStyle(Palette.red.color).frame(maxWidth: .infinity, alignment: .leading) }
            Button(action: create) {
                HStack(spacing: Space.s) {
                    Icon.prOpen.image(size: 16)
                    Text(PullRequestText.createLabel(draft: draft, busy: model.busy))
                }
            }
            .buttonStyle(.action(.primary, fullWidth: true))
            .disabled(title.trimmingCharacters(in: .whitespaces).isEmpty || model.busy != nil || offline)
        }
        .padding(.horizontal, Space.l)
    }

    private func create() {
        error = nil
        Task {
            do {
                _ = try await store.create(model.tree, title: title.trimmingCharacters(in: .whitespaces), body: bodyText, draft: draft, base: base)
                Haptics.success()
                dismiss()
            } catch {
                Haptics.warning()
                self.error = store.describe(error)
            }
        }
    }
}
