import DesignSystem
import SwiftUI

/// What Home can narrow to, with how many sessions that shows.
struct ScopeChoice: Identifiable {
    let scope: Scope
    let name: String
    let face: ProjectFace
    let groups: SessionGroups

    var id: Scope { scope }

    var detail: String {
        let count = groups.upNext.count + groups.working.count + groups.recent.count
        guard count > 0 else { return "No sessions" }
        let sessions = count == 1 ? "1 session" : "\(count) sessions"
        return groups.upNext.isEmpty ? sessions : "\(groups.upNext.count) up next · \(sessions)"
    }
}

@MainActor
struct ScopePicker: View {
    let name: String
    let face: ProjectFace
    let picked: Scope
    let choices: () -> [ScopeChoice]
    let pick: (Scope) -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Menu {
            ForEach(choices()) { choice in
                MenuChoice(choice.name, detail: choice.detail, icon: MenuTile.project(choice.face, scheme), picked: choice.scope == picked) { pick(choice.scope) }
            }
        } label: {
            HStack(spacing: 6) {
                ProjectIcon(face, size: 24)
                Text(name).font(.system(size: 15, weight: .medium)).foregroundStyle(Palette.text.color).lineLimit(1)
                Image(systemName: "chevron.down").font(.system(size: 10, weight: .semibold)).foregroundStyle(Palette.text2.color)
            }
            .padding(.leading, 6)
            .padding(.trailing, Space.m)
            .frame(height: 36)
            .glass(in: Capsule(), interactive: true)
            .hitTarget()
        }
        .opensMenu()
        .accessibilityLabel("Filter: \(name)")
    }
}
