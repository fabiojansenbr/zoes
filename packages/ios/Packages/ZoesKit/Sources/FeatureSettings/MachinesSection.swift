import DesignSystem
import Stores
import SwiftUI
import Wire

@MainActor
struct MachinesSection: View {
    let app: AppModel
    let host: HostModel
    @State private var adding: MachineImport
    @State private var help: String?

    init(app: AppModel, host: HostModel) {
        self.app = app
        self.host = host
        _adding = State(initialValue: MachineImport(app: app, host: host, phoneName: CloudSignIn.deviceName))
    }

    var body: some View {
        let machines = app.unpaired(on: host)
        if !machines.isEmpty {
            VStack(alignment: .leading, spacing: 0) {
                SectionHeader("Also on \(host.name)")
                GroupCard(machines) { row($0) }
                if let text = machines.first(where: { $0.id == help }).flatMap({ adding.status(of: $0).help }) {
                    Text(text).textStyle(.meta).foregroundStyle(Palette.text2.color).fixedSize(horizontal: false, vertical: true)
                        .padding(.horizontal, Space.xs).padding(.top, Space.s)
                        .transition(.opacity)
                }
            }
            .animation(.snappy, value: help)
            .animation(.snappy, value: machines)
        }
    }

    private func row(_ machine: Machine) -> some View {
        let status = adding.status(of: machine)
        return GroupRow(machine.name, leading: { RowIcon(.server).accessibilityHidden(true) }, meta: {
            Text(status.text).font(Typography.meta).foregroundStyle(status.help == nil ? Palette.text2.color : Palette.amber.color)
        }, trailing: {
            HStack(spacing: Space.xs) {
                if status.help != nil { link("How", "How to add \(machine.name)") { help = help == machine.id ? nil : machine.id } }
                if status.addable {
                    link("Add", "Add \(machine.name)") {
                        Haptics.tap()
                        Task { await adding.add([machine]) }
                    }
                }
                if adding.outcomes[machine.id] == .adding { ProgressView() }
            }
        })
    }

    private func link(_ title: String, _ label: String, action: @escaping () -> Void) -> some View {
        Button(title, action: action)
            .font(TextStyle.body.weight(.medium).font).foregroundStyle(Palette.accent.color)
            .frame(minWidth: 44, minHeight: 44)
            .accessibilityLabel(label)
    }
}
