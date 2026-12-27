import SwiftUI

/// A file's type on a tile of its own colour, as a flat list's rows lead with it.
@MainActor
public struct FileTile: View {
    let type: FileType?
    let size: CGFloat

    public init(_ path: String, size: CGFloat = FlatRow.tile) {
        type = FileType.of(path)
        self.size = size
    }

    public var body: some View {
        let tint = type?.tint ?? Palette.text2
        let shape = RoundedRectangle(cornerRadius: size * 0.29, style: .continuous)
        Group {
            if let type {
                Text(type.label).font(.system(size: size * (type.label.count > 2 ? 0.28 : 0.33), weight: .bold))
            } else {
                Image(systemName: "doc").font(.system(size: size * 0.38, weight: .medium))
            }
        }
        .foregroundStyle(tint.color)
        .frame(width: size, height: size)
        .background(tint.color.opacity(0.11), in: shape)
        .background(Palette.surface.color, in: shape)
        .overlay(shape.strokeBorder(tint.color.opacity(0.2), lineWidth: Border.width))
        .accessibilityHidden(true)
    }
}

extension FileType {
    /// Its colour as text: halfway to white on dark, where the colour alone is too dim to read.
    var tint: Token {
        let lifted = (0..<3).reduce(UInt32(0)) { out, i in
            let c = rgb >> (16 - 8 * UInt32(i)) & 0xFF
            return out << 8 | (c + (0xFF - c) * 45 / 100)
        }
        return Token(rgb << 8 | 0xFF, lifted << 8 | 0xFF)
    }
}
