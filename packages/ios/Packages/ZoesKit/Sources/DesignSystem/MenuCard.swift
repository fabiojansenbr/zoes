import SwiftUI

public struct MenuItem: Identifiable {
    public let id: String
    let title: String
    let hint: String?
    let icon: Icon?
    let iconTint: Token?
    let checked: Bool
    let destructive: Bool
    let detail: String?
    let action: @MainActor () -> Void

    public init(
        _ title: String, hint: String? = nil, icon: Icon? = nil, iconTint: Token? = nil, checked: Bool = false, destructive: Bool = false,
        detail: String? = nil, action: @escaping @MainActor () -> Void
    ) {
        id = title
        self.title = title
        self.hint = hint
        self.icon = icon
        self.iconTint = iconTint
        self.checked = checked
        self.destructive = destructive
        self.detail = detail
        self.action = action
    }
}

public struct MenuSection: Identifiable {
    public let id: Int
    let title: String?
    let leadingChecks: Bool
    let items: [MenuItem]

    public init(_ title: String? = nil, leadingChecks: Bool = false, items: [MenuItem]) {
        id = items.map(\.id).hashValue
        self.title = title
        self.leadingChecks = leadingChecks
        self.items = items
    }
}

/// The gallery's drawing of a system menu, which doesn't render off iOS.
@MainActor
public struct MenuCard: View {
    let sections: [MenuSection]
    let width: CGFloat?

    public init(_ sections: [MenuSection], width: CGFloat? = 240) {
        self.sections = sections
        self.width = width
    }

    public var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.card, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(sections.enumerated()), id: \.element.id) { index, section in
                if index > 0 {
                    Palette.fill2.color.frame(height: 8).overlay(alignment: .top) { Palette.line.color.frame(height: Border.width) }
                }
                if let title = section.title {
                    Text(title).font(TextStyle.meta.weight(.semibold).font).foregroundStyle(Palette.text2.color)
                        .padding(EdgeInsets(top: 10, leading: 14, bottom: 6, trailing: 14))
                }
                ForEach(Array(section.items.enumerated()), id: \.element.id) { row, item in
                    MenuRow(item: item, leadingCheck: section.leadingChecks)
                        .overlay(alignment: .top) {
                            if row > 0 { Palette.line.color.frame(height: Border.width) }
                        }
                }
            }
        }
        .frame(minWidth: 220)
        .frame(width: width)
        .background(Palette.menu.color, in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
        .floatingShadow()
    }
}

@MainActor
private struct MenuRow: View {
    let item: MenuItem
    let leadingCheck: Bool

    private var iconTrailing: Bool { item.hint == nil && !leadingCheck }

    private var iconColor: Color { (item.iconTint ?? (item.destructive ? Palette.red : item.checked ? Palette.text : Palette.text2)).color }

    var body: some View {
        Button(action: item.action) {
            HStack(spacing: item.hint == nil ? 10 : 12) {
                if leadingCheck {
                    Image(systemName: "checkmark").font(.system(size: 13, weight: .semibold)).opacity(item.checked ? 1 : 0).frame(width: 18, alignment: .leading)
                }
                if let icon = item.icon, !iconTrailing {
                    icon.image(size: 18).font(.system(size: 16)).frame(width: 22).foregroundStyle(iconColor)
                }
                VStack(alignment: .leading, spacing: 3) {
                    Text(item.title).font(item.hint == nil ? Typography.body : Typography.rowTitle)
                    if let hint = item.hint { Text(hint).font(Typography.meta).foregroundStyle(Palette.text2.color) }
                }
                Spacer(minLength: Space.s)
                if let detail = item.detail { Text(detail).font(Typography.body).foregroundStyle(Palette.text3.color) }
                if let icon = item.icon, iconTrailing {
                    icon.image(size: 16).font(.system(size: 14)).foregroundStyle(iconColor)
                }
                if item.checked && !leadingCheck { Image(systemName: "checkmark").font(.system(size: 14, weight: .semibold)) }
            }
            .foregroundStyle((item.destructive ? Palette.red : Palette.text).color)
            .padding(.horizontal, 14)
            .padding(.vertical, item.hint == nil ? 0 : Space.s)
            .frame(minHeight: item.hint == nil ? RowHeight.single : RowHeight.double)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(item.checked ? .isSelected : [])
    }
}
