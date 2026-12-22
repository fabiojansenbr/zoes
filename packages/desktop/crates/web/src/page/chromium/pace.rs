//! How often a page paints. Chromium paints on its own clock, whether or not the app draws what it painted: with the
//! window on a workspace nothing shows, or minimized, every frame is still made and handed over. So a page whose
//! frames go undrawn paints slowly, and at its full rate again as soon as the app draws one. And a page the app
//! draws paints no more often than the app draws it, which is less often while the window is out of focus.

use std::cell::Cell;
use std::time::Duration;

/// Frames a second a page paints while the app draws them all.
const FULL: i32 = 60;
/// And while it draws none: enough to keep the page current for an agent driving it.
const UNSEEN: i32 = 5;
/// Frames in a row left undrawn before the page slows: half a second of them, longer than the app's drawing stalls.
const PATIENCE: u32 = 30;
/// How long the user's input to a page keeps it at its full rate under a limit: GPUI draws a window out of focus at
/// its full rate for as long after input.
const INPUT_HOLD: Duration = Duration::from_secs(1);

thread_local! {
    /// The most often the app draws a page now; see [`set_draw_limit`].
    static LIMIT: Cell<Option<u32>> = const { Cell::new(None) };
}

/// Tells pages the app draws them at most `per_second` times a second from now on, so they paint no more often; `None`
/// once it draws every frame again. Call on the main thread.
pub fn set_draw_limit(per_second: Option<u32>) {
    LIMIT.set(per_second);
}

/// Frames a second the app takes of a page it is drawing, `since_input` after the user's last input to that page, and
/// while an agent is `recording` it.
pub(super) fn seen(since_input: Option<Duration>, recording: bool) -> i32 {
    seen_under(LIMIT.get(), since_input, recording)
}

fn seen_under(limit: Option<u32>, since_input: Option<Duration>, recording: bool) -> i32 {
    match limit {
        // Each of a recording's 12 pictures a second waits for the page's next frame, and at 30 a second they fall behind.
        _ if recording => FULL,
        Some(limit) if since_input.is_none_or(|since| since >= INPUT_HOLD) => limit.clamp(1, FULL as u32) as i32,
        _ => FULL,
    }
}

#[derive(Default)]
pub(super) struct Pace {
    undrawn: Cell<u32>,
    slow: Cell<bool>,
    /// The rate the page was last given.
    given: Cell<i32>,
}

impl Pace {
    /// The rate a page opens at, the app drawing `seen` frames a second of one it draws.
    pub(super) fn opened(&self, seen: i32) -> i32 {
        let rate = self.rate(seen);
        self.given.set(rate);
        rate
    }

    /// The page painted, `over` a frame the app never drew, and `recording` while an agent records it; the app draws
    /// `seen` frames a second of a page it draws. The rate to paint at from now on, when that changes it.
    pub(super) fn painted(&self, over: bool, recording: bool, seen: i32) -> Option<i32> {
        // A recording takes the page's frames 12 times a second whether or not the app draws them.
        if recording {
            return self.drawn(seen);
        }
        if over { self.replaced(seen) } else { None }
    }

    /// The page painted over a frame the app never drew.
    fn replaced(&self, seen: i32) -> Option<i32> {
        let undrawn = self.undrawn.get().saturating_add(1);
        self.undrawn.set(undrawn);
        if undrawn >= PATIENCE {
            self.slow.set(true);
        }
        self.give(seen)
    }

    /// The app drew the page. The rate to paint at from now on, when that changes it.
    pub(super) fn drawn(&self, seen: i32) -> Option<i32> {
        self.undrawn.set(0);
        self.slow.set(false);
        self.give(seen)
    }

    fn rate(&self, seen: i32) -> i32 {
        if self.slow.get() { UNSEEN } else { seen }
    }

    fn give(&self, seen: i32) -> Option<i32> {
        let rate = self.rate(seen);
        (self.given.replace(rate) != rate).then_some(rate)
    }
}

