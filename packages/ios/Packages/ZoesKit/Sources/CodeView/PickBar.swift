import DesignSystem
import SwiftUI

#if os(iOS)
    import UIKit
#else
    import AppKit
#endif

@MainActor
struct PickBar: View {
    let quote: CodeQuote
    /// What Copy puts on the clipboard: the lines as they read in the file.
    let copyText: String
    let ask: ((CodeQuote) -> Void)?
    let close: () -> Void
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var copied = false

    var body: some View {
        FloatingBar {
            Button(action: close) { Icon.close.image(size: 18).font(.system(size: 15, weight: .semibold)) }
                .buttonStyle(BarButtonStyle(round: true))
                .accessibilityLabel("Clear selection")
            Button(action: copy) { (copied ? Icon.check : Icon.copy).image(size: 18).font(.system(size: 15, weight: .medium)) }
                .buttonStyle(BarButtonStyle(round: true))
                .accessibilityLabel(copied ? "Copied" : "Copy")
            if let ask {
                let button = Button {
                    ask(quote)
                    close()
                } label: {
                    Label("Ask about \(quote.title.lowercased())", systemImage: "text.quote")
                        .foregroundStyle(Palette.textInverse.color)
                        .lineLimit(typeSize.isAccessibilitySize ? 2 : 1)
                        .minimumScaleFactor(0.8)
                        .frame(maxWidth: .infinity)
                }
                #if os(iOS) && compiler(>=6.2)
                    if #available(iOS 26, *) {
                        button.buttonStyle(.glassProminent).controlSize(.large).tint(Palette.text.color)
                    } else {
                        button.buttonStyle(BarButtonStyle(primary: true))
                    }
                #else
                    button.buttonStyle(BarButtonStyle(primary: true))
                #endif
            } else {
                Spacer(minLength: 0)
            }
        }
        .task(id: copied) {
            guard copied else { return }
            try? await Task.sleep(for: .seconds(2.4))
            copied = false
        }
    }

    private func copy() {
        #if os(iOS)
            UIPasteboard.general.string = copyText
        #else
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(copyText, forType: .string)
        #endif
        Haptics.success()
        copied = true
    }
}
