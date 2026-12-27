import Testing
import Wire
@testable import ChatModel

private func call(_ kind: ToolKind, _ at: Int) -> Call {
    Call(id: "c\(at)", name: "Task", kind: kind, status: .running, at: at)
}

private func agent(_ task: String, _ calls: [Call]) -> Call {
    let turn = Turn(id: "t", blocks: calls.map(Block.tool))
    return call(.agent(SubAgent(description: task, transcript: Transcript(turns: [turn]))), 0)
}

private func summary(provider: String = "claude", model: String? = nil, effort: String? = nil) -> AgentSummary {
    AgentSummary(
        id: "a", terminalId: "t", title: "", cwd: "/", provider: provider, model: model, effort: effort, status: .idle, attached: true,
        epoch: 1, maxSeq: 0, createdAt: 0, updatedAt: 0)
}

@Test("a task says what it does now and a command just its name")
func aTaskSaysWhatItDoes() {
    let reading = agent("Review the spec", [call(.search(query: "fold"), 1), call(.read(path: "docs/spec.md"), 2)])
    #expect(Background.name(reading) == "Review the spec" && Background.doing(reading) == "Read docs/spec.md")
    #expect(Background.doing(agent("Review the spec", [])) == "Starting…")
    let server = call(.shell(command: "bun run dev\n"), 0)
    #expect(Background.name(server) == "bun run dev" && Background.doing(server) == nil)
}

@Test("the folded tray shows the newest step of any task")
func theFoldedTrayShowsTheNewestStep() {
    let a = agent("a", [call(.read(path: "old.rs"), 5)])
    let b = agent("b", [call(.search(query: "left-pad"), 9)])
    let server = call(.shell(command: "bun run dev"), 20)
    #expect(Background.newest([a, b, server]) == "Find left-pad")
    #expect(Background.newest([server]) == nil)
}

@Test("a chat left with only background work still offers a stop")
func aChatLeftWithOnlyBackgroundWork() {
    let (a, server) = (agent("Review", []), call(.shell(command: "bun run dev"), 0))
    #expect(Background.stops(chatOnly: true, interrupt: true, busy: false, [a, server]))
    #expect(!Background.stops(chatOnly: false, interrupt: true, busy: false, [a]))
    #expect(!Background.stops(chatOnly: true, interrupt: false, busy: false, [a]))
}

@Test("the tray offers no stop that would end a turn or reach no sub agent")
func theTrayOffersNoStop() {
    let (a, server) = (agent("Review", []), call(.shell(command: "bun run dev"), 0))
    #expect(!Background.stops(chatOnly: true, interrupt: true, busy: true, [a]))
    #expect(!Background.stops(chatOnly: true, interrupt: true, busy: false, [server]))
}

@Test("the queue lists only queued sends")
func theQueueListsOnlyQueuedSends() {
    var out = Outgoing()
    _ = out.push("lost", working: false, now: 0)
    out.settle(Transcript(), working: false, now: 200_000)
    _ = out.push("next", working: true, now: 200_000)
    _ = out.push("sending", working: false, now: 200_000)
    #expect(Queue.waiting(out.list).map(\.text) == ["next"])
}

@Test("editing a held send keeps what was typed")
func editingAHeldSend() {
    #expect(Queue.editing("", "held") == "held")
    #expect(Queue.editing("  ", "held") == "held")
    #expect(Queue.editing("typed", "held") == "typed\n\nheld")
}

@Test("a goal keeps its pill only while active or paused")
func aGoalKeepsItsPillOnlyWhileActiveOrPaused() {
    #expect(GoalPill.label("active") == "Goal active")
    #expect(GoalPill.label("paused") == "Goal paused")
    #expect(GoalPill.label("complete") == nil && GoalPill.label("blocked") == nil)
}

@Test("a goal shows its tokens against a budget only when it has one")
func aGoalShowsItsTokens() {
    let goal = { (used: Int, budget: Int) in Goal(objective: "", status: "active", tokensUsed: used, tokenBudget: budget) }
    #expect(GoalPill.spent(goal(16510, 50000)) == "16,510 / 50,000 tokens")
    #expect(GoalPill.spent(goal(16510, 0)) == "16,510 tokens")
    #expect(GoalPill.spent(goal(0, 0)) == nil)
}

@Test("thousands groups digits")
func thousandsGroupsDigits() {
    #expect([0, 999, 1000, 184_000, 1_000_000].map(thousands) == ["0", "999", "1,000", "184,000", "1,000,000"])
}

@Test("the model pill reads model and effort")
func theModelPillReads() {
    #expect(ModelPill.label(summary(model: "claude-opus-4-5", effort: "xhigh")) == ("Opus 4.5", "Extra high"))
    #expect(ModelPill.label(summary(model: "claude-opus-4-5", effort: "medium")).effort == "Medium")
    #expect(ModelPill.label(summary(model: "claude-opus-4-5")).effort == nil)
    #expect(ModelPill.label(summary(provider: "pi", model: "openai-codex/gpt-5.4", effort: "off")) == ("GPT 5.4", "Off"))
    #expect(ModelPill.label(summary(provider: "opencode")).model == "OpenCode", "its name until it says its model")
}

