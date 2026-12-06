import SwiftUI

/// The newest text of a streaming block, fading in as the desktop's does: it shows `rate` glyphs a second, the last
/// of it `since` seconds ago, and each glyph takes `duration` to reach full colour.
public struct StreamFade: Equatable, Sendable {
    public let rate: Double
    public let since: Double
    public let duration: Double

    public init(rate: Double, since: Double, duration: Double) {
        self.rate = rate
        self.since = since
        self.duration = duration
    }

    /// How opaque the glyph `back` glyphs before the last is.
    func opacity(back: Int) -> Double { min(1, (since + Double(back) / rate) / duration) }

    /// How many glyphs from the end are still fading in.
    var fading: Int { max(0, Int(((duration - since) * rate).rounded(.up))) }
}

extension EnvironmentValues {
    /// Set over a streaming block; only the text its newest words land in reads it.
    @Entry public var streamFade: StreamFade? = nil
}
