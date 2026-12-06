import DesignSystem
import SwiftUI

@MainActor
public struct MacSwitcherCard: View {
    let macSwitch: MacSwitch

    public init(_ macSwitch: MacSwitch) {
        self.macSwitch = macSwitch
    }

    public var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.card, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(macSwitch.macs) { mac in
                Button { macSwitch.select(mac.id) } label: { MacRow(mac: mac) }
                    .accessibilityAddTraits(mac.current ? .isSelected : [])
            }
            Button(action: macSwitch.pair) { action("Pair another machine", icon: .plus) }
        }
        .buttonStyle(MacRowButton())
        .frame(width: 290)
        .background(Palette.menu.color, in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
        .floatingShadow()
    }

    private func action(_ title: String, icon: Icon) -> some View {
        HStack(spacing: Space.m) {
            icon.image(size: 18).font(.system(size: 16)).foregroundStyle(Palette.text2.color).frame(width: 22)
            Text(title).font(Typography.body).foregroundStyle(Palette.text.color)
        }
        .frame(minHeight: RowHeight.single)
    }
}

private struct MacRow: View {
    let mac: MacSwitch.Mac

    var body: some View {
        HStack(spacing: Space.m) {
            Icon.laptop.image(size: 18).font(.system(size: 16)).foregroundStyle(Palette.text2.color).frame(width: 22)
                .overlay(alignment: .bottomTrailing) {
                    Circle().fill(LinkDot.color(mac.tone).color).frame(width: 6, height: 6)
                        .overlay(Circle().strokeBorder(Palette.menu.color, lineWidth: 2).padding(-2))
                        .offset(x: 3, y: 1)
                }
            VStack(alignment: .leading, spacing: 3) {
                Text(mac.name).font(Typography.body).foregroundStyle(Palette.text.color).lineLimit(1)
                Text(mac.detail).font(Typography.meta).foregroundStyle(Palette.text2.color).lineLimit(1)
            }
            Spacer(minLength: 0)
            if mac.current { Icon.check.image(size: 16).font(.system(size: 14, weight: .semibold)).foregroundStyle(Palette.text.color) }
        }
        .frame(minHeight: RowHeight.double)
        .accessibilityElement(children: .combine)
    }
}

private struct MacRowButton: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .padding(.horizontal, 14)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(configuration.isPressed ? Palette.press.color : .clear)
            .overlay(alignment: .bottom) { Palette.line.color.frame(height: Border.width) }
            .contentShape(Rectangle())
    }
}
