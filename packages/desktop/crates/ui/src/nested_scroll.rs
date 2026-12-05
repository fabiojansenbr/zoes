//! A scroll area inside another one keeps the wheel until it reaches an end. GPUI's own scroll never stops the
//! event, so without this the outer area moves along with the inner one.

use gpui_kit::component::scroll::ScrollbarHandle;
use gpui_kit::*;
use std::cell::Cell;
use std::rc::Rc;
use std::time::{Duration, Instant};

/// The longest pause between wheel events of one gesture, momentum included.
const GESTURE_GAP: Duration = Duration::from_millis(500);

/// When a wheel last moved a scroll area. The outer area records its own, so an inner one leaves it the rest of a
/// gesture it took; the inner one keeps the last it owned, which lives as long as the area does.
pub type Wheeled = Rc<Cell<Option<Instant>>>;

/// The `on_scroll` listener for an outer scroll area tracking `scroll`, recording in `outer` each wheel that moved
/// it. One that didn't, at an end or on a page too short to scroll, mustn't keep an inner area from the wheel.
pub fn outer_wheel(scroll: &ScrollHandle, outer: &Wheeled) -> impl Fn(&ScrollEvent, &mut Window, &mut App) + 'static {
    let (scroll, outer) = (scroll.clone(), outer.clone());
    let before = Cell::new(clamped(&scroll));
    move |_, _, _| {
        if moved(before.get(), f32::from(scroll.offset().y), f32::from(scroll.max_offset().y)) {
            outer.set(Some(Instant::now()));
        }
        before.set(clamped(&scroll));
    }
}

/// The `on_scroll` listener for an inner area tracking `scroll`. It keeps the outer area still while the wheel moves
/// the inner one, and hands the outer the event once the inner one is at its end. A fling of the outer area's
/// (`outer`) that carries the inner one under the pointer stays the outer's, and the inner offset is put back.
pub fn inner_wheel<H: ScrollbarHandle + Clone>(scroll: &H, last: &Wheeled, outer: &Wheeled) -> impl Fn(&ScrollEvent, &mut Window, &mut App) + 'static {
    let (scroll, last, outer) = (scroll.clone(), last.clone(), outer.clone());
    let before = Cell::new(clamped(&scroll));
    move |e, _, cx| {
        let now = Instant::now();
        let began = e.touch_phase == TouchPhase::Started;
        if !owns(began, last.get(), outer.get(), now) {
            scroll.set_offset(point(px(0.), px(before.get())));
            return;
        }
        last.set(Some(now));
        if moved(before.get(), f32::from(scroll.offset().y), max_y(&scroll)) {
            cx.stop_propagation();
        }
        before.set(clamped(&scroll));
    }
}

fn max_y(s: &impl ScrollbarHandle) -> f32 {
    f32::from(s.content_size().height - s.viewport_bounds().size.height).max(0.)
}

fn clamped(s: &impl ScrollbarHandle) -> f32 {
    f32::from(s.offset().y).clamp(-max_y(s), 0.)
}

/// Whether a wheel moved the area's offset from `before` to `now`, given its `max` scroll: the area's own scroll
/// runs first and leaves `now` unclamped.
fn moved(before: f32, now: f32, max: f32) -> bool {
    now.clamp(-max, 0.) != before
}

/// Whether the inner area owns a wheel event: one that `began` a gesture, the rest of a gesture it owned `last`, or
/// any while the `outer` wheel is still.
fn owns(began: bool, last: Option<Instant>, outer: Option<Instant>, now: Instant) -> bool {
    let recent = |t: Option<Instant>| t.is_some_and(|t| now.duration_since(t) < GESTURE_GAP);
    began || recent(last) || !recent(outer)
}

#[cfg(test)]
mod tests {
    use super::{GESTURE_GAP, moved, owns};

    #[test]
    fn a_wheel_stays_in_the_inner_area_until_it_reaches_an_end() {
        assert!(moved(-40., -20., 100.), "scrolled up with rows above");
        assert!(moved(-10., 10., 100.), "reached the top on the way");
        assert!(!moved(0., 20., 100.), "already at the top");
        assert!(moved(-60., -80., 100.), "scrolled down with rows below");
        assert!(!moved(-100., -120., 100.), "already at the bottom");
        assert!(!moved(0., 20., 0.), "an area that doesn't scroll");
    }

    #[test]
    fn the_inner_area_leaves_the_outer_the_rest_of_its_gesture() {
        let t = std::time::Instant::now();
        let soon = t + GESTURE_GAP / 2;
        assert!(owns(false, None, None, t), "a wheel with no phase, the outer still");
        assert!(owns(false, None, Some(t), t + GESTURE_GAP), "a pause in a gesture over the inner area");
        assert!(!owns(false, None, Some(t), soon), "an outer fling arriving over the inner area");
        assert!(owns(true, None, Some(t), soon), "a new trackpad gesture over the inner area");
        assert!(owns(false, Some(t), Some(t), soon), "the rest of a gesture begun over the inner area, after an outer fling");
    }
}
