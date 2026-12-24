import ChatModel
import DesignSystem
import Domain
import Stores
import Wire

/// An agent's first stop, "Default", leaves its effort unset.
enum ModelPicks {
    static func levels(_ efforts: [String]) -> [String] {
        efforts.isEmpty ? [] : ["Default"] + efforts.map(levelName)
    }

    static func levelName(_ effort: String) -> String {
        effort == "xhigh" ? "Extra high" : effort.capitalized
    }

    static func level(of effort: String?, in efforts: [String]) -> Int {
        effort.flatMap { efforts.firstIndex(of: $0) }.map { $0 + 1 } ?? 0
    }

    static func effort(at level: Int, in efforts: [String]) -> String? {
        efforts.indices.contains(level - 1) ? efforts[level - 1] : nil
    }

    static func hint(level: Int, efforts: [String]) -> String? {
        guard level > 0 else { return "The agent picks" }
        switch effort(at: level, in: efforts) {
        case "low", "minimal": return "Quick, with little thinking"
        case "medium": return "Balanced speed and depth"
        case "high": return "Thinks deeper before answering"
        case "xhigh", "max": return "Thinks longest, slowest to answer"
        default: return nil
        }
    }

    static func models(_ provider: ProviderId, listed: [AgentModel] = []) -> [ModelEffortPicker.Model] {
        let own = listed.isEmpty ? NewSessionDraft.models(provider).map { AgentModel(value: $0) } : listed
        return own.isEmpty ? [] : [.init(id: "", name: "Default")] + own.map { .init(id: $0.value, name: $0.name ?? modelName($0.value), group: ModelPill.group($0)) }
    }
}
