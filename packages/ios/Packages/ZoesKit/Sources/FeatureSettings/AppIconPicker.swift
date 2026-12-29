import DesignSystem
import SwiftUI

enum AppIcon: String, CaseIterable {
    case peek = "Peek"
    case iris = "Iris"
    case cutout = "Cutout"

    var alternateName: String? { self == .peek ? nil : rawValue }
}

#if os(iOS)
    import UIKit

    @MainActor
    struct AppIconPicker: View {
        @Environment(\.scenePhase) private var phase
        @State private var current = UIApplication.shared.alternateIconName
        @State private var changing = false
        @State private var failed = false

        var body: some View {
            if UIApplication.shared.supportsAlternateIcons {
                VStack(alignment: .leading, spacing: 0) {
                    SectionHeader("App Icon")
                    HStack(spacing: Space.s) {
                        ForEach(AppIcon.allCases, id: \.self) { icon in
                            let selected = current == icon.alternateName
                            Button { choose(icon) } label: {
                                VStack(spacing: Space.s) {
                                    Image(decorative: "\(icon.rawValue)Preview")
                                        .resizable()
                                        .frame(width: 56, height: 56)
                                        .clipShape(RoundedRectangle(cornerRadius: 13, style: .continuous))
                                        .padding(4)
                                        .overlay {
                                            if selected {
                                                RoundedRectangle(cornerRadius: 17, style: .continuous)
                                                    .strokeBorder(Palette.accent.color, lineWidth: 2)
                                            }
                                        }
                                    Text(icon.rawValue).font(Typography.meta)
                                        .foregroundStyle(selected ? Palette.accent.color : Palette.text2.color)
                                }
                                .frame(maxWidth: .infinity)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(selected ? .isSelected : [])
                        }
                    }
                    .padding(.vertical, Space.m)
                    .cardBackground()
                    .disabled(changing)
                }
                .onChange(of: phase) {
                    if phase == .active { current = UIApplication.shared.alternateIconName }
                }
                .alert("Couldn’t change the app icon", isPresented: $failed) {
                    Button("OK", role: .cancel) {}
                }
            }
        }

        private func choose(_ icon: AppIcon) {
            guard !changing, icon.alternateName != current else { return }
            changing = true
            Haptics.tap()
            Task {
                do {
                    try await UIApplication.shared.setAlternateIconName(icon.alternateName)
                } catch {
                    failed = true
                }
                current = UIApplication.shared.alternateIconName
                changing = false
            }
        }
    }
#endif
