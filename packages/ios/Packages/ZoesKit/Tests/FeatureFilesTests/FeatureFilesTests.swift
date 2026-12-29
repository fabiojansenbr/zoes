import Fixtures
import Foundation
import Stores
import Testing
import Wire
@testable import FeatureFiles

private func read(_ kind: FileKind, size: Int = 4, text: String? = nil, language: String? = nil, mime: String? = nil, data: Data? = nil) -> FsRead {
    FsRead(tree: "/r", path: "x", kind: kind, size: size, mtime: 1, text: text, language: language, mime: mime, data: data)
}

@Suite("File preview")
struct PreviewBodyTests {
    @Test("markdown text renders unless its source is asked for; code shows as code")
    func markdown() {
        let md = read(.text, text: "# hi", language: "markdown")
        #expect(PreviewBody.of(md, path: "README.md", source: false) == .markdown("# hi"))
        #expect(PreviewBody.of(md, path: "README.md", source: true) == .code("# hi", language: "markdown"))
        #expect(PreviewBody.of(read(.text, text: "fn a() {}", language: "rust"), path: "a.rs", source: false) == .code("fn a() {}", language: "rust"))
        #expect(PreviewBody.hasSource(md, path: "README.md"))
        #expect(!PreviewBody.hasSource(read(.text, text: "x", language: "rust"), path: "a.rs"))
    }

    @Test("files without text show the image or say why not, and nothing while loading")
    func notes() {
        #expect(PreviewBody.of(read(.binary, size: 4), path: "x.md", source: false) == .note("Binary file · 4 B", systemImage: "doc.zipper"))
        #expect(
            PreviewBody.of(read(.tooLarge, size: 3 * 1024 * 1024), path: "big.log", source: false)
                == .note("Too large to preview · 3 MB", systemImage: "doc.badge.ellipsis"))
        #expect(
            PreviewBody.of(read(.unreadable), path: "gone.rs", source: false)
                == .note("Can't read this file", systemImage: "eye.slash", detail: PreviewBody.unreadableWhy))
        #expect(PreviewBody.of(read(.image, mime: "image/png", data: Sample.png), path: "logo.png", source: false) == .image(Sample.png))
        #expect(PreviewBody.of(.loading, path: "a.rs", source: false) == .loading)
        #expect(PreviewBody.of(.failed("Not connected to Studio"), path: "a.rs", source: false) == .failed("Not connected to Studio"))
        #expect(PreviewBody.of(.folder, path: "docs", source: false) == .folder)
    }

    @Test("a binary file with its bytes is a document, its size in the subtitle, and without them a note")
    func document() {
        let bytes = Data("%PDF".utf8)
        let pdf = read(.binary, size: 2048, data: bytes)
        #expect(PreviewBody.of(pdf, path: "report.pdf", source: false) == .document(bytes))
        #expect(PreviewBody.subtitle(pdf, path: "/tmp/report.pdf") == "/tmp/ · 2 KB")
        #expect(PreviewBody.of(read(.binary, size: 2048), path: "report.pdf", source: false) == .note("Binary file · 2 KB", systemImage: "doc.zipper"))
    }

    @Test("a file outside the project previews only when a chat named it, by its whole path")
    @MainActor func outside() {
        #expect(FilesView.previewed("/tmp/report.pdf", tree: "/project", chat: "a1") == "/tmp/report.pdf")
        #expect(FilesView.previewed("/project/out/report.pdf", tree: "/project", chat: "a1") == "out/report.pdf")
        #expect(FilesView.previewed("C:/Users/me/out/report.pdf", tree: "C:/Users/me/app", chat: "a1") == "C:/Users/me/out/report.pdf")
        #expect(FilesView.previewed("/tmp/report.pdf", tree: "/project", chat: nil) == nil)
        #expect(FilesView.previewed("../report.pdf", tree: "/project", chat: "a1") == nil)
    }

    @Test("a shared file goes as an image, a PDF or plain data, under its own name")
    func shared() {
        func types(_ name: String) -> [String] {
            let provider = NSItemProvider()
            provider.register(SharedFile(data: Data([0]), name: name))
            return provider.registeredContentTypes.map(\.identifier)
        }
        #expect(types("shot.png") == ["public.image"])
        #expect(types("report.PDF") == ["com.adobe.pdf"])
        #expect(types("notes.docx") == ["public.data"])
        #expect(types("blob") == ["public.data"])
    }

    @Test("code highlights in the Mac's language, else the one its path names")
    func language() {
        #expect(PreviewBody.of(read(.text, text: "x", language: "html"), path: "a.htm", source: false) == .code("x", language: "html"))
        #expect(PreviewBody.of(read(.text, text: "x"), path: "Makefile", source: false) == .code("x", language: "makefile"))
        #expect(PreviewBody.of(read(.text, text: "x", language: "text"), path: "Makefile", source: false) == .code("x", language: "makefile"))
    }

    @Test("an SVG draws unless its source is asked for")
    func svg() {
        let svg = read(.text, text: "<svg/>", language: "text", mime: "image/svg+xml")
        #expect(PreviewBody.of(svg, path: "icon.svg", source: false) == .svg("<svg/>"))
        #expect(PreviewBody.of(svg, path: "icon.svg", source: true) == .code("<svg/>", language: "html"))
        #expect(PreviewBody.hasSource(svg, path: "icon.svg"))
    }

    @Test("a cut file says how much of it shows")
    func cut() {
        var cut = read(.text, size: 3 * 1024 * 1024, text: String(repeating: "a", count: 512 * 1024), language: "text")
        cut.truncated = true
        #expect(PreviewBody.truncation(cut) == "Showing the first 512 KB of 3 MB")
        #expect(PreviewBody.truncation(read(.text, text: "a")) == nil)
    }

    @Test("the subtitle names the folder and the lines of code, the size of other files, and says rendered for markdown")
    func subtitle() {
        #expect(PreviewBody.subtitle(read(.text, size: 2048, text: "a\nb\n"), path: "src/a.rs") == "src/ · 2 lines")
        #expect(PreviewBody.subtitle(read(.text, size: 2048, text: "a"), path: "a.rs") == "1 line")
        #expect(PreviewBody.subtitle(read(.text, text: "# hi", language: "markdown"), path: "README.md") == "Rendered")
        #expect(PreviewBody.subtitle(read(.text, text: "# hi", language: "markdown"), path: "README.md", source: true) == "1 line")
        #expect(PreviewBody.subtitle(read(.binary, size: 2048), path: "web/a.zip") == "web/ · 2 KB")
        #expect(PreviewBody.subtitle(read(.unreadable), path: "src/a.rs") == "src")
        #expect(PreviewBody.subtitle(nil, path: "a.rs") == nil)
    }

    @Test("an image's subtitle gives its pixels and size, an SVG's its size and drawn size")
    func pictures() {
        #expect(PreviewBody.subtitle(read(.image, size: 612, mime: "image/png", data: Sample.png), path: "a.png") == "160 × 100 · 612 B")
        #expect(PreviewBody.subtitle(read(.image, size: 612), path: "a.png") == "612 B")
        let svg = read(.text, size: 1434, text: #"<svg viewBox="0 0 200 100"></svg>"#, language: "text", mime: "image/svg+xml")
        #expect(PreviewBody.subtitle(svg, path: "logo.svg") == "1.4 KB · 200 × 100")
        #expect(SVGSize.of(#"<svg width="64px" height="32"><g/></svg>"#) == CGSize(width: 64, height: 32))
        #expect(SVGSize.of("<svg></svg>") == nil)
        #expect(SVGSize.of(#"<svg viewBox="0 0 1e20 10"></svg>"#) == nil)
    }

    @Test("a format is the mime's subtype, and a change reads relative to now")
    func facts() {
        #expect(ImageFacts.format("image/png") == "PNG")
        #expect(ImageFacts.format("image/svg+xml") == "SVG")
        #expect(ImageFacts.format(nil) == nil)
        let now = Date(timeIntervalSince1970: 10 * 86_400)
        #expect(ImageFacts.changed(7 * 86_400 * 1000, now: now) == "3 days ago")
    }

    @Test("wrap follows the width until picked, and text size stops at its ends")
    func settings() {
        #expect(PreviewSettings.wrap(nil, compact: true))
        #expect(!PreviewSettings.wrap(nil, compact: false))
        #expect(!PreviewSettings.wrap(false, compact: true))
        #expect(PreviewSettings.step(0, by: 1) == 1)
        #expect(PreviewSettings.step(8, by: 1) == nil)
        #expect(PreviewSettings.step(-4, by: -1) == nil)
    }

    @Test("the SVG page loads nothing but itself and follows the appearance")
    func svgPage() {
        let page = SVGView.page("<svg/>")
        #expect(page.contains("default-src 'none'"))
        #expect(page.contains("color-scheme: light dark"))
        #expect(page.contains("<body><svg/></body>"))
    }
}

