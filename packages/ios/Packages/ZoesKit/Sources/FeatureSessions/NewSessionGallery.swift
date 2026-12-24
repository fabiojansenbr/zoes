import CoreGraphics
import DesignSystem
import Domain
import Fixtures
import Foundation
import ImageIO
import Stores
import SwiftUI
import Wire

public enum NewSessionGallery {
    @MainActor public static var scenes: [GalleryScene] {
        let host = Ferry.host()
        let launching = Ferry.launch(host, steps: ["prepare", "verify", "fetch", "worktree"])
        let queued = Ferry.launch(host, steps: [], took: 1)
        let failed = Ferry.launch(host, steps: ["prepare", "verify", "fetch", "worktree"], failed: true)
        let typed = "Users hit an infinite loop when wallet connect times out. Add backoff and cap it at 3 retries."
        let opus = NewSessionPreview(provider: .claude, model: "opus", effort: "high")

        func sheet(
            _ id: String, dark: Bool = false, project: StartProject = .path(Ferry.projects[0].path), place: NewSessionDraft.Place? = nil, prompt: String = typed,
            images: Bool = true, preview: NewSessionPreview
        ) -> GalleryScene {
            scene(id, dark: dark) {
                SheetFrame(dark: dark) {
                    NewSessionView(
                        host: host, project: project, place: place, prompt: prompt, images: images ? Ferry.images() : nil, preview: preview.with(Ferry.branches))
                }
            }
        }

        let codex = NewSessionPreview(provider: .codex, effort: "high")
        let wallet = Ferry.projects[0].worktrees[1].path

        return [
            sheet("d4.1", preview: opus),
            sheet("d4.2", dark: true, preview: opus),
            scene("d4.5") { ConfirmStandIn(host: host, typed: typed) },
            scene("d4.7") { launching },
            scene("d4.19") { queued },
            scene("d4.20") { failed },
            sheet("d4.8", place: .newLocal, preview: codex),
            sheet("new-session-empty", prompt: "", images: false, preview: opus),
            sheet("d4.16", place: .tree(wallet), prompt: "", images: false, preview: opus),
            scene("d4.18", size: CGSize(width: 393, height: 647)) { EffortLevels() },
            scene("d5.1") { worktree(host, dark: false, source: .new) },
            scene("d5.2") {
                SheetOver(host: host, dark: false) {
                    NavigationStack { BranchPicker(title: "Base", branches: Ferry.branches, error: nil, retry: {}, allowDefault: true, selection: .constant(nil)) }
                }
            },
            scene("d5.3") { worktree(host, dark: false, source: .branch("feat/apple-pay")) },
            scene("d5.4") { worktree(host, dark: false, source: .pr("128")) },
        ]
    }

    @MainActor
    private static func worktree(_ host: HostModel, dark: Bool, source: NewSessionDraft.Source) -> some View {
        SheetOver(host: host, dark: dark) {
            NavigationStack {
                NewWorktreeView(host: host, project: Ferry.projects[0].path, source: source, name: "wallet-retry-2", branches: Ferry.branches)
            }
        }
    }

    @MainActor
    private static func scene<Content: View>(_ id: String, dark: Bool = false, size: CGSize = CGSize(width: 393, height: 852), @ViewBuilder _ content: @escaping @MainActor () -> Content) -> GalleryScene {
        GalleryScene(id, size: size, dark: dark) {
            AnyView(content().frame(maxWidth: .infinity, maxHeight: .infinity).screenBackground().preferredColorScheme(dark ? .dark : .light))
        }
    }
}

extension NewSessionPreview {
    fileprivate func with(_ branches: BranchList) -> NewSessionPreview {
        var copy = self
        copy.branches = branches
        return copy
    }
}

@MainActor
private enum Ferry {
    static let projects: [Project] = [
        Project(path: "/Users/mingo/code/ferry", name: "Ferry", worktrees: [
            Worktree(name: "ferry", path: "/Users/mingo/code/ferry", branch: "main", isMain: true),
            Worktree(name: "wallet-retry", path: "/Users/mingo/.worktrees/ferry/wallet-retry", branch: "fix/wallet-retry", isMain: false),
        ]),
    ] + ["Atlas", "Quill", "Lumen", "Harbor", "Orbit"].map { name in
        Project(path: "/Users/mingo/code/\(name.lowercased())", name: name, worktrees: [
            Worktree(name: name.lowercased(), path: "/Users/mingo/code/\(name.lowercased())", branch: "main", isMain: true)
        ])
    }

