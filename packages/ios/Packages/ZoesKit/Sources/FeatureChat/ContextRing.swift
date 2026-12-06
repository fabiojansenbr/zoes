import ChatModel
import DesignSystem
import SwiftUI

@MainActor
struct ContextRingButton: View {
    let used: Int
    let window: Int
    let open: Bool
    let tap: () -> Void

    var body: some View {
        let percent = ContextMeter.percent(used, window)
        Button(action: tap) {
            ContextRing(percent: percent, tint: ContextRing.tint(used, window), size: 20)
                .frame(width: 36, height: 36)
                .background(Palette.surface.color, in: Circle())
                .overlay(Circle().strokeBorder((open ? Palette.text : Palette.line).color, lineWidth: open ? 1.5 : Border.width))
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Context \(percent)% used")
    }
}

@MainActor
struct ContextRing: View {
    let percent: Int
    let tint: Token
    let size: CGFloat

    var body: some View {
        let width = size * 2.5 / 20
        ZStack {
            Circle().stroke(Palette.line2.color, lineWidth: width)
            Circle().trim(from: 0, to: Double(percent) / 100).rotation(.degrees(-90))
                .stroke(tint.color, style: StrokeStyle(lineWidth: width, lineCap: .round))
        }
        .frame(width: size * 15 / 20, height: size * 15 / 20)
        .frame(width: size, height: size)
    }

    static func tint(_ used: Int, _ window: Int) -> Token {
        switch ContextMeter.level(used, window) {
        case .low: Palette.text
        case .warn: Palette.amberDot
        case .danger: Palette.red
        }
    }
}

@MainActor
struct ContextCard: View {
    let used: Int
    let window: Int

    var body: some View {
        let percent = ContextMeter.percent(used, window)
        HStack(spacing: 14) {
            ContextRing(percent: percent, tint: ContextRing.tint(used, window), size: 36)
            VStack(alignment: .leading, spacing: 2) {
                Text("Context window").font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.text.color)
                Text("\(percent)% used").font(.system(size: 13)).foregroundStyle(Palette.text2.color)
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, Space.l)
        .padding(.vertical, 14)
        .frame(width: 220)
        .cardBackground(Palette.popover)
        .floatingShadow()
        .accessibilityElement(children: .combine)
        .accessibilityValue(ContextMeter.lines(used, window).0)
    }
}
