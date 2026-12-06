import DesignSystem
import SwiftUI

@MainActor
struct EntryField: View {
    let prompt: String
    @Binding var text: String
    var mono = false
    var label: String
    var onSubmit: (() -> Void)?
    @FocusState private var focused: Bool

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.card, style: .continuous)
        TextField("", text: $text, prompt: Text(prompt).foregroundStyle(Palette.text3.color))
            .font(mono || !text.isEmpty ? .system(size: 15, design: .monospaced) : .system(size: 16))
            .foregroundStyle(Palette.text.color)
            .textFieldStyle(.plain)
            .plainEntry()
            .focused($focused)
            .onSubmit { onSubmit?() }
            .accessibilityLabel(label)
            .padding(.horizontal, Space.m)
            .frame(height: 44)
            .background(Palette.surface.color, in: shape)
            .overlay(shape.strokeBorder((focused ? Palette.text : Palette.line).color, lineWidth: Border.width))
            .overlay(shape.inset(by: -1.5).strokeBorder(Palette.fill.color, lineWidth: focused ? 3 : 0))
    }
}

extension View {
    @ViewBuilder
    func plainEntry() -> some View {
        #if os(iOS)
            textInputAutocapitalization(.never).autocorrectionDisabled().keyboardType(.asciiCapable).submitLabel(.next)
        #else
            autocorrectionDisabled()
        #endif
    }
}
