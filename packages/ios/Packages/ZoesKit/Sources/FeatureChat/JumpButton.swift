import DesignSystem
import SwiftUI

/// Scrolls to the bottom, floating just above the composer while the end is far.
@MainActor
struct JumpButton: View {
    let action: () -> Void

    var body: some View {
        button
            .accessibilityLabel("Scroll to bottom")
            .motionTransition(.opacity.combined(with: .scale(scale: 0.9)))
    }

    @ViewBuilder
    private var button: some View {
        #if os(iOS) && compiler(>=6.2)
            if #available(iOS 26, *) {
                Button(action: tapped) { arrow.frame(width: 24, height: 28) }
                    .buttonStyle(.glass)
                    .buttonBorderShape(.circle)
            } else {
                material
            }
        #else
            material
        #endif
    }

    private var material: some View {
        Button(action: tapped) { arrow.frame(width: 40, height: 40).glass(in: Circle()).hitTarget() }.buttonStyle(.pressable)
    }

    private var arrow: some View {
        Image(systemName: "arrow.down").font(.system(size: 16, weight: .medium)).foregroundStyle(Palette.text.color)
    }

    private func tapped() {
        Haptics.tap()
        action()
    }
}
