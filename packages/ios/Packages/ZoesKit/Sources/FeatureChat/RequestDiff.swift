import DesignSystem
import SwiftUI
import Wire

/// What an edit waiting on permission would change, up to its first lines.
@MainActor
struct RequestDiff: View {
    let diff: FileDiff
    private static let most = 60

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(diff.lines.prefix(Self.most).enumerated()), id: \.offset) { _, line in
                let (sign, tint, fill) = look(line.kind)
                HStack(alignment: .firstTextBaseline, spacing: Space.s) {
                    Text(sign).foregroundStyle(tint.color)
                    Text(line.text).foregroundStyle(Palette.text.color)
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 1)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(fill?.color)
                .accessibilityElement(children: .combine)
            }
            if diff.lines.count > Self.most {
                Text("\(diff.lines.count - Self.most) more lines").foregroundStyle(Palette.text2.color).padding(.horizontal, 14).padding(.top, Space.s)
            }
        }
        .font(.system(size: 12, design: .monospaced))
        .padding(.vertical, Space.s)
    }

    private func look(_ kind: DiffLine.Kind) -> (String, Token, Token?) {
        switch kind {
        case .add: ("+", Palette.green, Palette.greenBackground)
        case .del: ("−", Palette.red, Palette.redBackground)
        default: (" ", Palette.text3, nil)
        }
    }
}
