import Foundation

/// The user's prompt as its bubble shows it.
public enum Bubble {
    public static let collapsedLines = 5
    public static let lineHeight: Double = 24
    public static let textSize: Double = 16
    /// A bubble's widest, of the reading width.
    public static let width = 0.78

    /// A run of a prompt's text, and how it shows.
    public struct Segment: Hashable, Sendable {
        public enum Kind: Hashable, Sendable {
            case plain
            /// A `/command` or `/skill`, as a chip.
            case command
            /// An `@path`, as a chip of its name; `path` is what it names.
            case mention(path: String)
            /// A web address, which opens `url`.
            case link(url: String)
            /// `code` between backticks, shown without them.
            case code

            /// A command or a mention, which a backspace takes whole.
            public var isChip: Bool {
                switch self {
                case .command, .mention: true
                default: false
                }
            }
        }

        public var text: String
        public var kind: Kind

        public init(_ text: String, _ kind: Kind) {
            self.text = text
            self.kind = kind
        }
    }

    /// A stretch of the raw text and how it shows, in UTF-8 offsets.
    public struct Span: Hashable, Sendable {
        public var range: Range<Int>
        /// Never `plain`.
        public var kind: Segment.Kind

        public init(_ range: Range<Int>, _ kind: Segment.Kind) {
            self.range = range
            self.kind = kind
        }
    }

    /// A paragraph or a quote, of the segments it shows.
    public struct Block: Hashable, Sendable {
        public enum Kind: Hashable, Sendable { case text, quote }

        public var kind: Kind
        public var segments: [Segment]

        public init(_ kind: Kind, _ segments: [Segment]) {
            self.kind = kind
            self.segments = segments
        }
    }

    /// Where a quote line's text starts, after its `> `.
    public static let quoteMark = 2

    /// The chips, links and code in `text`, in order and apart. A chip or code wins over a link it holds, and code over a chip.
    public static func spans(_ text: String) -> [Span] {
        let bytes = Array(text.utf8)
        func slice(_ r: Range<Int>) -> String { String(decoding: bytes[r], as: UTF8.self) }
        var out = codeRanges(bytes).map { Span($0, .code) }
        func free(_ r: Range<Int>) -> Bool { !out.contains { $0.range.overlaps(r) } }
        let m = marks(text)
        for r in m.commands where free(r) { out.append(Span(r, .command)) }
        for r in m.mentions where free(r) { out.append(Span(r, .mention(path: slice(r.lowerBound + 1..<r.upperBound)))) }
        for (r, url) in links(text) where free(r) { out.append(Span(r, .link(url: url))) }
        return out.sorted { $0.range.lowerBound < $1.range.lowerBound }
    }

    /// Each line of `text` that starts with `> `, `> ` included.
    public static func quoteLines(_ text: String) -> [Range<Int>] {
        lines(Array(text.utf8)).filter(\.quote).map(\.range)
    }

    /// `text` as paragraphs and quotes, the lines of each kept together.
    public static func blocks(_ text: String) -> [Block] {
        let bytes = Array(text.utf8)
        let spans = spans(text)
        var out: [Block] = []
        var run: [(range: Range<Int>, quote: Bool)] = []
        func flush() {
            guard let first = run.first else { return }
            if first.quote {
                var segments: [Segment] = []
                for (i, line) in run.enumerated() {
                    if i > 0 { segments.append(Segment("\n", .plain)) }
                    segments += Self.segments(bytes, spans, in: line.range.lowerBound + quoteMark..<line.range.upperBound)
                }
                out.append(Block(.quote, joined(segments)))
            } else {
                // A blank line beside a quote is the gap between blocks, not a line of its own.
                let edge = run.drop { $0.range.isEmpty }.dropLast(run.reversed().prefix { $0.range.isEmpty }.count)
                if let from = edge.first, let to = edge.last {
                    out.append(Block(.text, Self.segments(bytes, spans, in: from.range.lowerBound..<to.range.upperBound)))
                }
            }
            run = []
        }
        for line in lines(bytes) {
            if let last = run.last, last.quote != line.quote { flush() }
            run.append(line)
        }
        flush()
        return out
    }

    /// `text` with its chips and links named and each mention shown by its name.
    public static func segments(_ text: String) -> [Segment] {
        let bytes = Array(text.utf8)
        return segments(bytes, spans(text), in: 0..<bytes.count)
    }

    /// Where the chip a backspace at `cursor` deletes whole stands: one ending just before the space that follows it, as a
    /// pick leaves it, so that correcting a name still being typed takes a letter at a time.
    public static func chipBeforeSpace(_ text: String, cursor: Int) -> Range<Int>? {
        let bytes = Array(text.utf8)
        guard cursor >= 1, cursor <= bytes.count, bytes[cursor - 1] == 0x20 else { return nil }
        return spans(text).first { $0.range.upperBound == cursor - 1 && $0.kind.isChip }.map { $0.range.lowerBound..<cursor }
    }

