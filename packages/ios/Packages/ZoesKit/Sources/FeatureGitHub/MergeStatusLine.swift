import DesignSystem
import SwiftUI

/// Why the merge button waits or failed, above it: a mark, then the words in the mark's tone.
@MainActor
struct MergeStatusLine: View {
    let status: PullRequestText.MergeStatus

    var body: some View {
        HStack(spacing: Space.s) {
            mark.frame(width: 16)
            words
            Spacer(minLength: 0)
        }
        .font(.system(size: 13.5))
        .foregroundStyle(status.tone.text.color)
        .frame(maxWidth: .infinity, minHeight: 30, alignment: .leading)
        .padding(.horizontal, 2)
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder
    private var mark: some View {
        switch status.mark {
        case .working: GradientSpinner(size: 12)
        case .failed: DotMatrix(DotMatrix.cross, color: Palette.red, size: 12)
        case .waiting: DotMatrix(DotMatrix.full, color: Palette.amber, size: 12)
        }
    }

    private var words: Text {
        guard let code = status.code else { return Text(status.text) }
        return Text("\(Text(status.text))\(Text(code).font(.system(size: 12.5, design: .monospaced)))\(Text(status.suffix))")
    }
}
