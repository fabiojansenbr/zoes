import Client
import DesignSystem
import SwiftUI

/// The Mac's address and code, typed or pasted.
@MainActor
struct EnterCodeView: View {
    let model: PairingModel
    @State private var host: String
    @State private var code = ""
    @State private var pasteFound = true

    init(model: PairingModel) {
        self.model = model
        _host = State(initialValue: model.knownHost ?? "")
    }

    private var link: PairingLink? { PairingEntry.link(host: host, code: code) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            PairingBar(icon: .chevronLeft, label: "Back", leading: { model.path = [] }) {
                Button("Next", action: next)
                    .buttonStyle(.plain)
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle((link == nil ? Palette.text2 : Palette.text).color)
                    .disabled(link == nil)
                    .padding(.horizontal, 4)
            }
            .fromScreenTop(54)
            Text("Enter code instead").font(.system(size: 28, weight: .bold)).foregroundStyle(Palette.text.color)
                .padding(.horizontal, Space.l).padding(.top, Space.l)
                .accessibilityAddTraits(.isHeader)
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    field("Machine address", prompt: "100.101.102.103", text: $host, mono: true, caption: "The machine’s Tailscale address or name. Port 4517 is added if you leave it out.")
                    field("Code", prompt: "22 letters and digits", text: $code, caption: "Your machine shows it under the QR code.", submit: next)
                        .padding(.top, Space.xl)
                    Button(action: paste) {
                        Label { Text("Paste") } icon: { Icon.clip.image(size: 16) }
                            .textStyle(.rowTitle)
                            .foregroundStyle(Palette.text.color)
                            .frame(maxWidth: .infinity, minHeight: 44)
                    }
                    .buttonStyle(.plain)
                    .cardBackground(radius: Radius.card)
                    .padding(.top, Space.xl)
                    Text(pasteFound ? "Paste the pairing link or the line pocketd pair prints." : "There’s no pairing code in what you copied.")
                        .textStyle(.meta)
                        .foregroundStyle((pasteFound ? Palette.text2 : Palette.red).color)
                        .padding(.horizontal, 4).padding(.top, Space.s)
                }
                .padding(.horizontal, Space.l)
                .padding(.top, Space.xl)
            }
            .scrollDismissesKeyboard(.interactively)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .screenBackground()
        .hidesNavigationBar()
    }

    private func field(_ title: String, prompt: String, text: Binding<String>, mono: Bool = false, caption: String, submit: (() -> Void)? = nil) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(title).textStyle(.groupHeader).foregroundStyle(Palette.text2.color).padding(.horizontal, 4).padding(.bottom, Space.s)
            EntryField(prompt: prompt, text: text, mono: mono, label: title, onSubmit: submit)
            Text(caption).textStyle(.meta).foregroundStyle(Palette.text2.color).padding(.horizontal, 4).padding(.top, Space.s)
        }
    }

    private func paste() {
        #if os(iOS)
            let copied = UIPasteboard.general.string
        #else
            let copied = NSPasteboard.general.string(forType: .string)
        #endif
        pasteFound = copied.map { model.open($0) } ?? false
    }

    private func next() {
        guard let link else { return }
        Haptics.tap()
        model.confirm(link)
    }
}
