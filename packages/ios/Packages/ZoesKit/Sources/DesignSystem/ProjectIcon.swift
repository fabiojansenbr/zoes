import CoreGraphics
import Foundation
import ImageIO
import SwiftUI

public enum PixelIcon: String, CaseIterable, Sendable {
    case alien, books, brain, coffee, diamond, lightning, palette, rocket

    /// The same icon for the same name on every launch and device, for a project that hasn't picked one.
    public static func stable(for name: String) -> PixelIcon {
        let sum = name.unicodeScalars.reduce(UInt32(5381)) { $0 &* 33 &+ $1.value }
        return allCases[Int(sum % UInt32(allCases.count))]
    }

    @MainActor private static var images: [PixelIcon: CGImage] = [:]

    @MainActor public var image: CGImage? {
        if let image = Self.images[self] { return image }
        guard let url = Bundle.module.url(forResource: rawValue, withExtension: "png", subdirectory: "pixel"),
            let source = CGImageSourceCreateWithURL(url as CFURL, nil), let image = CGImageSourceCreateImageAtIndex(source, 0, nil)
        else { return nil }
        Self.images[self] = image
        return image
    }
}

public enum ProjectFace: Hashable, Sendable {
    case pixel(PixelIcon)
    case initial(String)
    case icon(Icon)
}

extension ProjectFace {
    /// A project that hasn't picked an icon: the pixel icon its name hashes to.
    public static func hashed(_ name: String) -> ProjectFace { .pixel(.stable(for: name)) }

    /// The design's sample projects (2.1, 2.9) with the icons it draws, Orbit with its initial; any other name hashes.
    public static func sample(_ name: String) -> ProjectFace {
        switch name {
        case "Ferry": .pixel(.rocket)
        case "Atlas": .pixel(.books)
        case "Quill": .pixel(.palette)
        case "Lumen": .pixel(.lightning)
        case "Harbor": .pixel(.coffee)
        case "Orbit": .initial(name)
        default: hashed(name)
        }
    }
}

/// How a project without its own icon gets one: by hash in the app, as the design draws them in fixtures and gallery scenes.
public enum ProjectFaces: Sendable {
    case hashed, sample

    public func callAsFunction(_ name: String) -> ProjectFace {
        switch self {
        case .hashed: .hashed(name)
        case .sample: .sample(name)
        }
    }
}

extension EnvironmentValues {
    @Entry public var projectFace = ProjectFaces.hashed
}

@MainActor
public struct ProjectTile: View {
    let face: ProjectFace
    let name: String
    let selected: Bool

    public init(_ face: ProjectFace, name: String, selected: Bool = false) {
        self.face = face
        self.name = name
        self.selected = selected
    }

    public var body: some View {
        VStack(spacing: 6) {
            ProjectIcon(face, size: 56)
                .overlay {
                    if selected {
                        RoundedRectangle(cornerRadius: Radius.tile, style: .continuous).strokeBorder(Palette.text.color, lineWidth: 1.5).padding(-0.5)
                    }
                }
            Text(name).font(.system(size: 13, weight: selected ? .semibold : .medium)).foregroundStyle(Palette.text.color).lineLimit(1).frame(maxWidth: 60)
        }
        .frame(width: 60)
        .accessibilityElement()
        .accessibilityLabel(name)
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
    }
}

@MainActor
public struct ProjectIcon: View {
    let face: ProjectFace
    let size: CGFloat

    public init(_ face: ProjectFace, size: CGFloat = 56) {
        self.face = face
        self.size = size
    }

    public var body: some View {
        ZStack {
            switch face {
            case .pixel(let icon):
                if let image = icon.image {
                    Image(decorative: image, scale: 1).interpolation(.none).resizable().frame(width: size * 32 / 56, height: size * 32 / 56)
                }
            case .initial(let letter):
                Text(letter.prefix(1).uppercased()).font(.system(size: size * 22 / 56, weight: .bold)).foregroundStyle(Palette.text.color)
            case .icon(let icon):
                icon.image(size: size * 24 / 56).font(.system(size: size * 21 / 56)).foregroundStyle(Palette.text.color)
            }
        }
        .frame(width: size, height: size)
        .cardBackground(radius: Radius.tile * size / 56)
    }
}

@MainActor
public struct ProjectInitial: View {
    let name: String

    public init(_ name: String) {
        self.name = name
    }

    public var body: some View {
        Text(name.prefix(1).uppercased())
            .font(.system(size: 9.5, weight: .semibold))
            .foregroundStyle(Palette.text.color)
            .frame(width: 16, height: 16)
            .background(Palette.fill.color, in: RoundedRectangle(cornerRadius: 4, style: .continuous))
            .accessibilityHidden(true)
    }
}
