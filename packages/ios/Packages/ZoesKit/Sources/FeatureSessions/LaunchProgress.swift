import DesignSystem
import Domain
import Stores
import SwiftUI

@MainActor
struct LaunchProgress: View {
    let host: HostModel
    let mac: String
    let requestId: String
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var scheme
    var shown: Creation?
    /// The launch as the sheet last showed it, kept while the sheet closes once the store has let it go.
    @State private var started: Creation?

    private var workspace: WorkspaceStore { host.workspace }

    var body: some View {
        let creation = shown ?? workspace.creations[requestId] ?? started
        let rows = LaunchRow.rows(creation)
        let error = creation?.error
        let provider = creation?.plan?.spec.provider.rawValue ?? "claude"
        GeometryReader { screen in
            ScrollView {
                VStack(spacing: 0) {
                    VStack(spacing: Space.xs) {
                        AgentTile(provider, size: 64, running: error == nil).padding(.bottom, Space.m)
                        Text(error == nil ? "Starting session" : "Couldn’t start the session").textStyle(.title).foregroundStyle(Palette.text.color)
                        if let plan = creation?.plan {
                            Self.where_(SessionText.launchWhere(plan, project: workspace.project(plan.spec.project)?.name))
                        }
                    }
                    .multilineTextAlignment(.center)
                    .padding(.top, 46)
                    LaunchSteps(rows: rows, progress: LaunchRow.progress(creation), started: creation?.started, ended: creation?.ended)
                        .padding(.top, Space.xl)
                }
                .padding(.horizontal, Space.l)
                .padding(.bottom, Space.l)
                .frame(minHeight: screen.size.height, alignment: .top)
            }
            .scrollBounceBehavior(.basedOnSize)
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            Group {
                if error != nil {
                    HStack(spacing: Space.s) {
                        Button("Dismiss") { dismissFailed() }.buttonStyle(.action(.secondary, fullWidth: true))
                        Button("Try Again") { workspace.runKept(requestId) }.buttonStyle(.action(.primary, fullWidth: true))
                    }
                } else {
                    Button("Hide") { dismiss() }.buttonStyle(.action(.secondary, fullWidth: true))
                }
            }
            .padding(EdgeInsets(top: Space.s, leading: Space.l, bottom: Space.s, trailing: Space.l))
            .frame(maxWidth: 560)
            .frame(maxWidth: .infinity)
        }
        .ditherBackground(Dither.newSession(provider, dark: scheme == .dark), height: 470)
        .background {
            Color.clear.overlay(alignment: .bottom) {
                DitherBackground(Dither.composerGlow(provider, dark: scheme == .dark)).frame(height: 300)
            }
            .ignoresSafeArea()
        }
        .screenBackground()
        .hidesNavigationBar()
        .animation(.smooth, value: rows)
        .onAppear { workspace.watch(requestId, true) }
        .onDisappear { workspace.watch(requestId, false) }
        .onChange(of: workspace.creations[requestId]?.error != nil) { _, failed in
            if failed { Haptics.warning() }
        }
        .onChange(of: workspace.creations[requestId]?.agentId, initial: true) { _, agentId in
            guard let agentId else { return }
            Haptics.success()
            started = workspace.creations[requestId]
            workspace.forget(creation: requestId)
            dismiss()
            openURL(DeepLink.agent(mac: mac, agentId: agentId).url)
        }
    }

    private static func where_(_ text: String) -> some View {
        let mono = Font.system(size: 13, design: .monospaced)
        let parts = text.components(separatedBy: " from ")
        return Group {
            if parts.count == 2 {
                Text("\(Text(parts[0]).font(mono)) from \(Text(parts[1]).font(mono))")
            } else {
                Text(text).font(mono)
            }
        }
        .font(Typography.meta)
        .foregroundStyle(Palette.text2.color)
        .lineLimit(1)
        .truncationMode(.middle)
    }

    private func dismissFailed() {
        started = workspace.creations[requestId]
        workspace.forget(creation: requestId)
        dismiss()
    }
}

/// A line of a launch's steps: what it says, a note pocketd sent with it, and where it stands.
struct LaunchRow: Hashable {
    enum Mark: Hashable { case done, running, failed, later }

