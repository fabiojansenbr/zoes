import DesignSystem
import SwiftUI
#if os(iOS)
    import PhotosUI
    import UniformTypeIdentifiers
#endif

/// Case order is the menu's order.
public enum AttachSource: String, CaseIterable, Identifiable, Sendable {
    case photos, camera, file, paste

    public var id: String { rawValue }

    public var title: String {
        switch self {
        case .photos: "Photo Library"
        case .camera: "Take Photo"
        case .file: "Choose File"
        case .paste: "Paste Image"
        }
    }

    public var icon: Icon {
        switch self {
        case .photos: .photo
        case .camera: .camera
        case .file: .read
        case .paste: .copy
        }
    }

    @MainActor public static var available: [AttachSource] {
        #if os(iOS)
            allCases.filter {
                switch $0 {
                case .camera: UIImagePickerController.isSourceTypeAvailable(.camera)
                case .paste: UIPasteboard.general.hasImages
                default: true
                }
            }
        #else
            // Only the gallery runs off iOS, and draws the menu whole.
            allCases
        #endif
    }
}

extension EnvironmentValues {
    @Entry fileprivate var attachSources: [AttachSource] = []
}

/// The ways to add an image, in a system menu inside `attachPickers`.
@MainActor
public struct AttachButtons: View {
    let pick: (AttachSource) -> Void
    @Environment(\.attachSources) private var sources

    public init(pick: @escaping (AttachSource) -> Void) {
        self.pick = pick
    }

    public var body: some View {
        ForEach(sources) { source in
            Button { pick(source) } label: { Label { Text(source.title) } icon: { source.icon.image(size: 17) } }
        }
    }
}

/// Adding an image from Photos, the camera, Files or the clipboard. `attach` takes its data, a file name, and a
/// thumbnail; reading, encoding and the thumbnail happen off the main actor.
@MainActor
public enum AttachMenu {
    public typealias Attach = (_ data: Data, _ name: String, _ thumbnail: Data?) -> Void

    static func add(ext: String, _ load: @escaping @Sendable () -> Data?, to attach: @escaping Attach, unreadable: @escaping () -> Void = {}) {
        let name = "\(UUID().uuidString.prefix(8)).\(ext)"
        Task {
            let loaded = await Task.detached(priority: .userInitiated) { () -> (Data, Data?)? in
                guard let data = load() else { return nil }
                return (data, Thumbnail.make(data))
            }.value
            guard let (data, thumbnail) = loaded else { return unreadable() }
            attach(data, name, thumbnail)
        }
    }
}

extension View {
    /// Lets a composer draw its own attach menu. Pasting reads the clipboard at once.
    public func attachPickers(_ source: Binding<AttachSource?>, attach: @escaping AttachMenu.Attach, unreadable: @escaping () -> Void = {}) -> some View {
        modifier(AttachPickers(source: source, attach: attach, unreadable: unreadable))
    }
}

@MainActor
private struct AttachPickers: ViewModifier {
    @Binding var source: AttachSource?
    let attach: AttachMenu.Attach
    let unreadable: () -> Void
    #if os(iOS)
        @State private var photos: [PhotosPickerItem] = []
        @State private var sources = AttachSource.available
        @Environment(\.scenePhase) private var scenePhase
    #endif

    func body(content: Content) -> some View {
        #if os(iOS)
            content
                .environment(\.attachSources, sources)
                .onChange(of: scenePhase) { _, _ in sources = AttachSource.available }
                .onReceive(NotificationCenter.default.publisher(for: UIPasteboard.changedNotification)) { _ in sources = AttachSource.available }
                .photosPicker(isPresented: shows(.photos), selection: $photos, maxSelectionCount: 4, matching: .images)
                .onChange(of: photos) { _, items in
                    guard !items.isEmpty else { return }
                    photos = []
                    for item in items {
                        let ext = item.supportedContentTypes.first?.preferredFilenameExtension ?? "jpg"
                        Task { @MainActor in
                            guard let data = try? await item.loadTransferable(type: Data.self) else { return unreadable() }
                            add(ext: ext) { data }
                        }
                    }
                }
                .fullScreenCover(isPresented: shows(.camera)) {
                    CameraPicker { image in add(ext: "jpg") { image.jpegData(compressionQuality: 0.85) } }.ignoresSafeArea()
                }
                .fileImporter(isPresented: shows(.file), allowedContentTypes: [.image], allowsMultipleSelection: true) { result in
                    guard case .success(let urls) = result else { return unreadable() }
                    for url in urls {
                        add(ext: url.pathExtension.isEmpty ? "jpg" : url.pathExtension) {
                            let scoped = url.startAccessingSecurityScopedResource()
                            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
                            return try? Data(contentsOf: url)
                        }
                    }
                }
                .onChange(of: source) { _, s in
                    guard s == .paste else { return }
                    source = nil
                    AttachMenu.pasteClipboard(to: attach)
                }
        #else
            content.environment(\.attachSources, AttachSource.available)
        #endif
    }

    private func shows(_ s: AttachSource) -> Binding<Bool> {
        Binding(get: { source == s }, set: { if !$0, source == s { source = nil } })
    }

    private func add(ext: String, _ load: @escaping @Sendable () -> Data?) {
        AttachMenu.add(ext: ext, load, to: attach, unreadable: unreadable)
    }
}

extension AttachMenu {
    #if os(iOS)
        /// The clipboard's own JPEG or PNG bytes when it has them; a PNG re-encode of a photo can run to many MB.
        static func pasteClipboard(to attach: @escaping Attach) {
            let board = UIPasteboard.general
            for (type, ext) in [(UTType.jpeg, "jpg"), (.png, "png")] {
                if let data = board.data(forPasteboardType: type.identifier) { return add(ext: ext, { data }, to: attach) }
            }
            guard let image = board.image else { return }
            add(ext: "jpg", { image.jpegData(compressionQuality: 0.85) }, to: attach)
        }
    #endif
}
