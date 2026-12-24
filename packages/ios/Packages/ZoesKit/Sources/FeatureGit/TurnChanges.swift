import CodeView
import DesignSystem
import DiffModel
import Stores
import SwiftUI
import Wire

/// What one chat turn changed, from its start checkpoint to its end, read-only: each file's patch in one list, with a bar
/// to step between files and ask the agent about one. `range` is `start..end`, which `git.compare` and `git.diff` read
/// straight, with no merge-base.
@MainActor
public struct TurnChanges: View {
    let host: HostModel
    let tree: String
    let range: String
    /// "Turn 3".
    let title: String
    let who: String
    /// Its options show in the bar.
    let active: Bool
    /// A file to bring into view.
    @Binding var file: String?
    /// Puts `@path` or a quote in the chat's draft.
    let refer: (String) -> Void
    @State private var folded: Set<String> = []
    @State private var current: String?
    @State private var pick: Pick?
    @State private var unchanged: String?
    @State private var tops = Tops()
    @AppStorage("diff.wrap") private var wrap = true
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private struct Pick: Equatable {
        let path: String
        let lines: LinePick
        let quote: CodeQuote
    }

    private struct Wanted: Equatable {
        let file: String?
        let shown: Int
    }

    /// Where each file's header sits, kept out of what redraws the list.
    private final class Tops {
        var y: [String: CGFloat] = [:]
    }

    public init(
        host: HostModel, tree: String, range: String, title: String, who: String, active: Bool, file: Binding<String?>, refer: @escaping (String) -> Void
    ) {
        self.host = host
        self.tree = tree
        self.range = range
        self.title = title
        self.who = who
        self.active = active
        _file = file
        self.refer = refer
    }

