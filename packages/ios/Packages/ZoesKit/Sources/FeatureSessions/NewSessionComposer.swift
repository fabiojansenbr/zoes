import AttachUI
import ChatModel
import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

extension NewSessionView {
    var composer: some View {
        ComposerBox(
            plusLabel: "Attachments and access", plusEnabled: !starting, text: starting ? form.followUp : draft.prompt, maxRows: 8,
            headroom: headroom, expanded: $composerExpanded
        ) {
            AttachButtons { attachSource = $0 }
            Section { accessChoice }
        } attached: {
            if !images.list.isEmpty && !starting {
                AttachmentStrip(images: images.list, locked: false, detach: { images.detach($0) }, retry: { images.retry($0) })
                    .padding([.horizontal, .top], Space.m)
            }
        } editor: {
            let hint = starting ? Composer.placeholder : "Message \(AgentName.label(draft.provider.rawValue))"
            TextField(hint, text: starting ? $form.followUp : $form.draft.prompt, prompt: Text(hint).foregroundStyle(Palette.text3.color), axis: .vertical)
                // Not `textStyle`: a field's line limit leaves its line spacing out, and cuts the first line off.
                .font(Typography.body)
                .foregroundStyle(Palette.text.color)
                .textFieldStyle(.plain)
                .focused($focused)
                #if os(iOS)
                    .pastesImages(attach)
                #endif
        } sizer: { text in
            Text(text).font(Typography.body)
        } trailing: {
            startButton
        }
        .attachPickers($attachSource, attach: attach, unreadable: { images.unreadable() })
        .confirmsFullAccess($confirmingFull, who: AgentName.label(draft.provider.rawValue)) {
            form.accessPicked = true
            pick { $0.access = .full }
        }
    }

    private var startButton: some View {
        Button(action: startTapped) {
            Image(systemName: "arrow.up")
                .font(.system(size: 15, weight: .bold))
                .foregroundStyle((startBlocked ? Palette.text3 : Palette.textInverse).color)
                .frame(width: 32, height: 32)
                .background((startBlocked ? Palette.fill : Palette.text).color, in: Circle())
                .hitTarget()
        }
        .buttonStyle(.pressable)
        .disabled(startBlocked)
        .accessibilityLabel("Start")
        .confirmsFullAccess($confirmingStart, who: AgentName.label(draft.provider.rawValue), action: "Start with Full") { start() }
    }

    // MARK: Setup

    var setup: some View {
        VStack(spacing: Space.m) {
            card {
                machineRow
                line
                projectRow
                if project != nil {
                    line
                    placeRow
                    if draft.place == .newWorktree {
                        line
                        branchRow
                    }
                }
            }
            card {
                agentRow
                if !models.isEmpty {
                    line
                    modelRow
                }
                if !efforts.isEmpty {
                    line
                    effortRow
                }
                if draft.chat {
                    ForEach(pickedModel?.settings ?? []) { setting in
                        line
                        settingRow(setting)
                    }
                }
            }
        }
    }

    private func card<Rows: View>(@ViewBuilder _ rows: () -> Rows) -> some View {
        VStack(spacing: 0, content: rows)
            .opensMenu()
            .glass(in: RoundedRectangle(cornerRadius: 22, style: .continuous))
    }

    private var line: some View { Palette.line.color.frame(height: Border.width).padding(.leading, Space.l) }

    @ViewBuilder
    private var machineRow: some View {
        if hosts.count > 1 {
            Menu {
                ForEach(hosts) { other in
                    MenuChoice(other.name, detail: other.reachability(at: .now).label, icon: Icon.laptop.image(size: 17), picked: other.id == host.id) { pick(host: other) }
                }
            } label: { machineLabel }
        } else {
            machineLabel
        }
    }

    private var machineLabel: some View {
        SetupRow("Machine", value: host.name, mark: hosts.count > 1 ? .picks : nil) { Icon.laptop.image(size: 17).font(.system(size: 14)) }
    }

