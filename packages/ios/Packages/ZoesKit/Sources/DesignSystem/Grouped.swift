import Domain
import SwiftUI

/// The app's screen background and grouped rows, in light and dark.
extension View {
    public func screenBackground() -> some View {
        background(Palette.bg.color.ignoresSafeArea())
    }
}

public struct MacSwitch {
    public struct Mac: Identifiable, Sendable {
        public let id: String
        public let name: String
        public let detail: String
        public let tone: LinkTone
        public let current: Bool

        public init(id: String, name: String, detail: String, tone: LinkTone, current: Bool) {
            self.id = id
            self.name = name
            self.detail = detail
            self.tone = tone
            self.current = current
        }
    }

    public let othersWaiting: Bool
    public let macs: [Mac]
    public let allMachines: Bool
    public let selectAll: @MainActor () -> Void
    public let select: @MainActor (String) -> Void
    public let pair: @MainActor () -> Void

    public init(othersWaiting: Bool, macs: [Mac], allMachines: Bool, selectAll: @escaping @MainActor () -> Void,
                select: @escaping @MainActor (String) -> Void, pair: @escaping @MainActor () -> Void) {
        self.othersWaiting = othersWaiting
        self.macs = macs
        self.allMachines = allMachines
        self.selectAll = selectAll
        self.select = select
        self.pair = pair
    }
}

extension EnvironmentValues {
    @Entry public var macSwitch: MacSwitch? = nil
}

/// A search or filter box under a screen's title.
@MainActor
public struct SearchField: View {
    let prompt: String
    let floating: Bool
    @Binding var text: String

    public init(_ prompt: String, text: Binding<String>, floating: Bool = false) {
        self.prompt = prompt
        self.floating = floating
        _text = text
    }

    public var body: some View {
        SearchBox(floating: floating) {
            TextField(prompt, text: $text)
                .textFieldStyle(.plain)
                .font(Typography.body)
                .autocorrectionDisabled()
            if !text.isEmpty {
                Button { text = "" } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(Palette.text3.color).hitTarget() }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Clear")
            }
        }
    }
}

/// The box a search field sits in, for one that opens elsewhere too.
@MainActor
public struct SearchBox<Content: View>: View {
    let floating: Bool
    @ViewBuilder let content: Content

    /// `floating` draws it as glass, for one that sits over a list.
    public init(floating: Bool = false, @ViewBuilder content: () -> Content) {
        self.floating = floating
        self.content = content()
    }

    public var body: some View {
        HStack(spacing: 10) {
            Image(systemName: "magnifyingglass").font(.system(size: 14, weight: .medium)).foregroundStyle(Palette.text3.color)
            content
        }
        .padding(.leading, floating ? Space.l : Space.m)
        .padding(.trailing, Space.xs)
        .frame(minHeight: floating ? 50 : 44)
        .modifier(SearchFace(floating: floating))
    }
}

private struct SearchFace: ViewModifier {
    let floating: Bool

    func body(content: Content) -> some View {
        if floating {
            content.glass(in: Capsule()).floatingShadow()
        } else {
            content.cardBackground()
        }
    }
}

/// Opens a route in another column. Equal while its owner is, so a redraw that makes a new closure doesn't invalidate every row reading it.
public struct ShowInDetail: Equatable {
    let owner: ObjectIdentifier
    let open: @MainActor (Route) -> Void

    public init(owner: AnyObject, open: @escaping @MainActor (Route) -> Void) {
        self.owner = ObjectIdentifier(owner)
        self.open = open
    }

    @MainActor public func callAsFunction(_ route: Route) {
        open(route)
    }

    public static func == (a: Self, b: Self) -> Bool {
        a.owner == b.owner
    }
}

extension EnvironmentValues {
    /// Set on a split view column whose rows open in another column: a `NavigationLink` only finds destinations in its own.
    @Entry public var showInDetail: ShowInDetail?
}

/// Leaves the bar's middle empty over a screen that leads with its own large title; `navigationTitle` still names it for
/// the back button.
@MainActor
public struct NoBarTitle: ToolbarContent {
    public init() {}

    public var body: some ToolbarContent {
        ToolbarItem(placement: .principal) { Color.clear.frame(width: 1, height: 1) }
    }
}
