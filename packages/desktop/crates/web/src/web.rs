//! The in-app browser's page, a WKWebView laid over the window's own view, and what turns typed or printed text into a URL.

mod address;
mod link;
mod page;
mod pick;

pub use address::{file_url, host, resolve};
pub use link::link_at;
pub use page::{Edit, Event, Page, Parent, Rect};
pub use pick::Element;

/// Whether pages open inside the app here. Linux has no in-app page yet (see `page/linux.rs`), so its links go to the system browser.
pub const IN_APP: bool = cfg!(not(target_os = "linux"));
