use super::Update;
use gpui_kit::{App, Task, Window};
use objc2::MainThreadMarker;
use objc2_app_kit::NSApplication;
use objc2_foundation::{NSDistributedNotificationCenter, NSString};
use std::io::{Read, Write};
use std::os::fd::OwnedFd;
use std::os::unix::net::UnixStream;
use std::process::{Child, Command};
use std::time::Duration;

const READY_WITHIN: Duration = Duration::from_secs(3);

pub(super) struct Cover {
    child: Child,
    link: UnixStream,
}

impl Cover {
    pub(super) fn dismiss(self) {
        let Self { mut child, mut link } = self;
        if link.write_all(b"x").is_err() {
            let _ = child.kill();
        }
        std::thread::spawn(move || child.wait());
    }
}

pub(super) struct PendingCover {
    pub cover: Cover,
    pub visible: Task<bool>,
}

pub(super) fn show(update: &Update, cx: &App) -> Option<PendingCover> {
    let Update::Ready { version } = update else { return None };
    let app = NSApplication::sharedApplication(MainThreadMarker::new()?);
    let window = app.mainWindow().or_else(|| app.windows().iter().find(|w| w.isVisible() && w.canBecomeMainWindow()))?;
    let frame = window.frame();
    let helper = std::env::current_exe().ok()?.parent()?.parent()?.join("Library/Helpers/ZoesUpdate.app/Contents/MacOS/zoes-update");
    let (link, end) = UnixStream::pair().ok()?;
    let ready = link.try_clone().ok()?;
    ready.set_read_timeout(Some(READY_WITHIN)).ok()?;
    let child = Command::new(helper)
        .args(args(version, cx.reduce_motion(), frame))
        .stdin(OwnedFd::from(end.try_clone().ok()?))
        .stdout(OwnedFd::from(end))
        .spawn()
        .ok()?;
    let shown = cx.background_executor().spawn(async move { renderer_ready(ready) });
    Some(PendingCover { cover: Cover { child, link }, visible: shown })
}

fn renderer_ready(mut link: UnixStream) -> bool {
    let mut byte = [0];
    link.read_exact(&mut byte).is_ok() && byte == [1]
}

fn args(version: &str, reduced: bool, frame: objc2_foundation::NSRect) -> [String; 6] {
    [
        version.to_string(),
        reduced.to_string(),
        frame.origin.x.to_string(),
        frame.origin.y.to_string(),
        frame.size.width.to_string(),
        frame.size.height.to_string(),
    ]
}

#[derive(Clone, Copy)]
pub(crate) struct Opening {
    pub held: bool,
    pub said_hello: bool,
    pub waiting: bool,
    /// pocketd needs the user, whom the cover would keep from its page.
    pub stuck: bool,
    /// The sign-in screen stands in for the layouts.
    pub signing_in: bool,
    pub laid_out: bool,
}

impl Opening {
    pub(crate) fn ready(self) -> bool {
        !self.held && (self.stuck || self.said_hello && !self.waiting && (self.signing_in || self.laid_out))
    }
}

pub(crate) fn when_presented(window: &Window) {
    // GPUI runs callbacks before drawing. Force a draw and wait one more frame before posting.
    window.on_next_frame(|window, _| {
        window.refresh();
        window.on_next_frame(|_, _| presented());
    });
}

fn presented() {
    let name = NSString::from_str(&notification(channel::bundle_id()));
    let version = NSString::from_str(channel::version());
    // SAFETY: the distributed notification's object is a string.
    unsafe { NSDistributedNotificationCenter::defaultCenter().postNotificationName_object(&name, Some(&version)) }
}

fn notification(bundle_id: &str) -> String {
    format!("{bundle_id}.update.presented")
}

#[cfg(test)]
mod tests {
    use super::{Opening, UnixStream, Write, args, notification, renderer_ready};

    #[test]
    fn only_the_ready_byte_confirms_the_overlay_is_visible() {
        for (message, expected) in [(b"".as_slice(), false), (b"x", false), (&[1], true)] {
            let (link, mut helper) = UnixStream::pair().unwrap();
            helper.write_all(message).unwrap();
            drop(helper);
            assert_eq!(renderer_ready(link), expected);
        }
    }

    #[test]
    fn the_helper_gets_the_version_motion_and_window_frame_in_the_order_it_reads_them() {
        use objc2_foundation::{NSPoint, NSRect, NSSize};
        let frame = NSRect::new(NSPoint::new(10., 20.5), NSSize::new(1200., 800.));
        assert_eq!(args("0.2.0", true, frame), ["0.2.0", "true", "10", "20.5", "1200", "800"]);
    }

    const UP: Opening = Opening { held: false, said_hello: true, waiting: false, stuck: false, signing_in: false, laid_out: true };

    #[test]
    fn the_cover_stays_over_a_launch_until_everything_under_it_is_in() {
        assert!(UP.ready());
        assert!(!Opening { held: true, ..UP }.ready(), "a blank window");
        assert!(!Opening { said_hello: false, ..UP }.ready(), "a link not down only because pocketd hasn't answered yet");
        assert!(!Opening { waiting: true, ..UP }.ready(), "pocketd still updating");
        assert!(!Opening { laid_out: false, ..UP }.ready(), "empty panes");
    }

    #[test]
    fn the_cover_opens_onto_a_pocketd_that_needs_the_user() {
        let stuck = Opening { said_hello: false, waiting: true, stuck: true, laid_out: false, ..UP };
        assert!(stuck.ready());
        assert!(!Opening { held: true, ..stuck }.ready());
    }

    #[test]
    fn the_cover_opens_onto_the_sign_in_screen_without_the_layouts_under_it() {
        let signing_in = Opening { signing_in: true, laid_out: false, ..UP };
        assert!(signing_in.ready());
        assert!(!Opening { waiting: true, ..signing_in }.ready());
    }

    #[test]
    fn the_new_version_announces_itself_under_the_app_s_bundle_id() {
        assert_eq!(notification("org.example.zoes"), "org.example.zoes.update.presented");
    }
}
