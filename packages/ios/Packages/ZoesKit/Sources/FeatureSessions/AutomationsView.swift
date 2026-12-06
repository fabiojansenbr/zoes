import DesignSystem
import Domain
import Foundation
import Stores
import SwiftUI
import Wire

/// The Mac's automations: each one's schedule, whether it is on, and its last run. pocketd sends them only to its owner.
@MainActor
struct AutomationsView: View {
    let host: HostModel
    let mac: String
    var revealing: String?
    @State private var failure: String?

    var body: some View {
        let all = host.workspace.automations
        let automations = all?.automations ?? []
        VStack(spacing: 0) {
            TopBar()
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    LargeTitle("Automations").padding(.top, 6).padding(.bottom, Space.l)
                    if automations.isEmpty {
                        EmptyState("No automations", figure: { Mascot(.waiting, size: 112) }, detail: "Make one on your machine.")
                            .padding(.top, 96).padding(.horizontal, 24)
                    } else {
                        GroupCard(automations, separatorInset: Space.m) { automation in
                            row(automation, last: all?.runs.first { $0.automationId == automation.id })
                        }
                    }
                }
                .padding(.horizontal, Space.l)
            }
        }
        .screenBackground()
        .hidesNavigationBar()
        .alert("Something went wrong", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(failure ?? "")
        }
    }

    private func row(_ automation: Automation, last: Run?) -> some View {
        let runNow = { run { try await host.workspace.runAutomation(automation.id) } }
        return RunNowSwipe(open: automation.id == revealing, action: runNow) {
            AutomationRow(
                automation: automation, last: last, mac: mac,
                enabled: Binding(get: { automation.enabled }, set: { on in run { try await host.workspace.setAutomation(automation.id, enabled: on) } }))
        }
        .accessibilityAction(named: "Run Now", runNow)
    }

    private func run(_ work: @escaping @MainActor () async throws -> Void) {
        Task {
            do { try await work() } catch {
                guard let text = ErrorText.describe(error, mac: host.name) else { return }
                Haptics.warning()
                failure = text
            }
        }
    }
}

@MainActor
struct AutomationRow: View {
    let automation: Automation
    let last: Run?
    let mac: String
    @Binding var enabled: Bool

    var body: some View {
        TimelineView(.everyMinute) { context in
            let now = Int(context.date.timeIntervalSince1970 * 1000)
            HStack(spacing: Space.m) {
                VStack(alignment: .leading, spacing: 3) {
                    Text(automation.name).font(Typography.rowTitle).foregroundStyle((enabled ? Palette.text : Palette.text2).color).lineLimit(1)
                    meta(icon: automation.schedule == .webhook ? "link" : "clock", text: AutomationText.trigger(automation, now: now))
                    if let last { lastRun(last, now: now) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                Toggle("On", isOn: $enabled).labelsHidden().toggleStyle(.switch).tint(Palette.greenBar.color)
            }
            .padding(.horizontal, Space.m)
            .frame(minHeight: 76)
            .contentShape(Rectangle())
        }
    }

    private func meta(icon: String, text: String) -> some View {
        HStack(spacing: 5) {
            Image(systemName: icon).font(.system(size: 10, weight: .medium)).foregroundStyle(Palette.text3.color).frame(width: 12)
            Text(text).lineLimit(1)
        }
        .font(Typography.meta)
        .foregroundStyle(Palette.text2.color)
    }

    @ViewBuilder
    private func lastRun(_ run: Run, now: Int) -> some View {
        let line = HStack(spacing: 6) {
            switch AutomationText.mark(run) {
            case .seal: Seal(size: 13)
            case .status(let status): StatusGlyph(status, size: 11)
            case nil: EmptyView()
            }
            Text("Last run: \(AutomationText.last(run, now: now))").lineLimit(1)
        }
        .font(Typography.meta)
        .foregroundStyle(Palette.text2.color)
        if let agentId = run.agentId {
            Link(destination: DeepLink.agent(mac: mac, agentId: agentId).url) { line }
        } else {
            line
        }
    }
}

@MainActor
struct RunNowSwipe<Content: View>: View {
    static var width: CGFloat { 112 }

    let action: () -> Void
    let content: Content
    @State private var open: Bool
    @State private var drag: CGFloat = 0
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(open: Bool = false, action: @escaping () -> Void, @ViewBuilder content: () -> Content) {
        _open = State(initialValue: open)
        self.action = action
        self.content = content()
    }

    var body: some View {
        content
            .offset(x: offset)
            #if os(iOS)
                .gesture(SidewaysPan(moved: { drag = $0 }, ended: { x, _ in end(x) }, cancelled: { end(0) }))
            #endif
            .background(alignment: .trailing) {
                if offset < 0 {
                HStack(spacing: 6) {
                    Text("Run Now").font(.system(size: 14, weight: .semibold))
                    Icon.play.image(size: 16)
                }
                .foregroundStyle(.white)
                .padding(.trailing, Space.l)
                .frame(width: Self.width, alignment: .trailing)
                .frame(maxHeight: .infinity)
                .background(Token.fixed(0x3D3D3AFF).color)
                .contentShape(Rectangle())
                .onTapGesture {
                    settle(open: false)
                    action()
                }
                .accessibilityHidden(true)
                }
            }
    }

    private var offset: CGFloat {
        min(0, max(-Self.width, (open ? -Self.width : 0) + drag))
    }

    private func end(_ translation: CGFloat) {
        drag = 0
        settle(open: (open ? -Self.width : 0) + translation < -Self.width / 2)
    }

    private func settle(open: Bool) {
        withAnimation(reduceMotion ? nil : .snappy(duration: 0.25)) { self.open = open }
    }
}
