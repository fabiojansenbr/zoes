import CodeView
import DesignSystem
import DiffModel
import Stores
import SwiftUI

/// Its own view, so typing redraws only it.
@MainActor
struct CommitComposer: View {
    let store: GitStore
    let changes: TreeChanges
    let draft: CommitDraft
    @FocusState private var focused: Bool
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    /// The desktop's `git.commit_all`, as pocketd reads it.
    private var commitAll: Bool { changes.head?.commitAll ?? true }

    var body: some View {
        let _ = BodyCount.hit("CommitComposer")
        let totals = changes.head?.totals ?? .init(files: 0, added: 0, removed: 0, staged: 0)
        let busy = changes.busy
        VStack(alignment: .leading, spacing: 0) {
            if let note = draft.note {
                Text(note).font(Typography.meta).foregroundStyle(Palette.amber.color).padding(.horizontal, Space.xl).padding(.top, Space.l)
            }
            FloatingBar {
                let layout = focused ? AnyLayout(VStackLayout(alignment: .trailing, spacing: 0)) : AnyLayout(HStackLayout(spacing: 0))
                layout {
                    TextField(
                        draft.amend ? "Message (empty keeps the last)" : "Commit message", text: Bindable(draft).message, axis: .vertical
                    )
                    .lineLimit(focused ? 2...6 : 1...1)
                    .textFieldStyle(.plain)
                    .focused($focused)
                    .font(Typography.body)
                    .padding(.leading, 18)
                    .padding(.trailing, focused ? 18 : Space.m)
                    .padding(.top, focused ? Space.l : 0)
                    .padding(.bottom, focused ? Space.s : 0)
                    .frame(maxWidth: .infinity, minHeight: CardButtonFace.height, alignment: .leading)
                    .contentShape(Rectangle())
                    .onTapGesture { focused = true }
                    Menu {
                        Group {
                            MenuChoice("Amend Last Commit", picked: draft.amend) { draft.amend.toggle() }
                            Button("Commit & Push") { commit(.push) }
                        }
                        .disabled(busy != nil)
                    } label: {
                        CommitLabel(
                            title: busy ?? (draft.amend ? "Amend" : "Commit"),
                            count: busy == nil && !draft.amend ? Composer.count(totals: totals, commitAll: commitAll) : 0,
                            ready: draft.amend || busy != nil || totals.files > 0 && draft.message.contains { !$0.isWhitespace })
                    } primaryAction: {
                        commit(draft.amend ? .amend : .commit)
                    }
                    .opensMenu()
                    .fixedSize()
                    .padding(6)
                }
                .composerCard()
            }
        }
        .animation(reduceMotion ? nil : .timingCurve(0.23, 1, 0.32, 1, duration: 0.24), value: focused)
    }

    private func commit(_ kind: CommitKind) {
        draft.commit(kind, store: store, changes: changes, askMessage: { focused = true }, dismissKeyboard: { focused = false })
    }
}

@MainActor
private struct CommitLabel: View {
    let title: String
    let count: Int
    /// Solid once a tap would commit; quiet until there's a message.
    let ready: Bool

    var body: some View {
        HStack(spacing: 6) {
            Text(title)
            if count > 0 { Text(count.formatted()).opacity(0.6) }
        }
        .modifier(CardButtonFace(ready: ready))
    }
}
