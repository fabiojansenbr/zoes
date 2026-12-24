#if DEBUG || BENCH
import AppShell
import DesignSystem
import GalleryIndex
import SwiftUI

/// `-scene <name>` shows one gallery scene full screen; `-demo` runs the app over sample Macs with no connection. Both let
/// a simulator walk the screens without pairing a Mac.
@MainActor
enum SceneRun {
    static var scene: GalleryScene? {
        let args = ProcessInfo.processInfo.arguments
        guard let at = args.firstIndex(of: "-scene"), at + 1 < args.count else { return nil }
        return GalleryIndex.scenes.first { $0.name == args[at + 1] }
    }

    static let demo = ProcessInfo.processInfo.arguments.contains("-demo")
}

struct SceneView: View {
    let scene: GalleryScene
    /// Made once, out of `body`: a scene reads what it seeds, so one made in `body` is made again without end.
    @State private var view: AnyView?

    var body: some View {
        Color.clear
            .overlay { view }
            .onAppear { if view == nil { view = scene.view() } }
            .environment(\.colorScheme, scene.dark ? .dark : .light)
            .preferredColorScheme(scene.dark ? .dark : .light)
    }
}
#endif
