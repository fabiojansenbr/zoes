//! A machine's seats as a row of bars: those taken, the one the new session gets, and those free.

use agents::sandbox::Machine;
use gpui_kit::*;
use theme::*;

/// More would no longer be told apart; the count beside them says it.
const MOST: u32 = 16;

pub(crate) fn seats(m: &Machine, joining: bool) -> Option<Div> {
    let bar = |i: u32| {
        let bar = div().w(px(4.)).h(px(11.)).rounded(px(1.5));
        match i.cmp(&m.working) {
            std::cmp::Ordering::Less => bar.bg(TEXT_3),
            std::cmp::Ordering::Equal if joining => bar.bg(INDIGO),
            _ => bar.bg(FILL_4),
        }
    };
    (1..=MOST).contains(&m.seats).then(|| div().flex().flex_none().gap(px(2.)).children((0..m.seats).map(bar)))
}