    static let providers = AgentProviders(
        providers: ["claude", "codex", "cursor", "grok", "opencode", "pi", "omp", "fx", "hermes", "antigravity", "copilot", "kimi", "cline", "vibe"].map { id in
            let efforts: [String] =
                switch id {
                case "claude", "codex": ["low", "medium", "high", "xhigh"]
                case "opencode", "pi", "omp": ["low", "medium", "high"]
                default: []
                }
            return ProviderInfo(id: id, available: true, efforts: efforts, plan: id != "grok")
        },
        maxAccess: "full", phoneMaxAccess: "edits")

    static let branches = BranchList(
        current: "main",
        local: ["main", "develop", "release/3.2", "fix/wallet-retry", "feat/apple-pay"].map { Branch(name: $0, at: 1_792_000_000) }, remote: [])

    static func host() -> HostModel {
        HostModel.offline(hello: Sample.hello, messages: [
            .projectList(ProjectList(projects: projects)), .localList(LocalList(locals: [])), .agentProviders(providers),
        ])
    }

    static func images() -> LaunchImages {
        LaunchImages(files: nil, macName: Sample.mac, list: [
            .init(id: "a", name: "wallet.png", path: "/att/wallet.png", thumbnail: tile([0xE9E6F1FF, 0xC9C3E6FF, 0x7A6FD0FF], .field)),
            .init(id: "b", name: "sunset.png", path: "/att/sunset.png", thumbnail: tile([0xF6E7DCFF, 0xEDB396FF, 0xC25A33FF], .horizon)),
        ])
    }

    private static func tile(_ palette: [UInt32?], _ scene: Dither.Scene) -> Data? {
        let dither = Dither(scene, palette: palette, cell: 2, fade: 2...3)
        let cells = 28
        let scale = 4
        let bytes = dither.pixels(cols: cells, rows: cells)
        let side = cells * scale
        var scaled = [UInt8](repeating: 0, count: side * side * 4)
        for y in 0..<side {
            for x in 0..<side {
                let from = ((y / scale) * cells + x / scale) * 4
                let to = (y * side + x) * 4
                for k in 0..<4 { scaled[to + k] = bytes[from + k] }
            }
        }
        guard let provider = CGDataProvider(data: Data(scaled) as CFData),
            let image = CGImage(
                width: side, height: side, bitsPerComponent: 8, bitsPerPixel: 32, bytesPerRow: side * 4, space: CGColorSpace(name: CGColorSpace.sRGB)!,
                bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.premultipliedLast.rawValue), provider: provider, decode: nil, shouldInterpolate: false,
                intent: .defaultIntent)
        else { return nil }
        let data = NSMutableData()
        guard let destination = CGImageDestinationCreateWithData(data, "public.png" as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(destination, image, nil)
        return CGImageDestinationFinalize(destination) ? data as Data : nil
    }

    static func launch(_ host: HostModel, steps: [String], failed: Bool = false, took: TimeInterval = 4) -> some View {
        var draft = NewSessionDraft(project: projects[0].path, place: .newWorktree)
        draft.prompt = "Add backoff to wallet connect"
        draft.name = "wallet-retry-2"
        draft.base = "main"
        host.workspace.add(draft.plan(taken: [], localId: "", localName: "", neverAsks: false), requestId: "launch", title: draft.prompt, place: nil, draft: draft)
        host.apply(steps.map { .message(.agentProgress(.init(requestId: "launch", step: $0))) })
        var shown = host.workspace.creations["launch"]!
        let each: [TimeInterval] = [0.8, 0.2, 1.9, 0.5, 0.1, 1.8]
        shown.started = Date().addingTimeInterval(-took)
        for i in shown.steps.indices { shown.steps[i].at = shown.started.addingTimeInterval(each.prefix(i).reduce(0, +)) }
        if failed {
            shown.error = ServerError(message: "Couldn't create the worktree", detail: "fatal: 'wallet-retry-2' is already checked out")
            shown.ended = shown.started.addingTimeInterval(took)
        }
        return NewSessionView(host: host, starting: "launch", preview: NewSessionPreview(creation: shown)) { text, _ in AnyView(Text(text).frame(maxWidth: .infinity, alignment: .trailing)) }
    }
}

