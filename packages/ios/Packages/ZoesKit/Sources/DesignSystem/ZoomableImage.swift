import Foundation
import ImageIO
import SwiftUI

/// An image decoded off the main actor, fit to the screen; pinch or double-tap to zoom, drag to pan while zoomed.
@MainActor
public struct ZoomableImage: View {
    let data: Data?
    let name: String

    public init(data: Data, name: String) {
        self.data = data
        self.name = name
    }

    /// An image already decoded.
    public init(image: CGImage, name: String) {
        self.data = nil
        self.name = name
        _image = State(initialValue: image)
    }

    @State private var image: CGImage?
    @State private var failed = false
    @State private var scale: CGFloat = 1
    @State private var settled: CGFloat = 1
    @State private var offset: CGSize = .zero
    @State private var dragged: CGSize = .zero

    nonisolated public static let maxScale: CGFloat = 6
    /// The longest side decoded; bigger images are downsampled so a 20 MB photo doesn't take 300 MB.
    nonisolated public static let maxPixels = 4096

    public var body: some View {
        GeometryReader { geo in
            Group {
                if let image {
                    Image(decorative: image, scale: 1)
                        .resizable()
                        .interpolation(.high)
                        .aspectRatio(contentMode: .fit)
                        .accessibilityLabel(name)
                        .scaleEffect(scale)
                        .offset(x: offset.width + dragged.width, y: offset.height + dragged.height)
                        // At rest a drag gesture would take the swipe that closes a full screen cover or scrolls the page.
                        .gesture(magnify.simultaneously(with: settled > 1 ? pan : nil))
                        .onTapGesture(count: 2) { toggleZoom() }
                } else if failed {
                    EmptyState("This image can't be shown.", figure: { Icon.photo.image(size: 28).foregroundStyle(Palette.text3.color) })
                } else {
                    ProgressView()
                }
            }
            .frame(width: geo.size.width, height: geo.size.height)
        }
        .clipped()
        .task(id: data) {
            guard let data else { return }
            let decoded = await Task.detached(priority: .userInitiated) { Self.decode(data, maxPixels: Self.maxPixels) }.value
            image = decoded
            failed = decoded == nil
        }
    }

    private var magnify: some Gesture {
        MagnifyGesture()
            .onChanged { scale = Self.clamp(settled * $0.magnification) }
            .onEnded { _ in
                settled = scale
                if scale <= 1 { reset() }
            }
    }

    private var pan: some Gesture {
        DragGesture()
            .onChanged { if scale > 1 { dragged = $0.translation } }
            .onEnded { _ in
                offset.width += dragged.width
                offset.height += dragged.height
                dragged = .zero
            }
    }

    private func toggleZoom() {
        withAnimation(.spring(duration: 0.3)) {
            if scale > 1 {
                reset()
            } else {
                scale = 2.5
                settled = 2.5
            }
        }
        Haptics.tap()
    }

    private func reset() {
        withAnimation(.spring(duration: 0.3)) {
            scale = 1
            settled = 1
            offset = .zero
            dragged = .zero
        }
    }

    nonisolated public static func clamp(_ scale: CGFloat) -> CGFloat { min(max(scale, 0.8), maxScale) }

    /// The image, at most `maxPixels` on its longest side, decoded now rather than on first draw.
    nonisolated public static func decode(_ data: Data, maxPixels: Int) -> CGImage? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil) else { return nil }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: maxPixels,
        ]
        return CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary)
    }
}
