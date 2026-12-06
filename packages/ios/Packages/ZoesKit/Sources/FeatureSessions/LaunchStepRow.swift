import DesignSystem
import Domain
import SwiftUI

@MainActor
struct LaunchStepRow: View {
    let row: LaunchRow

    var body: some View {
        let title = row.mark == .later ? Palette.text3 : row.mark == .failed ? Palette.red : Palette.text
        if let note = row.note {
            GroupRow(row.label, leading: { mark }, meta: { Text(note).font(Typography.meta).foregroundStyle(Palette.text2.color) }, trailing: { took })
                .foregroundStyle(title.color)
                .opacity(row.mark == .later ? 0.65 : 1)
        } else {
            GroupRow(row.label, leading: { mark }, trailing: { took })
                .foregroundStyle(title.color)
                .opacity(row.mark == .later ? 0.65 : 1)
        }
    }

    @ViewBuilder
    private var took: some View {
        if let took = row.took { Text(TimeText.took(seconds: took)).font(.system(size: 13, design: .monospaced)).foregroundStyle(Palette.text3.color) }
    }

    @ViewBuilder
    private var mark: some View {
        Group {
            switch row.mark {
            case .done: Seal(size: 16)
            case .running: StatusGlyph(.working)
            case .failed: StatusGlyph(.failed)
            case .later: StatusGlyph(.queued)
            }
        }
        .frame(width: 28)
    }
}
