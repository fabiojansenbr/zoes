import SwiftUI

#if os(iOS)
    import QuickLook

    /// A binary file as Quick Look draws it, which takes its type from the name; one it can't draw it names itself.
    @MainActor
    struct DocumentPreview: UIViewControllerRepresentable {
        let data: Data
        let name: String

        func makeCoordinator() -> Coordinator { Coordinator() }

        func makeUIViewController(context: Context) -> QLPreviewController {
            let controller = QLPreviewController()
            controller.dataSource = context.coordinator
            return controller
        }

        func updateUIViewController(_ controller: QLPreviewController, context: Context) {
            if context.coordinator.take(data, name: name) { controller.reloadData() }
        }

        static func dismantleUIViewController(_ controller: QLPreviewController, coordinator: Coordinator) {
            coordinator.discard()
        }

        @MainActor
        final class Coordinator: NSObject, QLPreviewControllerDataSource {
            private var data: Data?
            private var url: URL?

            /// Writes the file Quick Look reads; false when it already holds these bytes.
            func take(_ data: Data, name: String) -> Bool {
                guard data != self.data else { return false }
                discard()
                self.data = data
                url = try? SharedFile(data: data, name: name).write()
                return true
            }

            func discard() {
                if let url { try? FileManager.default.removeItem(at: url.deletingLastPathComponent()) }
                url = nil
            }

            func numberOfPreviewItems(in controller: QLPreviewController) -> Int { url == nil ? 0 : 1 }

            func previewController(_ controller: QLPreviewController, previewItemAt index: Int) -> any QLPreviewItem { url! as NSURL }
        }
    }
#else
    import DesignSystem

    /// Quick Look's screen is iOS's; the Mac build only tests.
    struct DocumentPreview: View {
        let data: Data
        let name: String

        var body: some View { EmptyState(name) }
    }
#endif