@MainActor
private struct SheetFrame<Content: View>: View {
    let dark: Bool
    @ViewBuilder let content: Content

    var body: some View {
        let shape = UnevenRoundedRectangle(topLeadingRadius: Radius.sheet, topTrailingRadius: Radius.sheet)
        ZStack(alignment: .bottom) {
            Color.black.ignoresSafeArea()
            DitherBackground(Dither.home(dark: dark)).frame(height: 420).frame(maxHeight: .infinity, alignment: .top).opacity(0.9)
            content
                .safeAreaPadding(.bottom, 26)
                .frame(height: 796)
                .background(Palette.bg.color)
                .clipShape(shape)
                .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
        }
    }
}

@MainActor
private struct SheetOver<Content: View>: View {
    let host: HostModel
    let dark: Bool
    @ViewBuilder let content: Content

    var body: some View {
        ZStack(alignment: .bottom) {
            SheetFrame(dark: dark) {
                NewSessionView(host: host, project: .path(Ferry.projects[0].path), place: nil, prompt: "", images: LaunchImages(files: nil, macName: Sample.mac),
                               preview: NewSessionPreview(provider: .claude, model: "opus", effort: "high").with(Ferry.branches))
            }
            Palette.scrim.color.ignoresSafeArea()
            content
                .frame(height: 470)
                .background(Palette.surface.color)
                .clipShape(UnevenRoundedRectangle(topLeadingRadius: Radius.sheet, topTrailingRadius: Radius.sheet))
        }
    }
}

@MainActor
private struct ConfirmStandIn: View {
    let host: HostModel
    let typed: String

    var body: some View {
        ZStack(alignment: .bottom) {
            SheetFrame(dark: false) {
                NewSessionView(
                    host: host, project: .path(Ferry.projects[0].path), place: nil, prompt: typed, images: Ferry.images(),
                    preview: NewSessionPreview(provider: .claude, model: "opus", effort: "high").with(Ferry.branches))
            }
            Color.black.opacity(0.32).ignoresSafeArea()
            VStack(spacing: Space.s) {
                VStack(spacing: 0) {
                    VStack(spacing: 4) {
                        Text("Skip every approval?").font(.system(size: 13, weight: .semibold))
                        Text("Claude Code will run commands and change files without asking.").font(.system(size: 13)).foregroundStyle(Palette.text2.color)
                    }
                    .multilineTextAlignment(.center)
                    .padding(Space.l)
                    Palette.line.color.frame(height: Border.width)
                    Text("Start with Full").font(.system(size: 17)).foregroundStyle(Palette.red.color).frame(maxWidth: .infinity, minHeight: 56)
                }
                .background(Palette.surface.color.opacity(0.94), in: RoundedRectangle(cornerRadius: 26, style: .continuous))
                Text("Cancel").font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.accent.color).frame(maxWidth: .infinity, minHeight: 56)
                    .background(Palette.surface.color.opacity(0.94), in: RoundedRectangle(cornerRadius: 26, style: .continuous))
            }
            .foregroundStyle(Palette.text.color)
            .padding(.horizontal, Space.s)
            .padding(.bottom, Space.s)
        }
    }
}

@MainActor
private struct EffortLevels: View {
    private let levels = ["Low", "Medium", "High", "Extra high", "Max"]

    var body: some View {
        VStack(alignment: .leading, spacing: Space.l) {
            ForEach(Array(levels.enumerated()), id: \.offset) { index, name in
                VStack(alignment: .leading, spacing: Space.s) {
                    Text(name).font(Typography.groupHeader).foregroundStyle(Palette.text.color)
                    EffortSlider(levels: levels, selection: index, pick: { _ in })
                }
            }
        }
        .padding(Space.xl)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .cardBackground(radius: Radius.sheet)
        .padding(Space.s)
    }
}
