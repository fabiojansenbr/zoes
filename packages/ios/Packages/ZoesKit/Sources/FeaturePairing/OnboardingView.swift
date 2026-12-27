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
            let horizontal = width >= 540 && width > screen.size.height
            VStack(spacing: horizontal ? Space.m : Space.xl) {
                HStack(spacing: 0) {
                    ForEach(OnboardingSlide.allCases) { slide in
                        page(slide, live: slide == pager.slide, horizontal: horizontal).frame(width: width).accessibilityHidden(slide != pager.slide)
                    }
                }
                .offset(x: -width * CGFloat(pager.slide.rawValue) + drag)
                .frame(width: width, alignment: .leading)
                .clipped()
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
                footer.frame(maxWidth: 560)
            }
            .padding(.top, horizontal ? HitTarget.minimum : max(0, 96 - screen.safeAreaInsets.top))
            .padding(.bottom, max(0, (horizontal ? Space.s : 34) - screen.safeAreaInsets.bottom))
            .frame(maxHeight: .infinity)
            .overlay(alignment: .topTrailing) {
                Button { turn { pager.skip() } } label: {
                    Text("Skip").padding(.horizontal, 10).hitTarget()
                }
                .buttonStyle(.plain)
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(Palette.text2.color)
                .opacity(pager.isLast ? 0 : 1)
                .allowsHitTesting(!pager.isLast)
                .accessibilityHidden(pager.isLast)
                .animation(.easeOut(duration: 0.25), value: pager.isLast)
                .padding(.trailing, Space.s)
                .padding(.top, horizontal ? 0 : max(0, 52 - screen.safeAreaInsets.top))
            }
        }
        .background(alignment: .top) {
            DitherBackground(.onboarding(dark: scheme == .dark)).frame(height: 540).opacity(0.6).ignoresSafeArea(edges: [.top, .horizontal])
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

    private func page(_ slide: OnboardingSlide, live: Bool, horizontal: Bool) -> some View {
        let layout = horizontal ? AnyLayout(HStackLayout(spacing: Space.xxl)) : AnyLayout(VStackLayout(spacing: Space.l))
        return layout {
            // The art takes the room the words leave, shrinking on a short screen and gone when too little is left.
            GeometryReader { room in
                let scale = min(1, room.size.height / OnboardingArt.height, room.size.width / OnboardingArt.width)
                art(slide, live: live)
                    .scaleEffect(scale)
                    .frame(width: room.size.width, height: room.size.height)
                    .opacity(!horizontal && scale < 0.4 ? 0 : 1)
            }
            .frame(maxHeight: OnboardingArt.height)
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
            .frame(minWidth: horizontal ? 280 : nil, maxWidth: 340)
            .padding(.horizontal, horizontal ? Space.s : Space.xxl)
            .accessibilityElement(children: .combine)
            .accessibilityValue("\(slide.rawValue + 1) of \(OnboardingSlide.allCases.count)")
        }
        .frame(maxWidth: 780)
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
