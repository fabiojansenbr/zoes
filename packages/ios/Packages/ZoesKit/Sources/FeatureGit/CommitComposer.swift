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

    /// The desktop's `git.commit_all`, as pocketd reads it.
    private var commitAll: Bool { changes.head?.commitAll ?? true }

    var body: some View {
        let _ = BodyCount.hit("CommitComposer")
        let totals = changes.head?.totals ?? .init(files: 0, added: 0, removed: 0, staged: 0)
        let busy = changes.busy
                VStack(alignment: .leading, spacing: 0) {
            if let note = draft.note {
                Text(note).font(Typography.meta).foregroundStyle(Palette.amber.color).padding(.horizontal, Space.l).padding(.top, Space.s)
            }
            TextField(
                draft.amend ? "Message (empty keeps the last)" : "Commit message", text: Bindable(draft).message, axis: .vertical
            )
            .lineLimit(1...6)
            .textFieldStyle(.plain)
            .focused($focused)
            .font(Typography.body)
            .padding(EdgeInsets(top: 13, leading: Space.l, bottom: 6, trailing: Space.l))
            .frame(minHeight: 42, alignment: .topLeading)
            HStack {
                Spacer(minLength: 0)
                CommitButton(
                    title: draft.amend && busy == nil ? "Amend" : Composer.label(totals: totals, busy: busy, commitAll: commitAll),
                    held: draft.menuOpen,
                    tap: { commit(draft.amend ? .amend : .commit) },
                    hold: {
                        guard busy == nil else { return }
                        Haptics.tap()
                        draft.menuOpen = true
                    })
            }
            .padding(EdgeInsets(top: Space.xs, leading: Space.s, bottom: Space.s, trailing: Space.s))
        }
        .raised(in: RoundedRectangle(cornerRadius: Radius.composer, style: .continuous), fill: Palette.surface)
        .padding(.horizontal, Space.l)
        .padding(.bottom, Space.xs)
        .background(alignment: .bottom) {
            LinearGradient(colors: [Palette.bg.color.opacity(0), Palette.bg.color], startPoint: .top, endPoint: UnitPoint(x: 0.5, y: 0.4))
                .frame(height: 200)
                .allowsHitTesting(false)
        }
    }

    private func commit(_ kind: CommitKind) {
        draft.commit(kind, store: store, changes: changes, askMessage: { focused = true }, dismissKeyboard: { focused = false })
    }
}

@MainActor
private struct CommitButton: View {
    let title: String
    let held: Bool
    let tap: () -> Void
    let hold: () -> Void

    var body: some View {
        Text(title)
            .font(.system(size: 14, weight: .semibold))
            .foregroundStyle(Palette.textInverse.color)
            .lineLimit(1)
            .padding(.horizontal, Space.m)
            .frame(height: 32)
            .background(Palette.text.color, in: Capsule(style: .circular))
            .overlay {
                if held { Capsule(style: .circular).strokeBorder(Palette.text.color, lineWidth: 1.5).padding(-3) }
            }
            .contentShape(Capsule(style: .circular))
            .onTapGesture(perform: tap)
            .onLongPressGesture(minimumDuration: 0.4, perform: hold)
            .accessibilityElement()
            .accessibilityLabel(title)
            .accessibilityAddTraits(.isButton)
            .accessibilityAction(named: "More Commit Options", hold)
    }
}