    let label: String
    var note: String?
    let mark: Mark
    var took: TimeInterval?

    /// Done ones, the running one, and those still to come in pocketd's order.
    nonisolated static func rows(_ creation: Creation?) -> [LaunchRow] {
        let steps = creation?.steps ?? []
        let failed = creation?.error != nil
        let waiting = creation?.waiting == true
        var rows: [LaunchRow] = []
        let reason = creation?.error.map { $0.detail.flatMap { $0.isEmpty ? nil : $0 } ?? $0.message }
        if steps.isEmpty && !waiting { rows.append(LaunchRow(label: "Asking your machine", note: reason, mark: failed ? .failed : .running)) }
        for (i, step) in steps.enumerated() {
            let mark: Mark = i < steps.count - 1 || creation?.done == true ? .done : failed ? .failed : waiting ? .done : .running
            let note = mark == .failed ? reason : step.note
            rows.append(LaunchRow(label: SessionText.step(step.step), note: note, mark: mark, took: creation?.took(i)))
        }
        if let creation, waiting { rows.append(LaunchRow(label: SessionText.creating(creation), mark: .running)) }
        return rows + SessionText.stepsLeft(after: steps.last?.step, order: order(creation)).map { LaunchRow(label: SessionText.step($0), mark: .later) }
    }

    /// The steps pocketd sends, as the desktop lists them (`Create::new`): a new worktree's, less copy or setup when off;
    /// only Preparing and Starting agent in an existing worktree or Local, or tried again in the worktree it made.
    nonisolated static func order(_ creation: Creation?) -> [String] {
        if creation?.agentOnly == true { return ["prepare", "agent"] }
        guard let plan = creation?.plan, plan.worktree == nil else { return SessionText.launchSteps }
        guard case .new(let new) = plan.spec.checkout else { return ["prepare", "agent"] }
        return SessionText.launchSteps.filter { !($0 == "copy" && new.copy == false || $0 == "setup" && new.setup == false) }
    }

    /// How far along it is, 0...1: the steps done and half the running one, of all it will take; nothing before the
    /// Mac reports its first.
    nonisolated static func progress(_ creation: Creation?) -> Double {
        guard let creation, !creation.steps.isEmpty else { return 0 }
        let rows = rows(creation)
        let done = Double(rows.count { $0.mark == .done || $0.mark == .failed })
        let running = Double(rows.count { $0.mark == .running })
        return min((done + running / 2) / Double(rows.count), 1)
    }
}

@MainActor
private struct LaunchSteps: View {
    let rows: [LaunchRow]
    let progress: Double
    let started: Date?
    let ended: Date?

    var body: some View {
        let at = rows.firstIndex { $0.mark == .running || $0.mark == .failed } ?? rows.lastIndex { $0.mark == .done }
        VStack(spacing: 0) {
            HStack(spacing: Space.s) {
                Text(stage(at))
                Spacer(minLength: Space.s)
                if let started {
                    HStack(spacing: 4) {
                        Image(systemName: "stopwatch").font(.system(size: 11))
                        TimelineView(.periodic(from: started, by: 1)) { context in
                            Text(TimeText.stopwatch(seconds: Int((ended ?? context.date).timeIntervalSince(started))))
                        }
                    }
                    .font(.system(size: 13, design: .monospaced))
                }
            }
            .font(Typography.meta)
            .foregroundStyle(Palette.text2.color)
            .padding(.bottom, Space.s)
            GeometryReader { g in
                Capsule().fill((ended != nil ? Palette.redBar : Palette.text).color).frame(width: max(g.size.width * progress, 4))
            }
            .frame(height: 4)
            .background(Palette.fill.color, in: Capsule())
            .accessibilityElement()
            .accessibilityLabel("Progress")
            .accessibilityValue("\(Int(progress * 100))%")
            .padding(.bottom, Space.m)
            GroupCard(Array(rows.enumerated()), id: \.offset) { _, row in LaunchStepRow(row: row) }
        }
    }

    private func stage(_ at: Int?) -> String {
        guard let at, progress > 0 else { return "Waiting for the first step" }
        return rows.count > 1 ? "Step \(at + 1) of \(rows.count)" : "Step 1"
    }
}