    /// The draft once a backspace from `old` to `new` takes the chip `chipBeforeSpace` names whole, and where the caret goes;
    /// nil for any other edit. `caret` is the insertion point in `old`, nil while a range was selected: cutting a selected
    /// space reads the same as a backspace. So does a forward delete of a second space after the caret, so a chip followed
    /// by two spaces goes a space at a time.
    public static func backspaced(from old: String, to new: String, caret: Int?) -> (text: String, cursor: Int)? {
        let a = Array(old.utf8), b = Array(new.utf8)
        guard let end = caret, end <= a.count, b.count < a.count else { return nil }
        let start = end - (a.count - b.count)
        guard start >= 0, end == a.count || a[end] != a[end - 1], a[..<start] == b[..<start], a[end...] == b[start...],
              String(decoding: a[start..<end], as: UTF8.self).count == 1,
              let chip = chipBeforeSpace(old, cursor: end)
        else { return nil }
        return (String(decoding: a[..<chip.lowerBound] + a[chip.upperBound...], as: UTF8.self), chip.lowerBound)
    }

    private static func segments(_ bytes: [UInt8], _ spans: [Span], in range: Range<Int>) -> [Segment] {
        func slice(_ r: Range<Int>) -> String { String(decoding: bytes[r], as: UTF8.self) }
        var out: [Segment] = []
        var at = range.lowerBound
        for span in spans where range.contains(span.range.lowerBound) && span.range.upperBound <= range.upperBound {
            let r = span.range
            if r.lowerBound > at { out.append(Segment(slice(at..<r.lowerBound), .plain)) }
            switch span.kind {
            case .mention(let path): out.append(Segment(mentionName(path), span.kind))
            case .code: out.append(Segment(slice(r.lowerBound + 1..<r.upperBound - 1), .code))
            default: out.append(Segment(slice(r), span.kind))
            }
            at = r.upperBound
        }
        if at < range.upperBound { out.append(Segment(slice(at..<range.upperBound), .plain)) }
        return out
    }

    private static func joined(_ segments: [Segment]) -> [Segment] {
        segments.reduce(into: []) { out, s in
            if s.kind == .plain, let last = out.last, last.kind == .plain {
                out[out.count - 1].text += s.text
            } else {
                out.append(s)
            }
        }
    }

    private static func lines(_ bytes: [UInt8]) -> [(range: Range<Int>, quote: Bool)] {
        guard !bytes.isEmpty else { return [] }
        var out: [(Range<Int>, Bool)] = []
        var start = 0
        for i in 0...bytes.count where i == bytes.count || bytes[i] == 0x0A {
            out.append((start..<i, bytes[start..<i].starts(with: [0x3E, 0x20])))
            start = i + 1
        }
        return out
    }

    /// Each `` `code` `` on one line, backticks included.
    private static func codeRanges(_ bytes: [UInt8]) -> [Range<Int>] {
        var out: [Range<Int>] = []
        var i = 0
        while i < bytes.count {
            guard bytes[i] == 0x60 else {
                i += 1
                continue
            }
            var j = i + 1
            while j < bytes.count, bytes[j] != 0x60, bytes[j] != 0x0A { j += 1 }
            if j < bytes.count, bytes[j] == 0x60, j > i + 1 {
                out.append(i..<j + 1)
                i = j + 1
            } else {
                i += 1
            }
        }
        return out
    }

    private static let detector = try? NSDataDetector(types: NSTextCheckingResult.CheckingType.link.rawValue)

    /// The web addresses in `text`. Bare `parser.rs` and `notes.md` pass for hosts, as do emails, so a link is one with a
    /// scheme, a `www.`, or a path after its host.
    private static func links(_ text: String) -> [(Range<Int>, String)] {
        let whole = NSRange(text.startIndex..., in: text)
        return (detector?.matches(in: text, range: whole) ?? []).compactMap { m in
            guard let url = m.url, let range = Range(m.range, in: text), ["http", "https"].contains(url.scheme?.lowercased()) else { return nil }
            let written = text[range].lowercased()
            guard written.hasPrefix("http") || written.hasPrefix("www.") || written.contains("/") else { return nil }
            let lower = text.utf8.distance(from: text.utf8.startIndex, to: range.lowerBound)
            // The detector's scheme for a bare address differs by OS version.
            return (lower..<lower + text[range].utf8.count, written.hasPrefix("http") ? url.absoluteString : "https://\(text[range])")
        }
    }

    public static func needsCollapse(_ lines: Int) -> Bool { lines > collapsedLines }

    /// Growing or shrinking by `delta` pt takes longer the further it goes, up to 850 ms.
    public static func tween(_ delta: Double) -> Seconds {
        Double(Int(min(220 + delta * 0.32, 850))) / 1000
    }

    /// Under the last prompt the agent hasn't taken: when it will.
    public static func waiting(_ who: String, _ count: Int) -> String {
        count > 1 ? "\(who) reads these \(count) after its current step" : "\(who) reads this after its current step"
    }

    /// Under a command sent mid-turn, which the agent runs only once the turn ends.
    public static func afterTurn(_ who: String) -> String {
        "\(who) runs this when its current turn ends"
    }

    public static let notDelivered = "Not delivered — tap to retry"
}
