import DesignSystem
import SwiftUI

/// "↓ Scroll to bottom", floating just above the composer while the end is far.
@MainActor
struct JumpPill: View {
    let action: () -> Void

    var body: some View {
        Button {
            Haptics.tap()
            action()
        } label: {
            HStack(spacing: 6) {
                Image(systemName: "arrow.down").font(.system(size: 12, weight: .medium))
                Text("Scroll to bottom")
            }
            .font(.system(size: 14, weight: .medium))
            .foregroundStyle(Palette.text.color)
            .padding(.horizontal, 12)
            .frame(height: 32)
            .background(Palette.surface.color, in: Capsule())
            .overlay(Capsule().strokeBorder(Palette.line.color, lineWidth: Border.width))
            .floatingShadow()
            .hitPad()
        }
        .buttonStyle(.plain)
        .motionTransition(.opacity.combined(with: .offset(y: 2)))
    }
}
