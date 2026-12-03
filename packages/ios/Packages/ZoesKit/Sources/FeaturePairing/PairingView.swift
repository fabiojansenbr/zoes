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
    let cloud: CloudAccount?

    /// `link` opens straight at the confirm screen; `knownHost` at the code entry, for a Mac that revoked this phone.
    /// `intro` opens at the onboarding slides rather than the welcome. `cloud` offers signing in to Zoes Cloud instead of a code.
    public init(
        app: AppModel, link: URL? = nil, knownHost: String? = nil, intro: Bool = false, onPaired: (@MainActor () -> Void)? = nil,
        cloud: CloudAccount? = nil
    ) {
        _model = State(initialValue: PairingModel(app: app, link: link, knownHost: knownHost))
        self.intro = intro
        self.onPaired = onPaired
        self.cloud = cloud
    }

    init(model: PairingModel, intro: Bool = false) {
        _model = State(initialValue: model)
        self.intro = intro
        onPaired = nil
        cloud = nil
    }

    public var body: some View {
        NavigationStack(path: $model.path) {
            Group {
                if intro {
                    OnboardingView(model: model, signIn: cloud == nil ? nil : { @MainActor in model.path.append(.signIn) })
                } else {
                    WelcomeView(model: model, cloud: cloud)
                }
            }
            .navigationDestination(for: PairingStep.self) { step in
                switch step {
                case .signIn: WelcomeView(model: model, cloud: cloud)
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
