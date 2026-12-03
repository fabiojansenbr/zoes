import DesignSystem
import SwiftUI
import Wire

extension PrTone {
    nonisolated var text: Token {
        switch self {
        case .success: Palette.green
        case .failed: Palette.red
        case .waiting: Palette.amber
        case .merged: Palette.accent
        case .muted: Palette.text3
        case .quiet: Palette.text2
        }
    }

    nonisolated var fill: Token {
        switch self {
        case .success: Palette.greenBackground
        case .failed: Palette.redBackground
        case .waiting: Palette.amberBackground
        case .merged: Palette.accentBackground
        case .muted, .quiet: Palette.fill
        }
    }
}

@MainActor
struct PrPill: View {
    let text: String
    let tone: PrTone

    var body: some View {
        Text(text)
            .font(Typography.meta.weight(.medium))
            .lineLimit(1)
            .foregroundStyle(tone.text.color)
            .padding(.horizontal, Space.s)
            .frame(height: 20)
            .background(tone.fill.color, in: Capsule())
    }
}

@MainActor
struct PrGlyph: View {
    let state: String
    let draft: Bool

    var body: some View {
        let g = PullRequestText.glyph(state: state, draft: draft)
        g.icon.image(size: 16)
            .font(.system(size: 14, weight: .medium))
            .foregroundStyle(g.tone.text.color)
            .frame(width: 28)
            .accessibilityLabel(PullRequestText.stateLabel(state: state, draft: draft))
    }
}
