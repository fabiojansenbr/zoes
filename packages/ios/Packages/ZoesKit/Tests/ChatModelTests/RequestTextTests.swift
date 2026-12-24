import Testing
import Wire
@testable import ChatModel

private func text(_ name: String, _ detail: ToolDetail) -> RequestText {
    RequestText(PermissionRequest(requestId: "r", agentId: "a", toolName: name, detail: detail))
}

@Test("a request is titled by what the agent said it does and shows the exact command")
func aRequestShowsTheExactCommand() {
    let said = text("Bash", .shell(command: "rm -rf build", description: "Clean the build"))
    #expect(said.title == "Clean the build" && said.wants == "run this command" && said.subject == "rm -rf build")
    #expect(text("Bash", .shell(command: "ls", description: " ")).title == "Run a command")
}

@Test("a request for another tool shows the input it would run with")
func anotherToolShowsItsInput() {
    let query = text("mcp__db__query", .other(name: "mcp__db__query", input: .object(["sql": .string("drop table users")]), description: nil))
    #expect(query.title == "Use mcp__db__query" && query.subject.contains("drop table users"))
}

@Test("an edit names its file and carries its changes")
func anEditCarriesItsChanges() {
    let diff = FileDiff(lines: [DiffLine(kind: .add, text: "a")], additions: 1, deletions: 0)
    let edit = text("Edit", .edit(path: "src/wallet/retry.ts", diff: diff))
    #expect(edit.title == "Edit retry.ts" && edit.subject == "src/wallet/retry.ts" && edit.diff == diff)
}
