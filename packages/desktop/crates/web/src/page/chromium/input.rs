//! How GPUI's input reads to Chromium, and how a `<select>`'s popup goes over the page's picture.

use crate::{Button, Mods};

/// Chromium's virtual key code for a GPUI key name: letters and digits are their uppercase ASCII, as on Windows.
pub(super) fn vkey(key: &str) -> i32 {
    match key {
        "backspace" => 0x08,
        "tab" => 0x09,
        "enter" => 0x0D,
        "shift" => 0x10,
        "control" => 0x11,
        "alt" => 0x12,
        "escape" => 0x1B,
        "space" => 0x20,
        "pageup" => 0x21,
        "pagedown" => 0x22,
        "end" => 0x23,
        "home" => 0x24,
        "left" => 0x25,
        "up" => 0x26,
        "right" => 0x27,
        "down" => 0x28,
        "insert" => 0x2D,
        "delete" => 0x2E,
        ";" => 0xBA,
        "=" => 0xBB,
        "," => 0xBC,
        "-" => 0xBD,
        "." => 0xBE,
        "/" => 0xBF,
        "`" => 0xC0,
        "[" => 0xDB,
        "\\" => 0xDC,
        "]" => 0xDD,
        "'" => 0xDE,
        k if k.len() == 1 && k.as_bytes()[0].is_ascii_alphanumeric() => k.as_bytes()[0].to_ascii_uppercase() as i32,
        k => match k.strip_prefix('f').and_then(|n| n.parse::<i32>().ok()) {
            Some(n @ 1..=24) => 0x6F + n,
            _ => 0,
        },
    }
}

/// The character a key types on its own, which Chromium wants as a char event besides the key: GPUI hands these to no
/// input handler.
pub(super) fn char_of(key: &str) -> Option<u16> {
    match key {
        "enter" => Some(0x0D),
        "tab" => Some(0x09),
        _ => None,
    }
}

/// CEF's event flags (`cef_event_flags_t`) for the modifiers and the mouse button held.
pub(super) fn flags(mods: Mods, held: Option<Button>) -> u32 {
    let mut f = 0;
    for (on, bit) in [(mods.shift, 1), (mods.control, 2), (mods.alt, 3), (mods.platform, 7)] {
        if on {
            f |= 1 << bit;
        }
    }
    f | match held {
        Some(Button::Left) => 1 << 4,
        Some(Button::Middle) => 1 << 5,
        Some(Button::Right) => 1 << 6,
        None => 0,
    }
}

/// Copies `popup`, `pw` pixels wide, onto `view` with its top left at device pixel (`x`, `y`), clipped to the view.
pub(super) fn composite(view: &mut [u8], vw: usize, popup: &[u8], pw: usize, x: i64, y: i64) {
    if vw == 0 || pw == 0 {
        return;
    }
    let (vh, ph) = (view.len() / 4 / vw, popup.len() / 4 / pw);
    let left = x.max(0);
    let skip = (left - x) as usize;
    let right = (x + pw as i64).min(vw as i64);
    if right <= left {
        return;
    }
    let n = (right - left) as usize;
    for row in 0..ph {
        let vy = y + row as i64;
        if vy < 0 || vy >= vh as i64 {
            continue;
        }
        let src = (row * pw + skip) * 4;
        let dst = (vy as usize * vw + left as usize) * 4;
        view[dst..dst + n * 4].copy_from_slice(&popup[src..src + n * 4]);
    }
}

#[cfg(test)]
mod tests {
    use super::{composite, flags, vkey};
    use crate::{Button, Mods};

    #[test]
    fn keys_read_as_the_codes_chromium_knows() {
        assert_eq!(vkey("a"), 0x41);
        assert_eq!(vkey("Z"), 0x5A);
        assert_eq!(vkey("7"), 0x37);
        assert_eq!(vkey("enter"), 0x0D);
        assert_eq!(vkey("f5"), 0x74);
        assert_eq!(vkey("/"), 0xBF);
        assert_eq!(vkey("f99"), 0);
        assert_eq!(vkey("é"), 0);
        assert_eq!(vkey("fn"), 0);
    }

    #[test]
    fn modifiers_and_the_held_button_become_event_flags() {
        assert_eq!(flags(Mods::default(), None), 0);
        assert_eq!(flags(Mods { shift: true, control: true, ..Mods::default() }, None), 0b110);
        assert_eq!(flags(Mods { platform: true, ..Mods::default() }, Some(Button::Left)), 0b1001_0000);
    }

    #[test]
    fn a_popup_draws_over_the_page_clipped_to_its_edges() {
        let px = |v: u8| [v; 4];
        let mut view: Vec<u8> = [0u8; 4 * 3 * 2].to_vec(); // 3×2
        let popup: Vec<u8> = [px(1), px(2), px(3), px(4)].concat(); // 2×2
        composite(&mut view, 3, &popup, 2, 2, 1);
        let at = |x: usize, y: usize| view[(y * 3 + x) * 4];
        assert_eq!((at(2, 1), at(1, 1), at(2, 0)), (1, 0, 0));
        let mut view = vec![0u8; 4 * 3 * 2];
        composite(&mut view, 3, &popup, 2, -1, -1);
        assert_eq!(view[0], 4);
    }
}
