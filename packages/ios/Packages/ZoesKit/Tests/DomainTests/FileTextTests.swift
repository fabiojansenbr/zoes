import Testing
@testable import Domain

@Suite("File text")
struct FileTextTests {
    @Test("a path an agent names from a folder inside the tree is the tree's own")
    func namedInFolder() {
        #expect(FileText.named("/r/pkg/main.go", cwd: "/r/pkg", top: "/r") == "pkg/main.go")
        #expect(FileText.named("main.go", cwd: "/r/pkg", top: "/r") == "pkg/main.go")
        #expect(FileText.named("../go.mod", cwd: "/r/pkg", top: "/r") == "go.mod")
        #expect(FileText.named("/etc/hosts", cwd: "/r/pkg", top: "/r") == nil)
    }

    @Test("names languages by their id in any case, and sizes, as the desktop's Explorer")
    func languagesAndSizes() {
        #expect(FileText.language("tsx") == "TypeScript")
        #expect(FileText.language("HTML") == "HTML")
        #expect(FileText.language("bash") == "Shell")
        #expect(FileText.language("text") == "Plain text")
        #expect(FileText.size(612) == "612 B")
        #expect(FileText.size(2048) == "2 KB")
        #expect(FileText.size(86_016) == "84 KB")
        #expect(FileText.size(1434) == "1.4 KB")
        #expect(FileText.size(3 * 1024 * 1024) == "3 MB")
    }

    @Test("a path splits into folder, base name and extension; a dotfile has none")
    func parts() {
        #expect(FileText.folder("src/chat/view.rs") == "src/chat")
        #expect(FileText.folder("README.md") == "")
        #expect(FileText.baseName("src/chat/view.rs") == "view.rs")
        #expect(FileText.ext("a/logo.PNG") == "PNG")
        #expect(FileText.ext(".env") == "")
        #expect(FileText.ext("Makefile") == "")
        #expect(FileText.isMarkdown("docs/PLAN.MD"))
    }

    @Test("a relative path joins its tree and folder")
    func joins() {
        #expect(FileText.absolute(tree: "/Users/me/app", "src/a.rs") == "/Users/me/app/src/a.rs")
        #expect(FileText.absolute(tree: "/Users/me/app", "") == "/Users/me/app")
        #expect(FileText.absolute(tree: "/Users/me/app", "/tmp/a.pdf") == "/tmp/a.pdf")
        #expect(FileText.absolute(tree: "C:/Users/me/app", "C:/Users/me/out/a.pdf") == "C:/Users/me/out/a.pdf")
        #expect(FileText.isAbsolute(#"D:\out\a.pdf"#))
        #expect(!FileText.isAbsolute("C:a.pdf"))
        #expect(!FileText.isAbsolute("docs/a.pdf"))
        #expect(FileText.join("", "src") == "src")
        #expect(FileText.join("src", "a.rs") == "src/a.rs")
    }

    @Test("a name a chat wrote means the one file whose path ends in it, and none when two do")
    func meant() {
        let files = ["out/report.pdf", "docs/report.pdf", "src/out/data.csv", "notes.md"]
        #expect(FileText.meant(by: "data.csv", among: files) == "src/out/data.csv")
        #expect(FileText.meant(by: "out/data.csv", among: files) == "src/out/data.csv")
        #expect(FileText.meant(by: "notes.md", among: files) == "notes.md")
        #expect(FileText.meant(by: "report.pdf", among: files) == nil)
        #expect(FileText.meant(by: "port.pdf", among: files) == nil)
        #expect(FileText.meant(by: "missing.md", among: files) == nil)
    }

    @Test("a markdown file's link finds its file beside it, inside the tree or nowhere")
    func links() {
        #expect(FileText.linked("lanes.md", from: "docs/README.md", tree: "/w") == "docs/lanes.md")
        #expect(FileText.linked("../src/./a.rs", from: "docs/README.md", tree: "/w") == "src/a.rs")
        #expect(FileText.linked("/w/src/a.rs", from: "docs/README.md", tree: "/w") == "src/a.rs")
        #expect(FileText.linked("../../etc/passwd", from: "docs/README.md", tree: "/w") == nil)
        #expect(FileText.linked("/etc/passwd", from: "README.md", tree: "/w") == nil)
        #expect(FileText.linked("chart.png", from: "/tmp/report.md", tree: "/w") == nil)
    }

    @Test("an absolute or file:// path inside the tree loses its prefix, a relative one stays, one outside has none")
    func relative() {
        #expect(FileText.relative("/Users/me/app/src/a.rs", tree: "/Users/me/app") == "src/a.rs")
        #expect(FileText.relative("file:///Users/me/app/src/a.rs", tree: "/Users/me/app/") == "src/a.rs")
        #expect(FileText.relative("./src/a.rs", tree: "/Users/me/app") == "src/a.rs")
        #expect(FileText.relative("/Users/me/app-2/a.rs", tree: "/Users/me/app") == nil)
        #expect(FileText.relative("../other/a.rs", tree: "/Users/me/app") == nil)
    }

    @Test("a path under a home folder reads from ~, and any other as it is")
    func home() {
        #expect(FileText.home("/Users/mingo/.worktrees/zoes/calm-otter") == "~/.worktrees/zoes/calm-otter")
        #expect(FileText.home("/home/me/dev") == "~/dev")
        #expect(FileText.home("/srv/app") == "/srv/app")
    }
}
