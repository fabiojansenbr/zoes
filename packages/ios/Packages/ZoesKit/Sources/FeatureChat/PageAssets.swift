import Foundation

/// A page file's own stylesheets and scripts, put into the page: the phone has no folder to load them from.
enum PageAssets {
    /// `html` with each plain `<link rel="stylesheet" href>` and `<script src></script>` naming a file beside `path`
    /// replaced by that file's text, as `read` gives it. A tag with other attributes (a module, `defer`, `media`,
    /// `integrity`, …) stays as it is, since inline it would run or apply differently. `complete` is false when a file
    /// couldn't be read; its tag stays.
    @MainActor
    static func inlined(_ html: String, at path: String, read: @MainActor @Sendable (String) async -> String?) async -> (html: String, complete: Bool) {
        let out = NSMutableString(string: html)
        var complete = true
        for tag in tags(html).reversed() {
            guard let text = await read(sibling(tag.ref, of: path)) else {
                complete = false
                continue
            }
            let body = text.replacingOccurrences(of: "</\(tag.element)", with: "<\\/\(tag.element)", options: .caseInsensitive)
            out.replaceCharacters(in: tag.range, with: "<\(tag.element)>\(body)</\(tag.element)>")
        }
        return (out as String, complete)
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

    private static let script = try! NSRegularExpression(pattern: #"<script\b((?:[^>"']|"[^"]*"|'[^']*')*)>\s*</script\s*>"#, options: .caseInsensitive)
    private static let link = try! NSRegularExpression(pattern: #"<link\b((?:[^>"']|"[^"]*"|'[^']*')*)>"#, options: .caseInsensitive)
    private static let attribute = try! NSRegularExpression(pattern: #"([^\s=/>]+)(?:\s*=\s*("[^"]*"|'[^']*'|[^\s>]+))?"#)

    private static func tags(_ html: String) -> [Tag] {
        let text = html as NSString
        let all = NSRange(location: 0, length: text.length)
        // A tag found inside another, as in a script's attribute, is part of that one, never a tag of its own.
        var found = (script.matches(in: html, range: all).map { ($0, true) } + link.matches(in: html, range: all).map { ($0, false) })
            .sorted { $0.0.range.location < $1.0.range.location }
        var end = 0
        found = found.filter { m, _ in
            defer { end = max(end, NSMaxRange(m.range)) }
            return m.range.location >= end
        }
        let scripts = found.filter(\.1).map(\.0).compactMap { m -> Tag? in
            let attrs = attributes(text.substring(with: m.range(at: 1)))
            guard let src = attrs["src"], attrs.keys.allSatisfy({ $0 == "src" || $0 == "type" }),
                  ["text/javascript", "application/javascript", nil].contains(attrs["type"]?.lowercased()) else { return nil }
            return Tag(range: m.range, element: "script", ref: src)
        }
        let links = found.filter { !$0.1 }.map(\.0).compactMap { m -> Tag? in
            let attrs = attributes(text.substring(with: m.range(at: 1)))
            guard attrs["rel"]?.lowercased() == "stylesheet", let href = attrs["href"],
                  attrs.keys.allSatisfy({ ["rel", "href", "type", "media"].contains($0) }),
                  ["text/css", nil].contains(attrs["type"]?.lowercased()), ["all", nil].contains(attrs["media"]?.lowercased()) else { return nil }
            return Tag(range: m.range, element: "style", ref: href)
        }
        return (scripts + links).filter { beside($0.ref) }.sorted { $0.range.location < $1.range.location }
    }

    /// A tag's attributes by lowercased name, values unquoted; a bare attribute has an empty value.
    private static func attributes(_ text: String) -> [String: String] {
        let ns = text as NSString
        var out: [String: String] = [:]
        for m in attribute.matches(in: text, range: NSRange(location: 0, length: ns.length)) {
            let name = ns.substring(with: m.range(at: 1)).lowercased()
            var value = m.range(at: 2).location == NSNotFound ? "" : ns.substring(with: m.range(at: 2))
            if let first = value.first, first == "\"" || first == "'" { value = String(value.dropFirst().dropLast()) }
            out[name] = value
        }
        return out
    }

    /// Whether `ref` names a file beside the page rather than a web address, a data URL or the machine's root.
    private static func beside(_ ref: String) -> Bool {
        !ref.isEmpty && !ref.contains(":") && !ref.hasPrefix("/") && !ref.contains("?") && !ref.contains("#")
    }
}
