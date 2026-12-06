import SwiftUI

/// How a prompt's chips, links, quotes and code look, in the bubble and in the composer alike.
enum PromptStyle {
    enum Chip { case chip, code }

    static let chipSize: CGFloat = 15
    static let codeSize: CGFloat = 14.5
    static let chipRadius: CGFloat = 6
    static let codeRadius: CGFloat = 4
    static let barWidth: CGFloat = 3
    /// Where a quote's text starts: its bar, and the gap after it.
    static let quoteInset: CGFloat = 13
    static let barOpacity = 0.22
    static let codeOpacity = 0.07
}
