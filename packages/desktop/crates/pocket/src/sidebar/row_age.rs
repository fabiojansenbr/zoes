//! How long ago a sidebar row's sessions last moved, as the row shows it at its right end.

use crate::status::Card;

const MINUTE_MS: i64 = 60_000;
const DAY_MS: i64 = 1440 * MINUTE_MS;
const WEEK_MS: i64 = 7 * DAY_MS;

/// How long ago the sessions in `cards` last moved, as a row of theirs shows it: none without one, nor while one works,
/// as its spinner says that already.
pub(super) fn row_age(cards: &[Card], state: Option<ui::State>, now_ms: i64) -> Option<String> {
    let at = cards.iter().map(|c| c.at).max()?;
    (state != Some(ui::State::Working)).then(|| age(at, now_ms))
}

/// How long ago `at` was, in its largest whole unit: "now", "5m", "3h", "2d" or "1w".
fn age(at: i64, now_ms: i64) -> String {
    match (now_ms - at).max(0) {
        a if a < MINUTE_MS => "now".into(),
        a if a < 60 * MINUTE_MS => format!("{}m", a / MINUTE_MS),
        a if a < DAY_MS => format!("{}h", a / (60 * MINUTE_MS)),
        a if a < WEEK_MS => format!("{}d", a / DAY_MS),
        a => format!("{}w", a / WEEK_MS),
    }
}

#[cfg(test)]
mod tests {
    use super::{DAY_MS, MINUTE_MS, WEEK_MS, age, row_age};
    use crate::status::{Card, Status};

    fn card(title: &str, status: Status, at: i64) -> Card {
        Card { title: title.into(), status, at, ..crate::status::card(&agents::Summary::default(), "/w") }
    }

    #[test]
    fn a_row_says_how_long_ago_its_newest_session_moved_unless_one_works() {
        let now = 1_000 * DAY_MS;
        let cards = [card("a", Status::Idle, now - 3 * 60 * MINUTE_MS), card("b", Status::Idle, now - 5 * MINUTE_MS)];
        assert_eq!(row_age(&cards, Some(ui::State::Idle(0, 0)), now).as_deref(), Some("5m"));
        assert_eq!(row_age(&cards[..1], None, now).as_deref(), Some("3h"));
        assert_eq!(row_age(&cards, Some(ui::State::Working), now), None);
        assert_eq!(row_age(&[], None, now), None);
    }

    #[test]
    fn an_age_reads_in_its_largest_whole_unit() {
        let now = 1_000 * WEEK_MS;
        let ago = |ms: i64| age(now - ms, now);
        assert_eq!([ago(30_000), ago(5 * MINUTE_MS), ago(3 * 60 * MINUTE_MS), ago(2 * DAY_MS), ago(15 * DAY_MS)], ["now", "5m", "3h", "2d", "2w"]);
        assert_eq!(age(now + 5_000, now), "now");
    }
}
