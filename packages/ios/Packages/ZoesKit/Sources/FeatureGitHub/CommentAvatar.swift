import DesignSystem
import SwiftUI

@MainActor
struct CommentAvatar: View {
    let author: String
    var size: CGFloat = 24
    @Environment(\.redactionReasons) private var redaction

    private nonisolated static let colours: [Token] = [0x7A6FD0, 0xC9705F, 0x4F9A82, 0xB98A3E, 0x5F89C9, 0xAD6896].map { .fixed($0 << 8 | 0xFF) }

    var body: some View {
        let placeholder = redaction.contains(.placeholder)
        Text(placeholder ? "" : Self.initials(author))
            .font(.system(size: size * 0.42, weight: .semibold))
            .foregroundStyle(.white)
            .frame(width: size, height: size)
            .background(placeholder ? Palette.text.color.opacity(0.12) : Self.colour(author).color, in: Circle())
            .accessibilityHidden(true)
    }

    nonisolated static func initials(_ author: String) -> String {
        let words = author.split { !$0.isLetter && !$0.isNumber }
        let letters = words.count > 1 ? words.prefix(2).compactMap(\.first) : Array(words.first?.prefix(2) ?? "")
        return String(letters).uppercased()
    }

    /// The same colour for the same name every launch.
    nonisolated static func colour(_ author: String) -> Token {
        colours[author.unicodeScalars.reduce(0) { $0 &+ Int($1.value) } % colours.count]
    }
}
