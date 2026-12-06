import AttachUI
import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

extension NewSessionView {
    private static let composerSpace = "composer"


    var composer: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.composer, style: .continuous)
        return VStack(alignment: .leading, spacing: 0) {
            if !images.list.isEmpty {
                AttachmentStrip(images: images.list, locked: false, detach: { images.detach($0) }, retry: { images.retry($0) })
                    .padding(EdgeInsets(top: Space.m, leading: Space.m, bottom: 0, trailing: Space.m))
            }
            TextField("Prompt", text: $draft.prompt, prompt: Text("Describe the task…").foregroundStyle(Palette.text3.color), axis: .vertical)
                .lineLimit(1...8)
                .textStyle(.body)
                .foregroundStyle(Palette.text.color)
                .textFieldStyle(.plain)
                .focused($focused)
                #if os(iOS)
                    .pastesImages(attach)
                #endif
                .padding(EdgeInsets(top: 13, leading: Space.l, bottom: 6, trailing: Space.l))
                .frame(minHeight: 42, alignment: .top)
                // Short of room (large text, the keyboard up), the headline above gives way rather than the prompt shrinking under the pills.
                .fixedSize(horizontal: false, vertical: true)
            bar
        }
        .background(Palette.surface.color, in: shape)
        .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
        .floatingShadow()
        .coordinateSpace(.named(Self.composerSpace))
        .onGeometryChange(for: CGFloat.self) { $0.frame(in: .named(Self.screenSpace)).minY } action: { composerTop = $0 }
        .overlay(alignment: .topLeading) { composerMenu }
    }

    private var bar: some View {
        HStack(spacing: 6) {
            attachButton
            agentPill
            modelPill
            accessPill
            Spacer(minLength: 0)
            startButton
        }
        .padding(EdgeInsets(top: 4, leading: Space.s, bottom: Space.s, trailing: Space.s))
    }

    private var attachButton: some View {
        ZStack {
            Circle().strokeBorder(Palette.line.color, lineWidth: Border.width)
            #if os(iOS)
                AttachMenu(enabled: true, attach: attach, unreadable: { images.unreadable() })
            #else
                Icon.plus.image(size: 15).foregroundStyle(Palette.text2.color)
            #endif
        }
        .frame(width: 32, height: 32)
        .clipShape(Circle())
        .contentShape(Rectangle().inset(by: -6))
    }

    private var agentPill: some View {
        Button { toggle(.agent) } label: {
            ComposerPill(nil, state: open == .agent ? .open : .closed) { AgentTile(draft.provider.rawValue, size: 16) }
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Agent: \(AgentName.full(draft.provider.rawValue) ?? draft.provider.rawValue)")
        .onGeometryChange(for: CGFloat.self, of: { $0.frame(in: .named(Self.composerSpace)).midX }) { agentTail = $0 }
    }

    @ViewBuilder
    private var modelPill: some View {
        let efforts = info?.efforts ?? []
        if let words = ModelPicks.pill(provider: draft.provider, model: draft.model, effort: draft.effort, efforts: efforts) {
            let pillState: ComposerPill<EmptyView>.State = open == .model ? .open : .closed
            Button { toggle(.model) } label: {
                ViewThatFits(in: .horizontal) {
                    ComposerPill(words.title, detail: words.detail, state: pillState) { EmptyView() }
                    ComposerPill(words.title, state: pillState) { EmptyView() }
                }
                .padding(.leading, 2)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Model and \(AgentName.effort(draft.provider.rawValue).lowercased())")
            .accessibilityValue([words.title, words.detail].compactMap(\.self).joined(separator: ", "))
            .onGeometryChange(for: CGFloat.self, of: { $0.frame(in: .named(Self.composerSpace)).midX }) { modelTail = $0 }
        }
    }

    /// An agent that never asks before a tool has only Full, so nothing to pick.
    @ViewBuilder
    private var accessPill: some View {
        if neverAsks {
            ComposerPill(AccessPill.label(Access.full.rawValue), icon: AccessMenu.icon(Access.full.rawValue), state: .readOnly)
                .accessibilityElement(children: .combine)
                .accessibilityLabel("Access: \(AccessPill.label(Access.full.rawValue))")
        } else {
            Button { toggle(.access) } label: {
                ComposerPill(AccessPill.label(draft.access.rawValue), icon: AccessMenu.icon(draft.access.rawValue), state: open == .access ? .open : .closed)
                    .padding(.leading, 1)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Access level: \(AccessPill.label(draft.access.rawValue))")
            .confirmsFullAccess($confirmingFull, who: AgentName.label(draft.provider.rawValue)) { draft.access = .full }
        }
    }

    private var startButton: some View {
        Button(action: startTapped) {
            Image(systemName: "arrow.up")
                .font(.system(size: 15, weight: .bold))
                .foregroundStyle((startBlocked ? Palette.text3 : Palette.textInverse).color)
                .frame(width: 32, height: 32)
                .background((startBlocked ? Palette.fill : Palette.text).color, in: Circle())
                .contentShape(Rectangle().inset(by: -6))
        }
        .buttonStyle(.plain)
        .disabled(startBlocked)
        .accessibilityLabel("Start")
        .confirmsFullAccess($confirmingStart, who: AgentName.label(draft.provider.rawValue), action: "Start with Full") { start() }
    }


    var placeRow: some View {
        HStack(spacing: Space.s) {
            Button { toggle(.project) } label: {
                ComposerPill(project?.name ?? "No project", state: open == .project ? .open : .closed, surface: true) {
                    if let project { ProjectIcon(face(project.name), size: 16).accessibilityHidden(true) } else { Icon.folder.image(size: 14).foregroundStyle(Palette.text.color) }
                }
            }
            .buttonStyle(.plain)
            .disabled(workspace.ownProjects.count < 2 && project != nil && !preview.noProject)
            .accessibilityLabel("Project: \(project?.name ?? "No project")")
            if project != nil {
                Button { toggle(.place) } label: { placePill }.buttonStyle(.plain)
                if draft.place == .newWorktree {
                    Button { open = nil; worktreeOptions = true } label: {
                        ComposerPill(branchLabel, icon: branchIcon, mono: true, surface: true).padding(.trailing, 0)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Starts from \(branchLabel)")
                }
            }
            Spacer(minLength: 0)
        }
        .onGeometryChange(for: CGFloat.self) { $0.frame(in: .named(Self.screenSpace)).minY } action: { placeRowTop = $0 }
        .overlay(alignment: .topLeading) { placeMenu }
    }

    private var placePill: some View {
        let state: ComposerPill<AnyView>.State = open == .place ? .open : .closed
        if let existing {
            return ComposerPill(existing.label, icon: existing.symbol, mono: true, state: state, surface: true)
        }
        let option = places.first { $0.place == draft.place }
        return ComposerPill(option?.label ?? "Worktree", icon: option?.symbol ?? .worktree, state: state, surface: true)
    }

    private var branchIcon: Icon {
        if case .pr = draft.source { .prOpen } else { .branch }
    }

    private var branchLabel: String {
        switch draft.source {
        case .new: return draft.base ?? Places.defaultBase(project: project, branches: branches) ?? "Default"
        case .branch(let b): return b.isEmpty ? "Pick a branch" : b
        case .pr(let typed): return typed.isEmpty ? "Pick a pull request" : "PR \(typed)"
        }
    }


    @ViewBuilder
    private var composerMenu: some View {
        if let open, [.attach, .agent, .model, .access].contains(open) {
            let gap: CGFloat = open == .attach ? -16 : 12
            Group {
                switch open {
                case .attach: AttachMenuStandIn()
                case .agent: agentMenu
                case .model: modelMenu
                default: accessMenu
                }
            }
            .environment(\.popoverRoom, composerTop.map { $0 - gap - Space.s })
            .anchoredAbove(gap: gap)
            .transition(.scale(scale: 0.96, anchor: .bottomLeading).combined(with: .opacity))
        }
    }

    @ViewBuilder
    private var placeMenu: some View {
        if open == .place || open == .project {
            Group {
                if open == .place { placeChoices } else { projectChoices }
            }
                .environment(\.popoverRoom, placeRowTop.map { $0 - 8 - Space.s })
                .anchoredAbove(gap: 8)
                .transition(.scale(scale: 0.96, anchor: .bottomLeading).combined(with: .opacity))
        }
    }

    private var agentMenu: some View {
        let available = providers?.providers.filter(\.available).map(\.id) ?? []
        let named = accounts.map { AgentPopover.Account(id: $0.id, name: SessionText.account($0)) }
        return AgentPopover(
            agents: available, provider: draft.provider.rawValue, supportsPlan: info?.plan == true, plan: $draft.plan, chat: $draft.chat,
            accounts: named.isEmpty ? [] : [.init(id: nil, name: "Default Account")] + named, account: draft.account, tail: agentTail,
            pick: { draft.pick(provider: ProviderId(rawValue: $0)) }, pickAccount: { draft.account = $0 })
    }

    private var modelMenu: some View {
        let efforts = info?.efforts ?? []
        let level = ModelPicks.level(of: draft.effort, in: efforts)
        return PopoverCard(width: 300, tail: modelTail) {
            ModelEffortPicker(
                provider: draft.provider.rawValue, effortTitle: AgentName.effort(draft.provider.rawValue), levels: ModelPicks.levels(efforts),
                level: level, unsetFirst: true, levelHint: ModelPicks.hint(level: level, efforts: efforts), models: ModelPicks.models(draft.provider),
                model: draft.model ?? "", pickLevel: { draft.effort = ModelPicks.effort(at: $0, in: efforts) },
                pickModel: { draft.model = $0.isEmpty ? nil : $0 })
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var accessMenu: some View {
        AccessMenu(choices: AccessPill.choices(launching: true), picked: draft.access.rawValue, pick: pickAccess)
    }

    private var placeChoices: some View {
        var rows = places.map { option in
            CardChoice(
                id: option.label, title: option.label, hint: option.hint, checked: existing == nil && option.place == draft.place,
                leading: Self.glyph(option.symbol)
            ) {
                draft.place = option.place
                open = nil
            }
        }
        if let existing {
            rows.append(
                CardChoice(
                    id: "existing", title: existing.label, hint: existing.symbol == .folder ? "This Local" : "This worktree", mono: true, checked: true,
                    leading: Self.glyph(existing.symbol)
                ) { open = nil })
        }
        return CardChoiceMenu(groups: [rows])
    }

    private var projectChoices: some View {
        let own = workspace.ownProjects.map { item in
            CardChoice(id: item.path, title: item.name, checked: item.path == draft.project, leading: AnyView(ProjectIcon(face(item.name), size: 20).accessibilityHidden(true))) {
                draft.pick(project: item.path)
                open = nil
            }
        }
        let none = CardChoice(
            id: "none", title: "No project", hint: "Its own folder on the machine", checked: draft.project.isEmpty,
            leading: Self.glyph(.folder)
        ) {
            draft.pick(project: "")
            open = nil
        }
        return CardChoiceMenu(groups: preview.noProject ? [[none], own] : [own], width: 260)
    }

    private static func glyph(_ icon: Icon) -> AnyView {
        AnyView(icon.image(size: 18).font(.system(size: 16)).foregroundStyle(Palette.text2.color))
    }
}

extension Places.Option {
    var symbol: Icon {
        switch icon {
        case "worktree": .worktree
        case "laptop": .laptop
        default: .folder
        }
    }
}

extension View {
    /// Draws this view above the top edge of the view it is an overlay of, `gap` clear of it, whatever its height.
    fileprivate func anchoredAbove(gap: CGFloat) -> some View {
        fixedSize(horizontal: false, vertical: true).frame(height: 0, alignment: .bottom).offset(y: -gap)
    }
}
