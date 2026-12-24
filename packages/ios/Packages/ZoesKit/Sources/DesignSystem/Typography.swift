import SwiftUI

/// SF Mono only for branches, paths, diff stats and code.
public struct TextStyle: Hashable, Sendable {
    public let size: CGFloat
    public let weight: Font.Weight
    public let lineHeight: CGFloat
    public let mono: Bool
    public let tracking: CGFloat
    /// The Dynamic Type style whose default size is `size` on iOS, so the step follows the reader's text size there.
    let relativeTo: Font.TextStyle?

    init(_ size: CGFloat, _ weight: Font.Weight, line: CGFloat, mono: Bool = false, tracking: CGFloat = 0, relativeTo: Font.TextStyle? = nil) {
        self.size = size
        self.weight = weight
        lineHeight = line
        self.mono = mono
        self.tracking = tracking
        self.relativeTo = relativeTo
    }

    public var font: Font {
        let design: Font.Design = mono ? .monospaced : .default
        // macOS's text styles are smaller than iOS's, so there (the gallery) the design's points are used as they are.
        #if os(iOS)
            if let relativeTo { return Font.system(relativeTo, design: design, weight: weight) }
        #endif
        return Font.system(size: size, weight: weight, design: design)
    }

    /// The leading SwiftUI adds between lines to reach `lineHeight`; SF's own line is about 1.2× its size.
    public var lineSpacing: CGFloat { max(0, lineHeight - size * 1.2) }

    public func weight(_ weight: Font.Weight) -> TextStyle {
        TextStyle(size, weight, line: lineHeight, mono: mono, tracking: tracking, relativeTo: relativeTo)
    }

    public static let largeTitle = TextStyle(34, .bold, line: 41, tracking: 0.34, relativeTo: .largeTitle)
    public static let title = TextStyle(22, .semibold, line: 28, relativeTo: .title2)
    public static let headline = TextStyle(17, .semibold, line: 22, relativeTo: .headline)
    public static let rowTitle = TextStyle(17, .medium, line: 22, relativeTo: .body)
    public static let body = TextStyle(17, .regular, line: 23, relativeTo: .body)
    public static let callout = TextStyle(16, .regular, line: 21, relativeTo: .callout)
    /// "Up next", "Working".
    public static let groupHeader = TextStyle(15, .semibold, line: 20, relativeTo: .subheadline)
    public static let footnote = TextStyle(13, .regular, line: 18, relativeTo: .footnote)
    /// A row's second line, in `text2`.
    public static let meta = TextStyle(13, .regular, line: 18, relativeTo: .footnote)
    /// Tab labels.
    public static let micro = TextStyle(11, .medium, line: 13)
    /// The composer's pills.
    public static let pill = TextStyle(13, .medium, line: 16)
    public static let branch = TextStyle(12.5, .medium, line: 16, mono: true)
    public static let diffStat = TextStyle(13, .medium, line: 16, mono: true)
    public static let code = TextStyle(12, .regular, line: 18, mono: true)
    /// Menu section titles: "ACCESS", in capitals with tracking.
    public static let caps = TextStyle(12, .semibold, line: 14, tracking: 0.66)
}

extension View {
    public func textStyle(_ style: TextStyle) -> some View {
        font(style.font).lineSpacing(style.lineSpacing).tracking(style.tracking)
    }
}

public enum Typography {
    public static let largeTitle = TextStyle.largeTitle.font
    public static let title = TextStyle.title.font
    public static let headline = TextStyle.headline.font
    public static let rowTitle = TextStyle.rowTitle.font
    public static let body = TextStyle.body.font
    public static let callout = TextStyle.callout.font
    public static let groupHeader = TextStyle.groupHeader.font
    public static let footnote = TextStyle.footnote.font
    public static let meta = TextStyle.meta.font
    public static let micro = TextStyle.micro.font
    public static let pill = TextStyle.pill.font
    public static let branch = TextStyle.branch.font
    public static let diffStat = TextStyle.diffStat.font
    public static let code = TextStyle.code.font
    /// Elapsed times and counts that tick, so their width holds still.
    public static let digits = TextStyle.meta.font.monospacedDigit()
}