    @ViewBuilder
    private var projectRow: some View {
        let own = workspace.ownProjects
        if own.count > 1 || (project == nil && !own.isEmpty) {
            Menu {
                ForEach(own, id: \.path) { other in
                    MenuChoice(other.name, detail: FileText.home(other.path), icon: MenuTile.project(face(other.name), scheme), picked: other.path == draft.project) {
                        pick { $0.pick(project: other.path) }
                    }
                }
            } label: { projectLabel(mark: .picks) }
        } else {
            projectLabel(mark: nil)
        }
    }

    private func projectLabel(mark: SetupMark?) -> some View {
        SetupRow("Project", value: project?.name ?? "No project", mark: mark) {
            if let project { ProjectIcon(face(project.name), size: 20) }
        }
    }

    @ViewBuilder
    private var placeRow: some View {
        let options = (existing.map { [$0] } ?? []) + places
        if let picked = options.first(where: { $0.place == draft.place }) ?? options.first {
            if options.count > 1 {
                Menu {
                    ForEach(options) { option in
                        MenuChoice(option.label, detail: option.hint, icon: option.symbol.image(size: 17), picked: option.place == picked.place) {
                            pick { $0.place = option.place }
                        }
                    }
                } label: { placeLabel(picked, mark: .picks) }
            } else {
                placeLabel(picked, mark: nil)
            }
        }
    }

    private func placeLabel(_ option: Places.Option, mark: SetupMark?) -> some View {
        SetupRow("Run in", value: option.label, mark: mark) { option.symbol.image(size: 15) }
    }

    private var branchRow: some View {
        Button {
            worktreeDraft = draft
            worktreeOptions = true
        } label: {
            SetupRow("From", value: branchLabel, mark: .opens) { branchIcon.image(size: 15).font(.system(size: 13)) }
        }
    }

    private var chat: Binding<Bool> {
        Binding(get: { draft.chat }, set: { chat in pick { $0.chat = chat } })
    }

    private var agentRow: some View {
        let available = providers?.providers.filter(\.available).map(\.id) ?? []
        let named = accounts.map { AgentPicker.Account(id: $0.id, name: SessionText.account($0)) }
        return Menu {
            AgentPicker(
                agents: available, provider: draft.provider.rawValue, supportsPlan: info?.plan == true, plan: $form.draft.plan, chat: chat,
                accounts: named.isEmpty ? [] : [.init(id: nil, name: "Default Account")] + named, account: draft.account,
                pick: { id in pick { $0.pick(provider: ProviderId(rawValue: id)) } }, pickAccount: { draft.account = $0 })
        } label: {
            SetupRow("Agent", value: AgentPicker.name(draft.provider.rawValue)) { AgentTile(draft.provider.rawValue, size: 20) }
        }
    }

    private var models: [ModelEffortPicker.Model] { ModelPicks.models(draft.provider, listed: workspace.models[draft.provider.rawValue] ?? []) }

    private var modelRow: some View {
        Menu {
            ModelChoices(models, picked: draft.model ?? "") { model in
                pick {
                    $0.model = model.isEmpty ? nil : model
                    $0.keepSupported(info, listed: workspace.models[$0.provider.rawValue])
                }
            }
        } label: {
            SetupRow("Model", value: draft.model.map { id in models.first { $0.id == id }?.name ?? modelName(id) } ?? "Default") { EmptyView() }
        }
    }

    private var pickedModel: AgentModel? { workspace.models[draft.provider.rawValue]?.first { $0.value == draft.model } }

    private var efforts: [String] { ModelPill.efforts(pickedModel, info) }

    private func settingRow(_ setting: ModelSetting) -> some View {
        let picked = setting.picked(in: draft.options)
        return Menu {
            ForEach(setting.choices, id: \.value) { choice in
                MenuChoice(choice.name, picked: choice == picked) { pick { $0.options[setting.id] = choice.value } }
            }
        } label: {
            SetupRow(setting.name, value: picked?.name ?? "Default") { EmptyView() }
        }
    }

