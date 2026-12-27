import DesignSystem
import SwiftUI

/// What the agent waits on, in place of the composer. A tap only opens it; the answer is given in its sheet.
@MainActor
struct RequestCard: View {
    let icon: Icon
    let title: String
    let detail: String
    let sent: Bool
    let open: () -> Void
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        Button {
            Haptics.tap()
            open()
        } label: {
            HStack(spacing: Space.m) {
                if !typeSize.isAccessibilitySize { RequestGlyph(icon: icon, size: 38) }
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(Typography.callout.weight(.semibold)).foregroundStyle(Palette.text.color)
                    Text(detail).font(Typography.footnote).foregroundStyle(Palette.text2.color)
                }
                .lineLimit(typeSize.isAccessibilitySize ? 2 : 1)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                if sent {
                    RingSpinner(size: 16, tint: Palette.text2)
                } else {
                    Image(systemName: "chevron.right").font(.system(size: 13, weight: .semibold)).foregroundStyle(Palette.text3.color)
                }
            }
            .padding(.leading, 10)
            .padding(.trailing, Space.l)
            .padding(.vertical, 9)
            .contentShape(Rectangle())
        }
        .buttonStyle(.pressable)
        .composerCard()
        .accessibilityHint("Opens the request")
        .transition(.opacity)
    }
}

@MainActor
struct RequestGlyph: View {
    let icon: Icon
    let size: CGFloat

    var body: some View {
        icon.image(size: size * 0.48).font(.system(size: size * 0.44, weight: .medium)).foregroundStyle(Palette.amber.color)
            .frame(width: size, height: size)
            .background(Palette.amberBackground.color, in: RoundedRectangle(cornerRadius: size * 0.34, style: .continuous))
            .accessibilityHidden(true)
    }
}
