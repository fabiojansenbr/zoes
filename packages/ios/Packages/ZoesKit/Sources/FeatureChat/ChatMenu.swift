import DesignSystem
import SwiftUI

enum ChatOverlay: Hashable {
    case context, goal, model, effort
    case background
}

struct ChatMenuItem: Identifiable {
    var id: String { title }
    let title: String
    /// A hint read only while the menu shows, so what it reads doesn't redraw the chat.
    var liveHint: (@MainActor () -> String?)?
    var icon: Icon?
    var destructive = false
    let action: @MainActor () -> Void
}

/// Drawn, not a system menu, for what its header says in full.
@MainActor
struct ChatMenu<Header: View>: View {
    let items: [ChatMenuItem]
    @ViewBuilder let header: Header

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.card, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            header
            ForEach(items) { item in
                Button(action: item.action) {
                    HStack(spacing: 10) {
                        Text(item.title).font(.system(size: 17))
                        Spacer(minLength: Space.s)
                        if let icon = item.icon {
                            icon.image(size: 16).font(.system(size: 14))
                                .foregroundStyle((item.destructive ? Palette.red : Palette.text2).color)
                        }
                    }
                    .foregroundStyle((item.destructive ? Palette.red : Palette.text).color)
                    .padding(.horizontal, 14)
                    .frame(minHeight: RowHeight.single)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .overlay(alignment: .top) {
                    Palette.line.color.frame(height: Border.width)
                }
            }
        }
        .scrollsPastPopoverRoom()
        .frame(width: 298)
        .background(Palette.menu.color, in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
        .floatingShadow()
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
