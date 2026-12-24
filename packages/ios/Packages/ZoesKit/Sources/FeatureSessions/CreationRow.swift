import DesignSystem
import Stores
import SwiftUI

/// A session being started, listed where it will run until it does: what it is and its step, or what stopped it with
/// Try Again and Dismiss.
@MainActor
struct CreationRow: View {
    let creation: Creation
    let retry: () -> Void
    let dismiss: () -> Void

    var body: some View {
        HStack(spacing: FlatRow.gap) {
            Group {
                if creation.error != nil { StatusGlyph(.failed) } else { StatusGlyph(.working) }
            }
            .frame(width: FlatRow.tile)
            VStack(alignment: .leading, spacing: Space.xxs) {
                Text(creation.title.isEmpty ? "New session" : creation.title).textStyle(.rowTitle).foregroundStyle(Palette.text.color).lineLimit(1)
                Text(creation.error?.message ?? SessionText.creating(creation))
                    .textStyle(.meta).foregroundStyle((creation.error == nil ? Palette.text2 : Palette.red).color).lineLimit(2)
            }
            Spacer(minLength: Space.s)
            if creation.error != nil {
                Button(action: retry) { Text("Try Again").hitTarget() }.font(TextStyle.footnote.weight(.semibold).font)
                Button { dismiss() } label: { Image(systemName: "xmark").hitTarget() }
                    .accessibilityLabel("Dismiss")
            }
        }
        .buttonStyle(.borderless)
        .padding(.horizontal, FlatRow.margin)
        .padding(.vertical, Space.s)
        .frame(minHeight: RowHeight.double)
        .contentShape(Rectangle())
        .accessibilityElement(children: .contain)
    }
}
