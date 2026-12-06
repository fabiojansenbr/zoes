import CoreImage.CIFilterBuiltins
import DesignSystem
import SwiftUI
#if os(iOS)
    import AVFoundation
    import UIKit
#endif

@MainActor
struct ScanView: View {
    enum Fixed {
        case scanning, notOurs, denied
    }

    let model: PairingModel
    let fixed: Fixed?
    @State private var notOurs: Bool
    /// nil until the camera permission is known; the camera starts only once it's granted.
    @State private var allowed: Bool?

    init(model: PairingModel, fixed: Fixed? = nil) {
        self.model = model
        self.fixed = fixed
        _notOurs = State(initialValue: fixed == .notOurs)
        _allowed = State(initialValue: fixed.map { $0 != .denied })
    }

    private var denied: Bool { allowed == false }

    var body: some View {
        VStack(spacing: 0) {
            PairingBar(.close, label: "Close", title: "Scan pairing code", titleColor: .white) { model.path = [] }
                .fromScreenTop(54)
            Spacer(minLength: 0)
            Group {
                if denied { noCamera } else { viewfinder }
            }
            .padding(.bottom, 60)
            Spacer(minLength: 0)
            Button { model.path = [.enter] } label: {
                Label { Text("Enter code instead") } icon: { Icon.keyboard.image(size: 18) }
            }
            .buttonStyle(DarkButtonStyle())
            .padding(.horizontal, Space.l)
            .fromScreenBottom(44)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background {
            ZStack {
                Scan.ground
                if !denied { DitherBackground(.scanner) }
            }
            .ignoresSafeArea()
        }
        .hidesNavigationBar()
        .preferredColorScheme(.dark)
        .task {
            if fixed == nil { allowed = await Self.cameraAllowed() }
        }
    }

    private var viewfinder: some View {
        VStack(spacing: 28) {
            ZStack {
                camera
                    .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .padding(38)
                    .opacity(0.92)
                ScanBrackets()
                ScanLine(at: fixed == nil ? nil : 0.52)
            }
            .frame(width: 250, height: 250)
            if notOurs {
                HStack(spacing: Space.s) {
                    StatusGlyph(.failed, size: 11)
                    Text("That isn’t a Zoes pairing code.")
                }
                .font(.system(size: 17, weight: .medium))
                .foregroundStyle(Scan.errorText)
                .padding(.horizontal, 14)
                .padding(.vertical, Space.s)
                .background(Scan.errorFill, in: Capsule())
                .transition(.opacity)
            } else {
                Text("Point at the QR code on your machine.").textStyle(.body).foregroundStyle(Scan.hint)
            }
        }
        .animation(.snappy, value: notOurs)
    }

    private var noCamera: some View {
        VStack(spacing: 14) {
            Icon.camera.image(size: 26).font(.system(size: 24)).foregroundStyle(Scan.hint)
                .frame(width: 64, height: 64)
                .background(Color.white.opacity(0.08), in: RoundedRectangle(cornerRadius: 18, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 18, style: .continuous).strokeBorder(Color.white.opacity(0.1), lineWidth: Border.width))
            Text("Zoes can’t use the camera.").textStyle(.headline).foregroundStyle(.white)
            settingsLink
        }
    }

    @ViewBuilder
    private var camera: some View {
        #if os(iOS)
            if allowed == true {
                QRScanner { text in
                    if model.open(text) {
                        Haptics.success()
                    } else if !notOurs {
                        notOurs = true
                        Haptics.warning()
                    }
                }
            }
        #else
            SampleCode(clear: notOurs)
        #endif
    }

    @ViewBuilder
    private var settingsLink: some View {
        #if os(iOS)
            Button("Allow in Settings") {
                if let url = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(url) }
            }
            .buttonStyle(AllowButtonStyle())
        #else
            Button("Allow in Settings") {}.buttonStyle(AllowButtonStyle())
        #endif
    }

    static func cameraAllowed() async -> Bool {
        #if os(iOS)
            switch AVCaptureDevice.authorizationStatus(for: .video) {
            case .authorized: return true
            case .notDetermined: return await AVCaptureDevice.requestAccess(for: .video)
            default: return false
            }
        #else
            return true
        #endif
    }
}

/// Fixed: a viewfinder looks the same in both appearances.
enum Scan {
    static let ground = Color(red: 0x0C / 255, green: 0x0C / 255, blue: 0x0B / 255)
    static let hint = Color(red: 0xC9 / 255, green: 0xC9 / 255, blue: 0xC4 / 255)
    static let errorText = Color(red: 0xFF / 255, green: 0xB4 / 255, blue: 0xB0 / 255)
    static let errorFill = Color(red: 0xE5 / 255, green: 0x48 / 255, blue: 0x4D / 255).opacity(0.16)
    static let line = Color(red: 0x9A / 255, green: 0x91 / 255, blue: 0xFA / 255)
}

private struct DarkButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 17, weight: .semibold))
            .foregroundStyle(.white)
            .frame(maxWidth: .infinity)
            .frame(height: 44)
            .background(Color.white.opacity(0.1), in: RoundedRectangle(cornerRadius: Radius.card, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: Radius.card, style: .continuous).strokeBorder(Color.white.opacity(0.12), lineWidth: Border.width))
            .opacity(configuration.isPressed ? 0.7 : 1)
    }
}

private struct AllowButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 17, weight: .semibold))
            .foregroundStyle(Color(red: 0x11 / 255, green: 0x11 / 255, blue: 0x11 / 255))
            .padding(.horizontal, Space.l)
            .frame(height: 40)
            .background(Color(red: 0xF3 / 255, green: 0xF3 / 255, blue: 0xF0 / 255), in: Capsule())
            .opacity(configuration.isPressed ? 0.7 : 1)
    }
}

#if !os(iOS)
    /// For the macOS gallery, which has no camera.
    private struct SampleCode: View {
        let clear: Bool

        var body: some View {
            ZStack {
                Color(red: 0xF4 / 255, green: 0xF4 / 255, blue: 0xF1 / 255)
                if let image = Self.image {
                    Image(decorative: image, scale: 1).interpolation(.none).resizable().padding(Space.xl)
                }
            }
        }

        private static var image: CGImage? {
            let filter = CIFilter.qrCodeGenerator()
            filter.message = Data("zoes".utf8)
            guard let output = filter.outputImage else { return nil }
            let dark = output.applyingFilter("CIFalseColor", parameters: ["inputColor0": CIColor(red: 0.1, green: 0.1, blue: 0.09), "inputColor1": CIColor(red: 0.96, green: 0.96, blue: 0.95)])
            return CIContext().createCGImage(dark, from: dark.extent)
        }
    }
#endif
