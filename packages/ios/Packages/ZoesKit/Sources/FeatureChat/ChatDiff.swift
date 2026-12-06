import DesignSystem
import SwiftUI
import Wire

/// Edits are short, so every row is built; long lines clip.
@MainActor
struct ChatDiff: View {
    let lines: [DiffLine]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(lines.enumerated()), id: \.offset) { _, line in row(line) }
        }
        .font(.system(size: 12, design: .monospaced))
        .padding(.vertical, Space.xs)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func row(_ line: DiffLine) -> some View {
        let (mark, tint, bar): (String, Color, Color?) =
            switch line.kind {
            case .add: ("+", Palette.greenBackground.color, Palette.greenBar.color)
            case .del: ("-", Palette.redBackground.color, Palette.redBar.color)
            default: (" ", .clear, nil)
            }
        return HStack(spacing: 0) {
            Text(line.number.map(String.init) ?? "").foregroundStyle(Palette.text3.color).frame(width: 30, alignment: .trailing).padding(.trailing, 8)
            // An overlay takes no room, so a long line clips at the card's edge instead of widening it.
            Color.clear.frame(height: 18).overlay(alignment: .leading) {
                Text(verbatim: "\(mark) \(line.text)").foregroundStyle(Palette.text.color).lineLimit(1).fixedSize()
            }
            .clipped()
        }
        .background(tint)
        .overlay(alignment: .leading) { if let bar { bar.frame(width: 3) } }
        .accessibilityElement(children: .combine)
    }
}