    public var body: some View {
        let compare = host.git.compare(tree, against: range)
        ScrollViewReader { proxy in
            GeometryReader { geo in
                ScrollView { list(compare, width: geo.size.width) }
                    .coordinateSpace(name: Self.space)
            }
            .overlay { state(compare) }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if !compare.files.isEmpty { dock(compare, proxy) }
            }
            .toolbar {
                if active, !compare.files.isEmpty {
                    ToolbarItem(placement: .primaryAction) { options(compare, proxy) }
                }
            }
            .onChange(of: Wanted(file: file, shown: compare.files.count), initial: true) { _, wanted in
                guard let path = wanted.file, wanted.shown > 0 else { return }
                let found = compare.files.contains { $0.path == path }
                if !found, compare.nextCursor != nil {
                    Task {
                        await host.git.loadCompare(tree, against: range, more: true)
                        if compare.error != nil { file = nil }
                    }
                    return
                }
                file = nil
                unchanged = found ? nil : path
                if found { Task { jump(to: path, proxy) } }
            }
        }
        .background(Palette.bg.color)
        .task(id: host.link == .online) { if compare.totals == nil { await host.git.loadCompare(tree, against: range) } }
        .navigationDestination(for: CompareFileRoute.self) { r in
            DiffScreen(host: host, tree: r.tree, path: r.path, at: .base(rev: r.against), files: .compare(against: r.against), refer: { refer($0) })
        }
    }

    private nonisolated static let space = "turn-changes"

    @ViewBuilder
    private func list(_ compare: TreeCompare, width: CGFloat) -> some View {
        if let totals = compare.totals, !compare.files.isEmpty {
            LazyVStack(spacing: 0, pinnedViews: .sectionHeaders) {
                HStack {
                    Text("\(totals.files) file\(totals.files == 1 ? "" : "s") changed").font(Typography.callout.weight(.semibold)).foregroundStyle(Palette.text.color)
                    Spacer()
                    DiffStat(added: totals.added, removed: totals.removed)
                }
                .padding(.horizontal, Space.xs)
                .padding(.vertical, Space.s)
                if let unchanged {
                    Text("\(GitText.split(unchanged).name) ended this turn as it began, so it has no changes to show.")
                        .font(Typography.meta).foregroundStyle(Palette.text2.color).frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, Space.xs)
                }
                ForEach(compare.files, id: \.path) { f in
                    Section {
                        if !folded.contains(f.path) {
                            PatchCard(
                                host: host, route: CompareFileRoute(tree: tree, against: range, path: f.path), width: width - Space.m * 2, wrap: wrap,
                                pick: pick?.path == f.path ? pick?.lines : nil
                            ) { lines, quote in
                                guard lines != nil || pick?.path == f.path else { return }
                                pick = lines.flatMap { lines in quote.map { Pick(path: f.path, lines: lines, quote: $0) } }
                            }
                        }
                    } header: {
                        header(f)
                    }
                    .id(f.path)
                }
                if compare.nextCursor != nil, let error = compare.error {
                    VStack(spacing: Space.s) {
                        Text("Couldn’t load the other files: \(error)").font(Typography.footnote).foregroundStyle(Palette.text2.color).multilineTextAlignment(.center)
                        Button("Retry") { Task { await host.git.loadCompare(tree, against: range, more: true) } }
                            .buttonStyle(ActionButtonStyle(.secondary, shape: .capsule))
                    }
                    .frame(maxWidth: .infinity).padding(.vertical, Space.l)
                } else if compare.nextCursor != nil {
                    ProgressView().frame(maxWidth: .infinity).padding(.vertical, Space.l)
                        .onAppear { Task { await host.git.loadCompare(tree, against: range, more: true) } }
                }
            }
            .padding(.horizontal, Space.m)
            .padding(.bottom, Space.l)
        }
    }

    private func header(_ f: CommitFile) -> some View {
        let shut = folded.contains(f.path)
        return Button {
            Haptics.tap()
            withAnimation(reduceMotion ? nil : .snappy(duration: 0.2)) {
                if folded.remove(f.path) == nil { folded.insert(f.path) }
            }
        } label: {
            HStack(spacing: 0) {
                FileRow(path: f.path, oldPath: f.oldPath, status: f.status, added: f.added, removed: f.removed, binary: f.added == nil && f.status != .deleted)
                Image(systemName: "chevron.down").font(.system(size: 11, weight: .semibold)).foregroundStyle(Palette.text3.color)
                    .rotationEffect(.degrees(shut ? -90 : 0))
                    .padding(.trailing, Space.m)
            }
            .contentShape(Rectangle())
            .modifier(CardEdge(top: true, bottom: shut))
        }
        .buttonStyle(.plain)
        .accessibilityValue(shut ? "Collapsed" : "Expanded")
        .padding(.top, Space.m)
        .background(Palette.bg.color)
        .onGeometryChange(for: CGFloat.self) { $0.frame(in: .named(Self.space)).minY } action: { y in
            tops.y[f.path] = y
            let files = host.git.compare(tree, against: range).files
            let top = files.last { (tops.y[$0.path] ?? .infinity) <= 60 }?.path ?? files.first?.path
            if top != current { current = top }
        }
    }

    @ViewBuilder
    private func state(_ compare: TreeCompare) -> some View {
        if compare.missing {
            EmptyPane("\(title) isn't checkpointed any more", systemImage: "questionmark.folder", detail: "Its checkpoints are gone, so what it changed can't be read.")
        } else if compare.totals == nil, let error = compare.error {
            EmptyPane("Couldn't read \(title)", systemImage: "exclamationmark.triangle", detail: error) {
                Task { await host.git.loadCompare(tree, against: range) }
            }
        } else if compare.totals == nil {
            ProgressView("Loading changes…").foregroundStyle(Palette.text3.color)
        } else if compare.files.isEmpty {
            EmptyPane("\(title) changed no file", systemImage: "checkmark.circle")
        }
    }

    private func options(_ compare: TreeCompare, _ proxy: ScrollViewProxy) -> some View {
        Menu {
            MenuChoice("Wrap Lines", icon: Image(systemName: "text.alignleft"), picked: wrap) { wrap.toggle() }
            let all = Set(compare.files.map(\.path))
            let shut = all.isSubset(of: folded)
            Button(shut ? "Expand All" : "Collapse All", systemImage: shut ? "rectangle.expand.vertical" : "rectangle.compress.vertical") {
                folded = shut ? [] : all
            }
            if compare.files.count > 1 {
                Menu("Jump to File", systemImage: "arrow.down.to.line") {
                    ForEach(compare.files, id: \.path) { f in Button(GitText.split(f.path).name) { jump(to: f.path, proxy) } }
                }
            }
        } label: {
            Label("Diff options", systemImage: "ellipsis")
        }
    }

    private func dock(_ compare: TreeCompare, _ proxy: ScrollViewProxy) -> some View {
        let paths = compare.files.map(\.path)
        let at = current.flatMap(paths.firstIndex) ?? 0
        func jumping(_ i: Int) -> (() -> Void)? {
            guard paths.indices.contains(i) else { return nil }
            return {
                Haptics.tap()
                jump(to: paths[i], proxy)
            }
        }
        return FloatingCorner {
            if paths.count > 1, pick == nil {
                FileStepper(
                    path: paths[at], paths: paths, count: compare.totals?.files ?? paths.count, previous: jumping(at - 1), next: jumping(at + 1),
                    open: { jump(to: $0, proxy) })
            }
            Button {
                guard let path = pick?.path ?? current ?? paths.first else { return }
                Haptics.success()
                refer(pick?.quote.payload(path: path, change: "changed in \(title.lowercased())") ?? "@" + path)
            } label: {
                Label(pick.map { "Ask about \($0.quote.title.lowercased())" } ?? "Ask \(who)", systemImage: "text.quote")
                    .minimumScaleFactor(0.8)
            }
            .buttonStyle(BarButtonStyle(height: BarButtonStyle.small))
        }
    }

    private func jump(to path: String, _ proxy: ScrollViewProxy) {
        folded.remove(path)
        current = path
        withAnimation(reduceMotion ? nil : .snappy(duration: 0.3)) { proxy.scrollTo(path, anchor: .top) }
    }
}

