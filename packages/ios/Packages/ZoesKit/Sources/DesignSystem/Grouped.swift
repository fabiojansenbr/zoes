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
    public let select: @MainActor (String) -> Void
    public let pair: @MainActor () -> Void

    public init(othersWaiting: Bool, macs: [Mac], select: @escaping @MainActor (String) -> Void, pair: @escaping @MainActor () -> Void) {
        self.othersWaiting = othersWaiting
        self.macs = macs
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
    @Binding var text: String

    public init(_ prompt: String, text: Binding<String>) {
        self.prompt = prompt
        _text = text
    }

    public var body: some View {
        SearchBox {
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
    @ViewBuilder let content: Content

    public init(@ViewBuilder content: () -> Content) {
        self.content = content()
    }

    public var body: some View {
        HStack(spacing: 10) {
            Image(systemName: "magnifyingglass").font(.system(size: 14, weight: .medium)).foregroundStyle(Palette.text3.color)
            content
        }
        .padding(.leading, Space.m)
        .padding(.trailing, Space.xs)
        .frame(minHeight: 44)
        .cardBackground()
    }
}

/// A row that pushes `value`, without the disclosure chevron a `NavigationLink` row draws: the list's rows are
/// plainly places to go, and the chevron costs every title its width.
@MainActor
public struct PushRow<Content: View>: View {
    let value: Route
    let content: Content
    @Environment(\.showInDetail) private var showInDetail

    public init(value: Route, @ViewBuilder content: () -> Content) {
        self.value = value
        self.content = content()
    }

    public var body: some View {
        if let showInDetail {
            Button { showInDetail(value) } label: {
                content.frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        } else {
            link
        }
    }

    @ViewBuilder
    private var link: some View {
        #if os(iOS)
            if #available(iOS 26, *) {
                NavigationLink(value: value) { content }.navigationLinkIndicatorVisibility(.hidden)
            } else {
                // Before iOS 26 only a link hidden behind the row drops the chevron; VoiceOver reads it as a button.
                ZStack(alignment: .leading) {
                    NavigationLink(value: value) { EmptyView() }.opacity(0)
                    content
                }
                .accessibilityElement(children: .combine)
                .accessibilityAddTraits(.isButton)
            }
        #else
            NavigationLink(value: value) { content }
        #endif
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

/// A navigation bar's title with a quieter line under it.
@MainActor
public struct BarTitle: View {
    let title: String
    let detail: String?
    let mono: Bool
    let truncation: Text.TruncationMode

    public init(_ title: String, detail: String?, mono: Bool = true, truncation: Text.TruncationMode = .middle) {
        self.title = title
        self.detail = detail
        self.mono = mono
        self.truncation = truncation
    }

    public var body: some View {
        VStack(spacing: 2) {
            Text(title).font(TextStyle.rowTitle.weight(.semibold).font).foregroundStyle(Palette.text.color).lineLimit(1).truncationMode(.middle)
            if let detail {
                Text(detail).font(mono ? Typography.branch : Typography.meta).foregroundStyle(Palette.text2.color).lineLimit(1).truncationMode(truncation)
            }
        }
    }
}
