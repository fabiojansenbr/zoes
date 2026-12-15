import Foundation

/// A page file's own stylesheets and scripts, put into the page: the phone has no folder to load them from.
enum PageAssets {
    /// `html` with each `<link rel="stylesheet" href>` and `<script src></script>` naming a file beside `path` replaced by
    /// that file's text, as `read` gives it. A tag whose file can't be read, or that names a web address, stays.
    @MainActor
    static func inlined(_ html: String, at path: String, read: @MainActor @Sendable (String) async -> String?) async -> String {
        let out = NSMutableString(string: html)
        for tag in tags(html).reversed() {
            guard let text = await read(sibling(tag.ref, of: path)) else { continue }
            let body = text.replacingOccurrences(of: "</\(tag.element)", with: "<\\/\(tag.element)", options: .caseInsensitive)
            out.replaceCharacters(in: tag.range, with: "<\(tag.element)>\(body)</\(tag.element)>")
        }
        return out as String
    }

    /// Where `ref` points from the page at `path`, with `.` and `..` resolved.
    static func sibling(_ ref: String, of path: String) -> String {
        var parts = path.split(separator: "/", omittingEmptySubsequences: false).dropLast().map(String.init)
        for part in ref.split(separator: "/").map(String.init) {
            switch part {
            case "", ".": continue
            case "..": if let last = parts.last, !last.isEmpty { parts.removeLast() }
            default: parts.append(part)
            }
        }
        return parts.joined(separator: "/")
    }

    private struct Tag {
        let range: NSRange
        let element: String
        let ref: String
    }

    nonisolated(unsafe) private static let script = try! NSRegularExpression(pattern: #"<script\b[^>]*\bsrc\s*=\s*["']([^"']+)["'][^>]*>\s*</script\s*>"#, options: .caseInsensitive)
    nonisolated(unsafe) private static let link = try! NSRegularExpression(pattern: #"<link\b[^>]*>"#, options: .caseInsensitive)
    nonisolated(unsafe) private static let href = try! NSRegularExpression(pattern: #"\bhref\s*=\s*["']([^"']+)["']"#, options: .caseInsensitive)
    nonisolated(unsafe) private static let stylesheet = try! NSRegularExpression(pattern: #"\brel\s*=\s*["']?stylesheet\b"#, options: .caseInsensitive)

    private static func tags(_ html: String) -> [Tag] {
        let text = html as NSString
        let all = NSRange(location: 0, length: text.length)
        let scripts = script.matches(in: html, range: all).map { Tag(range: $0.range, element: "script", ref: text.substring(with: $0.range(at: 1))) }
        let links = link.matches(in: html, range: all).compactMap { m -> Tag? in
            let tag = text.substring(with: m.range)
            let whole = NSRange(location: 0, length: (tag as NSString).length)
            guard stylesheet.firstMatch(in: tag, range: whole) != nil, let h = href.firstMatch(in: tag, range: whole) else { return nil }
            return Tag(range: m.range, element: "style", ref: (tag as NSString).substring(with: h.range(at: 1)))
        }
        return (scripts + links).filter { beside($0.ref) }.sorted { $0.range.location < $1.range.location }
    }

    /// Whether `ref` names a file beside the page rather than a web address, a data URL or the machine's root.
    private static func beside(_ ref: String) -> Bool {
        !ref.contains(":") && !ref.hasPrefix("/") && !ref.contains("?") && !ref.contains("#")
    }
}
