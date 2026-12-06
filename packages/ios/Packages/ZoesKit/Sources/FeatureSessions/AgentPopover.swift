import DesignSystem
import Domain
import SwiftUI

@MainActor
struct AgentPopover: View {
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
    let tail: CGFloat
    let pick: (String) -> Void
    let pickAccount: (String?) -> Void

    private let columns = Array(repeating: GridItem(.flexible(), spacing: 0), count: 5)

    var body: some View {
        PopoverCard(width: nil, tail: tail) {
            VStack(spacing: 0) {
                section {
                    Text("Agent").font(Typography.groupHeader).foregroundStyle(Palette.text2.color).padding(.horizontal, 2).padding(.bottom, Space.s)
                    LazyVGrid(columns: columns, spacing: Space.s) {
                        ForEach(agents, id: \.self) { agent in tile(agent) }
                    }
                }
                rule
                section(vertical: 4) {
                    if supportsPlan { toggle("Plan First", hint: "Starts in plan mode", icon: .todo, isOn: $plan) }
                    toggle("Chat Only", hint: "No terminal, driven from this chat", icon: .sessions, isOn: $chat)
                }
                if !accounts.isEmpty {
                    rule
                    section(vertical: 4) {
                        Text("Account").font(Typography.groupHeader).foregroundStyle(Palette.text2.color).padding(.horizontal, 2).padding(.top, Space.s).padding(.bottom, 2)
                        ForEach(Array(accounts.enumerated()), id: \.offset) { index, choice in
                            accountRow(choice).overlay(alignment: .top) {
                                if index > 0 { RowSeparator(inset: 34) }
                            }
                        }
                    }
                }
            }
        }
    }

    private var rule: some View { Palette.line.color.frame(height: Border.width) }

    private func section<Content: View>(vertical: CGFloat = Space.m, @ViewBuilder _ content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 0, content: content)
            .padding(.horizontal, Space.m)
            .padding(.vertical, vertical)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func tile(_ agent: String) -> some View {
        let picked = agent == provider
        return Button { pick(agent) } label: {
            VStack(spacing: 4) {
                AgentTile(agent, size: 32)
                    .padding(2)
                    .overlay(RoundedRectangle(cornerRadius: 13, style: .continuous).strokeBorder(Palette.text.color, lineWidth: 1.5).opacity(picked ? 1 : 0))
                Text(Self.name(agent))
                    .font(.system(size: 12, weight: picked ? .semibold : .medium))
                    .foregroundStyle((picked ? Palette.text : Palette.text2).color)
                    .lineLimit(1)
                    .minimumScaleFactor(0.8)
            }
            .frame(maxWidth: .infinity)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(AgentName.full(agent) ?? agent)
        .accessibilityAddTraits(picked ? .isSelected : [])
    }

    private func toggle(_ title: String, hint: String, icon: Icon, isOn: Binding<Bool>) -> some View {
        HStack(spacing: 10) {
            icon.image(size: 18).font(.system(size: 16)).foregroundStyle(Palette.text2.color).frame(width: 20)
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(Typography.rowTitle).foregroundStyle(Palette.text.color)
                Text(hint).font(Typography.meta).foregroundStyle(Palette.text2.color)
            }
            Spacer(minLength: Space.s)
            Toggle(title, isOn: isOn).labelsHidden().toggleStyle(.switch).tint(Palette.greenBar.color)
        }
        .padding(.horizontal, 2)
        .frame(minHeight: 52)
    }

    private func accountRow(_ choice: Account) -> some View {
        Button { pickAccount(choice.id) } label: {
            HStack(spacing: 10) {
                Image(systemName: "person").font(.system(size: 15)).foregroundStyle(Palette.text2.color).frame(width: 20)
                Text(choice.name).font(.system(size: 15, weight: .medium)).foregroundStyle(Palette.text.color).lineLimit(1)
                Spacer(minLength: Space.s)
                if choice.id == account { Image(systemName: "checkmark").font(.system(size: 14, weight: .semibold)).foregroundStyle(Palette.text.color) }
            }
            .padding(.horizontal, 2)
            .frame(minHeight: RowHeight.single)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(choice.id == account ? .isSelected : [])
    }

    nonisolated static func name(_ agent: String) -> String {
        agent == "claude" ? AgentName.full(agent) ?? "Claude Code" : AgentName.label(agent)
    }
}
