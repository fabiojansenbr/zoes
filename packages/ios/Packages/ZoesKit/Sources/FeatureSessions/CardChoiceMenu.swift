import DesignSystem
import SwiftUI

struct CardChoice: Identifiable {
    let id: String
    let title: String
    var hint: String?
    var mono = false
    var checked = false
    let leading: AnyView
    let action: @MainActor () -> Void
}

/// For rows `MenuItem` can't draw: a custom leading view or a mono title.
@MainActor
struct CardChoiceMenu: View {
    let groups: [[CardChoice]]
    var width: CGFloat? = 300

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.card, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(groups.enumerated()), id: \.offset) { index, group in
                if index > 0 { Palette.fill2.color.frame(height: 8).overlay(alignment: .top) { Palette.line.color.frame(height: Border.width) } }
                ForEach(Array(group.enumerated()), id: \.element.id) { row, choice in
                    CardChoiceRow(choice: choice).overlay(alignment: .top) {
                        if row > 0 { Palette.line.color.frame(height: Border.width) }
                    }
                }
            }
        }
        .scrollsPastPopoverRoom()
        .frame(width: width)
        .background(Palette.menu.color, in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
        .floatingShadow()
    }
}

@MainActor
private struct CardChoiceRow: View {
    let choice: CardChoice

    var body: some View {
        Button(action: choice.action) {
            HStack(spacing: 11) {
                choice.leading.frame(width: 20)
                VStack(alignment: .leading, spacing: 3) {
                    Text(choice.title)
                        .font(choice.mono ? .system(size: 16, weight: .medium, design: .monospaced) : choice.hint == nil ? Typography.body : Typography.rowTitle)
                        .lineLimit(1)
                    if let hint = choice.hint { Text(hint).font(Typography.meta).foregroundStyle(Palette.text2.color) }
                }
                Spacer(minLength: Space.s)
                if choice.checked { Image(systemName: "checkmark").font(.system(size: 14, weight: .semibold)) }
            }
            .foregroundStyle(Palette.text.color)
            .padding(.horizontal, 14)
            .padding(.vertical, choice.hint == nil ? 0 : Space.s)
            .frame(minHeight: choice.hint == nil ? RowHeight.single : RowHeight.double)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(choice.checked ? .isSelected : [])
    }
}
