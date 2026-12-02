import DesignSystem
import FeatureSettings
import Stores
import SwiftUI

/// Zoes Cloud from the welcome screen, before any Mac is paired. It closes once the phone is signed in.
@MainActor
struct CloudSignInSheet: View {
    let account: CloudAccount
    let done: @MainActor () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Space.l) {
            Text("Zoes Cloud").textStyle(.largeTitle).foregroundStyle(Palette.text.color)
            Text("Sign in with the account your Macs use, and this iPhone reaches them without a pairing code.")
                .textStyle(.body).foregroundStyle(Palette.text2.color)
            CloudSignIn(account: account)
            if let failure = account.failure { Text(failure).textStyle(.meta).foregroundStyle(Palette.text2.color) }
            Spacer(minLength: 0)
        }
        .padding(Space.l)
        .padding(.top, Space.l)
        .screenBackground()
        .presentationDetents([.medium])
        .onChange(of: account.state) { _, state in
            if state == .signedIn { done() }
        }
    }
}
