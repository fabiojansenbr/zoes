import DesignSystem
import SwiftUI

@MainActor
struct FindBar: View {
    @Binding var query: String
    let position: String
    let hasMatches: Bool
    let step: (Int) -> Void
    @Environment(\.dynamicTypeSize) private var typeSize
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: Space.s) {
            HStack(spacing: 10) {
                if !typeSize.isAccessibilitySize { Icon.search.image(size: 16).foregroundStyle(Palette.text3.color) }
                TextField("Find", text: $query)
                    .textFieldStyle(.plain)
                    .font(.subheadline.monospaced())
                    .foregroundStyle(Palette.text.color)
                    .focused($focused)
                    .autocorrectionDisabled()
                    .submitLabel(.search)
                    .onSubmit { step(1) }
                #if os(iOS)
                    .textInputAutocapitalization(.never)
                #endif
                Text(position)
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(Palette.text2.color)
                    .lineLimit(1)
                    .fixedSize()
            }
            .padding(.horizontal, Space.m)
            .frame(minHeight: 44)
            .glass(in: Capsule())
            stepButton("Previous Match", systemName: "chevron.up", by: -1)
            stepButton("Next Match", systemName: "chevron.down", by: 1)
        }
        .padding(EdgeInsets(top: Space.xs, leading: Space.l, bottom: Space.s, trailing: Space.l))
        .onAppear { focused = true }
    }

    private func stepButton(_ label: String, systemName: String, by: Int) -> some View {
        Button(label, systemImage: systemName) { step(by) }
            .labelStyle(.iconOnly)
            .buttonStyle(BarButtonStyle(round: true, height: BarButtonStyle.small))
            .disabled(!hasMatches)
    }
}
