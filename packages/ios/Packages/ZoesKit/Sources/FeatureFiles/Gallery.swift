import DesignSystem
import Fixtures
import Stores
import SwiftUI
import Wire

public enum FilesGallery {
    @MainActor public static var scenes: [GalleryScene] {
        let design: [GalleryScene] = [
            GalleryScene("d12.1") { AnyView(NavigationStack { ferryTree() }) },
            GalleryScene("d12.2") { AnyView(goToFile()) },
            GalleryScene("d12.3") { AnyView(ferryPreview("src/wallet/connect.ts", findQuery: "retry", picked: 10...13)) },
            GalleryScene("d12.4") { AnyView(ferryPreview("icon.png")) },
            GalleryScene("d12.5") { AnyView(ferryPreview("logo.svg")) },
            GalleryScene("d12.6") { AnyView(ferryPreview("README.md")) },
        ]
        let states = [false, true].flatMap { dark in
            let suffix = dark ? "-dark" : ""
            return [
                GalleryScene("files-binary\(suffix)", dark: dark) { AnyView(preview("dist/app.zip")) },
                GalleryScene("files-document\(suffix)", dark: dark) { AnyView(preview("docs/report.pdf")) },
                GalleryScene("files-too-large\(suffix)", dark: dark) { AnyView(preview("logs/pocketd.log")) },
                // No Mac in the gallery, so these reads fail as offline.
                GalleryScene("files-failed\(suffix)", dark: dark) { AnyView(failedPreview()) },
                GalleryScene("files-folder-failed\(suffix)", dark: dark) { AnyView(NavigationStack { tree(at: "docs/adr") }) },
            ]
        }
        return design + states
    }

    /// A store holding the sample tree as if pocketd had listed it.
    @MainActor static func store() -> FilesStore {
        let files = FilesStore()
        let model = files.tree(Sample.fileTree)
        for (dir, entries) in Sample.listings { _ = files.apply(.fsList(FsList(tree: Sample.fileTree, dir: dir, entries: entries))) }
        files.reveal(model, "packages/pocketd/internal/fsview")
        files.reveal(model, "docs/mobile")
        return files
    }

    @MainActor static func ferryStore() -> FilesStore {
        let files = FilesStore()
        let model = files.tree(FerrySample.tree)
        for (dir, entries) in FerrySample.listings { _ = files.apply(.fsList(FsList(tree: FerrySample.tree, dir: dir, entries: entries))) }
        files.reveal(model, "src/wallet")
        return files
    }

    @MainActor static func tree(at dir: String = "") -> some View {
        let files = store()
        return FileTreeScreen(files: files, model: files.tree(Sample.fileTree), dir: dir)
    }

    @MainActor static func ferryTree() -> some View {
        let files = ferryStore()
        return FileTreeScreen(files: files, model: files.tree(FerrySample.tree), context: FilesContext(place: FerrySample.place))
    }

    @MainActor static func failedPreview() -> some View {
        let files = store()
        return NavigationStack { FilePreviewScreen(files: files, preview: files.preview(tree: Sample.fileTree, path: "src/gone.rs")) }
    }

    @MainActor static func goToFile() -> some View {
        let search = FileSearch(tree: FerrySample.tree, query: "wconn", results: FerrySample.searchResults) { _ in FerrySample.searchResults }
        return ZStack(alignment: .bottom) {
            NavigationStack { ferryTree() }
            Palette.scrim.color.ignoresSafeArea()
            GoToFileSheet(search: search) { _ in }
                .background(Palette.sheet.color, in: UnevenRoundedRectangle(topLeadingRadius: Radius.sheet, topTrailingRadius: Radius.sheet))
                .padding(.top, 60)
        }
    }

    @MainActor static func preview(_ path: String) -> some View {
        let files = store()
        let preview = files.preview(tree: Sample.fileTree, path: path)
        _ = files.apply(.fsRead(Sample.fileRead(path)))
        return NavigationStack { FilePreviewScreen(files: files, preview: preview) }
    }

    /// Applies the read itself: the screen doesn't read again, which with no Mac would fail as offline.
    @MainActor static func ferryPreview(_ path: String, findQuery: String = "", picked: ClosedRange<Int>? = nil) -> some View {
        let files = ferryStore()
        let preview = files.preview(tree: FerrySample.tree, path: path)
        _ = files.apply(.fsRead(FerrySample.read(path)))
        return NavigationStack {
            FilePreviewScreen(
                files: files, preview: preview, context: FilesContext(place: FerrySample.place, open: picked == nil ? nil : { _ in }), reads: false, findQuery: findQuery, picked: picked,
                finding: !findQuery.isEmpty)
        }
    }
}
