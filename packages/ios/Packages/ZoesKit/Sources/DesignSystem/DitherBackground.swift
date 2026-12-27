import CoreGraphics
import SwiftUI

/// Rendered once per dither and grid and cached, so redraws and scrolling only stretch a bitmap.
@MainActor
public struct DitherBackground: View {
    let dither: Dither

    public init(_ dither: Dither) {
        self.dither = dither
    }

    public var body: some View {
        GeometryReader { geometry in
            let (cols, rows) = dither.grid(geometry.size)
            if let image = DitherCache.image(dither, cols: cols, rows: rows) {
                Image(decorative: image, scale: 1).interpolation(.none).resizable().frame(width: geometry.size.width, height: geometry.size.height)
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

extension View {
    /// Anchored to the screen's top edge.
    public func ditherBackground(_ dither: Dither, height: CGFloat) -> some View {
        background(alignment: .top) {
            DitherBackground(dither).frame(height: height).ignoresSafeArea(edges: [.top, .horizontal])
        }
    }
}

@MainActor
enum DitherCache {
    struct Key: Hashable {
        let dither: Dither
        let cols: Int
        let rows: Int
    }

    private static var images: [Key: CGImage] = [:]

    static func image(_ dither: Dither, cols: Int, rows: Int) -> CGImage? {
        guard cols > 0, rows > 0 else { return nil }
        let key = Key(dither: dither, cols: cols, rows: rows)
        if let image = images[key] { return image }
        // A handful of screens and sizes; dropping all on overflow keeps the cache from growing with rotations and resizes.
        if images.count > 24 { images.removeAll() }
        let image = render(dither, cols: cols, rows: rows)
        images[key] = image
        return image
    }

    nonisolated static func render(_ dither: Dither, cols: Int, rows: Int) -> CGImage? {
        let bytes = dither.pixels(cols: cols, rows: rows)
        guard let provider = CGDataProvider(data: Data(bytes) as CFData) else { return nil }
        return CGImage(
            width: cols, height: rows, bitsPerComponent: 8, bitsPerPixel: 32, bytesPerRow: cols * 4, space: CGColorSpace(name: CGColorSpace.sRGB)!,
            bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.premultipliedLast.rawValue), provider: provider, decode: nil, shouldInterpolate: false,
            intent: .defaultIntent)
    }
}
