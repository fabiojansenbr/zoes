import SwiftUI

public struct TabItem: Identifiable, Hashable, Sendable {
    public var id: String { title }
    public let title: String
    public let icon: Icon
    /// Nil or 0 shows none.
    public let badge: Int?

    public init(_ title: String, icon: Icon, badge: Int? = nil) {
        self.title = title
        self.icon = icon
        self.badge = badge
    }
}

@MainActor
public struct TabBar: View {
    let items: [TabItem]
    let selected: String
    let select: (String) -> Void

    public init(_ items: [TabItem], selected: String, select: @escaping (String) -> Void) {
        self.items = items
        self.selected = selected
        self.select = select
    }

    /// Its height above the safe area, which a list under it keeps clear at its end.
    public static let height: CGFloat = itemHeight + 2 * inset + bottom
    private static let itemHeight: CGFloat = 54
    private static let inset: CGFloat = 4
    private static let bottom: CGFloat = 4

    @Namespace private var lens
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    /// A floating Liquid Glass capsule, as iOS 26's own tab bar: content scrolls on under it, and a lens sits on the
    /// selected item.
    public var body: some View {
        HStack(spacing: 0) {
            ForEach(items) { item in
                let on = item.id == selected
                Button {
                    withAnimation(reduceMotion ? nil : .spring(duration: 0.35, bounce: 0.2)) { select(item.id) }
                } label: {
                    VStack(spacing: 2) {
                        item.icon.image(size: 24).font(.system(size: 20))
                            .frame(height: 24)
                            .overlay(alignment: .topLeading) {
                                if let badge = item.badge, badge > 0 { TabBadge(count: badge).offset(x: 15, y: -4) }
                            }
                        Text(item.title).font(Typography.micro.weight(on ? .semibold : .medium))
                    }
                    .foregroundStyle((on ? Palette.accent : Palette.text).color)
                    .frame(width: 96, height: Self.itemHeight)
                    .background {
                        if on { Capsule(style: .continuous).fill(Palette.text.color.opacity(0.08)).matchedGeometryEffect(id: "lens", in: lens) }
                    }
                    .contentShape(Capsule(style: .continuous))
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(on ? .isSelected : [])
                .accessibilityValue(item.badge.map { "\($0) need you" } ?? "")
            }
        }
        .padding(Self.inset)
        .glass(in: Capsule(style: .continuous), interactive: true)
        .overlay(Capsule(style: .continuous).strokeBorder(Palette.line.color.opacity(0.5), lineWidth: Border.width))
        .floatingShadow()
        .frame(maxWidth: .infinity)
        .padding(.bottom, Self.bottom)
    }
}

@MainActor
public struct TabBadge: View {
    let count: Int

    public init(count: Int) {
        self.count = count
    }

    public var body: some View {
        Text("\(count)")
            .font(.system(size: 11, weight: .semibold))
            .foregroundStyle(.white)
            .padding(.horizontal, 5)
            .frame(minWidth: 18, minHeight: 18)
            .background(Token.fixed(0xE5484DFF).color, in: Capsule(style: .circular))
    }
}
