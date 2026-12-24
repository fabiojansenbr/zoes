import DesignSystem
import DiffModel
import Observation
import Stores

/// Its own model, so typing redraws only the composer.
@MainActor
@Observable
final class CommitDraft {
    var message = ""
    var amend = false
    var note: String?

    func commit(_ kind: CommitKind, store: GitStore, changes: TreeChanges, askMessage: () -> Void, dismissKeyboard: () -> Void) {
        let totals = changes.head?.totals ?? .init(files: 0, added: 0, removed: 0, staged: 0)
        switch Composer.step(totals: totals, kind: kind, message: message, busy: changes.busy != nil, commitAll: changes.head?.commitAll ?? true) {
        case .skip:
            return
        case .askMessage:
            askMessage()
        case .stageFirst:
            note = "Stage the changes to commit first"
        case .run(let all, _):
            note = nil
            dismissKeyboard()
            let text = message
            let tree = changes.tree
            Haptics.tap()
            Task {
                // The message goes once the commit lands, so a failed push leaves Push N as the retry, not a second commit.
                guard await store.commit(tree, message: text, kind: kind == .amend ? .amend : .commit, all: all) else { return Haptics.warning() }
                message = ""
                amend = false
                if kind == .push, !(await store.push(tree)) { return Haptics.warning() }
                Haptics.success()
            }
        }
    }
}