#[cfg(test)]
mod tests {
    use super::{FULL, INPUT_HOLD, PATIENCE, Pace, UNSEEN, seen_under};

    #[test]
    fn a_page_nobody_draws_slows_down_and_is_back_at_full_rate_once_drawn() {
        let pace = Pace::default();
        assert_eq!(pace.opened(FULL), FULL);
        let changes: Vec<_> = (0..PATIENCE * 3).filter_map(|_| pace.replaced(FULL)).collect();
        assert_eq!(changes, [UNSEEN], "told once, however long it goes undrawn");
        assert_eq!(pace.drawn(FULL), Some(FULL));
        assert_eq!(pace.drawn(FULL), None, "already at full rate");
    }

    #[test]
    fn frames_the_app_skips_between_draws_leave_the_page_at_full_rate() {
        let pace = Pace::default();
        pace.opened(FULL);
        for _ in 0..PATIENCE * 4 {
            assert_eq!(pace.replaced(FULL), None);
            assert_eq!(pace.replaced(FULL), None);
            assert_eq!(pace.drawn(FULL), None);
        }
    }

    #[test]
    fn a_page_paints_no_more_often_than_the_app_draws_it() {
        let pace = Pace::default();
        pace.opened(FULL);
        assert_eq!(pace.drawn(30), Some(30), "the app began drawing less often");
        assert_eq!(pace.replaced(30), None);
        assert_eq!(pace.drawn(30), None, "told once");
        assert_eq!(pace.drawn(FULL), Some(FULL), "and every frame again");
    }

    #[test]
    fn a_page_nobody_draws_stays_slow_however_often_the_app_would_draw_it() {
        let pace = Pace::default();
        pace.opened(30);
        let changes: Vec<_> = (0..PATIENCE).filter_map(|_| pace.replaced(30)).collect();
        assert_eq!(changes, [UNSEEN]);
        assert_eq!(pace.replaced(FULL), None, "still undrawn");
        assert_eq!(pace.opened(FULL), UNSEEN, "a page opened again while undrawn");
        assert_eq!(pace.drawn(30), Some(30));
    }

    #[test]
    fn a_page_an_agent_records_keeps_its_rate_while_nobody_draws_it() {
        let pace = Pace::default();
        pace.opened(30);
        assert!((0..PATIENCE * 3).all(|_| pace.painted(true, true, 30).is_none()), "never slowed");
    }

    #[test]
    fn a_recording_brings_a_slowed_page_back_and_its_end_lets_it_slow_again() {
        let pace = Pace::default();
        pace.opened(FULL);
        (0..PATIENCE).for_each(|_| {
            pace.painted(true, false, FULL);
        });
        assert_eq!(pace.painted(true, true, FULL), Some(FULL), "at the first frame of the recording");
        let changes: Vec<_> = (0..PATIENCE).filter_map(|_| pace.painted(true, false, FULL)).collect();
        assert_eq!(changes, [UNSEEN]);
    }

    #[test]
    fn a_frame_the_app_drew_counts_for_nothing() {
        let pace = Pace::default();
        pace.opened(FULL);
        assert!((0..PATIENCE * 3).all(|_| pace.painted(false, false, FULL).is_none()));
    }

    #[test]
    fn the_users_input_keeps_a_page_at_its_full_rate_for_a_moment() {
        assert_eq!(seen_under(None, None, false), FULL);
        assert_eq!(seen_under(Some(30), None, false), 30);
        assert_eq!(seen_under(Some(30), Some(INPUT_HOLD / 2), false), FULL);
        assert_eq!(seen_under(Some(30), Some(INPUT_HOLD), false), 30);
        assert_eq!(seen_under(Some(240), None, false), FULL, "a page paints no faster than its full rate");
    }

    #[test]
    fn a_page_an_agent_records_paints_at_its_full_rate_under_a_limit() {
        assert_eq!(seen_under(Some(30), None, true), FULL);
    }
}
