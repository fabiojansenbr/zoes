import ChatModel
import DesignSystem
import Domain
import SwiftUI

@MainActor
struct StickyPrompt: View {
    static let height: CGFloat = 40

    let text: String
    let images: Int
    let at: Int
    /// How far the next prompt pushed it up, as `Sticky.pushed` has it; zero or less.
    let shift: Double
    let jump: () -> Void

    var body: some View {
        let one = Sticky.oneLine(text)
        Button(action: jump) {
            HStack(spacing: Space.s) {
                Icon.arrowUp.image(size: 14).font(.system(size: 13, weight: .medium)).foregroundStyle(Palette.text2.color)
                Text(one.isEmpty ? Sticky.imageCount(images) : one).font(.system(size: 14)).foregroundStyle(Palette.text.color)
                    .lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
                Text(TimeText.clock(ms: at)).font(ChatFont.caption).monospacedDigit().foregroundStyle(Palette.text2.color)
            }
            .padding(.leading, 10)
            .padding(.trailing, 14)
            .frame(height: Self.height)
            .background(Palette.surface.color.opacity(0.94), in: Capsule())
            .overlay(Capsule().strokeBorder(Palette.line.color, lineWidth: Border.width))
            .shadow(color: .black.opacity(0.08 * Sticky.lift(shift)), radius: 10, y: 3)
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Go to the prompt")
        .offset(y: shift)
        .padding(.horizontal, Space.l)
        .padding(.top, Sticky.marginTop)
        .motionTransition(.opacity.combined(with: .offset(y: -6)))
    }
}
