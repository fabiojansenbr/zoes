use gpui_kit::*;
use std::sync::{Arc, OnceLock};
use store::AppIcon;

pub(crate) const ICONS: [AppIcon; 3] = [AppIcon::Peek, AppIcon::Iris, AppIcon::Cutout];

pub(crate) struct Artwork {
    pub name: &'static str,
    png: &'static [u8],
}

pub(crate) fn artwork(icon: AppIcon) -> Artwork {
    match icon {
        AppIcon::Peek => Artwork { name: "Peek", png: include_bytes!("../../../assets/AppIcon.png") },
        AppIcon::Iris => Artwork { name: "Iris", png: include_bytes!("../../../assets/AppIconIris.png") },
        AppIcon::Cutout => Artwork { name: "Cutout", png: include_bytes!("../../../assets/AppIconCutout.png") },
    }
}

pub(crate) fn image(icon: AppIcon, side: f32) -> impl IntoElement {
    static IMAGES: [OnceLock<Arc<Image>>; ICONS.len()] = [const { OnceLock::new() }; ICONS.len()];
    let image = IMAGES[icon as usize].get_or_init(|| Arc::new(Image::from_bytes(ImageFormat::Png, artwork(icon).png.to_vec())));
    img(image.clone()).size(px(side)).flex_none()
}

#[cfg(target_os = "macos")]
pub(crate) fn apply(icon: AppIcon) {
    use objc2::{AnyThread, MainThreadMarker};
    use objc2_app_kit::{NSApplication, NSImage};
    use objc2_foundation::NSData;

    let Some(mtm) = MainThreadMarker::new() else { return };
    let image = match icon {
        AppIcon::Peek => None,
        _ => NSImage::initWithData(NSImage::alloc(), &NSData::with_bytes(artwork(icon).png)),
    };
    // AppKit accepts nil to restore the bundle icon.
    unsafe { NSApplication::sharedApplication(mtm).setApplicationIconImage(image.as_deref()) };
}

#[cfg(not(target_os = "macos"))]
pub(crate) fn apply(icon: AppIcon) {
    use std::sync::mpsc;

    if !channel::is_release() {
        return;
    }
    static MENU: OnceLock<mpsc::Sender<AppIcon>> = OnceLock::new();
    let menu = MENU.get_or_init(|| {
        let (tx, rx) = mpsc::channel();
        std::thread::spawn(move || {
            for choice in rx {
                #[cfg(windows)]
                let icon = choice as i32;
                #[cfg(not(windows))]
                let icon = artwork(choice).png;
                daemon::service::add_to_app_menu(icon);
            }
        });
        tx
    });
    let _ = menu.send(icon);
}
