import DesignSystem
import Stores
import SwiftUI

@MainActor
struct CreationProgress: View {
    let creation: Creation?
    let retry: () -> Void
    /// Offered beside Try Again when given.
    var dismiss: (() -> Void)?

    var body: some View {
        let rows = rows
        VStack(alignment: .leading, spacing: Space.m) {
            Text("Starting").font(Typography.groupHeader).foregroundStyle(Palette.text2.color).padding(.leading, Space.xs)
            GroupCard(Array(rows.enumerated()), id: \.offset) { _, row in LaunchStepRow(row: row) }
            if let error = creation?.error {
                VStack(alignment: .leading, spacing: Space.xs) {
                    Text(error.message).font(Typography.footnote).foregroundStyle(Palette.red.color)
                    if let detail = error.detail { Text(detail).font(Typography.code).foregroundStyle(Palette.text2.color) }
                }
                .padding(Space.m)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Palette.redBackground.color, in: RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
                HStack(spacing: Space.s) {
                    if let dismiss { Button("Dismiss", action: dismiss).buttonStyle(.action(.secondary, fullWidth: true)) }
                    Button("Try Again", action: retry).buttonStyle(.action(.primary, fullWidth: true))
                }
            }
        }
    }

    private var rows: [LaunchRow] {
        let steps = creation?.steps ?? []
        let failed = creation?.error != nil
        let waiting = creation?.waiting == true
        var rows = steps.enumerated().map { i, step in
            let last = i == steps.count - 1
            let mark: LaunchRow.Mark = !last || creation?.done == true || waiting ? .done : failed ? .failed : .running
            return LaunchRow(label: SessionText.step(step.step), note: step.note, mark: mark, took: creation?.took(i))
        }
        if let creation, waiting {
            rows.append(LaunchRow(label: SessionText.creating(creation), mark: .running))
        } else if steps.isEmpty && !failed {
            rows.append(LaunchRow(label: "Asking your machine", mark: .running))
        }
        return rows
    }
}
