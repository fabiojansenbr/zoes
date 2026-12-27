import Testing
@testable import Wire

@Test("a model's own efforts and settings are read, an empty list of efforts apart from none given")
func modelsWithSettings() throws {
    guard case .agentModels(let list) = try ServerFrame.decode(Golden.data("server", "agent_models_settings.json")).message else {
        Issue.record("not agent.models")
        return
    }
    #expect(list.models[0].efforts == ["low", "high"] && list.models[0].defaultEffort == "low")
    #expect(list.models[1].efforts == [] && list.models[1].upstream == "openai")
    #expect(list.models[1].settings?.first?.picked(in: ["fast": "true"])?.name == "On")
    guard case .agentModels(let plain) = try ServerFrame.decode(Golden.data("server", "agent_models.json")).message else { return }
    #expect(plain.models[0].efforts == nil)
}
