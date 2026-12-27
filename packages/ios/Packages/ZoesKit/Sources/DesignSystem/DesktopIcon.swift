import CoreGraphics
import SwiftUI

extension Image {
    /// An icon by name: the drawn outline of `DesktopIcon` where SF Symbols has no match, else that SF Symbol. `size` is in
    /// points and applies only to the drawn ones, which don't follow the font.
    @MainActor
    public static func named(_ name: String, size: CGFloat) -> Image {
        guard let glyph = DesktopIcon(rawValue: name), let image = glyph.image(size: size) else { return Image(systemName: name) }
        return image
    }
}

/// Outlines on a 24-unit grid that SF Symbols draws differently or not at all: the design's (page 02), drawn once per
/// size since iOS can't draw an SVG file.
enum DesktopIcon: String, CaseIterable {
    case worktree, branch, commit, prOpen, prMerged, prClosed, prDraft, laptop

    @MainActor private static var drawn: [String: CGImage] = [:]

    @MainActor
    func image(size: CGFloat) -> Image? {
        let key = "\(rawValue)-\(size)"
        let scale: CGFloat = 3
        if Self.drawn[key] == nil { Self.drawn[key] = draw(pixels: Int(size * scale)) }
        return Self.drawn[key].map { Image(decorative: $0, scale: scale).renderingMode(.template) }
    }

    private func draw(pixels: Int) -> CGImage? {
        guard let context = CGContext(
            data: nil, width: pixels, height: pixels, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        else { return nil }
        let unit = CGFloat(pixels) / 24
        context.translateBy(x: 0, y: CGFloat(pixels))
        context.scaleBy(x: unit, y: -unit)
        context.setStrokeColor(CGColor(red: 0, green: 0, blue: 0, alpha: 1))
        context.setLineWidth(1.5)
        context.setLineCap(.round)
        context.setLineJoin(.round)
        context.addPath(outline.cgPath)
        context.strokePath()
        return context.makeImage()
    }

    private var outline: Path {
        var path = Path()
        func ring(_ x: CGFloat, _ y: CGFloat) { path.addEllipse(in: CGRect(x: x - 2, y: y - 2, width: 4, height: 4)) }
        func line(_ x0: CGFloat, _ y0: CGFloat, _ x1: CGFloat, _ y1: CGFloat) {
            path.move(to: CGPoint(x: x0, y: y0))
            path.addLine(to: CGPoint(x: x1, y: y1))
        }
        switch self {
        case .worktree:
            path.move(to: CGPoint(x: 11.5, y: 18.5))
            path.addLine(to: CGPoint(x: 5, y: 18.5))
            path.addLine(to: CGPoint(x: 5, y: 4))
            line(5, 9.5, 11.5, 9.5)
            path.addRoundedRect(in: CGRect(x: 12, y: 7, width: 8, height: 5), cornerSize: CGSize(width: 1.6, height: 1.6))
            path.addRoundedRect(in: CGRect(x: 12, y: 16, width: 8, height: 5), cornerSize: CGSize(width: 1.6, height: 1.6))
        case .branch:
            ring(6.5, 5.5)
            ring(6.5, 18.5)
            ring(17.5, 6.5)
            line(6.5, 7.5, 6.5, 16.5)
            path.move(to: CGPoint(x: 17.5, y: 8.5))
            path.arc(to: CGPoint(x: 12.5, y: 13.5), radius: 5, clockwise: true)
            path.addLine(to: CGPoint(x: 10.5, y: 13.5))
            path.arc(to: CGPoint(x: 6.5, y: 16.5), radius: 4, clockwise: false)
        case .commit:
            path.addEllipse(in: CGRect(x: 8.5, y: 8.5, width: 7, height: 7))
            line(3, 12, 8.5, 12)
            line(15.5, 12, 21, 12)
        case .prOpen:
            ring(6, 6)
            ring(6, 18)
            ring(18, 18)
            line(6, 8, 6, 16)
            path.move(to: CGPoint(x: 18, y: 16))
            path.addLine(to: CGPoint(x: 18, y: 9.5))
            path.arc(to: CGPoint(x: 15, y: 6.5), radius: 3, clockwise: false)
            path.addLine(to: CGPoint(x: 10.5, y: 6.5))
            path.move(to: CGPoint(x: 12.5, y: 4))
            path.addLine(to: CGPoint(x: 10, y: 6.5))
            path.addLine(to: CGPoint(x: 12.5, y: 9))
        case .prMerged:
            ring(6, 6)
            ring(6, 18)
            ring(18, 13)
            line(6, 8, 6, 16)
            path.move(to: CGPoint(x: 6, y: 8))
            path.addCurve(to: CGPoint(x: 12, y: 13), control1: CGPoint(x: 6, y: 11), control2: CGPoint(x: 8.5, y: 13))
            path.addLine(to: CGPoint(x: 16, y: 13))
        case .prClosed:
            ring(6, 6)
            ring(6, 18)
            ring(18, 18)
            line(6, 8, 6, 16)
            line(18, 12.5, 18, 16)
            line(15.8, 4.8, 20.2, 9.2)
            line(20.2, 4.8, 15.8, 9.2)
        case .prDraft:
            ring(6, 6)
            ring(6, 18)
            ring(18, 18)
            line(6, 8, 6, 16)
            line(18, 6, 18, 7)
            line(18, 10.5, 18, 12)
        case .laptop:
            path = LaptopOutline.Shape24().path(in: CGRect(x: 0, y: 0, width: 24, height: 24))
        }
        return path
    }
}

extension Path {
    /// An SVG `a r r 0 0 sweep` from the current point: the shorter arc of `radius` to `end`.
    fileprivate mutating func arc(to end: CGPoint, radius: CGFloat, clockwise: Bool) {
        guard let start = currentPoint else { return }
        let chord = hypot(end.x - start.x, end.y - start.y)
        let height = (radius * radius - chord * chord / 4).squareRoot()
        let side: CGFloat = clockwise ? 1 : -1
        let center = CGPoint(
            x: (start.x + end.x) / 2 + side * height * -(end.y - start.y) / chord,
            y: (start.y + end.y) / 2 + side * height * (end.x - start.x) / chord)
        let from = atan2(start.y - center.y, start.x - center.x)
        var sweep = atan2(end.y - center.y, end.x - center.x) - from
        if clockwise && sweep < 0 { sweep += 2 * .pi }
        if !clockwise && sweep > 0 { sweep -= 2 * .pi }
        let k = 4 / 3 * tan(sweep / 4) * radius
        addCurve(
            to: end,
            control1: CGPoint(x: start.x - k * sin(from), y: start.y + k * cos(from)),
            control2: CGPoint(x: end.x + k * sin(from + sweep), y: end.y - k * cos(from + sweep)))
    }
}
