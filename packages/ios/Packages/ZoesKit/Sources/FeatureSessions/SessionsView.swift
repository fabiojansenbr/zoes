import DesignSystem
import Domain
import Stores
import SwiftUI

/// Projects, worktrees and Locals with their sessions, Up next and automations.
@MainActor
public struct SessionsView: View {
    let host: HostModel
    let route: Route
    let open: ((Route) -> Void)?
    /// Leaves the screens of a tree being deleted.
    let leave: ((String) -> Void)?

    public init(host: HostModel, route: Route, open: ((Route) -> Void)? = nil, leave: ((String) -> Void)? = nil) {
        self.host = host
        self.route = route
        self.open = open
        self.leave = leave
    }

    package static func allMachines(_ hosts: [HostModel], host: HostModel, sidebar: Bool, open: @escaping (Route) -> Void) -> some View {
        HomeView(host: host, mac: host.mac, open: open, sidebar: sidebar, machines: hosts)
    }

    public var body: some View {
        let mac = route.mac ?? host.hello?.serverId ?? host.id
        switch route {
        case .project(_, let path):
            HomeView(host: host, mac: mac, only: path, open: open)
        case .trees(_, let project):
            TreesView(host: host, mac: mac, project: project, open: open)
        case .worktree(_, let path):
            TreeView(host: host, mac: mac, key: path, open: open, leave: leave)
        case .local(_, let id):
            TreeView(host: host, mac: mac, key: id, open: open, leave: leave)
        case .automations:
            AutomationsView(host: host, mac: mac)
        default:
            HomeView(host: host, mac: mac, open: open)
        }
    }
}