@Test("a claude alias is the model its full id names")
func aClaudeAliasIsTheModel() {
    #expect(ModelPill.runs(summary(model: "claude-opus-5-5"), "opus"))
    #expect(ModelPill.runs(summary(model: "opus"), "opus"))
    #expect(!ModelPill.runs(summary(model: "claude-opus-5-5"), "sonnet"))
    #expect(ModelPill.runs(summary(provider: "codex", model: "gpt-6-sol"), "gpt-6-sol"))
    #expect(!ModelPill.runs(summary(provider: "codex", model: "gpt-6-sol"), "sol"))
}

@Test("level is low at 74 warn at 75 and 89 danger at 90")
func levelIsLowAt74() {
    let at = { ContextMeter.level($0, 200_000) }
    #expect([148_000, 149_998, 150_000, 179_998, 180_000, 400_000].map(at) == [.low, .low, .warn, .warn, .danger, .danger])
}

@Test("an empty window is zero percent full")
func anEmptyWindowIsZeroPercentFull() {
    #expect(ContextMeter.percent(184_000, 0) == 0 && ContextMeter.level(184_000, 0) == .low)
}

@Test("context is unknown without a window")
func contextIsUnknownWithoutAWindow() {
    var a = summary()
    a.tokensUsed = 184_000
    #expect(ContextMeter.context(a) == nil)
    a.contextWindow = 0
    #expect(ContextMeter.context(a) == nil)
    a.contextWindow = 200_000
    #expect(ContextMeter.context(a)! == (184_000, 200_000))
    #expect(ContextMeter.lines(184_000, 200_000) == ("184,000 / 200,000 tokens", "16,000 tokens remaining"))
}

private func to(_ drafts: inout Drafts<String>, _ input: inout String, _ agent: String) {
    let held = input
    if let draft = drafts.switchTo(agent, held: { held }) { input = draft }
}

@Test("switching chats keeps each draft")
func switchingChatsKeepsEachDraft() {
    var drafts = Drafts(empty: "")
    var input = ""
    to(&drafts, &input, "a")
    input += "for a"
    to(&drafts, &input, "b")
    #expect(input == "")
    #expect(drafts.parked("a") == "for a")
    input += "for b"
    to(&drafts, &input, "a")
    #expect(input == "for a")
    to(&drafts, &input, "a")
    #expect(input == "for a")
    to(&drafts, &input, "b")
    #expect(input == "for b")
}

@Test("a closed chat drops its draft")
func aClosedChatDropsItsDraft() {
    var drafts = Drafts(empty: "")
    var input = ""
    to(&drafts, &input, "a")
    input += "for a"
    to(&drafts, &input, "b")
    input += "for b"
    let a = drafts.close("a")
    #expect(!a)
    let b = drafts.close("b")
    #expect(b)
    #expect(drafts.owner == nil)
    input = ""
    to(&drafts, &input, "a")
    #expect(input == "")
}

@Test("a listed model runs by its value or the id it stands for, so an alias isn't mistaken for an older version")
func theRunningModelOfTheMacsList() {
    let listed = [
        AgentModel(value: "opus", name: "Opus 5.6", resolved: "claude-opus-5-6"), AgentModel(value: "claude-opus-4-8", name: "Opus 4.8", older: true),
    ]
    #expect(ModelPill.running(summary(model: "claude-opus-5-6"), of: listed)?.name == "Opus 5.6")
    #expect(ModelPill.running(summary(model: "claude-opus-4-8"), of: listed)?.name == "Opus 4.8")
    #expect(ModelPill.running(summary(model: "claude-opus-4-1"), of: listed) == nil)
    #expect(ModelPill.running(summary(model: "claude-opus-4-1"), of: ModelPill.offered("claude", listed: []))?.value == "opus")
}

@Test("a listed model's own efforts are offered, none included, and the provider's for one that names none")
func effortsOfAModel() {
    let info = ProviderInfo(id: "codex", available: true, efforts: ["low"], plan: false)
    #expect(ModelPill.efforts(AgentModel(value: "a", efforts: ["high", "ultra"]), info) == ["high", "ultra"])
    #expect(ModelPill.efforts(AgentModel(value: "b", efforts: []), info).isEmpty)
    #expect(ModelPill.efforts(AgentModel(value: "c"), info) == ["low"])
    #expect(ModelPill.efforts(nil, info) == ["low"])
}

@Test("a setting shows the choice picked, else the model's own")
func aSettingsChoice() {
    let fast = ModelSetting(id: "fast", name: "Fast", default: "false", choices: [.init(value: "false", name: "Off"), .init(value: "true", name: "On")])
    #expect(fast.picked(in: nil)?.name == "Off")
    #expect(fast.picked(in: ["fast": "true"])?.name == "On")
}

@Test("the older models and each server's own go in submenus")
func modelGroups() {
    #expect(ModelPill.group(AgentModel(value: "opus")) == nil)
    #expect(ModelPill.group(AgentModel(value: "claude-opus-4-8", older: true)) == "Older models")
    #expect(ModelPill.group(AgentModel(value: "deepseek/v4", upstream: "deepseek")) == "deepseek")
}
