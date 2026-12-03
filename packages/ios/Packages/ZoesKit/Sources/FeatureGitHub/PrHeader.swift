import DesignSystem
import Domain
import Stores
import SwiftUI
import Wire

/// The PR's title and who opened it, its properties as rows, and its description.
@MainActor
struct PrHeader: View {
    let pr: PullRequest
    /// The tree's own branch; `pr.head` is only a commit.
    let branch: String?
    let target: ChatTarget
    let now: Int
    /// Takes a draft out of draft; nil when it isn't one or the Mac can't be asked.
    let markReady: (() -> Void)?
    @State private var checksOpen: Bool
    let descriptionOpen: Bool

    init(pr: PullRequest, branch: String?, target: ChatTarget, now: Int, markReady: (() -> Void)?, checksOpen: Bool = false, descriptionOpen: Bool = false) {
        self.pr = pr
        self.branch = branch
        self.target = target
        self.now = now
        self.markReady = markReady
        _checksOpen = State(initialValue: checksOpen)
        self.descriptionOpen = descriptionOpen
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(pr.title).textStyle(.title).foregroundStyle(Palette.text.color)
            byline.padding(.top, 10)
            properties.padding(.top, 14)
            if let body = pr.body?.trimmingCharacters(in: .whitespacesAndNewlines), !body.isEmpty {
                PrDescription(body, url: pr.url, head: pr.head, open: descriptionOpen).padding(.top, 14).padding(.horizontal, 2)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var byline: some View {
        HStack(spacing: Space.s) {
            if let author = pr.author {
                CommentAvatar(author: author, size: 22)
                Text(author).foregroundStyle(Palette.text.color).lineLimit(1)
                divider
            }
            Text(PullRequestText.reference(url: pr.url, number: pr.number)).lineLimit(1)
            if let opened = PullRequestText.opened(at: pr.createdAt, now: now) {
                divider
                Text(opened).lineLimit(1)
            }
        }
        .font(.system(size: 13.5))
        .foregroundStyle(Palette.text2.color)
    }

    private var divider: some View {
        Rectangle().fill(Palette.line2.color).frame(width: Border.width, height: 14)
    }

    private var properties: some View {
        VStack(alignment: .leading, spacing: 0) {
            status
            checks
            if checksOpen, PullRequestText.checksSummary(pr.checks, runs: pr.runs.count) != nil {
                ChecksList(pr: pr).padding(.vertical, Space.xs)
            }
            branchRow
            reviewers
            labels
            thread
            issues
        }
    }

    private var status: some View {
        let glyph = PullRequestText.glyph(state: pr.state, draft: pr.draft)
        let value = HStack(spacing: 7) {
            glyph.icon.image(size: 15).foregroundStyle(glyph.tone.text.color)
            Text(PullRequestText.statusLabel(state: pr.state, draft: pr.draft))
        }
        return PrPropertyRow(icon: Icon.prOpen.image(size: 15), label: "Status") {
            if let markReady {
                Menu {
                    Button("Ready for review") {
                        Haptics.tap()
                        markReady()
                    }
                } label: {
                    HStack(spacing: 7) {
                        value
                        Icon.chevronDown.image(size: 12).foregroundStyle(Palette.text3.color)
                    }
                }
                .menuIndicator(.hidden)
                .tint(Palette.text.color)
            } else {
                value
            }
        }
    }

    @ViewBuilder
    private var checks: some View {
        PrPropertyRow(icon: Image(systemName: "checkmark.circle"), label: "Checks") {
            if let summary = PullRequestText.checksSummary(pr.checks, runs: pr.runs.count) {
                Button {
                    Haptics.tap()
                    withAnimation(.snappy(duration: 0.2)) { checksOpen.toggle() }
                } label: {
                    HStack(spacing: 7) {
                        checksMark
                        Text(summary)
                        Spacer(minLength: 0)
                        (checksOpen ? Icon.chevronDown : Icon.chevronRight).image(size: 13).foregroundStyle(Palette.text3.color)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityValue(checksOpen ? "Expanded" : "Collapsed")
            } else {
                Text("No checks").foregroundStyle(Palette.text2.color)
            }
        }
    }

    @ViewBuilder
    private var checksMark: some View {
        if pr.checks.failed > 0 {
            StatusGlyph(.status(.failed), size: 12)
        } else if pr.checks.pending > 0 {
            StatusGlyph(.status(.working), size: 12)
        } else {
            Seal(size: 14)
        }
    }

    private var branchRow: some View {
        PrPropertyRow(icon: Icon.branch.image(size: 15), label: "Branch") {
            if let branch {
                Text(branch).font(.system(size: 13, weight: .medium, design: .monospaced)).lineLimit(1).truncationMode(.middle)
                Icon.chevronRight.image(size: 11).foregroundStyle(Palette.text3.color)
            }
            Text(PullRequestText.baseBranch(pr.base)).font(.system(size: 13, weight: .medium, design: .monospaced)).lineLimit(1).layoutPriority(1)
            if pr.additions != nil || pr.deletions != nil {
                HStack(spacing: Space.xs) {
                    Text("+\(pr.additions ?? 0)").foregroundStyle(Palette.green.color)
                    Text("\u{2212}\(pr.deletions ?? 0)").foregroundStyle(Palette.red.color)
                }
                .font(Typography.diffStat)
                .lineLimit(1)
                .fixedSize()
            }
        }
    }

    @ViewBuilder
    private var reviewers: some View {
        let logins = PullRequestText.reviewers(pr)
        if !logins.isEmpty {
            PrPropertyRow(icon: Image(systemName: "person"), label: "Reviewers") {
                ForEach(logins.prefix(2), id: \.self) { login in
                    CommentAvatar(author: login, size: 22)
                    Text(login).lineLimit(1)
                }
                if logins.count > 2 { Text("+\(logins.count - 2)").foregroundStyle(Palette.text2.color) }
            }
        }
    }

    @ViewBuilder
    private var labels: some View {
        if let labels = pr.labels, !labels.isEmpty {
            PrPropertyRow(icon: Icon.tag.image(size: 15), label: "Labels") {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: Space.s) { ForEach(labels, id: \.self) { PrPill(text: $0, tone: .quiet) } }
                }
            }
        }
    }

    @ViewBuilder
    private var thread: some View {
        if case .one(let session) = target {
            PrPropertyRow(icon: Image(systemName: "text.bubble"), label: "Thread") {
                if let provider = target.provider { AgentTile(provider, size: 16) }
                Text(session.title).lineLimit(1)
            }
        }
    }

    @ViewBuilder
    private var issues: some View {
        ForEach(Array((pr.closingIssues ?? []).prefix(3).enumerated()), id: \.offset) { index, issue in
            PrPropertyRow(icon: index == 0 ? Image(systemName: "circle") : nil, label: index == 0 ? "Issue" : "") {
                Text("#\(issue.number)").font(Typography.diffStat).foregroundStyle(Palette.text2.color)
                if let title = issue.title { Text(title).lineLimit(1) }
            }
        }
    }
}
