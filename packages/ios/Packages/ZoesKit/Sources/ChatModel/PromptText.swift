import Foundation

public enum PromptText {
    /// A prompt folded onto one line, its line breaks read as spaces.
    public static func oneLine(_ text: String) -> String {
        lines(text).map { $0.trimmingWhitespace() }.filter { !$0.isEmpty }.joined(separator: " ")
    }
}

/// `text`'s lines as Rust's `str::lines` reads them: split at `\n`, a trailing `\r` dropped, no empty last line.
func lines(_ text: String) -> [Substring] {
    var out = text.split(separator: "\n", omittingEmptySubsequences: false)
    if out.last == "" { out.removeLast() }
    return out.map { $0.hasSuffix("\r") ? $0.dropLast() : $0 }
}

private let imagesHeading = "# Attached images\n\n"

/// The prompt goes to the agent as text, so images go in as paths it can read.
public func prompt(_ typed: String, images: [String]) -> String {
    let typed = typed.trimmingWhitespace()
    if images.isEmpty { return typed }
    let block = imagesHeading + images.map { "- \($0)" }.joined(separator: "\n")
    return typed.isEmpty ? block : "\(typed)\n\n\(block)"
}

/// Undoes `prompt(_:images:)`: the typed text and the attached image paths.
public func splitImages(_ prompt: String) -> (text: String, images: [String]) {
    let end: String.Index
    let block: String.Index
    if let r = prompt.range(of: "\n\n" + imagesHeading, options: .backwards) {
        end = r.lowerBound
        block = prompt.index(r.lowerBound, offsetBy: 2)
    } else if prompt.hasPrefix(imagesHeading) {
        (end, block) = (prompt.startIndex, prompt.startIndex)
    } else {
        return (prompt, [])
    }
    let rest = String(prompt[block...].dropFirst(imagesHeading.count))
    var paths: [String] = []
    for line in lines(rest) {
        guard line.hasPrefix("- ") else { return (prompt, []) }
        paths.append(String(line.dropFirst(2)))
    }
    return paths.isEmpty ? (prompt, []) : (String(prompt[..<end]), paths)
}
