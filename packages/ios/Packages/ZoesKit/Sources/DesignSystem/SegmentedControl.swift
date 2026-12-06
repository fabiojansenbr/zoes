import SwiftUI

public struct Segment: Identifiable, Hashable, Sendable {
    public let id: String
    public let title: String
    public let hint: String?
    public let mono: Bool

    public init(_ id: String, title: String, hint: String? = nil, mono: Bool = false) {
        self.id = id
        self.title = title
        self.hint = hint
        self.mono = mono
    }
}

@MainActor
public struct SegmentedControl: View {
    let segments: [Segment]
    let selected: String
    let select: (String) -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public init(_ segments: [Segment], selected: String, select: @escaping (String) -> Void) {
        self.segments = segments
        self.selected = selected
        self.select = select
    }

    public var body: some View {
        let tall = segments.contains { $0.hint != nil }
        HStack(spacing: 2) {
            ForEach(segments) { segment in
                let on = segment.id == selected
                Button { select(segment.id) } label: {
                    VStack(spacing: 2) {
                        Text(segment.title)
                            .font(segment.mono ? .system(size: 13, weight: .semibold, design: .monospaced) : .system(size: 14, weight: tall ? .semibold : .medium))
                            .lineLimit(1)
                        if let hint = segment.hint { Text(hint).font(.system(size: 12)).foregroundStyle(Palette.text3.color).lineLimit(1) }
                    }
                    .foregroundStyle((on ? Palette.text : Palette.text2).color)
                    .padding(.horizontal, 6)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background {
                        if on {
                            RoundedRectangle(cornerRadius: tall ? 10 : 8, style: .continuous)
                                .fill(Palette.segmentOn.color)
                                .overlay(RoundedRectangle(cornerRadius: tall ? 10 : 8, style: .continuous).strokeBorder(Palette.line.color, lineWidth: Border.width))
                                .shadow(color: .black.opacity(0.05), radius: 1, y: 1)
                        }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .padding(2)
        .frame(height: tall ? 52 : 36)
        .background(Palette.fill.color, in: RoundedRectangle(cornerRadius: tall ? 12 : 10, style: .continuous))
        .animation(reduceMotion ? nil : .snappy(duration: 0.2), value: selected)
    }
}