@Suite("File tree rows")
struct FileRowTests {
    @Test("git letters read as the Explorer's words and colours")
    func letters() {
        #expect(GitLetter.word("A") == "Added")
        #expect(GitLetter.word("?") == "Untracked")
        #expect(GitLetter.word("M") == "Modified")
        #expect(GitLetter.color("?") == GitLetter.color("A"))
        #expect(GitLetter.color("D") != GitLetter.color("M"))
    }

    @Test("a go-to-file hit marks the letters that matched in the base name and the folder")
    func hits() {
        let hit = SearchHit(path: "packages/pocket/src/explorer.rs", query: "expl")
        #expect(hit.name == "explorer.rs")
        #expect(hit.folder == "packages/pocket/src")
        #expect(hit.marked == [0, 1, 2, 3])
        #expect(SearchHit(path: "docs/naïve.md", query: "ve").marked == [3, 4])
        #expect(SearchHit(path: "a.rs", query: "").marked.isEmpty)
        let both = SearchHit(path: "src/wallet/connect.ts", query: "wconn")
        #expect(both.folder == "src/wallet")
        #expect(both.folderMarked == [4])
        #expect(both.marked == [0, 1, 2, 3])
    }
}

@Suite("Handing files to a chat")
struct HandoffTests {
    @Test("the toast names the session for a mention and the agent for a quote")
    func toast() {
        let session = ChatSession(id: "a1", title: "Fix the build", agent: "Claude")
        #expect(Handoff.mention(path: "a.rs").done(session) == "Mentioned in Fix the build")
        #expect(Handoff.quote("a.rs:1").done(session) == "Added to Claude's input")
    }
}

@Suite("Files gallery")
@MainActor
struct FilesGalleryTests {
    @Test("every design screen has a scene, each other state has a light and a dark one, and the sample tree opens where the scenes say")
    func scenes() {
        let names = FilesGallery.scenes.map(\.name)
        #expect(names.count == Set(names).count)
        #expect(["d12.1", "d12.2", "d12.3", "d12.4", "d12.5", "d12.6"].allSatisfy(names.contains))
        let states = names.filter { !$0.hasPrefix("d") }
        #expect(states.filter { $0.hasSuffix("-dark") }.count * 2 == states.count)
        let rows = FilesGallery.store().tree(Sample.fileTree).rows.map(\.path)
        #expect(rows.contains("packages/pocketd/internal/fsview/search.go"))
        #expect(rows.contains("docs/mobile/plan.md"))
        #expect(!rows.contains("node_modules"))
    }
}
