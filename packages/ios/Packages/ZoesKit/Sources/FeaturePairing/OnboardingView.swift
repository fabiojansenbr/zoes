import DesignSystem
import SwiftUI

@MainActor
struct OnboardingView: View {
    let model: PairingModel
    var signIn: (@MainActor () -> Void)?
    @State private var pager: OnboardingPager
    @State private var drag: CGFloat = 0
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    init(model: PairingModel, at slide: OnboardingSlide = .agents, signIn: (@MainActor () -> Void)? = nil) {
        self.model = model
        self.signIn = signIn
        var pager = OnboardingPager()
        pager.go(to: slide)
        _pager = State(initialValue: pager)
    }

    var body: some View {
        GeometryReader { screen in
            let width = screen.size.width
            ZStack(alignment: .topTrailing) {
                HStack(spacing: 0) {
                    ForEach(OnboardingSlide.allCases) { slide in
                        page(slide, live: slide == pager.slide, insets: screen.safeAreaInsets).frame(width: width).accessibilityHidden(slide != pager.slide)
                    }
                }
                .offset(x: -width * CGFloat(pager.slide.rawValue) + drag)
                .frame(width: width, alignment: .leading)
                .contentShape(Rectangle())
                // One gesture for both, as the design's: a touch that moves under 6 points is a tap, which moves on.
                .gesture(
                    DragGesture(minimumDistance: 0)
                        .onChanged { value in
                            if abs(value.translation.width) > 6 { drag = value.translation.width }
                        }
                        .onEnded { value in
                            let moved = abs(value.translation.width) > 6 || abs(value.translation.height) > 6
                            turn {
                                if moved { pager.settle(dragged: value.translation.width) } else if !pager.isLast { _ = pager.advance() }
                            }
                        }
                )
                // In a stack of its own, so the button's frame is the word and not the room above it.
                VStack {
                    Button { turn { pager.skip() } } label: {
                        Text("Skip").padding(.horizontal, 10).frame(height: 32).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(Palette.text2.color)
                    .opacity(pager.isLast ? 0 : 1)
                    .allowsHitTesting(!pager.isLast)
                    .accessibilityHidden(pager.isLast)
                    .animation(.easeOut(duration: 0.25), value: pager.isLast)
                }
                .padding(.trailing, 8)
                .fromScreenTop(58)
            }
            .overlay(alignment: .bottom) { footer.fromScreenBottom(34) }
        }
        .background(alignment: .top) {
            DitherBackground(.onboarding(dark: scheme == .dark)).frame(height: 540).opacity(0.6).ignoresSafeArea(edges: .top)
        }
        .screenBackground()
        .hidesNavigationBar()
        .accessibilityAdjustableAction { direction in
            switch direction {
            case .increment: turn { _ = pager.advance() }
            case .decrement: turn { pager.back() }
            @unknown default: break
            }
        }
    }

    /// The design measures from the screen's edges; the page starts inside the safe area, so its insets come off.
    private func page(_ slide: OnboardingSlide, live: Bool, insets: EdgeInsets) -> some View {
        VStack(spacing: 0) {
            // The art takes the room the words leave, shrinking on a short screen and gone when too little is left.
            GeometryReader { room in
                let scale = min(1, room.size.height / OnboardingArt.height, room.size.width / OnboardingArt.width)
                art(slide, live: live)
                    .scaleEffect(scale, anchor: .top)
                    .frame(width: room.size.width, alignment: .top)
                    .opacity(scale < 0.4 ? 0 : 1)
            }
            .padding(.top, max(0, 96 - insets.top))
            VStack(spacing: 10) {
                Text(slide.title)
                    .font(.system(size: 28, weight: .bold))
                    .tracking(-0.42)
                    .lineSpacing(0)
                    .foregroundStyle(Palette.text.color)
                Text(slide.detail)
                    .font(.system(size: 16))
                    .lineSpacing(3)
                    .foregroundStyle(Palette.text2.color)
                    .frame(maxWidth: 310)
            }
            .multilineTextAlignment(.center)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 32)
            .padding(.bottom, max(0, 178 - insets.bottom))
            .accessibilityElement(children: .combine)
            .accessibilityValue("\(slide.rawValue + 1) of \(OnboardingSlide.allCases.count)")
        }
    }

    private func art(_ slide: OnboardingSlide, live: Bool) -> some View {
        ZStack {
            switch slide {
            case .agents: OnboardingAgentsArt(live: live)
            case .needsYou: OnboardingNeedsYouArt(live: live)
            case .answer: OnboardingAnswerArt(live: live)
            case .privateLink: OnboardingLinkArt(live: live)
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }

    private var footer: some View {
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                ForEach(OnboardingSlide.allCases) { slide in
                    let on = slide == pager.slide
                    Capsule()
                        .fill(on ? Palette.text.color : Palette.text.color.opacity(0.18))
                        .frame(width: on ? 18 : 6, height: 6)
                        .contentShape(Rectangle().inset(by: -6))
                        .onTapGesture { turn { pager.go(to: slide) } }
                }
            }
            .animation(OnboardingCurve.ease, value: pager.slide)
            .accessibilityHidden(true)
            .padding(.bottom, 22)
            Button(pager.primaryTitle) {
                Haptics.tap()
                turn {
                    if !pager.advance() { model.path.append(.scan) }
                }
            }
            .buttonStyle(.action(.primary, size: .large, fullWidth: true))
            VStack(spacing: 8) {
                GetTailscale()
                    .frame(height: 20)
                if let signIn {
                    Button("Sign in to Zoes Cloud") { signIn() }
                        .buttonStyle(.plain)
                        .font(Typography.meta).foregroundStyle(Palette.accent.color).frame(height: 20)
                }
            }
            .padding(.top, 12)
            .opacity(pager.isLast ? 1 : 0)
            .allowsHitTesting(pager.isLast)
            .accessibilityHidden(!pager.isLast)
        }
        .padding(.horizontal, Space.l)
    }

    /// Moves the pager and lets go of any drag in one animation, so the page glides from where the finger left it.
    private func turn(_ change: () -> Void) {
        withAnimation(reduceMotion ? .easeOut(duration: 0.01) : OnboardingCurve.page) {
            change()
            drag = 0
        }
    }
}

enum OnboardingArt {
    static let width: CGFloat = 393
    /// The tallest slide's content; the design's box is 450, but nothing is drawn in its last points.
    static let height: CGFloat = 412
}
