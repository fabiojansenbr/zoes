#if canImport(AppKit)
    import AppKit
    import SwiftUI
    import Testing
    @testable import DesignSystem

    @Suite("Brand logos")
    @MainActor
    struct BrandLogoTests {
        private func inked(_ brand: BrandLogo.Brand) -> Set<UInt32> {
            let renderer = ImageRenderer(content: BrandLogo(brand, size: 48).foregroundStyle(.white))
            renderer.scale = 1
            guard let cg = renderer.cgImage else { return [] }
            let rep = NSBitmapImageRep(cgImage: cg)
            var colours = Set<UInt32>()
            for x in 0..<rep.pixelsWide {
                for y in 0..<rep.pixelsHigh {
                    guard let c = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB), c.alphaComponent > 0.8 else { continue }
                    let r = UInt32(c.redComponent * 3.99), g = UInt32(c.greenComponent * 3.99), b = UInt32(c.blueComponent * 3.99)
                    colours.insert(r << 4 | g << 2 | b)
                }
            }
            return colours
        }

        @Test("Google's mark is drawn in its four colours, not one")
        func googleIsMulticolour() {
            #expect(inked(.google).count >= 4)
        }

        @Test("GitHub's mark is drawn in the tint it's given")
        func githubTakesTheTint() {
            #expect(inked(.github) == [0x3F])
        }
    }
#endif
