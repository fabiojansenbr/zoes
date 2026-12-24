import CodeView
import DesignSystem
import SwiftUI

/// "1 of 6" between the buttons that step a file back and on; the count opens a menu of the files around this one.
@MainActor
struct FileStepper: View {
    let path: String?
    let paths: [String]
    /// Of every file, when only some of `paths` are loaded.
    let count: Int
    let previous: (() -> Void)?
    let next: (() -> Void)?
    let open: (String) -> Void

    var body: some View {
        let at = path.flatMap(paths.firstIndex)
        HStack(spacing: 0) {
            step("Previous file", "chevron.up", previous)
            Menu {
                ForEach(DiffFiles.near(at ?? 0, in: paths), id: \.self) { p in
                    let (name, dir) = GitText.split(p)
                    MenuChoice(name, detail: dir.isEmpty ? nil : dir, picked: p == path) { open(p) }
                }
            } label: {
                HStack(spacing: 5) {
                    if let at { Text("\(at + 1)").foregroundStyle(Palette.text.color) }
                    Text(at == nil ? "\(count) files" : "of \(count)").fontWeight(.regular).foregroundStyle(Palette.text3.color)
                }
                .font(TextStyle.callout.weight(.semibold).font.monospacedDigit())
                .lineLimit(1)
                .frame(maxHeight: .infinity)
                .contentShape(Rectangle())
            }
            .opensMenu()
            .accessibilityHint("Lists the files")
            step("Next file", "chevron.down", next)
        }
        .fixedSize(horizontal: true, vertical: false)
        .frame(height: BarButtonStyle.small)
        .glass(in: Capsule())
    }

    private func step(_ label: String, _ symbol: String, _ action: (() -> Void)?) -> some View {
        Button { action?() } label: {
            Image(systemName: symbol).font(.system(size: 15, weight: .semibold)).foregroundStyle(Palette.text2.color)
                .frame(width: 44)
                .frame(maxHeight: .infinity)
                .contentShape(Rectangle())
        }
        .buttonStyle(.pressable)
        .disabled(action == nil)
        .opacity(action == nil ? 0.35 : 1)
        .accessibilityLabel(label)
    }
}
