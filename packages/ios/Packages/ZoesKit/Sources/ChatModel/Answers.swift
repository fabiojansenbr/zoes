public struct Answer: Hashable, Sendable {
    public let question: String
    public let text: String
}

/// What the user answered each question, read off AskUserQuestion's result:
/// `User has answered your questions: "Q"="A", "Q2"="A2". You can now continue…`, an answer maybe followed by its notes.
public func answers(_ questions: [Question], _ output: String) -> [Answer] {
    // An answer can hold quotes and commas, so it ends only at a quote the result's own wording follows.
    let closes = { (rest: Substring) in
        rest.isEmpty || [". You can", " user notes:", " selected preview:"].contains(where: rest.hasPrefix)
            || questions.contains { rest.hasPrefix(", \"\($0.question)\"=\"") }
    }
    return questions.compactMap { q in
        guard let tail = output.firstRange(of: "\"\(q.question)\"=\"").map({ output[$0.upperBound...] }) else { return nil }
        let end = tail.indices.first { tail[$0] == "\"" && closes(tail[tail.index(after: $0)...]) } ?? tail.lastIndex(of: "\"")
        return end.map { Answer(question: q.question, text: String(tail[..<$0])) }
    }
}
