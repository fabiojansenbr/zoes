//! What a sidebar row shows of its sessions beside and under its title, as Settings › Details on each row picks.

use crate::status::Card;
use store::prefs::sidebar::Details;

#[derive(Debug, Default, PartialEq)]
pub(super) struct RowDetails {
    /// The line under the title, model first so a long branch is what gets cut off.
    pub(super) under: Option<String>,
    pub(super) diff: Option<(usize, usize)>,
    pub(super) age: Option<String>,
}

impl RowDetails {
    pub(super) fn new(on: Details, title: &str, branch: &str, cards: &[Card], diff: Option<(usize, usize)>, age: Option<String>) -> Self {
        let branch = (on.branch && !branch.is_empty() && branch != title).then(|| branch.to_string());
        let model = on.model.then(|| newest_model(cards)).flatten();
        let under: Vec<_> = model.into_iter().chain(branch).collect();
        Self { under: (!under.is_empty()).then(|| under.join(" \u{b7} ")), diff: diff.filter(|_| on.diff), age: age.filter(|_| on.time) }
    }
}

/// Newest by start: by last activity it would flip while two sessions work.
fn newest_model(cards: &[Card]) -> Option<String> {
    cards.iter().max_by_key(|c| c.created).map(|c| c.model.clone()).filter(|m| !m.is_empty())
}

#[cfg(test)]
mod tests {
    use super::RowDetails;
    use crate::status::{Card, card};
    use store::prefs::sidebar::Details;

    const NONE: Details = Details { model: false, time: false, branch: false, diff: false };

    fn session(model: &str, created: i64, at: i64) -> Card {
        Card { model: model.into(), created, at, ..card(&agents::Summary::default(), "/w") }
    }

    fn details(on: Details, title: &str) -> RowDetails {
        RowDetails::new(on, title, "fix-login", &[session("Opus 5.5", 1, 9), session("GPT-6", 2, 5)], Some((3, 1)), Some("5m".into()))
    }

    #[test]
    fn a_row_shows_only_the_details_whose_chips_are_on() {
        assert_eq!(details(NONE, "Fix login"), RowDetails::default());
        assert_eq!(details(Details { time: true, ..NONE }, "Fix login"), RowDetails { age: Some("5m".into()), ..Default::default() });
        assert_eq!(details(Details { diff: true, ..NONE }, "Fix login"), RowDetails { diff: Some((3, 1)), ..Default::default() });
        assert_eq!(details(Details { branch: true, ..NONE }, "Fix login").under.as_deref(), Some("fix-login"));
        assert_eq!(details(Details { branch: true, model: true, ..NONE }, "Fix login").under.as_deref(), Some("GPT-6 · fix-login"));
    }

    #[test]
    fn a_row_titled_by_its_branch_does_not_repeat_it() {
        assert_eq!(details(Details { branch: true, ..NONE }, "fix-login").under, None);
        assert_eq!(details(Details { branch: true, model: true, ..NONE }, "fix-login").under.as_deref(), Some("GPT-6"));
    }

    #[test]
    fn a_row_with_no_sessions_or_branch_has_no_line_under_its_title() {
        let on = Details { model: true, time: true, branch: true, diff: true };
        assert_eq!(RowDetails::new(on, "Local", "", &[], None, None), RowDetails::default());
    }
}
