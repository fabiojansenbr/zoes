import DesignSystem
import SwiftUI

@MainActor
struct MachineNameRow: View {
    let name: String
    let own: String
    let rename: (String) -> Void
    @State private var asking = false
    @State private var typed = ""

    var body: some View {
        Button {
            typed = name
            asking = true
        } label: {
            GroupRow("Name", leading: { EmptyView() }, trailing: {
                HStack(spacing: Space.s) {
                    Text(name).font(Typography.body).foregroundStyle(Palette.text2.color).multilineTextAlignment(.trailing)
                    Icon.edit.image(size: 15).foregroundStyle(Palette.text3.color).accessibilityHidden(true)
                }
            })
            .contentShape(Rectangle())
            .accessibilityElement(children: .combine)
            .accessibilityHint("Renames this machine")
        }
        .buttonStyle(.plain)
        .cardBackground()
        .alert("Rename machine", isPresented: $asking) {
            TextField(own, text: $typed)
            Button("Cancel", role: .cancel) {}
            Button("Rename") { rename(typed) }
        } message: {
            Text("Only this device shows this name. Leave it empty to use “\(own)”.")
        }
    }
}
