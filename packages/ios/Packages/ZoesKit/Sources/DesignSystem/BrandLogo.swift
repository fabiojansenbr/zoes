import SwiftUI

/// A sign-in provider's own mark, drawn from the bundled vectors; Apple's is the system's.
public struct BrandLogo: View {
    public enum Brand: String, Hashable, Sendable {
        case apple, google, github
    }

    let brand: Brand
    let size: CGFloat

    public init(_ brand: Brand, size: CGFloat = 18) {
        self.brand = brand
        self.size = size
    }

    /// The mark of the brand called `name` (`"google"`), if there's one.
    public init?(_ name: String, size: CGFloat = 18) {
        guard let brand = Brand(rawValue: name) else { return nil }
        self.init(brand, size: size)
    }

    public var body: some View {
        switch brand {
        case .apple: Image(systemName: "apple.logo").font(.system(size: size - 1, weight: .medium))
        case .google: Image("google", bundle: .module).resizable().scaledToFit().frame(width: size, height: size)
        case .github: Image("github", bundle: .module).resizable().renderingMode(.template).scaledToFit().frame(width: size, height: size)
        }
    }
}
