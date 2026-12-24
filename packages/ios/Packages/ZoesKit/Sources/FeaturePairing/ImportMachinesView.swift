import DesignSystem
import Stores
import SwiftUI
import Wire

/// After pairing with a Mac: the machines it's connected to, ticked to pair with them too.
@MainActor
public struct ImportMachinesView: View {
    enum Step: Hashable {
        case pick
        case adding
        case done
    }

    /// The list as it was when the screen opened: a machine leaves the Mac's own as soon as it's paired.
    let machines: [Machine]
    let close: @MainActor () -> Void
    @State private var adding: MachineImport
    @State private var picked: Set<String>
    @State private var help: String?
    @Environment(\.colorScheme) private var scheme

    public init(app: AppModel, host: HostModel, machines: [Machine], close: @escaping @MainActor () -> Void) {
        self.init(MachineImport(app: app, host: host, phoneName: PairingModel.deviceName), machines: machines, close: close)
    }

    init(_ adding: MachineImport, machines: [Machine], help: String? = nil, close: @escaping @MainActor () -> Void = {}) {
        self.machines = machines
        self.close = close
        _adding = State(initialValue: adding)
        _picked = State(initialValue: Set(machines.filter { MachineStatus($0).addable }.map(\.id)))
        _help = State(initialValue: help)
    }

    public var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(spacing: 0) {
                    hero
                    Text(title).font(.system(size: 26, weight: .semibold)).foregroundStyle(Palette.text.color)
                        .multilineTextAlignment(.center).padding(.top, 20)
                        .accessibilityAddTraits(.isHeader)
                    Text(detail).textStyle(.body).foregroundStyle(Palette.text2.color)
                        .multilineTextAlignment(.center).padding(.top, 6).padding(.horizontal, Space.l)
                    GroupCard(rows) { row($0) }.padding(.top, 28)
                    if let text = shownHelp {
                        Text(text).textStyle(.meta).foregroundStyle(Palette.text2.color).fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.horizontal, Space.xs).padding(.top, Space.m)
                            .transition(.opacity)
                    }
                }
                .padding(.horizontal, Space.l)
                .padding(.top, 20)
                .frame(maxWidth: 560)
                .frame(maxWidth: .infinity)
            }
            .fromScreenTop(110)
            .scrollBounceBehavior(.basedOnSize)
            buttons
        }
        .animation(.snappy, value: step)
        .animation(.snappy, value: help)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .ditherBackground(.onboarding(dark: scheme == .dark), height: 260)
        .screenBackground()
        .onChange(of: step) { _, step in
            if step == .done { Haptics.success() }
        }
    }

    private var step: Step {
        if adding.outcomes.values.contains(.adding) { return .adding }
        return adding.outcomes.values.contains(.added) ? .done : .pick
    }

    private var rows: [Machine] {
        step == .pick ? machines : machines.filter { adding.outcomes[$0.id] != nil }
    }

    private var added: Int { adding.outcomes.values.filter { $0 == .added }.count }

    private var title: String {
        switch step {
        case .pick: "\(adding.host.name) is paired"
        case .adding: rows.count == 1 ? "Adding \(rows[0].name)" : "Adding \(rows.count) machines"
        case .done: added == 1 ? "1 machine added" : "\(added) machines added"
        }
    }

    private var detail: String {
        switch step {
        case .pick:
            machines.count == 1
                ? "It’s connected to 1 more machine. Add it to start sessions there too."
                : "It’s connected to \(machines.count) more machines. Add them to start sessions there too."
        case .adding: "This takes a few seconds."
        case .done:
            added == 1
                ? "Pick it when you start a session. It works even when \(adding.host.name) is asleep."
                : "Pick one when you start a session. They work even when \(adding.host.name) is asleep."
        }
    }

    private var hero: some View {
        LaptopOutline(size: 48).foregroundStyle(Palette.text.color)
            .frame(width: 88, height: 88)
            .cardBackground(radius: 24)
            .overlay(alignment: .bottomTrailing) {
                if step != .adding { Seal(size: 28).offset(x: 8, y: 8).transition(.scale(scale: 0.9).combined(with: .opacity)) }
            }
            .accessibilityHidden(true)
    }

    @ViewBuilder
    private func row(_ machine: Machine) -> some View {
        let status = adding.status(of: machine)
        if step == .pick, status.addable {
            let on = picked.contains(machine.id)
            Button {
                Haptics.tap()
                picked.formSymmetricDifference([machine.id])
            } label: {
                line(machine, status) {
                    Image(systemName: on ? "checkmark.circle.fill" : "circle").font(.system(size: 22))
                        .foregroundStyle(on ? Palette.accent.color : Palette.text3.color)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityAddTraits(on ? .isSelected : [])
        } else {
            line(machine, status) {
                switch adding.outcomes[machine.id] {
                case .adding?: ProgressView().accessibilityLabel("Adding")
                case .added?: Image(systemName: "checkmark").font(.system(size: 15, weight: .semibold)).foregroundStyle(Palette.success.color)
                default: if status.help != nil { howButton(machine) }
                }
            }
        }
    }

    private func line(_ machine: Machine, _ status: MachineStatus, @ViewBuilder trailing: () -> some View) -> some View {
        GroupRow(machine.name, leading: { RowIcon(.server).accessibilityHidden(true) }, meta: {
            Text(status.text).font(Typography.meta).foregroundStyle(status.help == nil ? Palette.text2.color : Palette.amber.color)
        }, trailing: trailing)
    }

    private func howButton(_ machine: Machine) -> some View {
        Button("How") { help = help == machine.id ? nil : machine.id }
            .font(TextStyle.body.weight(.medium).font).foregroundStyle(Palette.accent.color)
            .frame(minWidth: 44, minHeight: 44)
            .accessibilityLabel("How to add \(machine.name)")
    }

    /// A machine that couldn't be reached is ticked for another try, so its row has no How and the note shows by itself.
    private var shownHelp: String? {
        if let machine = machines.first(where: { $0.id == help }) { return adding.status(of: machine).help }
        return step == .pick ? machines.first { adding.outcomes[$0.id] == .unreachable }.flatMap { adding.status(of: $0).help } : nil
    }

    private var buttons: some View {
        VStack(spacing: Space.s) {
            switch step {
            case .pick:
                let chosen = machines.filter { picked.contains($0.id) && adding.status(of: $0).addable }
                Button(chosen.isEmpty ? "Add machines" : chosen.count == 1 ? "Add 1 machine" : "Add \(chosen.count) machines") {
                    Haptics.tap()
                    help = nil
                    Task { await adding.add(chosen) }
                }
                .buttonStyle(.action(.primary, fullWidth: true))
                .disabled(chosen.isEmpty)
                Button(action: close) {
                    Text("Not now").textStyle(.body).foregroundStyle(Palette.text2.color).frame(maxWidth: .infinity, minHeight: 44).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            case .adding: EmptyView()
            case .done: Button("Done", action: close).buttonStyle(.action(.primary, fullWidth: true))
            }
        }
        .padding(.horizontal, Space.l)
        .frame(maxWidth: 560)
        .fromScreenBottom(44)
    }
}
