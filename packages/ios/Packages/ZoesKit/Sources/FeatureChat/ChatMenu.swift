import DesignSystem
import SwiftUI

enum ChatOverlay: Hashable {
    case more, context, goal, send, attach, model, access
    case background
}

struct ChatMenuItem: Identifiable {
    var id: String { title }
    let title: String
    var hint: String?
    var icon: Icon?
    var destructive = false
    let action: @MainActor () -> Void
}

@MainActor
struct ChatMenu<Header: View>: View {
    let items: [ChatMenuItem]
    var width: CGFloat? = 218
    @ViewBuilder let header: Header

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.card, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            header
            ForEach(Array(items.enumerated()), id: \.element.id) { index, item in
                Button(action: item.action) {
                    HStack(spacing: 10) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(item.title).font(.system(size: 17))
                            if let hint = item.hint { Text(hint).font(.system(size: 13)).foregroundStyle(Palette.text2.color) }
                        }
                        Spacer(minLength: Space.s)
                        if let icon = item.icon {
                            icon.image(size: 16).font(.system(size: 14))
                                .foregroundStyle((item.destructive ? Palette.red : Palette.text2).color)
                        }
                    }
                    .foregroundStyle((item.destructive ? Palette.red : Palette.text).color)
                    .padding(.horizontal, 14)
                    .padding(.vertical, item.hint == nil ? 0 : Space.s)
                    .frame(minHeight: item.hint == nil ? RowHeight.single : RowHeight.double)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .overlay(alignment: .top) {
                    if index > 0 || !(header is EmptyView) { Palette.line.color.frame(height: Border.width) }
                }
            }
        }
        .frame(width: width)
        .background(Palette.menu.color, in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
        .floatingShadow()
    }
}

extension ChatMenu where Header == EmptyView {
    init(items: [ChatMenuItem], width: CGFloat? = 218) {
        self.init(items: items, width: width) { EmptyView() }
    }
}

extension View {
    func dismissesOverlay(_ overlay: Binding<ChatOverlay?>) -> some View {
        self.overlay {
            if overlay.wrappedValue != nil {
                Color.clear.contentShape(Rectangle()).onTapGesture { overlay.wrappedValue = nil }
            }
        }
    }
}
