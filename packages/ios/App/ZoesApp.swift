import AppIntents
import AppShell
import LiveActivityUI
import SwiftUI

@main
@MainActor
struct ZoesApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate

    var body: some Scene {
        WindowGroup {
            #if DEBUG || BENCH
                if let driver = BenchRun.driver {
                    BenchView(run: driver)
                } else if let scene = SceneRun.scene {
                    SceneView(scene: scene)
                } else if SceneRun.demo {
                    RootView(app: delegate.demo)
                } else {
                    root
                }
            #else
                root
            #endif
        }
    }

    private var root: some View {
        RootView(app: delegate.app)
            .onChange(of: delegate.app.hosts.isEmpty) { _, empty in
                if !empty { Task { await delegate.registerForNotifications() } }
            }
    }
}

struct ZoesIntents: AppIntentsPackage {
    static var includedPackages: [any AppIntentsPackage.Type] { [LiveActivityIntents.self] }
}
