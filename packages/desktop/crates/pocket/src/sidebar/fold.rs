use gpui_kit::*;
use std::borrow::Borrow;
use std::collections::HashMap;
use std::hash::Hash;
use std::time::{Duration, Instant};
use theme::SPRING;

pub(super) const BOUNCE: SpringConfig = SpringConfig { damping: SPRING.damping * 0.7, ..SPRING };

/// Long enough for both springs to settle, so a fold's rows stay drawn until it has closed over them.
pub(super) const SHUTTING: Duration = Duration::from_millis(500);

/// A sidebar fold: a project's trees, a group's projects, Pinned, Chats, or a status lane; and in the Active list a
/// project's working or quiet rows, the shelf of what is quiet, or the trees of a project on it.
#[derive(Clone, PartialEq, Eq, Hash)]
pub(crate) enum Fold {
    Project(String),
    Group(u32),
    Pinned,
    Scratch,
    Lane(store::sections::Lane),
    Working(String),
    Quiet(String),
    Shelf,
    Shelved(String),
}

/// Folds shut a moment ago.
pub(crate) struct Closing<K = Fold>(HashMap<K, Instant>);

impl<K> Default for Closing<K> {
    fn default() -> Self {
        Self(HashMap::new())
    }
}

impl<K: Eq + Hash> Closing<K> {
    pub(crate) fn start(&mut self, fold: K) {
        self.0.retain(|_, at| at.elapsed() < SHUTTING);
        self.0.insert(fold, Instant::now());
    }

    /// Whether `fold`'s rows are drawn: it is open, or still shutting.
    pub(crate) fn drawn<Q: Eq + Hash + ?Sized>(&self, fold: &Q, open: bool) -> bool
    where
        K: Borrow<Q>,
    {
        open || self.0.get(fold).is_some_and(|at| at.elapsed() < SHUTTING)
    }
}

/// The height of `heights` stacked `gap` apart; nothing when empty.
pub(super) fn stacked(heights: impl IntoIterator<Item = f32>, gap: f32) -> f32 {
    let (n, sum) = heights.into_iter().fold((0, 0.), |(n, sum), h| (n + 1, sum + h));
    if n == 0 { 0. } else { sum + gap * (n - 1) as f32 }
}

/// `rows` springing open to `height` and shut to nothing, clipped while they move; wrapped, since a height can't clip its own padding.
pub(super) fn springing(id: impl Into<ElementId>, open: bool, height: f32, rows: Div) -> SpringAnimationElement<Div> {
    div().flex().flex_col().child(rows).with_spring(id, SpringAnimation::new(SPRING).to(open), move |d, t| reveal(d, height, t.0))
}

pub(super) fn reveal(rows: Div, height: f32, progress: f32) -> Div {
    let (clip, rebound) = dimensions(height, progress);
    let rows = rows.mb(px(rebound));
    if let Some(h) = clip { rows.h(px(h)).overflow_hidden() } else { rows }
}

fn dimensions(height: f32, progress: f32) -> (Option<f32>, f32) {
    let visible = progress.clamp(0., 1.);
    // Cap the rebound so a tall group can't push its neighbours far away.
    let rebound = (progress - visible) * height.min(2. * ui::SIDEBAR_ROW_H);
    ((visible < 1.).then_some(height * visible), rebound)
}

#[cfg(test)]
mod tests {
    use super::{Closing, Fold, dimensions, stacked};

    #[test]
    fn a_folding_group_clips_its_rows_and_bounds_the_rebound_at_both_ends() {
        let cap = ui::SIDEBAR_ROW_H / 2.;
        assert_eq!(dimensions(400., -0.25), (Some(0.), -cap));
        assert_eq!(dimensions(400., 0.5), (Some(200.), 0.));
        assert_eq!(dimensions(400., 1.), (None, 0.));
        assert_eq!(dimensions(400., 1.25), (None, cap));
        assert_eq!(dimensions(32., 1.25), (None, 8.));
    }

    #[test]
    fn a_fold_just_shut_keeps_its_rows_drawn_and_others_stay_hidden() {
        let mut closing = Closing::default();
        closing.start(Fold::Group(1));
        assert!(closing.drawn(&Fold::Group(1), false));
        assert!(!closing.drawn(&Fold::Group(2), false));
        assert!(closing.drawn(&Fold::Pinned, true));
    }

    #[test]
    fn stacked_rows_add_a_gap_between_each_pair() {
        assert_eq!(stacked([28., 28., 28.], 1.), 86.);
        assert_eq!(stacked([], 1.), 0.);
    }
}
