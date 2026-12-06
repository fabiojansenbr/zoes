import Domain
import FeatureChat
import FeatureSessions
import Fixtures
import Observation
import Stores
import SwiftUI

/// The path of a `BenchStack`, held outside it so a scene's updates can push and pop.
@MainActor @Observable
final class BenchPath {
    var routes: [Route]

    init(_ routes: [Route]) { self.routes = routes }
}

/// A stack over a Mac's chats as the app pushes them, so a scene opens with Back and can push a sub-agent.
@MainActor
struct BenchStack: View {
    let host: HostModel
    @Bindable var nav: BenchPath
    var home = false

    init(host: HostModel, path: [Route]) { self.init(host: host, nav: BenchPath(path)) }

    init(host: HostModel, nav: BenchPath, home: Bool = false) {
        self.host = host
        self.nav = nav
        self.home = home
    }

    var body: some View {
        NavigationStack(path: $nav.routes) {
            root
                .navigationDestination(for: Route.self) { route in
                    switch route {
                    case .chat(_, let agentId): ChatView(host: host, agentId: agentId, open: push)
                    case .subAgent(_, let agentId, let callId): SubAgentView(host: host, agentId: agentId, callId: callId, open: push)
                    default: EmptyView()
                    }
                }
        }
    }

    @ViewBuilder
    private var root: some View {
        if home { SessionsView(host: host, route: .sessions(mac: Sample.mac), open: push) } else { Text("Sessions") }
    }

    /// As the app's navigator: a chat already on the stack is gone back to.
    private func push(_ route: Route) {
        if case .chat = route, let at = nav.routes.lastIndex(of: route) { nav.routes = Array(nav.routes[...at]) } else { nav.routes.append(route) }
    }
}
