# Zoes iOS redesign

Implement the [reviewed HTML prototype](../../.ui-review/prototypes/zoes-ios.html) in SwiftUI. Baseline is `origin/main` at `1c335001f`. Swift paths below are relative to [ZoesKit Sources](../../packages/ios/Packages/ZoesKit/Sources/).

Keep onboarding, login, pairing, credentials and link recovery unchanged. Reuse the existing stores, Git operations and capability checks. The HTML simulates the hosts, requests, command output, GitHub, Simulator and retry timing. Use those examples for tests only.

## Where actions belong

| Entry point | Opens | Data scope |
| --- | --- | --- |
| **View details** below an answer | Bottom sheet with **Changes** and **Activity** | That turn's checkpoints and tool events |
| **Working** in a live reply | Live activity sheet | The running turn |
| **…** in the chat header | **Changes**, **Files**, **Pull request**, **Simulator** | Current machine, checkout and session |
| **+** inside the chat composer | Attachments, Model, Effort, Access | Current draft and supported session settings |
| **+** inside New session | Attachments and Access | New draft. Machine, Project, Agent, Model and Effort appear on the screen |
| Approval or question card | Request-specific bottom sheet | The pending request ID on this machine and session |

**The header's Changes action always reads the current worktree.** A turn review stays tied to the tapped answer even after another turn finishes or the user edits files locally.

## Implementation order

### 1. Shared controls and composer

Start with `DesignSystem/Glass.swift`, `DesignSystem/CircleButton.swift`, `FeatureChat/ComposerView.swift`, `FeatureChat/ComposerEditor.swift` and `FeatureSessions/NewSessionComposer.swift`.

- [ ] Reuse native Liquid Glass on iOS 26 for floating controls, search, inputs and the composer. Keep the material fallback on iOS 18 and provide an opaque surface with Reduce Transparency. Keep transcript and diff text on stable backgrounds. _iOS 26 done; the iOS 18 fallback builds but was not run._
- [x] Share one compact composer layout between chat and New session. Place **+** inside the left edge, the multiline editor in the middle and send or stop on the right. Remove the separate options row and duplicate controls.
- [x] Keep attachments and removable file or line references above the editor inside the same surface. Preserve draft text, image upload state, queue, steer, stop and read-only behavior.
- [x] Grow from one line to a bounded scrolling editor. Keep the caret, last message and actions visible when the keyboard appears, the user dismisses it or a sheet closes.

### 2. Home and connection recovery

Use `FeatureSessions/HomeView.swift`, `FeatureSessions/HomeHeader.swift`, `FeatureSessions/SessionRow.swift` and `FeatureSessions/UpNextSections.swift`. The three session groups and machine switcher already exist.

- [x] Put the current machine, connection status, switcher and Settings at the top. Show **Sessions** with a project filter. Use **Up next**, **Working** and **Recent** with filtered counts and hide empty groups.
- [x] Give each row an agent icon, title, project, branch or action needed, and time or progress. Distinguish review, approval and question states with text. Preserve session actions and existing navigation.
- [x] Dock search and **New session** above the safe area. Search title, project, branch and agent within the selected machine and project. Distinguish a first load, an empty list and no matches.
- [x] Update `FeatureSessions/FirstLoad.swift` and the shared connection banner presentation. For an unreachable paired machine, show the Zoes illustration, machine name, relevant recovery hint, **Retry connection** and the machine switcher. Keep terminal link errors on their existing recovery path.
- [x] Drive **Reconnecting…**, **Cancel**, success and failure from `Stores/HostModel.swift` and `Client/DaemonConnection.swift`. Use `reconnectNow()` for manual retry. Scope cancellation to the manual attempt and keep automatic recovery intact. Ignore results from a previously selected machine.
- [x] Offer **View saved sessions** only when local content exists. Show an offline banner with Retry and the last successful sync time when known. Keep drafts and reading position. Disable new sessions, sending, approvals, answers, skipping and Git writes while offline. Refresh permissions and pending requests on reconnect.

