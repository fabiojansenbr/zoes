import AppShell
import CodeView
import DesignSystem
import FeatureChat
import FeatureFiles
import FeatureGit
import FeatureGitHub
import FeaturePairing
import FeatureSessions
import FeatureSettings
import LiveActivityUI
import MarkdownView
import Stores

@MainActor
public enum GalleryIndex {
    public static var scenes: [GalleryScene] {
        AppShellGallery.scenes + PairingGallery.scenes + SettingsGallery.scenes + NotificationsGallery.scenes + SessionsGallery.scenes
            + NewSessionGallery.scenes + AutomationsGallery.scenes
            + ChatGallery.scenes + GitGallery.scenes + GitHubGallery.scenes + FilesGallery.scenes
            + MarkdownGallery.scenes + CodeGallery.scenes + LiveActivityGallery.scenes + DesignSystemGallery.scenes
    }

    public static func demoApp() -> AppModel { SettingsGallery.sampleApp() }
}
