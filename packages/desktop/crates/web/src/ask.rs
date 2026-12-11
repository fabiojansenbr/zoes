//! What a page asks of the app and waits on: a script's dialogs, files for an upload, the camera or microphone. And
//! what it tells it without waiting: a right-click, a download. Only pages the app draws ([`crate::OFFSCREEN`]) ask:
//! WebKit and WebView2 answer these themselves.

use std::fmt;
use std::path::{Path, PathBuf};

/// The page's question, answered once with [`Reply::send`]. Dropped unanswered, it answers no, so a page never waits
/// on a tab that closed.
pub struct Reply<T>(Option<Box<dyn FnOnce(Option<T>)>>);

impl<T> Reply<T> {
    pub fn new(answer: impl FnOnce(Option<T>) + 'static) -> Self {
        Self(Some(Box::new(answer)))
    }

    /// `Some` says yes (OK, Allow, the files picked); `None` says no.
    pub fn send(mut self, answer: Option<T>) {
        if let Some(f) = self.0.take() {
            f(answer);
        }
    }
}

impl<T> Drop for Reply<T> {
    fn drop(&mut self) {
        if let Some(f) = self.0.take() {
            f(None);
        }
    }
}

impl<T> fmt::Debug for Reply<T> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("Reply")
    }
}

/// A script's `alert`, `confirm` or `prompt`, or the page asking before it's left.
#[derive(Clone, Debug, PartialEq)]
pub enum Dialog {
    Alert,
    Confirm,
    /// `prompt`, with the text its field starts with.
    Prompt(String),
    /// A `beforeunload` handler asks; `reload` if the page is reloading rather than going.
    Leave {
        reload: bool,
    },
}

/// What a file input or a page's save asks for.
#[derive(Clone, Debug, PartialEq)]
pub enum Files {
    Open {
        many: bool,
    },
    Folder,
    /// Where to save, starting from the name the page gave.
    Save(String),
}

/// What a right-click landed on, at `x`, `y` in the page's logical pixels.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Menu {
    pub x: f32,
    pub y: f32,
    pub link: Option<String>,
    pub image: Option<String>,
    /// The page's selected text, empty if none.
    pub selection: String,
    /// Whether it landed in a field the user can type in.
    pub editable: bool,
}

/// How a download went: started, saved, or not saved.
#[derive(Clone, Debug, PartialEq)]
pub enum Download {
    Started(String),
    Saved(PathBuf),
    Failed(String),
}

/// What to save a download as: the last part of the name the page suggested, so it can't climb out of the folder.
pub fn download_name(suggested: &str) -> String {
    let name = suggested.rsplit(['/', '\\']).next().unwrap_or_default().trim();
    if name.is_empty() || name == "." || name == ".." { "download".into() } else { name.into() }
}

/// `name` in `dir`, numbered as browsers do ("report (1).pdf") while `taken` says a path is in use.
pub fn free_path(dir: &Path, name: &str, taken: impl Fn(&Path) -> bool) -> PathBuf {
    let path = dir.join(name);
    if !taken(&path) {
        return path;
    }
    // A leading dot starts a hidden name, not its extension.
    let (stem, ext) = match name.rfind('.') {
        Some(i) if i > 0 => name.split_at(i),
        _ => (name, ""),
    };
    (1..).map(|n| dir.join(format!("{stem} ({n}){ext}"))).find(|p| !taken(p)).expect("some number is free")
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::cell::Cell;
    use std::rc::Rc;

    #[test]
    fn a_question_dropped_unanswered_answers_no_once() {
        let got = Rc::new(Cell::new(None));
        let seen = got.clone();
        drop(Reply::<()>::new(move |a| seen.set(Some(a.is_some()))));
        assert_eq!(got.get(), Some(false));

        let count = Rc::new(Cell::new(0));
        let c = count.clone();
        Reply::new(move |a: Option<String>| {
            assert_eq!(a.as_deref(), Some("hi"));
            c.set(c.get() + 1);
        })
        .send(Some("hi".into()));
        assert_eq!(count.get(), 1);
    }

    #[test]
    fn a_download_keeps_only_the_last_part_of_its_name() {
        assert_eq!(download_name("report.pdf"), "report.pdf");
        assert_eq!(download_name("../../.bashrc"), ".bashrc");
        assert_eq!(download_name("a\\b\\c.txt"), "c.txt");
        assert_eq!(download_name(" "), "download");
        assert_eq!(download_name(".."), "download");
    }

    #[test]
    fn a_taken_name_is_numbered_before_its_extension() {
        let dir = Path::new("/d");
        let taken = |names: &'static [&'static str]| move |p: &Path| names.iter().any(|n| p == dir.join(n));
        assert_eq!(free_path(dir, "a.pdf", taken(&[])), dir.join("a.pdf"));
        assert_eq!(free_path(dir, "a.pdf", taken(&["a.pdf", "a (1).pdf"])), dir.join("a (2).pdf"));
        assert_eq!(free_path(dir, "notes", taken(&["notes"])), dir.join("notes (1)"));
        assert_eq!(free_path(dir, ".env", taken(&[".env"])), dir.join(".env (1)"));
        assert_eq!(free_path(dir, "a.tar.gz", taken(&["a.tar.gz"])), dir.join("a.tar (1).gz"));
    }
}
