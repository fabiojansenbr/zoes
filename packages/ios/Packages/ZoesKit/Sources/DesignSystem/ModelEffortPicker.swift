import Domain
import SwiftUI

@MainActor
public struct PopoverCard<Content: View>: View {
    let width: CGFloat?
    let tail: CGFloat?
    let tailUp: Bool
    let content: Content

    public init(width: CGFloat? = 300, tail: CGFloat? = nil, tailUp: Bool = false, @ViewBuilder content: () -> Content) {
        self.width = width
        self.tail = tail
        self.tailUp = tailUp
        self.content = content()
    }

    public var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.popover, style: .continuous)
        content
            .scrollsPastPopoverRoom()
            .frame(width: width)
            .background(Palette.popover.color, in: shape)
            .clipShape(shape)
            .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
            .overlay(alignment: tailUp ? .topLeading : .bottomLeading) {
                if let tail {
                    Rectangle()
                        .fill(Palette.popover.color)
                        .overlay(alignment: .bottomTrailing) {
                            ZStack(alignment: .bottomTrailing) {
                                Rectangle().fill(Palette.line.color).frame(width: Border.width)
                                Rectangle().fill(Palette.line.color).frame(height: Border.width)
                            }
                        }
                        .frame(width: 12, height: 12)
                        .clipShape(UnevenRoundedRectangle(bottomTrailingRadius: 3))
                        .rotationEffect(.degrees(tailUp ? 225 : 45))
                        .offset(x: tail - 6, y: tailUp ? -6 : 6)
                }
            }
            .floatingShadow()
    }
}

extension EnvironmentValues {
    /// The most a popover may take up where it opens; past it, its content scrolls.
    @Entry public var popoverRoom: CGFloat?
}

extension View {
    public func scrollsPastPopoverRoom() -> some View { modifier(PopoverRoom()) }
}

private struct PopoverRoom: ViewModifier {
    @Environment(\.popoverRoom) private var room

    func body(content: Content) -> some View {
        if let room {
            ScrollView { content }.scrollIndicators(.never).scrollBounceBehavior(.basedOnSize).frame(maxHeight: max(room, 120))
        } else {
            content
        }
    }
}

@MainActor
public struct ModelEffortPicker: View {
    public struct Model: Hashable, Identifiable, Sendable {
        public let id: String
        public let name: String
        /// The submenu it goes in; nil for the first list.
        public let group: String?

        public init(id: String, name: String, group: String? = nil) {
            self.id = id
            self.name = name
            self.group = group
        }
    }

    let provider: String
    let effortTitle: String
    let levels: [String]
    let level: Int
    let unsetFirst: Bool
    let levelHint: String?
    let models: [Model]
    let model: String?
    let pickLevel: (Int) -> Void
    let pickModel: (String) -> Void

    /// `level` indexes `levels`; with `unsetFirst` the first level leaves the effort unset. `model` is a model id.
    public init(
        provider: String, effortTitle: String, levels: [String], level: Int, unsetFirst: Bool = true, levelHint: String? = nil, models: [Model],
        model: String?, pickLevel: @escaping (Int) -> Void, pickModel: @escaping (String) -> Void
    ) {
        self.provider = provider
        self.effortTitle = effortTitle
        self.levels = levels
        self.level = level
        self.unsetFirst = unsetFirst
        self.levelHint = levelHint
        self.models = models
        self.model = model
        self.pickLevel = pickLevel
        self.pickModel = pickModel
    }

    public var body: some View {
        VStack(spacing: 0) {
            if levels.isEmpty && models.isEmpty {
                HStack(spacing: 10) {
                    AgentTile(provider, size: 20)
                    Text("Set by \(AgentName.who(provider))").font(Typography.rowTitle).foregroundStyle(Palette.text.color)
                    Spacer(minLength: 0)
                    Image(systemName: "lock").font(.system(size: 13)).foregroundStyle(Palette.text3.color)
                }
                .padding(.horizontal, 14)
                .padding(.vertical, Space.s)
                .frame(minHeight: 52)
            }
            if !levels.isEmpty {
                VStack(alignment: .leading, spacing: 0) {
                    Text(effortTitle).font(Typography.groupHeader).fontWeight(.medium).foregroundStyle(Palette.text.color).padding(.horizontal, 2).padding(.bottom, 10)
                    EffortSlider(levels: levels, selection: level, unsetFirst: unsetFirst, hint: levelHint, pick: pickLevel)
                }
                .padding(Space.m)
            }
            if !levels.isEmpty && !models.isEmpty { Rectangle().fill(Palette.line.color).frame(height: Border.width) }
            if !models.isEmpty {
                VStack(alignment: .leading, spacing: 0) {
                    Text("Model").font(Typography.groupHeader).foregroundStyle(Palette.text2.color).padding(.horizontal, 2).padding(.bottom, 2)
                    ForEach(Array(models.enumerated()), id: \.element.id) { index, choice in
                        Button { pickModel(choice.id) } label: {
                            HStack(spacing: 10) {
                                AgentTile(provider, size: 20)
                                Text(choice.name).font(Typography.rowTitle).foregroundStyle(Palette.text.color)
                                if let group = choice.group { Text(group).font(Typography.meta).foregroundStyle(Palette.text2.color) }
                                Spacer(minLength: 0)
                                if choice.id == model { Image(systemName: "checkmark").font(.system(size: 14, weight: .semibold)).foregroundStyle(Palette.text.color) }
                            }
                            .padding(.horizontal, Space.xs)
                            .frame(minHeight: RowHeight.single)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .overlay(alignment: .top) {
                            if index > 0 { RowSeparator(inset: 34) }
                        }
                        .accessibilityAddTraits(choice.id == model ? .isSelected : [])
                    }
                }
                .padding([.horizontal, .top], Space.m)
                .padding(.bottom, 6)
            }
        }
    }
}
