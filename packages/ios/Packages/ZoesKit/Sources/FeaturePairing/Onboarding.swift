import CoreGraphics

enum OnboardingSlide: Int, CaseIterable, Identifiable, Sendable {
    case agents, needsYou, answer, privateLink

    var id: Int { rawValue }

    /// Non-breaking spaces keep the last words together, so a title wraps in balanced lines as the design's does.
    var title: String {
        switch self {
        case .agents: "Every agent on your machine,\u{00A0}in\u{00A0}your\u{00A0}pocket."
        case .needsYou: "Know when a session\u{00A0}needs\u{00A0}you"
        case .answer: "Answer from anywhere"
        case .privateLink: "Private link to your machine"
        }
    }

    var detail: String {
        switch self {
        case .agents: "Watch and drive Claude Code, Codex and the rest from your iPhone."
        case .needsYou: "Permission asks, questions, failures and finished turns come to you, with a notification and a Live Activity."
        case .answer: "Approve, reply, send prompts, review changes and start new sessions."
        case .privateLink: "Your iPhone reaches your machine over Tailscale."
        }
    }
}

struct OnboardingPager: Equatable, Sendable {
    static let turn: CGFloat = 50

    private(set) var slide = OnboardingSlide.agents

    var isLast: Bool { slide == OnboardingSlide.allCases.last }
    var primaryTitle: String { isLast ? "Pair with your machine" : "Continue" }

    mutating func go(to slide: OnboardingSlide) { self.slide = slide }

    mutating func advance() -> Bool {
        guard let next = OnboardingSlide(rawValue: slide.rawValue + 1) else { return false }
        slide = next
        return true
    }

    mutating func skip() { slide = .privateLink }

    mutating func back() {
        if let previous = OnboardingSlide(rawValue: slide.rawValue - 1) { slide = previous }
    }

    mutating func settle(dragged dx: CGFloat) {
        if dx < -Self.turn {
            _ = advance()
        } else if dx > Self.turn {
            back()
        }
    }
}
