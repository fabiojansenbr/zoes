//! The in-app browser's page, a WKWebView laid over the window's own view (WebView2 on Windows, Chromium drawn by the
//! app on Linux), and what turns typed or printed text into a URL.

mod address;
mod ask;
mod link;
mod offscreen;
mod page;
mod pick;

pub use address::{file_url, host, resolve};
pub use ask::{Dialog, Download, Files, Menu, Reply, download_name, free_path};
pub use link::link_at;
pub use offscreen::{Button, Cursor, Frame, Input, Mods};
pub use page::{Edit, Event, Page, Parent, Rect};
#[cfg(all(target_os = "linux", feature = "cef"))]
pub use page::{Gpu, Texture, pump, set_gpu, set_profile, set_waker, subprocess};
pub use pick::Element;

/// Whether pages open inside the app here. Linux has them only in Chromium (the `cef` feature); without it, its links
/// go to the system browser.
pub const IN_APP: bool = cfg!(any(not(target_os = "linux"), feature = "cef"));

/// Whether the app draws pages itself, from [`Page::take_frame`], and sends them their input ([`Page::send`]), rather
/// than the OS drawing a native view over the window. Such a page needs no parking under menus: GPUI draws over it.
pub const OFFSCREEN: bool = cfg!(all(target_os = "linux", feature = "cef"));

/// Without Chromium there is no engine of the app's own: no subprocess to run, profile to keep, or loop to pump.
#[cfg(not(all(target_os = "linux", feature = "cef")))]
mod no_engine {
    pub fn subprocess() -> Option<i32> {
        None
    }

    pub fn set_profile(_: std::path::PathBuf) {}

    pub fn set_waker(_: impl Fn() + Send + Sync + 'static) {}

    pub fn pump() -> std::time::Duration {
        std::time::Duration::from_secs(3600)
    }
}
#[cfg(not(all(target_os = "linux", feature = "cef")))]
pub use no_engine::{pump, set_profile, set_waker, subprocess};
