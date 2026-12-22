//! How often a page paints. Chromium paints on its own clock, whether or not the app draws what it painted: with the
//! window on a workspace nothing shows, or minimized, every frame is still made and handed over. So a page whose
//! frames go undrawn paints slowly, and at its full rate again as soon as the app draws one.

use std::cell::Cell;

/// Frames a second a page paints while the app draws them.
const FULL: i32 = 60;
/// And while it doesn't: enough to keep the page current for an agent driving it.
const UNSEEN: i32 = 5;
/// Frames in a row left undrawn before the page slows: half a second of them, longer than the app's drawing stalls.
const PATIENCE: u32 = 30;

#[derive(Default)]
pub(super) struct Pace {
    undrawn: Cell<u32>,
    slow: Cell<bool>,
}

impl Pace {
    /// Frames a second the page paints at now.
    pub(super) fn rate(&self) -> i32 {
        if self.slow.get() { UNSEEN } else { FULL }
    }

    /// The page painted over a frame the app never drew. The rate to paint at from now on, when that changes it.
    pub(super) fn replaced(&self) -> Option<i32> {
        let undrawn = self.undrawn.get().saturating_add(1);
        self.undrawn.set(undrawn);
        (undrawn >= PATIENCE && !self.slow.replace(true)).then_some(UNSEEN)
    }

    /// The app drew the page. The rate to paint at from now on, when that changes it.
    pub(super) fn drawn(&self) -> Option<i32> {
        self.undrawn.set(0);
        self.slow.replace(false).then_some(FULL)
    }
}

#[cfg(test)]
mod tests {
    use super::{FULL, PATIENCE, Pace, UNSEEN};

    #[test]
    fn a_page_nobody_draws_slows_down_and_is_back_at_full_rate_once_drawn() {
        let pace = Pace::default();
        assert_eq!(pace.rate(), FULL);
        let changes: Vec<_> = (0..PATIENCE * 3).filter_map(|_| pace.replaced()).collect();
        assert_eq!(changes, [UNSEEN], "told once, however long it goes undrawn");
        assert_eq!(pace.rate(), UNSEEN);
        assert_eq!(pace.drawn(), Some(FULL));
        assert_eq!(pace.rate(), FULL);
        assert_eq!(pace.drawn(), None, "already at full rate");
    }

    #[test]
    fn frames_the_app_skips_between_draws_leave_the_page_at_full_rate() {
        let pace = Pace::default();
        for _ in 0..PATIENCE * 4 {
            assert_eq!(pace.replaced(), None);
            assert_eq!(pace.replaced(), None);
            assert_eq!(pace.drawn(), None);
        }
        assert_eq!(pace.rate(), FULL);
    }
}
