import DesignSystem
import SwiftUI

@MainActor
struct FilterField: View {
    let prompt: String
    @Binding var text: String
    @FocusState private var typing: Bool

    var body: some View {
        HStack(spacing: 9) {
            Icon.search.image(size: 16).foregroundStyle(Palette.text3.color)
            TextField(prompt, text: $text)
                .textFieldStyle(.plain)
                .font(Typography.body)
                .autocorrectionDisabled()
                #if os(iOS)
                    .textInputAutocapitalization(.never)
                #endif
                .focused($typing)
        }
        .padding(.horizontal, Space.l)
        .frame(height: 44)
        .glass(in: Capsule())
        .padding(.horizontal, Space.l)
        .padding(.vertical, Space.xs)
        .onAppear { typing = true }
    }
}
