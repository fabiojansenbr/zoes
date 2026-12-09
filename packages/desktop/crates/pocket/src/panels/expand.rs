use super::Panels;
use super::frame::Drawing;
use gpui_kit::*;
use std::time::{Duration, Instant};
use theme::*;
use workspace::tree::{PaneId, Rect};

const EXPAND: Duration = Duration::from_millis(360);
const RESTORE: Duration = Duration::from_millis(320);
const FADE: Duration = Duration::from_millis(200);

/// A pane flying between its slot and the whole pane card, as it expands or gives the card back.
pub(super) struct Flip {
    pub(super) pane: PaneId,
    expanding: bool,
    started: Instant,
}

impl Flip {
    /// The flip for a zoom going from `was` to `now`, if it is one a pane flies for: into the card or out of it, not from one pane straight to another.
    pub(super) fn of(was: Option<PaneId>, now: Option<PaneId>, at: Instant) -> Option<Self> {
        match (was, now) {
            (None, Some(pane)) => Some(Self { pane, expanding: true, started: at }),
            (Some(pane), None) => Some(Self { pane, expanding: false, started: at }),
            _ => None,
        }
    }

    fn length(&self) -> Duration {
        if self.expanding { EXPAND } else { RESTORE }
    }

    pub(super) fn done(&self, now: Instant) -> bool {
        now - self.started >= self.length()
    }
}

/// Where a pane flying between `slot` and `card` is, `since` it set off, on the design's cubic-bezier(.32, .72, 0, 1).
fn flight(slot: Rect, card: Rect, expanding: bool, since: Duration) -> Rect {
    let length = if expanding { EXPAND } else { RESTORE };
    let k = ui::ease::cubic_bezier(0.32, 0.72, 0., 1.)(since.as_secs_f32() / length.as_secs_f32());
    let (from, to) = if expanding { (slot, card) } else { (card, slot) };
    let mix = |a: f32, b: f32| a + (b - a) * k;
    Rect { x: mix(from.x, to.x), y: mix(from.y, to.y), w: mix(from.w, to.w), h: mix(from.h, to.h) }
}

/// How visible the panes the flying one leaves behind are, `since` it set off: they fade out under an expanding pane and back in as it returns.
fn others(expanding: bool, since: Duration) -> f32 {
    let t = ui::ease::cubic_bezier(0., 0., 0.58, 1.)(since.as_secs_f32() / FADE.as_secs_f32());
    if expanding { 1. - t } else { t }
}

impl Panels {
    /// The tree with the flying pane's slot left empty and the rest fading, under the pane in flight.
    /// The pane lays out at the size it lands at and the box clips it, so a terminal in it resizes once rather than every frame.
    pub(super) fn flip_view(&mut self, draw: &mut Drawing, tree: &str, fill: Hsla, window: &mut Window, cx: &mut Context<Self>) -> Option<AnyElement> {
        let (pane, expanding, since) = {
            let f = self.flip.as_ref()?;
            (f.pane, f.expanding, Instant::now() - f.started)
        };
        let (root, shown, slot) = {
            let t = &self.workspaces.read(cx).get(tree)?.tree;
            (t.root.clone(), t.pane(pane)?.clone(), t.layout(self.bounds).into_iter().find(|(p, _)| *p == pane)?.1)
        };
        let b = self.bounds;
        // Inside the card's 1px border.
        let card = Rect { x: 0., y: 0., w: b.w - 2., h: b.h - 2. };
        let slot = Rect { x: slot.x - b.x, y: slot.y - b.y, w: slot.w.min(card.w), h: slot.h.min(card.h) };
        let lands = if expanding { card } else { slot };
        let at = flight(slot, card, expanding, since);
        let flying = self.pane_view(draw, tree, &shown, window, cx);
        let rest = self.node_view(draw, tree, &root, Vec::new(), window, cx);
        let flying = div()
            .absolute()
            .left(px(at.x))
            .top(px(at.y))
            .w(px(at.w))
            .h(px(at.h))
            .overflow_hidden()
            .rounded(px(12.))
            .bg(fill)
            .border_1()
            .border_color(SEPARATOR)
            .child(div().w(px(lands.w)).h(px(lands.h)).flex().child(flying));
        window.request_animation_frame();
        Some(
            div()
                .relative()
                .size_full()
                .flex()
                .child(div().size_full().flex().opacity(others(expanding, since)).child(rest))
                // The panes left behind take no mouse while one flies over them.
                .child(div().absolute().inset_0().occlude())
                .child(flying)
                .into_any_element(),
        )
    }
}

#[cfg(test)]
mod tests {
    use super::{EXPAND, FADE, Flip, RESTORE, flight, others};
    use std::time::{Duration, Instant};
    use workspace::tree::Rect;

    const SLOT: Rect = Rect { x: 400., y: 0., w: 400., h: 300. };
    const CARD: Rect = Rect { x: 0., y: 0., w: 800., h: 600. };

    #[test]
    fn an_expanding_pane_flies_from_its_slot_to_the_card_and_back() {
        assert_eq!(flight(SLOT, CARD, true, Duration::ZERO), SLOT);
        assert_eq!(flight(SLOT, CARD, true, EXPAND), CARD);
        assert_eq!(flight(SLOT, CARD, false, Duration::ZERO), CARD);
        assert_eq!(flight(SLOT, CARD, false, RESTORE), SLOT);
        let mid = flight(SLOT, CARD, true, EXPAND / 2);
        assert!(mid.x < SLOT.x && mid.x > CARD.x && mid.w > SLOT.w && mid.w < CARD.w);
    }

    #[test]
    fn the_panes_left_behind_fade_out_as_one_expands_and_back_as_it_returns() {
        assert_eq!([others(true, Duration::ZERO), others(true, FADE)], [1., 0.]);
        assert_eq!([others(false, Duration::ZERO), others(false, FADE * 2)], [0., 1.]);
    }

    #[test]
    fn a_pane_flies_only_into_the_card_or_out_of_it() {
        let at = Instant::now();
        assert!(Flip::of(None, Some(1), at).is_some_and(|f| f.pane == 1 && f.expanding));
        assert!(Flip::of(Some(1), None, at).is_some_and(|f| f.pane == 1 && !f.expanding));
        assert!(Flip::of(Some(1), Some(2), at).is_none() && Flip::of(None, None, at).is_none());
    }
}
