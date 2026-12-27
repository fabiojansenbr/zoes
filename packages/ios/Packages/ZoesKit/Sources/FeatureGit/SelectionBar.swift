import CodeView
import DesignSystem
import DiffModel
import SwiftUI

/// Select mode's bar, as the picked-lines bar is drawn: a way out, how many files, then Stage, Unstage and Discard for the
/// picked files they apply to. Its own view, so picking redraws only it and the rows.
@MainActor
struct SelectionBar: View {
    let selection: ChangeSelection
    let writable: Bool
    let done: () -> Void
    let stage: (_ paths: [String], _ staged: Bool) -> Void
    let discard: ([String]) -> Void

    var body: some View {
        let changed = ChangeLine.paths(selection.ids, in: .changes)
        let staged = ChangeLine.paths(selection.ids, in: .staged)
        let count = Set(changed + staged).count
        FloatingBar {
            Button(action: done) { Icon.close.image(size: 18).font(.system(size: 15, weight: .semibold)) }
                .buttonStyle(BarButtonStyle(round: true))
                .accessibilityLabel("Done")
            Text(count.formatted())
                .font(Typography.body.monospacedDigit())
                .foregroundStyle(Palette.text2.color)
                .frame(maxWidth: .infinity, minHeight: BarButtonStyle.height)
                .accessibilityLabel("\(count) file\(count == 1 ? "" : "s") selected")
            Group {
                if !staged.isEmpty {
                    Button("Unstage") { stage(staged, false) }.buttonStyle(BarButtonStyle(primary: changed.isEmpty))
                }
                if !changed.isEmpty {
                    Button("Discard") { discard(changed) }.buttonStyle(BarButtonStyle())
                    Button("Stage") { stage(changed, true) }.buttonStyle(BarButtonStyle(primary: true))
                }
                if count == 0 {
                    Button("Stage") {}.buttonStyle(BarButtonStyle(primary: true)).disabled(true)
                }
            }
            .fixedSize()
            .disabled(!writable)
        }
    }
}
