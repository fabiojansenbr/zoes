import Client
import DesignSystem
import Domain
import Stores
import SwiftUI

/// Pairs this phone with a Mac: scan its code, paste its link or type its code, then confirm.
@MainActor
public struct PairingView: View {
    @State private var model: PairingModel
    let intro: Bool
    let onPaired: (@MainActor () -> Void)?
    let signIn: (@MainActor () -> Void)?

    /// `link` opens straight at the confirm screen; `knownHost` at the code entry, for a Mac that revoked this phone.
    /// `intro` opens at the onboarding slides rather than the welcome. `signIn` offers Zoes Cloud instead of a code; the
    /// shell owns it because features don't import each other.
    public init(
        app: AppModel, link: URL? = nil, knownHost: String? = nil, intro: Bool = false, onPaired: (@MainActor () -> Void)? = nil,
        signIn: (@MainActor () -> Void)? = nil
    ) {
        _model = State(initialValue: PairingModel(app: app, link: link, knownHost: knownHost))
        self.intro = intro
        self.onPaired = onPaired
        self.signIn = signIn
    }

    init(model: PairingModel, intro: Bool = false) {
        _model = State(initialValue: model)
        self.intro = intro
        onPaired = nil
        signIn = nil
    }

    public var body: some View {
        NavigationStack(path: $model.path) {
            Group {
                if intro { OnboardingView(model: model, signIn: signIn) } else { WelcomeView(model: model, signIn: signIn) }
            }
            .navigationDestination(for: PairingStep.self) { step in
                switch step {
                case .scan: ScanView(model: model)
                case .enter: EnterCodeView(model: model)
                case .confirm(let link): ConfirmView(model: model, link: link)
                }
            }
        }
        .onChange(of: model.phase) { _, phase in
            if case .paired = phase { onPaired?() }
        }
    }
}
