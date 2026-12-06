import DesignSystem
import Domain
import Stores
import SwiftUI

/// A tree's folders and files, opened one folder at a time, with git's letters, as the desktop's Explorer.
@MainActor
struct FileTreeScreen: View {
    let files: FilesStore
    let model: FileTreeModel
    /// The folder the route opened at.
    var dir = ""
    var context = FilesContext()

    @AppStorage("files.hideIgnored") private var hideIgnored = true
    @AppStorage("files.hideDotfiles") private var hideDotfiles = false
    @State private var searching = false
    @State private var picked: FilePick?
    /// The route's folder is opened once per screen, so coming back keeps what the reader folded.
    @State private var revealed = false
    @State private var handoff: Handoff?
    @State private var toast: Toast?

    var body: some View {
        content
            .topBar { bar }.screenBackground()
            .sheet(isPresented: $searching) {
                GoToFileSheet(search: files.makeSearch(tree: model.tree)) { path in
                    searching = false
                    picked = FilePick(path: path)
                }
            }
            .navigationDestination(item: $picked) { pick in
                FilePreviewScreen(files: files, preview: files.preview(tree: model.tree, path: pick.path), context: context)
            }
            .task {
                files.filter = FileFilter(hideIgnored: hideIgnored, hideDotfiles: hideDotfiles)
                if !revealed {
                    revealed = true
                    files.reveal(model, dir)
                }
                files.open(model)
            }
            .onChange(of: FileFilter(hideIgnored: hideIgnored, hideDotfiles: hideDotfiles)) { _, filter in files.filter = filter }
            .handoff($handoff, files: files, tree: model.tree, context: context, toast: $toast)
            .toast($toast)
            .watching(model.tree, context)
    }

    private var bar: some View {
        TopBar {
            TopBarTitle("Files") {
                if let place = context.place {
                    MetaLine([.project(place.project)] + (place.branch.isEmpty ? [] : [.branch(place.branch)]))
                } else {
                    Text(FileText.home(model.tree)).font(Typography.branch).truncationMode(.head)
                }
            }
        } trailing: {
            options
        }
    }

    @ViewBuilder
    private var content: some View {
        if let failure = model.failure, !model.loaded {
            EmptyState("Can't show these files", mood: .stuck, detail: failure, actionTitle: "Try Again") { files.open(model) }
                .frame(maxHeight: .infinity)
        } else if !model.loaded {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if model.rows.isEmpty {
            EmptyState("No files", detail: hideIgnored || hideDotfiles ? "Hidden files aren't shown." : nil).frame(maxHeight: .infinity)
        } else {
            list
        }
    }

    /// The folder the route named is listed, so its row can be scrolled to.
    private var dirListed: Bool { !dir.isEmpty && model.state.listings[FileText.folder(dir)] != nil }

    private var list: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(spacing: 0) {
                    goTo
                    LazyVStack(spacing: 0) {
                        ForEach(model.rows) { row in
                            rowButton(row)
                                .id(row.path)
                                .overlay(alignment: .top) { if row.id != model.rows.first?.id { RowSeparator(inset: Space.m) } }
                        }
                    }
                    .padding(.vertical, Space.xs)
                    .clipShape(RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
                    .cardBackground()
                    .padding(.horizontal, Space.l)
                    .padding(.bottom, Space.l)
                }
            }
            .refreshable { files.open(model) }
            .task(id: dirListed) { if dirListed { proxy.scrollTo(dir, anchor: .top) } }
        }
    }

    private var goTo: some View {
        Button { searching = true } label: {
            SearchBox {
                Text("Go to file").font(.system(size: 15)).foregroundStyle(Palette.text3.color).frame(maxWidth: .infinity, alignment: .leading)
                Text("⌘P")
                    .font(.system(size: 12, weight: .medium, design: .monospaced))
                    .foregroundStyle(Palette.text2.color)
                    .padding(.horizontal, 9)
                    .frame(height: 22)
                    .background(Palette.fill.color, in: Capsule())
                    .padding(.trailing, Space.s)
            }
        }
        .buttonStyle(.plain)
        .keyboardShortcut("p", modifiers: .command)
        .padding(EdgeInsets(top: Space.xs, leading: Space.l, bottom: Space.m, trailing: Space.l))
    }

    private func rowButton(_ row: FileRow) -> some View {
        Button { open(row) } label: {
            FileRowView(row: row, count: row.entry.dir ? model.state.listings[row.path]?.count : nil).equatable().contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .overlay(alignment: .trailing) {
            if row.failure != nil {
                Button { files.retry(model, row.path) } label: {
                    Image(systemName: "arrow.clockwise").foregroundStyle(Palette.accent.color).hitTarget()
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("Try Again")
            }
        }
        .contextMenu { menu(row) }
    }

    @ViewBuilder
    private func menu(_ row: FileRow) -> some View {
        if !row.entry.dir {
            Button { picked = FilePick(path: row.path) } label: { Label("Open", systemImage: "doc.text") }
        }
        if context.target != .none {
            Button { handoff = .mention(path: row.path) } label: { Label("Mention in Chat", systemImage: "at") }
        }
        Button { copy(FileText.absolute(tree: model.tree, row.path)) } label: { Label("Copy Path", systemImage: "doc.on.doc") }
        Button { copy(row.path) } label: { Label("Copy Relative Path", systemImage: "arrow.turn.down.right") }
        if let letter = row.entry.git {
            Text(GitLetter.word(letter))
        }
    }

    private var options: some View {
        Menu {
            Toggle(isOn: Binding(get: { !hideIgnored }, set: { hideIgnored = !$0 })) { Label("Show Ignored Files", systemImage: "eye") }
            Toggle(isOn: Binding(get: { !hideDotfiles }, set: { hideDotfiles = !$0 })) { Label("Show Dotfiles", systemImage: "circle.dotted") }
            Divider()
            Button { copy(model.tree) } label: { Label("Copy Folder Path", systemImage: "doc.on.doc") }
            Button { files.open(model) } label: { Label("Refresh", systemImage: "arrow.clockwise") }
        } label: {
            CircleMenuLabel(icon: .filter)
        }
        .menuIndicator(.hidden)
        .buttonStyle(.plain)
        .accessibilityLabel("Options")
    }

    private func open(_ row: FileRow) {
        if row.entry.dir {
            Haptics.tap()
            withAnimation(.snappy(duration: 0.2)) { files.toggle(model, row.path) }
        } else {
            picked = FilePick(path: row.path)
        }
    }

    private func copy(_ path: String) {
        Clipboard.copy(path)
        Haptics.success()
        toast = Toast("Copied path")
    }
}

/// A file picked to preview, pushed on the tree's stack; `line` (from 1) when a link named one.
struct FilePick: Hashable, Identifiable {
    let path: String
    var line: Int?
    var id: String { path }
}
