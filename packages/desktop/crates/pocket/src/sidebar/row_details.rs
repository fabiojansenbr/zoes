//! What a sidebar row shows of its sessions beside and under its title, as Settings › Details on each row picks.

use crate::status::Card;
use store::prefs::sidebar::Details;

#[derive(Clone, Debug, PartialEq)]
pub(crate) struct Under {
    /// The provider of the agent whose model it names.
    pub(super) agent: Option<String>,
    /// Model first, so a long branch is what gets cut off.
    pub(super) text: String,
}

#[derive(Debug, Default, PartialEq)]
pub(super) struct RowDetails {
    pub(super) under: Option<Under>,
    pub(super) diff: Option<(usize, usize)>,
    pub(super) age: Option<String>,
}

impl RowDetails {
    pub(super) fn new(on: Details, title: &str, branch: &str, cards: &[Card], diff: Option<(usize, usize)>, age: Option<String>) -> Self {
        let branch = (on.branch && !branch.is_empty() && branch != title).then(|| branch.to_string());
        let (agent, model) = on.model.then(|| newest_model(cards)).flatten().unzip();
        let text: Vec<_> = model.into_iter().chain(branch).collect();
        Self { under: (!text.is_empty()).then(|| Under { agent, text: text.join(" \u{b7} ") }), diff: diff.filter(|_| on.diff), age: age.filter(|_| on.time) }
    }
}

/// The provider and model of the newest by start: by last activity it would flip while two sessions work.
fn newest_model(cards: &[Card]) -> Option<(String, String)> {
    cards.iter().max_by_key(|c| c.created).map(|c| (c.provider.clone(), c.model.clone())).filter(|(_, m)| !m.is_empty())
}

#[cfg(test)]
mod tests {
    use super::{RowDetails, Under};
    use crate::status::{Card, card};
    use store::prefs::sidebar::Details;

    const NONE: Details = Details { model: false, time: false, branch: false, diff: false };

    fn session(provider: &str, model: &str, created: i64, at: i64) -> Card {
        Card { provider: provider.into(), model: model.into(), created, at, ..card(&agents::Summary::default(), "/w") }
    }

    fn details(on: Details, title: &str) -> RowDetails {
        RowDetails::new(on, title, "fix-login", &[session("claude", "Opus 5.5", 1, 9), session("codex", "GPT-6", 2, 5)], Some((3, 1)), Some("5m".into()))
    }

    fn under(agent: Option<&str>, text: &str) -> Option<Under> {
        Some(Under { agent: agent.map(Into::into), text: text.into() })
    }

    #[test]
    fn a_row_shows_only_the_details_whose_chips_are_on() {
        assert_eq!(details(NONE, "Fix login"), RowDetails::default());
        assert_eq!(details(Details { time: true, ..NONE }, "Fix login"), RowDetails { age: Some("5m".into()), ..Default::default() });
        assert_eq!(details(Details { diff: true, ..NONE }, "Fix login"), RowDetails { diff: Some((3, 1)), ..Default::default() });
        assert_eq!(details(Details { branch: true, ..NONE }, "Fix login").under, under(None, "fix-login"));
        assert_eq!(details(Details { branch: true, model: true, ..NONE }, "Fix login").under, under(Some("codex"), "GPT-6 · fix-login"));
    }

    #[test]
    fn a_row_titled_by_its_branch_does_not_repeat_it() {
        assert_eq!(details(Details { branch: true, ..NONE }, "fix-login").under, None);
        assert_eq!(details(Details { branch: true, model: true, ..NONE }, "fix-login").under, under(Some("codex"), "GPT-6"));
    }

    #[test]
    fn a_row_with_no_sessions_or_branch_has_no_line_under_its_title() {
        let on = Details { model: true, time: true, branch: true, diff: true };
        assert_eq!(RowDetails::new(on, "Local", "", &[], None, None), RowDetails::default());
    }
}
