import ChatModel
import DesignSystem
import Domain
import SwiftUI
import Wire

/// The `/` menu of skills and commands, the `@` file picker or the `@mcp/` server picker, opening over the composer: about
/// eight rows showing, the rest a scroll away.
@MainActor
struct SuggestList: View {
    let rows: SuggestRows
    let selected: Int
    let provider: String
    let signsIn: (String) -> Bool
    let acting: (String) -> ClientMessage.AgentMcp.Action?
    let pick: (Int) -> Void
    /// The room over the composer it may take, no more than `maxHeight`.
    var height = SuggestList.maxHeight

    static let rowHeight: CGFloat = 44
    static let slashRowHeight: CGFloat = 54
    static let headerHeight: CGFloat = 27
    /// Of the files and servers, which hold one header; the commands, two, and taller rows.
    static let listMaxHeight = rowHeight * CGFloat(Suggest.shown) + headerHeight + 8
    static let maxHeight: CGFloat = 470

    private var cap: CGFloat {
        if case .commands = rows { Self.maxHeight } else { Self.listMaxHeight }
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.popover, style: .continuous)
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if let title { header(title) }
                    switch rows {
                    case .commands(_, let query, let list):
                        group("Skills", list, query, counted: true) { $0.skill }
                        group("Commands", list, query, counted: false) { !$0.skill }
                    case .files(_, let query, let paths):
                        ForEach(Array(paths.enumerated()), id: \.offset) { i, path in
                            row(i) { file(path, query) }
                        }
                    case .servers(_, _, nil, _):
                        note("Checking MCP servers…", Palette.text3)
                    case .servers(_, _, .failure(let e)?, _):
                        note(e.message, Palette.red)
                    case .servers(_, let query, .success(let all)?, _) where all.isEmpty:
                        note(query.isEmpty ? "No MCP servers found" : "No matching MCP servers", Palette.text3)
                    case .servers(_, _, .success(let all)?, let pickable):
                        ForEach(Array(all.enumerated()), id: \.offset) { i, s in server(i, s, pickable: i < pickable) }
                    }
                }
                .padding(.bottom, 4)
            }
            // The selected row stays in view: an exact command can be selected below the rows showing, and arrows step past them.
            .onAppear { if selected > 0 { proxy.scrollTo(selected) } }
            .onChange(of: selected) { _, row in proxy.scrollTo(row) }
        }
        .frame(maxHeight: min(height, cap))
        .fixedSize(horizontal: false, vertical: true)
        .background(Palette.surface.color, in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(Palette.line.color, lineWidth: Border.width))
        .shadow(color: .black.opacity(0.15), radius: 20, y: 18)
    }

    /// The one title over a list; the commands have a title for each group.
    private var title: String? {
        switch rows {
        case .commands: nil
        case .files: "Files"
        case .servers: "MCP servers"
        }
    }

    private func header(_ title: String, count: Int? = nil) -> some View {
        HStack(spacing: 6) {
            Text(title).font(.system(size: 11, weight: .semibold)).tracking(0.66).textCase(.uppercase)
            if let count { Text("\(count)").font(.system(size: 11, weight: .medium)) }
        }
        .foregroundStyle(Palette.text3.color)
        .padding(EdgeInsets(top: 10, leading: 14, bottom: 6, trailing: 14))
        .frame(height: Self.headerHeight, alignment: .bottom)
    }

    /// The rows of `list` in `group`, under their header; a group with none shows nothing. A row's index is its place in `list`,
    /// which the keyboard and a pick go by.
    @ViewBuilder
    private func group(_ title: String, _ list: [Slash], _ query: String, counted: Bool, _ member: (Slash) -> Bool) -> some View {
        let members = list.indices.filter { member(list[$0]) }
        if !members.isEmpty {
            header(title, count: counted ? members.count : nil)
            ForEach(members, id: \.self) { i in slash(i, list[i], query) }
        }
    }

    private func slash(_ i: Int, _ c: Slash, _ query: String) -> some View {
        let (before, hit, after) = matched(c.name, query)
        return row(i, height: Self.slashRowHeight) {
            let on = i == selected
            Group {
                if c.skill { Image(systemName: "bolt").font(.system(size: 14)) } else { SlashGlyph() }
            }
            .foregroundStyle(Palette.text2.color)
            .frame(width: 30, height: 30)
            .background((on ? Palette.surface : Palette.fill).color, in: RoundedRectangle(cornerRadius: 9, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 9, style: .continuous).strokeBorder(Palette.line.color, lineWidth: Border.width))
            VStack(alignment: .leading, spacing: 3) {
                Text("/\(before)\(Text(hit).fontWeight(.bold))\(after)").font(.system(size: 14, weight: .medium, design: .monospaced))
                    .foregroundStyle(Palette.text.color)
                Text(c.description).font(.system(size: 12.5)).foregroundStyle(Palette.text2.color)
            }
            .lineLimit(1)
            Spacer(minLength: 0)
        }
        .accessibilityLabel("/\(c.name)")
        .accessibilityHint(c.description)
    }

    private func row<Content: View>(_ i: Int, enabled: Bool = true, height: CGFloat = SuggestList.rowHeight, @ViewBuilder _ content: () -> Content) -> some View {
        Button {
            Haptics.tap()
            pick(i)
        } label: {
            HStack(spacing: height == Self.slashRowHeight ? 11 : 10) { content() }
                .padding(.horizontal, 14)
                .frame(maxWidth: .infinity, minHeight: height, alignment: .leading)
                .background(i == selected && enabled ? Palette.fill.color : .clear)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .id(i)
    }

    private func file(_ path: String, _ query: String) -> some View {
        let slash = path.lastIndex(of: "/")
        let name = slash.map { String(path[path.index(after: $0)...]) } ?? path
        let folder = slash.map { String(path[...$0]) } ?? ""
        let typed = query.split(separator: "/").last.map(String.init) ?? ""
        let bold = !typed.isEmpty && name.hasPrefix(typed) ? typed.count : 0
        return Group {
            FileTypeIcon(path, size: 20)
            VStack(alignment: .leading, spacing: 2) {
                Text("\(Text(name.prefix(bold)).fontWeight(.bold))\(Text(name.dropFirst(bold)))").font(.system(size: 14, weight: .medium))
                    .foregroundStyle(Palette.text.color)
                if !folder.isEmpty {
                    Text(folder).font(.system(size: 11, design: .monospaced)).foregroundStyle(Palette.text3.color).truncationMode(.head)
                }
            }
            .lineLimit(1)
        }
    }

    private func server(_ i: Int, _ s: McpServer, pickable: Bool) -> some View {
        let (label, tone) = Mcp.label(provider, s, signingIn: signsIn(s.name), acting: acting(s.name))
        let place = [AgentName.who(provider), s.scope ?? ""] + (Mcp.action(provider, s) != nil ? [Mcp.status(s, signingIn: signsIn(s.name))] : [])
        return row(i, enabled: pickable) {
            BrandMark(provider, size: 14)
            VStack(alignment: .leading, spacing: 1) {
                Text(s.name).font(.system(size: 14)).lineLimit(1)
                Text(place.filter { !$0.isEmpty }.joined(separator: " · ")).font(.system(size: 11)).foregroundStyle(Palette.text3.color).lineLimit(1)
            }
            .foregroundStyle((pickable ? Palette.text : Palette.text3).color)
            Spacer(minLength: 4)
            Text(label).font(.system(size: 11)).foregroundStyle(color(tone).color)
        }
    }

    private func color(_ tone: Mcp.Tone) -> Token {
        switch tone {
        case .muted: Palette.text3
        case .dim: Palette.text3
        case .waiting: Palette.amber
        case .link: Palette.accent
        }
    }

    private func note(_ text: String, _ color: Token) -> some View {
        Text(text).font(ChatFont.caption).foregroundStyle(color.color).padding(.horizontal, 14).frame(minHeight: Self.rowHeight)
    }
}

/// A slash in a rounded square, the icon of a command.
private struct SlashGlyph: View {
    var body: some View {
        RoundedRectangle(cornerRadius: 4.5, style: .continuous).strokeBorder(lineWidth: 1.4)
            .frame(width: 16, height: 16)
            .overlay { Capsule().frame(width: 1.4, height: 8).rotationEffect(.degrees(22)) }
    }
}
