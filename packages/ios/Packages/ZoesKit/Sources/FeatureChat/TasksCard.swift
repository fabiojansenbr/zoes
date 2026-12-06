import ChatModel
import DesignSystem
import SwiftUI

@MainActor
struct TasksCard: View {
    let todos: [Todo]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.s) {
                Icon.todo.image(size: 14).font(.system(size: 13, weight: .medium))
                Text("Tasks").font(.system(size: 15, weight: .semibold))
                Spacer()
                Text(todoProgress(todos)).font(.system(size: 13, weight: .medium)).foregroundStyle(Palette.text2.color)
            }
            .foregroundStyle(Palette.text.color)
            .padding(.horizontal, Space.m)
            .frame(minHeight: RowHeight.single)
            ForEach(Array(todos.enumerated()), id: \.offset) { _, todo in
                HStack(spacing: 10) {
                    mark(todo.status).frame(width: 14, height: 14)
                    Text(todo.text)
                        .strikethrough(todo.status == .done, color: Palette.line2.color)
                        .foregroundStyle((todo.status == .done ? Palette.text3 : Palette.text).color)
                }
                .font(.system(size: 15))
                .padding(.horizontal, Space.m)
                .padding(.vertical, Space.s)
                .frame(maxWidth: .infinity, minHeight: 36, alignment: .leading)
                .overlay(alignment: .top) { Palette.line.color.frame(height: Border.width) }
            }
        }
        .cardBackground()
        .padding(.vertical, 2)
    }

    @ViewBuilder
    private func mark(_ status: Todo.Status) -> some View {
        switch status {
        case .done: Seal(size: 14)
        case .active: StatusGlyph(.working, size: 12)
        case .pending: Circle().strokeBorder(Palette.text3.color, lineWidth: 1.2).frame(width: 7, height: 7)
        }
    }
}
