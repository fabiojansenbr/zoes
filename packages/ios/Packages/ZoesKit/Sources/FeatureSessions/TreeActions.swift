import DesignSystem
import Stores
import SwiftUI

@MainActor
struct TreeActions: ViewModifier {
    let tree: HomeList.Tree
    let project: String
    let canManage: Bool
    @Binding var making: Making?
    @Binding var action: RowAction?
    var open = false

    func body(content: Content) -> some View {
        content
            .swipe([SwipeButton(title: "New Session", icon: .newSession, tint: Palette.accent.color) { newSession() }] + Self.manage(tree, canManage: canManage, action: $action).map(SwipeButton.init), open: open)
            .contextMenu { ChoiceButtons([Choice(title: "New Session Here", icon: .newSession, action: newSession)] + Self.manage(tree, canManage: canManage, action: $action)) }
    }

    private func newSession() {
        making = .session(project: .path(project), place: Self.place(tree))
    }

    static func manage(_ tree: HomeList.Tree, canManage: Bool, action: Binding<RowAction?>) -> [Choice] {
        guard canManage else { return [] }
        let rename = Choice(title: "Rename", icon: .edit) { action.wrappedValue = .rename(tree) }
        guard tree.kind != .own else { return [rename] }
        return [rename, Choice(title: "Delete", icon: .trash, destructive: true) { action.wrappedValue = .delete(tree) }]
    }

    static func place(_ tree: HomeList.Tree) -> NewSessionDraft.Place {
        tree.kind == .local ? .local(tree.id) : .tree(tree.id)
    }
}
