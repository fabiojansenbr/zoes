import DesignSystem
import SwiftUI

/// Data, so the app's system menu and the gallery's drawing of it list the same rows.
struct Choice: Identifiable {
    let title: String
    var detail: String?
    var icon: Icon?
    var checked = false
    var destructive = false
    let action: @MainActor () -> Void

    var id: String { title }

    var item: MenuItem {
        MenuItem(title, icon: icon, checked: checked, destructive: destructive, action: action)
    }
}

@MainActor
struct ChoiceButtons: View {
    let choices: [Choice]

    init(_ choices: [Choice]) {
        self.choices = choices
    }

    var body: some View {
        ForEach(choices) { choice in
            if choice.checked {
                MenuChoice(choice.title, icon: choice.icon?.image(size: 17), picked: true, pick: choice.action)
            } else {
                Button(role: choice.destructive ? .destructive : nil, action: choice.action) {
                    if let icon = choice.icon {
                        Label { Text(choice.title) } icon: { icon.image(size: 17) }
                        if let detail = choice.detail { Text(detail) }
                    } else {
                        Text(choice.title)
                    }
                }
            }
        }
    }
}