    private var effortRow: some View {
        let efforts = efforts
        let level = ModelPicks.level(of: draft.effort, in: efforts)
        return Button {
            focused = false
            effortOpen.toggle()
        } label: {
            SetupRow(AgentName.effort(draft.provider.rawValue), value: (draft.effort ?? pickedModel?.defaultEffort).map(ModelPicks.levelName) ?? "Default") { EmptyView() }
        }
        .popover(isPresented: $effortOpen, arrowEdge: .top) {
            ModelEffortPicker(
                provider: draft.provider.rawValue, effortTitle: AgentName.effort(draft.provider.rawValue), levels: ModelPicks.levels(efforts), level: level,
                levelHint: ModelPicks.hint(level: level, efforts: efforts), models: [], model: nil,
                pickLevel: { level in pick { $0.effort = ModelPicks.effort(at: level, in: efforts) } }, pickModel: { _ in }
            )
            .frame(width: 310)
            .presentationCompactAdaptation(.popover)
        }
    }

    private var branchIcon: Icon {
        if case .pr = draft.source { .prOpen } else { .branch }
    }

    private var branchLabel: String {
        switch draft.source {
        case .new: return draft.base ?? Places.defaultBase(project: project, branches: branches) ?? "the default branch"
        case .branch(let b): return b.isEmpty ? "a branch you pick" : b
        case .pr(let typed): return typed.isEmpty ? "a pull request you pick" : "PR \(typed)"
        }
    }

    /// An agent that never asks before a tool has only Full, so nothing to pick.
    @ViewBuilder
    private var accessChoice: some View {
        let access = draft.access(neverAsks: neverAsks).rawValue
        let icon = AccessMenu.icon(access).image(size: 17)
        if neverAsks {
            Button {} label: {
                Text("Access · \(AccessPill.label(access))")
                icon
            }
            .disabled(true)
        } else {
            Submenu("Access", value: AccessPill.label(access), icon: icon) {
                AccessMenu(choices: AccessPill.choices(launching: true), picked: access, pick: pickAccess)
            }
        }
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

extension EnvironmentValues {
    /// The keyboard is up, and every choice should still show over it.
    @Entry var tightSetup = false
}

private enum SetupMark: String {
    case picks = "chevron.up.chevron.down"
    case opens = "chevron.right"
}

@MainActor
private struct SetupRow<Leading: View>: View {
    let title: String
    let value: String
    let mark: SetupMark?
    let leading: Leading
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.tightSetup) private var tight

    init(_ title: String, value: String, mark: SetupMark? = .picks, @ViewBuilder leading: () -> Leading) {
        self.title = title
        self.value = value
        self.mark = mark
        self.leading = leading()
    }

    var body: some View {
        let stacks = typeSize.isAccessibilitySize
        let layout = stacks ? AnyLayout(VStackLayout(alignment: .leading, spacing: Space.xs)) : AnyLayout(HStackLayout(spacing: Space.s))
        layout {
            Text(title).foregroundStyle(Palette.text2.color)
            if !stacks { Spacer(minLength: Space.m) }
            HStack(spacing: Space.s) {
                leading.accessibilityHidden(true)
                Text(value).fontWeight(.medium).foregroundStyle(Palette.text.color).lineLimit(stacks ? 2 : 1).truncationMode(.middle).multilineTextAlignment(.leading)
                if stacks { Spacer(minLength: 0) }
                if let mark { Image(systemName: mark.rawValue).font(.system(size: 11, weight: .semibold)).foregroundStyle(Palette.text3.color) }
            }
        }
        .font(Typography.callout)
        .padding(.horizontal, Space.l)
        .padding(.vertical, stacks ? Space.s : 0)
        .frame(minHeight: tight ? HitTarget.minimum : 48)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}
