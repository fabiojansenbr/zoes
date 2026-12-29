import DesignSystem
import Domain
import CoreGraphics
import Foundation
import Highlight
import Stores
import Wire

/// What the preview screen draws for a file, decided from its read alone (desktop `PreviewState::body`).
enum PreviewBody: Equatable {
    case loading
    case code(String, language: String)
    case markdown(String)
    case svg(String)
    case image(Data)
    /// A binary file with its bytes, for Quick Look.
    case document(Data)
    case note(String, systemImage: String, detail: String? = nil)
    /// The read failed; the screen offers Try Again.
    case failed(String)
    case folder

    /// Markdown and SVG render unless `source` asks for their text.
    static func of(_ phase: FilePreview.Phase, path: String, source: Bool) -> PreviewBody {
        switch phase {
        case .loading: return .loading
        case .failed(let message): return .failed(message)
        case .folder: return .folder
        case .loaded(let read): return of(read, path: path, source: source)
        }
    }

    static func of(_ read: FsRead, path: String, source: Bool) -> PreviewBody {
        switch read.kind {
        case .text:
            let text = read.text ?? ""
            if !source, read.mime == "image/svg+xml" { return .svg(text) }
            if !source, read.language == "markdown" || FileText.isMarkdown(path) { return .markdown(text) }
            return .code(text, language: language(read, path: path))
        case .image:
            guard let data = read.data else { return .note(unreadable, systemImage: "photo") }
            return .image(data)
        case .binary:
            guard let data = read.data else { return .note("Binary file · \(FileText.size(read.size))", systemImage: "doc.zipper") }
            return .document(data)
        case .tooLarge: return .note("Too large to preview · \(FileText.size(read.size))", systemImage: "doc.badge.ellipsis")
        default: return .note(unreadable, systemImage: "eye.slash", detail: unreadableWhy)
        }
    }

    static let unreadable = "Can't read this file"
    /// pocketd says only that it couldn't.
    static let unreadableWhy = "It may be a broken link, a special file, or not readable."

    /// The language id the preview highlights and names: the Mac's, else the highlighter's for the path. pocketd says
    /// "text" for every name it doesn't know, so that counts as not knowing.
    static func language(_ read: FsRead, path: String) -> String {
        read.language.flatMap { $0 == "text" ? nil : $0 } ?? Highlighter.language(for: path)
    }

    /// Whether the file has a rendered look and a source look to switch between.
    static func hasSource(_ read: FsRead?, path: String) -> Bool {
        guard let read, read.kind == .text else { return false }
        return read.mime == "image/svg+xml" || read.language == "markdown" || FileText.isMarkdown(path)
    }

    static func isSVG(_ read: FsRead?) -> Bool { read?.kind == .text && read?.mime == "image/svg+xml" }

    /// The line over a cut file: "Showing the first 512.0 KB of 3.0 MB".
    static func truncation(_ read: FsRead) -> String? {
        guard read.truncated == true else { return nil }
        return "Showing the first \(FileText.size(read.text?.utf8.count ?? 0)) of \(FileText.size(read.size))"
    }

    static func subtitle(_ read: FsRead?, path: String, source: Bool = false) -> String? {
        let folder = FileText.folder(path)
        guard let read, read.kind != .unreadable else { return folder.isEmpty ? nil : folder }
        let size = FileText.size(read.size)
        switch of(read, path: path, source: source) {
        case .markdown: return "Rendered"
        case .svg(let text): return ([size] + (SVGSize.of(text).map { ["\(Int($0.width)) × \(Int($0.height))"] } ?? [])).joined(separator: " · ")
        case .image(let data): return (ImageFacts.pixels(data).map { ["\($0.width) × \($0.height)"] } ?? []).appending(size).joined(separator: " · ")
        case .code(let text, _): return [folder.isEmpty ? nil : folder + "/", lines(text)].compactMap { $0 }.joined(separator: " · ")
        default: return [folder.isEmpty ? nil : folder + "/", size].compactMap { $0 }.joined(separator: " · ")
        }
    }

    /// A last line without its newline counts too.
    static func lines(_ text: String) -> String {
        let count = text.utf8.reduce(0) { $0 + ($1 == 0x0A ? 1 : 0) } + (text.isEmpty || text.hasSuffix("\n") ? 0 : 1)
        return count == 1 ? "1 line" : "\(count) lines"
    }
}

extension Array {
    fileprivate func appending(_ element: Element) -> [Element] { self + [element] }
}

enum SVGSize {
    static func of(_ svg: String) -> CGSize? {
        guard let open = svg.range(of: "<svg"), let close = svg[open.upperBound...].firstIndex(of: ">") else { return nil }
        let tag = String(svg[open.upperBound..<close])
        if let box = attribute("viewBox", in: tag) {
            let parts = box.split(whereSeparator: { $0 == " " || $0 == "," }).compactMap { Double($0) }
            if parts.count == 4, let size = sized(parts[2], parts[3]) { return size }
        }
        if let w = attribute("width", in: tag).flatMap(number), let h = attribute("height", in: tag).flatMap(number), let size = sized(w, h) {
            return size
        }
        return nil
    }

    /// Past a million points a size is nonsense, and its `Int` would trap.
    private static func sized(_ w: Double, _ h: Double) -> CGSize? {
        let fits = 0 < w && w <= 1_000_000 && 0 < h && h <= 1_000_000
        return fits ? CGSize(width: w, height: h) : nil
    }

    private static func attribute(_ name: String, in tag: String) -> String? {
        guard let start = tag.range(of: name + "=\"") else { return nil }
        let rest = tag[start.upperBound...]
        return rest.firstIndex(of: "\"").map { String(rest[..<$0]) }
    }

    private static func number(_ text: String) -> Double? { Double(text.filter { $0.isNumber || $0 == "." }) }
}

/// How a git letter reads: its colour and word, as the Explorer's `status_word`.
enum GitLetter {
    static func color(_ letter: String) -> Token {
        switch letter {
        case "A", "?": Palette.success
        case "D", "U": Palette.failed
        default: Palette.waiting
        }
    }

    static func word(_ letter: String) -> String {
        switch letter {
        case "A": "Added"
        case "?": "Untracked"
        case "D": "Deleted"
        case "R": "Renamed"
        case "U": "Conflict"
        default: "Modified"
        }
    }
}

struct SearchHit: Equatable {
    let name: String
    let folder: String
    /// Offsets into `name`'s characters that matched.
    let marked: [Int]
    /// Character offsets into `folder`.
    let folderMarked: [Int]

    init(path: String, query: String) {
        name = FileText.baseName(path)
        folder = FileText.folder(path)
        let offsets = Set(FuzzyMatch.positions(FuzzyMatch.normalize(query), in: path))
        let nameStart = path.utf8.count - name.utf8.count
        func characters(of text: String, from start: Int) -> [Int] {
            var out: [Int] = []
            var byte = start
            for (i, c) in text.enumerated() {
                if offsets.contains(byte) { out.append(i) }
                byte += c.utf8.count
            }
            return out
        }
        marked = characters(of: name, from: nameStart)
        folderMarked = characters(of: folder, from: 0)
    }
}
