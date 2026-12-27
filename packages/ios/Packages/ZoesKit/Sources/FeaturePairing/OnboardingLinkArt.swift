import DesignSystem
import SwiftUI
#if os(iOS)
    import UIKit
#endif

@MainActor
struct OnboardingLinkArt: View {
    let live: Bool
    @State private var drawn = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        HStack(alignment: .top, spacing: 0) {
            localDevice.arrives(live, from: .pop, delay: 0.05)
            wire.padding(.horizontal, 10)
            device("laptopcomputer", "Machine").arrives(live, from: .pop, delay: 0.17)
        }
        .padding(.horizontal, 36)
        .padding(.top, 196)
        .frame(width: OnboardingArt.width, height: OnboardingArt.height, alignment: .top)
        .onChange(of: live, initial: true) { _, live in
            guard live else {
                var still = Transaction()
                still.disablesAnimations = true
                withTransaction(still) { drawn = false }
                return
            }
            withAnimation(reduceMotion ? .easeOut(duration: 0.2).delay(0.2) : .timingCurve(0.4, 0, 0.2, 1, duration: 0.6).delay(0.35)) { drawn = true }
        }
    }

    private var localDevice: some View {
        #if os(iOS)
            if UIDevice.current.userInterfaceIdiom == .pad { return device("ipad", "iPad") }
        #endif
        return device("iphone", "iPhone")
    }

    private func device(_ symbol: String, _ name: String) -> some View {
        VStack(spacing: 10) {
            Image(systemName: symbol)
                .font(.system(size: 32, weight: .light))
                .foregroundStyle(Palette.text.color)
                .frame(width: 84, height: 84)
                .cardBackground(radius: 24)
                .floatingShadow()
            Text(name).font(.system(size: 13, weight: .medium)).foregroundStyle(Palette.text2.color)
        }
    }

    private var wire: some View {
        ZStack(alignment: .top) {
            Rule()
                .stroke(Palette.text.color.opacity(0.45), style: StrokeStyle(lineWidth: 2, lineCap: .round, dash: [0.1, 6]))
                .frame(height: 4)
                .mask(alignment: .leading) { Rectangle().scaleEffect(x: drawn ? 1 : 0, anchor: .leading) }
                .padding(.top, 40)
            Icon.lock.image(size: 16)
                .foregroundStyle(Palette.text.color)
                .frame(width: 36, height: 36)
                .background(Palette.surface.color, in: Circle())
                .overlay(Circle().strokeBorder(Palette.line.color, lineWidth: Border.width))
                .floatingShadow()
                .arrives(live, from: .pop, delay: 0.95)
                .padding(.top, 24)
            Text("Tailscale")
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(Palette.text3.color)
                .arrives(live, from: .pop, delay: 1.05)
                .padding(.top, 70)
        }
        .frame(maxWidth: .infinity)
    }
}

private struct Rule: Shape {
    func path(in rect: CGRect) -> Path {
        Path { path in
            path.move(to: CGPoint(x: rect.minX, y: rect.midY))
            path.addLine(to: CGPoint(x: rect.maxX, y: rect.midY))
        }
    }
}
