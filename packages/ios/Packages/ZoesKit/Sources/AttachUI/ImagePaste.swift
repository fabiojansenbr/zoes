#if os(iOS)
    import SwiftUI
    import UniformTypeIdentifiers

    extension View {
        /// Adds pasting an image to the edit menu of the text field this is on, where the system offers Paste only for text.
        /// `pasteDestination` needs iOS 27.
        public func pastesImages(_ attach: @escaping AttachMenu.Attach) -> some View {
            background(ImagePasteHook(attach: attach))
        }
    }

    private struct ImagePasteHook: UIViewRepresentable {
        let attach: AttachMenu.Attach

        func makeCoordinator() -> ImagePasteMenu { ImagePasteMenu() }

        func makeUIView(context: Context) -> UIView {
            let view = UIView()
            view.isUserInteractionEnabled = false
            return view
        }

        func updateUIView(_ view: UIView, context: Context) {
            context.coordinator.attach = attach
            // The field's text view isn't in the window yet during the first update.
            DispatchQueue.main.async { context.coordinator.hook(near: view) }
        }
    }

    /// Stands in as the text view's delegate for the edit menu, and its paste delegate for images pasted another way (the
    /// keyboard's Paste from Screenshots), passing everything else to SwiftUI's.
    @MainActor
    private final class ImagePasteMenu: NSObject, UITextViewDelegate, UITextPasteDelegate {
        var attach: AttachMenu.Attach = { _, _, _ in }
        private weak var field: UITextView?
        nonisolated(unsafe) private weak var swiftUI: (any UITextViewDelegate)?
        nonisolated(unsafe) private weak var swiftUIPaste: (any UITextPasteDelegate)?

        /// Takes the text view under `view`, whose centre it shares; a window can hold the transcript's text views too.
        func hook(near view: UIView) {
            if let field, field.window != nil, field.delegate === self { return }
            guard let window = view.window else { return }
            let center = view.convert(CGPoint(x: view.bounds.midX, y: view.bounds.midY), to: window)
            var root = view.superview
            while let at = root {
                if let found = Self.textView(in: at, at: center) {
                    if found.delegate !== self { swiftUI = found.delegate }
                    found.delegate = self
                    if found.pasteDelegate !== self { swiftUIPaste = found.pasteDelegate }
                    found.pasteDelegate = self
                    field = found
                    return
                }
                root = at.superview
            }
        }

        private static func textView(in view: UIView, at center: CGPoint) -> UITextView? {
            if let text = view as? UITextView, text.convert(text.bounds, to: nil).contains(center) { return text }
            return view.subviews.lazy.compactMap { textView(in: $0, at: center) }.first
        }

        func textView(_ textView: UITextView, editMenuForTextIn range: NSRange, suggestedActions: [UIMenuElement]) -> UIMenu? {
            let menu = swiftUI?.textView?(textView, editMenuForTextIn: range, suggestedActions: suggestedActions)
            let board = UIPasteboard.general
            guard board.hasImages else { return menu }
            let attach = attach
            let paste = UIAction(title: board.hasStrings || board.hasURLs ? "Paste Image" : "Paste") { _ in AttachMenu.pasteClipboard(to: attach) }
            return UIMenu(children: [paste] + (menu?.children ?? suggestedActions))
        }

        /// An image the text view would drop goes to the attachments instead; text pastes as it would.
        func textPasteConfigurationSupporting(_ supporting: any UITextPasteConfigurationSupporting, transform item: any UITextPasteItem) {
            let provider = item.itemProvider
            guard !provider.hasItemConformingToTypeIdentifier(UTType.plainText.identifier),
                let type = [UTType.jpeg, .png, .image].first(where: { provider.hasItemConformingToTypeIdentifier($0.identifier) })
            else {
                if let swiftUIPaste, swiftUIPaste.responds(to: #selector(UITextPasteDelegate.textPasteConfigurationSupporting(_:transform:))) {
                    swiftUIPaste.textPasteConfigurationSupporting?(supporting, transform: item)
                } else {
                    item.setDefaultResult()
                }
                return
            }
            item.setNoResult()
            let attach = attach
            Task {
                let loaded: Data? = await withCheckedContinuation { done in
                    _ = provider.loadDataRepresentation(for: type) { data, _ in done.resume(returning: data) }
                }
                guard let data = loaded else { return }
                if type == .jpeg || type == .png {
                    AttachMenu.add(ext: type == .png ? "png" : "jpg", { data }, to: attach)
                } else {
                    AttachMenu.add(ext: "jpg", { UIImage(data: data)?.jpegData(compressionQuality: 0.85) }, to: attach)
                }
            }
        }

        override func responds(to selector: Selector!) -> Bool {
            super.responds(to: selector) || swiftUI?.responds(to: selector) == true || swiftUIPaste?.responds(to: selector) == true
        }

        override func forwardingTarget(for selector: Selector!) -> Any? {
            swiftUI?.responds(to: selector) == true ? swiftUI : swiftUIPaste
        }
    }
#endif