/// A file's patch under its header; a long one shows its first lines and opens on its own screen for the rest.
@MainActor
private struct PatchCard: View {
    let host: HostModel
    let route: CompareFileRoute
    let width: CGFloat
    let wrap: Bool
    let pick: LinePick?
    let picked: (LinePick?, CodeQuote?) -> Void
    @State private var doc: DiffDocument?
    @State private var error: String?
    @State private var context: Int?
    @State private var attempt = 0

    private static let inline = 400

    private struct Load: Equatable {
        let context: Int?
        let attempt: Int
        let online: Bool
    }

    init(
        host: HostModel, route: CompareFileRoute, width: CGFloat, wrap: Bool, pick: LinePick?, picked: @escaping (LinePick?, CodeQuote?) -> Void
    ) {
        self.host = host
        self.route = route
        self.width = width
        self.wrap = wrap
        self.pick = pick
        self.picked = picked
        _doc = State(initialValue: host.git.cachedDiff(route.tree, path: route.path, at: .base(rev: route.against)))
    }

    var body: some View {
        content
            .frame(maxWidth: .infinity)
            .modifier(CardEdge(top: false, bottom: true))
            .task(id: Load(context: context, attempt: attempt, online: host.link == .online)) {
                if doc != nil && context == nil { return }
                do {
                    error = nil
                    let loaded = try await host.git.diff(route.tree, path: route.path, at: .base(rev: route.against), context: context)
                    // A pick holds places in the lines being replaced.
                    if doc != nil { picked(nil, nil) }
                    doc = loaded
                } catch {
                    if doc == nil { self.error = ErrorText.describe(error, mac: host.name) }
                }
            }
    }

    @ViewBuilder
    private var content: some View {
        if let doc {
            switch doc.state {
            case .rows where doc.lines.count <= Self.inline:
                VStack(spacing: 0) {
                    PatchView(
                        doc, width: width, wrap: wrap,
                        pick: Binding(get: { pick }, set: { lines in picked(lines, lines.flatMap { CodeQuote.diff(doc.lines, pick: $0.lines) }) }),
                        onHunk: { i in
                            if let hidden = DiffRows.hidden(above: i, in: doc.lines) { context = (context ?? 3) + hidden.count }
                        })
                    if doc.truncated != nil { link("Open the diff") }
                }
            case .rows: link("Show \(doc.added + doc.removed) changed lines")
            case .binary: note("Binary file")
            case .image: note("Image")
            case .tooLarge: note("Too large to diff")
            case .unchanged: note("No changes in its text")
            }
        } else if let error {
            Button { attempt += 1 } label: { Label("\(error) Try again", systemImage: "arrow.clockwise").frame(maxWidth: .infinity, minHeight: 56) }
                .buttonStyle(.plain).font(Typography.meta).foregroundStyle(Palette.text2.color)
        } else {
            ProgressView().frame(height: 88)
        }
    }

    private func link(_ title: String) -> some View {
        NavigationLink(value: route) {
            HStack { Text(title); Image(systemName: "chevron.right").font(.system(size: 11, weight: .semibold)) }
                .font(.system(size: 14, weight: .medium)).foregroundStyle(Palette.text2.color).frame(maxWidth: .infinity, minHeight: 48).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func note(_ text: String) -> some View {
        Text(text).font(Typography.meta).foregroundStyle(Palette.text3.color).frame(maxWidth: .infinity, minHeight: 48)
    }
}

/// The part of a card's outline a header or its body draws, so the two read as one card while the header stays pinned.
private struct CardEdge: ViewModifier {
    let top: Bool
    let bottom: Bool

    func body(content: Content) -> some View {
        let (t, b) = (top ? Radius.tile : 0, bottom ? Radius.tile : 0)
        let shape = UnevenRoundedRectangle(topLeadingRadius: t, bottomLeadingRadius: b, bottomTrailingRadius: b, topTrailingRadius: t, style: .continuous)
        content
            .background(Palette.surface.color)
            .clipShape(shape)
            .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
    }
}
