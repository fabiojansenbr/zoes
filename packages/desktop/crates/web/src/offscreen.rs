//! What the app draws and sends for a page it draws itself ([`crate::OFFSCREEN`]).

/// A page's picture, `width` × `height` device pixels of BGRA, top row first.
pub struct Frame {
    pub width: u32,
    pub height: u32,
    pub bgra: Vec<u8>,
}

/// The modifier keys held, as GPUI reports them; `platform` is ⌘, or the Super key.
#[derive(Clone, Copy, Default, PartialEq, Debug)]
pub struct Mods {
    pub shift: bool,
    pub control: bool,
    pub alt: bool,
    pub platform: bool,
}

#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Button {
    Left,
    Middle,
    Right,
}

/// Input for a page the app draws. Points are in logical pixels from the page's top left.
#[derive(Clone, PartialEq, Debug)]
pub enum Input {
    Move {
        x: f32,
        y: f32,
        held: Option<Button>,
        mods: Mods,
    },
    /// The pointer left the page.
    Leave,
    Press {
        x: f32,
        y: f32,
        button: Button,
        clicks: usize,
        mods: Mods,
    },
    Release {
        x: f32,
        y: f32,
        button: Button,
        clicks: usize,
        mods: Mods,
    },
    /// Pixels to scroll by, positive toward the page's top left.
    Wheel {
        x: f32,
        y: f32,
        dx: f32,
        dy: f32,
        mods: Mods,
    },
    /// A key by its GPUI name (`a`, `enter`, `f5`).
    KeyDown {
        key: String,
        mods: Mods,
    },
    KeyUp {
        key: String,
        mods: Mods,
    },
    /// Text typed, or an input method's commit.
    Text(String),
    /// An input method's text being composed; empty ends it.
    Compose(String),
    /// Text pasted into the focused field, as one edit.
    Paste(String),
}

/// The pointer a page asks for over itself.
#[derive(Clone, Copy, Default, PartialEq, Debug)]
pub enum Cursor {
    #[default]
    Arrow,
    Hand,
    Text,
    Crosshair,
    ResizeColumn,
    ResizeRow,
    NotAllowed,
    Grab,
    Grabbing,
}