### 3. New session

Work in `FeatureSessions/NewSessionView.swift`, `FeatureSessions/ModelPicks.swift`, `FeatureSessions/Places.swift` and `Stores/NewSession.swift`. The current view takes one host. Use `AppShell/MacSwitcher.swift` and `AppShell/Destinations.swift` for machine selection and routing.

- [x] Keep the existing `Dither.newSession` and `Dither.composerGlow` presets from `DesignSystem/DitherPresets.swift`. Follow the selected agent and color scheme. Center the Zoes mascot and title above the setup controls. Keep only Close in the header and leave the keyboard down on entry.
- [x] Show one group for **Machine**, **Project**, **Agent**, **Model** and **Effort**, followed by **Worktree / Local**. Hide unsupported choices. Preserve an explicit project or checkout from the entry route.
- [x] On machine change, retain the prompt and reload projects, branches, agents, accounts and permissions. Revalidate dependent selections and attachments. Prevent stale responses or host-specific paths from reaching the new host.
- [x] Use the selected provider's supported models and effort levels. Reuse `DesignSystem/ModelEffortPicker.swift` and `DesignSystem/EffortSlider.swift` in both flows. Match the [desktop slider](../../packages/desktop/crates/pocket/src/composer/effort_slider.rs) with labeled stops, drag preview, snap on release, tap and VoiceOver adjustment. **Default** leaves effort unset.
- [x] Default a fresh launch to a new worktree when `canSpawn` permits it. Use the project's checkout for Local when `canManage` allows it. Keep branch options and show actionable launch errors without losing the draft. Open the resulting chat on the selected machine.

### 4. Chat and diff review

Keep navigation in `FeatureChat/ChatView.swift` and `AppShell/Destinations.swift`. Reuse the Git views through the app shell so `FeatureChat` and `FeatureGit` remain independent.

- [x] Keep Back, session title, branch and **…** in the header. Preserve `more(_:)` and its existing routes. Gate GitHub Pull request on `Caps.gh` and Simulator on `Caps.sim` with `!Composer.observeOnly(scopes)`. Keep the Simulator connection error and screenshot handoff to the originating chat.
- [x] In `ChatModel/Rows.swift`, `FeatureChat/PhaseRow.swift` and `FeatureChat/EndRow.swift`, replace inline tool calls, logs, diff previews and change counts with **Working** during execution and **View details** beside Copy under the relevant answer. Hide the details action when there is nothing to inspect.
- [x] Keep prompts, assistant Markdown, tasks, notices, rendered pages, interruptions and errors readable in chat. Preserve copy, selection and retry. Retain the underlying tool events for the sheet.
- [x] Bind the sheet to machine, chat and stable turn ID. Resolve the selected turn again after streaming or refresh. Support drag to expand, swipe to dismiss and Close. Restore draft, focus and transcript position on dismissal.
- [x] Show loading and retry states for transient failures. If a checkpoint is missing, keep any recorded Activity available and explain why Changes is unavailable. Never substitute the latest turn or worktree.
- [x] **Changes** uses the selected turn's read-only `start..end` comparison from `FeatureGit/TurnScreen.swift`. Reuse `FeatureGit/CompareList.swift` and `FeatureGit/DiffScreen.swift` for totals, per-file patches, line numbers, folding, wrap, jump and previous/next file controls.
- [x] **Activity** shows that turn's reads, edits, commands, results and timing when available. Link edits to the matching patch. Open the available section directly for activity-only or diff-only turns. Keep live updates scoped to the open turn.
- [x] **Ask agent** attaches a file or selected line to the same chat draft, closes the sheet and focuses the editor. Preserve existing text. Show a removable reference in place of a pasted patch.
- [x] **… → Changes** uses `FeatureGit/ChangesScreen.swift` for uncommitted changes in the current checkout. Reuse the diff controls without a turn Activity tab. Keep existing stage, commit, compare and branch operations available.

