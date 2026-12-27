import DesignSystem
import Stores
import SwiftUI

@MainActor
struct TreeActions: ViewModifier {
    let tree: HomeList.Tree
    let canManage: Bool
    let newSession: @MainActor () -> Void
    @Binding var action: RowAction?

    func body(content: Content) -> some View {
        content
            .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                ForEach(Self.manage(tree, canManage: canManage, action: $action).reversed()) { choice in
                    Button(action: choice.action) { Label(choice.title, systemImage: choice.destructive ? "trash" : "pencil") }
                        .tint(choice.destructive ? Palette.redBar.color : SwipeTint.neutral)
                }
                Button(action: newSession) { Label("New Session", systemImage: Icon.newSession.systemName) }.tint(Palette.accent.color)
            }
            .contextMenu { ChoiceButtons([Choice(title: "New Session Here", icon: .newSession, action: newSession)] + Self.manage(tree, canManage: canManage, action: $action)) }
    }

    static func manage(_ tree: HomeList.Tree, canManage: Bool, action: Binding<RowAction?>) -> [Choice] {
        guard canManage else { return [] }
        let rename = Choice(title: "Rename", icon: .edit) { action.wrappedValue = .rename(tree) }
        guard tree.kind != .own else { return [rename] }
        return [rename, Choice(title: "Delete", icon: .trash, destructive: true) { action.wrappedValue = .delete(tree) }]
    }
}
