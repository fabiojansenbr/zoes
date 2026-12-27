import Testing
@testable import ChatModel

private func read(_ texts: [String], _ output: String) -> [Answer] {
    answers(texts.map { Question(question: $0) }, output)
}

@Test("each question reads its own answer")
func eachQuestionReadsItsOwnAnswer() {
    let out = #"User has answered your questions: "Which tests?"="Only chat_view", "Which parser?"="Tree-sitter". You can now continue with the user's answers in mind."#
    #expect(read(["Which tests?", "Which parser?"], out) == [Answer(question: "Which tests?", text: "Only chat_view"), Answer(question: "Which parser?", text: "Tree-sitter")])
}

@Test("an answer keeps its quotes and commas and drops its notes")
func anAnswerKeepsItsQuotesAndCommas() {
    let out = #"User has answered your questions: "Name?"="Say "hi", then go" user notes: keep it short, "Style?"="Bold, Italic". You can now continue."#
    #expect(read(["Name?", "Style?"], out).map(\.text) == [#"Say "hi", then go"#, "Bold, Italic"])
}

@Test("a question left out of the result has no answer")
func aQuestionLeftOut() {
    #expect(read(["Which tests?", "Which parser?"], #"User has answered your questions: "Which parser?"="Pest". You can now continue."#).map(\.question) == ["Which parser?"])
    #expect(read(["Which parser?"], "The user doesn't want to proceed with this tool use.").isEmpty)
}
