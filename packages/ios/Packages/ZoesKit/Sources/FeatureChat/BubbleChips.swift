import DesignSystem
import SwiftUI

/// Marks a run for `BubbleChipRenderer` to put a fill under: an attributed run carries a fill, but no corners.
@available(macOS 15, *)
struct BubbleChip: TextAttribute, Equatable {
    let kind: PromptStyle.Chip
}

/// Draws a rounded fill under each stretch of runs marked `BubbleChip`, as `CodeChipRenderer` does for markdown's code.
@available(macOS 15, *)
struct BubbleChipRenderer: TextRenderer {
    func draw(layout: Text.Layout, in context: inout GraphicsContext) {
        for line in layout {
            var open: (chip: BubbleChip, rect: CGRect)?
            func fill() {
                guard let (chip, rect) = open else { return }
                let (color, radius) = chip.kind == .chip ? (Palette.accentBackground.color, PromptStyle.chipRadius) : (Palette.text.color.opacity(PromptStyle.codeOpacity), PromptStyle.codeRadius)
                context.fill(RoundedRectangle(cornerRadius: radius, style: .continuous).path(in: rect.insetBy(dx: 0, dy: -1)), with: .color(color))
                open = nil
            }
            for run in line {
                let chip = run[BubbleChip.self]
                if let chip, let current = open, current.chip == chip {
                    open = (chip, current.rect.union(run.typographicBounds.rect))
                    continue
                }
                fill()
                if let chip { open = (chip, run.typographicBounds.rect) }
            }
            fill()
            for run in line { context.draw(run) }
        }
    }
}
