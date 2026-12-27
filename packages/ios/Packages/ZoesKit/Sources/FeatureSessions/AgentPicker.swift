import DesignSystem
import Domain
import SwiftUI

/// The agent, how it starts and the account it runs on, in a system menu.
@MainActor
struct AgentPicker: View {
    struct Account: Identifiable {
        let id: String?
        let name: String
    }

    let agents: [String]
    let provider: String
    let supportsPlan: Bool
    @Binding var plan: Bool
    @Binding var chat: Bool
    let accounts: [Account]
    let account: String?
    let pick: (String) -> Void
    let pickAccount: (String?) -> Void

    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Section {
            ForEach(agents, id: \.self) { agent in
                MenuChoice(Self.name(agent), icon: MenuTile.agent(agent, scheme), picked: agent == provider) { pick(agent) }
            }
        }
        Section {
            if supportsPlan {
                MenuChoice("Plan First", detail: "Starts in plan mode", icon: Icon.todo.image(size: 17), picked: plan) { plan.toggle() }
            }
            MenuChoice("Chat Only", detail: "No terminal, driven from this chat", icon: Icon.sessions.image(size: 17), picked: chat) { chat.toggle() }
        }
        #if os(iOS)
            .menuActionDismissBehavior(.disabled)
        #endif
        if !accounts.isEmpty {
            Submenu("Account", value: accounts.first { $0.id == account }?.name ?? "Default Account", icon: Image(systemName: "person")) {
                ForEach(accounts, id: \.id) { choice in MenuChoice(choice.name, picked: choice.id == account) { pickAccount(choice.id) } }
            }
        }
    }

    nonisolated static func name(_ agent: String) -> String {
        agent == "claude" ? AgentName.full(agent) ?? "Claude Code" : AgentName.label(agent)
    }
}