### 5. Approvals and AskUserQuestion

Use `FeatureChat/ChatScreen.swift`, `FeatureChat/PermissionCard.swift`, `FeatureChat/QuestionWizard.swift`, `FeatureChat/QuestionMarker.swift`, `ChatModel/Wizard.swift` and `Stores/ChatStore.swift`.

- [x] Replace the composer temporarily with a compact request card showing agent, purpose or question count and a disclosure indicator. Keep the draft intact. Dismissing either sheet leaves the request pending.
- [x] In the approval sheet, show the requesting agent, machine, project, branch and exact command or requested operation. Keep **Deny**, **Allow once** and supported feedback. Never approve by tapping the summary.
- [x] Reuse the wizard's single choice, multiple choice, free text and typed override behavior. Keep the 220 ms advance for a non-final single choice. Preserve progress on Back and dismissal, and cancel pending advances when navigating away.
- [x] Require explicit **Send answers** on the last question. Keep **Skip & stop** separate from dismissal. After confirmation, show **N answers sent** and reopen the submitted answers read-only for that request. Check what survives a transcript reload and show only recorded answers.
- [x] Recheck request ID, connection and `host.canApprove` before each decision. Approval permission is independent of drive access. Block double taps and stale submissions if another client answered. Preserve input on failure. Restore the composer and update **Up next** when the request resolves.

## Acceptance checks

Use the [HTML](../../.ui-review/prototypes/zoes-ios.html) as a visual reference. Reproduce these cases in the existing gallery and test fixtures. The numbers below belong to **Wallet connection retries** only.

| Path | Expected result |
| --- | --- |
| First answer → View details | 3 files, +24/−4. Activity shows 12 passing tests and 42 s |
| Second answer → View details | Only `retry.ts`, +1. Activity shows 3 passing tests and 11 s |
| Header → … → Changes | 2 uncommitted files, `retry.ts` and `retry.test.ts`, +5. No turn activity |
| Reopen the first answer after viewing both other diffs | Original 3 files. Picking a line returns to the existing draft with one reference |
| Home → Live Activity for builds | Dismiss leaves approval pending. Deny and Allow once each resolve a fresh request once |
| Home → Migrate to SwiftData | Answer two questions, go back, edit, close, resume and submit once. Reopen the correct answer summary |
| New session → switch machine → launch | Only valid choices remain. Both Worktree and Local launch on the intended machine when supported |
| No connection → Retry connection | Cancel, failure and success reflect the real connection. Saved sessions stay readable and reconnect restores the active screen |

### Verification before merge

- [x] Add focused tests for turn identity, checkpoint scope, request lifecycle, host switching and retry. Cover online, offline, observe-only and approve-only sessions.
- [ ] Run the [iOS package checks](../../packages/ios/README.md) from the repository root. Start with type-checking, then run the affected tests before the full suite. _The full suite passes; `typecheck-ios` could not run on the build machine._

```sh
make -C packages/ios typecheck-ios
(cd packages/ios/Packages/ZoesKit && swift test --filter 'ChatModelTests|FeatureChatTests|FeatureGitTests|FeatureSessionsTests|StoresTests|AppShellTests|ClientTests|DesignSystemTests')
make -C packages/ios test
```

- [ ] Follow the [iOS build checklist](../mobile/ios-build-checklist.md). Compare the gallery and device against the prototype on small and large iPhones, iOS 18 and 26, light and dark. Check iPad navigation and keyboard insets. _Done on iOS 26 simulators; iOS 18 and a physical device are left._
- [ ] Check long titles, large Dynamic Type, VoiceOver reading order, 44 pt touch targets, Reduce Motion, Reduce Transparency, pressed states and sheet dismissal. Confirm that login, pairing and onboarding still work unchanged. _VoiceOver order was read from the accessibility tree, not by ear._
