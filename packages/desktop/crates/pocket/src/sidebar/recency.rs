//! The order the bottom bar's sidebar lists projects and their threads in when sorted by recent activity: those with an
//! agent at work first, the one that began last on top, then the rest from the last one touched to the first.

use crate::desktop::Desktop;
use crate::sidebar::row_of;
use crate::spaces::unadded;
use crate::status::{Card, Status};
use gpui_kit::*;
use std::cmp::Reverse;
use std::collections::HashMap;
use std::time::{Duration, Instant, SystemTime};
use store::prefs::sidebar::Pages;
use store::sections::Sort;

/// How long a row stays among the working ones after its agent stops: a turn can end moments before the next begins,
/// and the row would drop down the list and jump back.
const GRACE: Duration = Duration::from_secs(2);

pub(super) fn orders(pages: Pages, sort: Sort) -> bool {
    pages == Pages::Bottom && sort == Sort::Recent
}

/// A project by its id, a thread without a project included, or a tree by its key; apart, as a project's own Local has
/// its path.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub(crate) enum Key {
    Project(String),
    Tree(String),
}

/// What a row's sessions are doing now.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub(crate) struct Seen {
    working: bool,
    /// One waits on the user or failed, so nothing is about to start again by itself.
    stuck: bool,
    /// When they last moved, in milliseconds.
    at: i64,
}

impl Seen {
    fn of(card: &Card, offline: bool) -> Self {
        // A machine that can't be reached has nothing working, as its rows' marks say.
        Self { working: card.status == Status::Working && !offline, stuck: matches!(card.status, Status::NeedsYou | Status::Failed), at: card.at }
    }

    fn and(self, other: Self) -> Self {
        Self { working: self.working || other.working, stuck: self.stuck || other.stuck, at: self.at.max(other.at) }
    }
}

#[derive(Default)]
struct Place {
    working: bool,
    /// Which observation it began working in, as the time its sessions last moved changes all through a turn.
    began: u64,
    at: i64,
    /// Its agent stopped, and it leaves the working rows then.
    leaves: Option<Instant>,
}

/// Where each row goes, from what was last observed.
#[derive(Default)]
pub(crate) struct Recency {
    places: HashMap<Key, Place>,
    observed: u64,
}

impl Recency {
    /// Notes what every row does `now`; true when a row began its `GRACE`, after which the rows must be observed again.
    fn observe(&mut self, seen: HashMap<Key, Seen>, now: Instant) -> bool {
        self.observed += 1;
        self.places.retain(|key, _| seen.contains_key(key));
        let mut waits = false;
        for (key, seen) in seen {
            let place = self.places.entry(key).or_default();
            place.at = seen.at;
            if seen.working {
                if !place.working {
                    place.began = self.observed;
                }
                (place.working, place.leaves) = (true, None);
            } else if place.working {
                let leaves = *place.leaves.get_or_insert_with(|| {
                    waits |= !seen.stuck;
                    now + GRACE
                });
                if seen.stuck || now >= leaves {
                    (place.working, place.leaves) = (false, None);
                }
            }
        }
        waits
    }

    /// In Focus a fresh reply should not fall below older running projects when GRACE expires.
    /// Only order the projects this way. Threads and the full list keep their working-first order.
    pub(super) fn sort_projects(&self, projects: &mut [String], focus: bool) {
        if focus {
            projects.sort_by_cached_key(|id| Reverse(self.places.get(&Key::Project(id.clone())).map_or(0, |p| p.at)));
        } else {
            self.sort(projects, |id| Key::Project(id.clone()));
        }
    }

    /// Orders `rows`; ones never observed go last, as they came.
    pub(super) fn sort<T>(&self, rows: &mut [T], key: impl Fn(&T) -> Key) {
        rows.sort_by_cached_key(|row| match self.places.get(&key(row)) {
            Some(p) if p.working => (0, Reverse(p.began as i64)),
            Some(p) => (1, Reverse(p.at)),
            None => (1, Reverse(0)),
        });
    }
}

/// Adds what one of a row's sessions does.
fn note(seen: &mut HashMap<Key, Seen>, row: Key, now: Seen) {
    seen.entry(row).and_modify(|s| *s = s.and(now)).or_insert(now);
}

pub(super) fn made_ms(created: Option<SystemTime>) -> i64 {
    created.and_then(|at| at.duration_since(SystemTime::UNIX_EPOCH).ok()).map_or(0, |d| d.as_millis() as i64)
}

/// Places a tree no session ran in by when it was made, which moves its `project` too; the main one, as old as the
/// project, only while nothing else tells when that moved. Called once every session is noted.
fn note_made(seen: &mut HashMap<Key, Seen>, project: &Key, tree: git::Worktree) {
    let row = Key::Tree(tree.path);
    if seen.contains_key(&row) {
        return;
    }
    let made = Seen { at: made_ms(tree.created), ..Seen::default() };
    seen.insert(row, made);
    if !tree.main || !seen.contains_key(project) {
        note(seen, project.clone(), made);
    }
}

impl Desktop {
    /// Hands the sidebar what each project and thread does, for the order it lists them in; under every sort, so picking
    /// recent activity starts from what they do now.
    pub(super) fn sync_recency(&self, cx: &mut Context<Self>) {
        if self.has_rail() {
            return;
        }
        let mut seen: HashMap<Key, Seen> = HashMap::new();
        for project in self.aside.merges.projects() {
            let id = Key::Project(project.id.clone());
            for checkout in &project.checkouts {
                let offline = self.space_offline(&crate::spaces::space_of(checkout));
                let listed = self.agents.projects.get(checkout).map(Vec::as_slice);
                for card in self.cards(checkout, cx) {
                    let now = Seen::of(&card, offline);
                    let tree =
                        if card.local.is_empty() { row_of(self.tree_of(&card.cwd, cx), listed, || self.tree_of(checkout, cx)) } else { Some(card.local) };
                    tree.into_iter().for_each(|tree| note(&mut seen, Key::Tree(tree), now));
                    note(&mut seen, id.clone(), now);
                }
            }
            for tree in project.checkouts.iter().flat_map(|c| self.trees_shown(c, cx).unwrap_or_default()) {
                note_made(&mut seen, &id, tree);
            }
        }
        for thread in self.store.scratches().into_iter().chain(unadded(self.projects(cx), &self.store.projects)) {
            let offline = self.space_offline(&crate::spaces::space_of(&thread));
            self.cards(&thread, cx).iter().for_each(|card| note(&mut seen, Key::Project(thread.clone()), Seen::of(card, offline)));
        }
        let waits = self.sidebar.update(cx, |s, _| s.recency.observe(seen, Instant::now()));
        if waits {
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(GRACE + Duration::from_millis(50)).await;
                this.update(cx, |_, cx| cx.notify()).ok();
            })
            .detach();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{GRACE, Key, Recency, Seen, note_made, orders};
    use std::collections::HashMap;
    use std::time::{Duration, Instant, SystemTime};
    use store::prefs::sidebar::Pages;
    use store::sections::Sort;

    const IDLE: Seen = Seen { working: false, stuck: false, at: 0 };
    const WORKING: Seen = Seen { working: true, ..IDLE };
    const STUCK: Seen = Seen { stuck: true, ..IDLE };

    fn observe(recency: &mut Recency, seen: &[(&str, Seen)], now: Instant) -> bool {
        recency.observe(seen.iter().map(|(key, seen)| (Key::Project(key.to_string()), *seen)).collect(), now)
    }

    fn order(recency: &Recency, rows: &[&str]) -> String {
        let mut rows = rows.to_vec();
        recency.sort(&mut rows, |r| Key::Project(r.to_string()));
        rows.concat()
    }

    fn at(at: i64) -> Seen {
        Seen { at, ..IDLE }
    }

    #[test]
    fn only_recent_activity_in_the_bottom_bar_takes_the_order_from_the_user() {
        let by = |pages| [Sort::Manual, Sort::Name, Sort::Recent].map(|sort| orders(pages, sort));
        assert_eq!((by(Pages::Bottom), by(Pages::Rail)), ([false, false, true], [false; 3]));
    }

    #[test]
    fn working_rows_come_first_then_the_rest_from_the_last_touched() {
        let mut r = Recency::default();
        observe(&mut r, &[("a", at(5)), ("b", at(9)), ("c", Seen { at: 1, ..WORKING })], Instant::now());
        assert_eq!(order(&r, &["a", "b", "c"]), "cba");
    }

    #[test]
    fn focus_keeps_a_fresh_reply_above_older_work_after_the_grace_period() {
        let (mut r, now) = (Recency::default(), Instant::now());
        observe(&mut r, &[("a", WORKING), ("b", WORKING)], now);
        let finished = [("a", Seen { at: 5, ..WORKING }), ("b", at(9))];
        observe(&mut r, &finished, now);
        observe(&mut r, &finished, now + GRACE);
        let mut projects = ["a".to_string(), "b".to_string()];
        r.sort_projects(&mut projects, true);
        assert_eq!(projects, ["b", "a"]);
        r.sort_projects(&mut projects, false);
        assert_eq!(projects, ["a", "b"]);
    }

    #[test]
    fn rows_without_a_session_go_last_in_the_order_they_came() {
        let mut r = Recency::default();
        observe(&mut r, &[("c", at(5))], Instant::now());
        assert_eq!(order(&r, &["b", "a", "c"]), "cba");
    }

    #[test]
    fn the_row_that_began_working_last_leads_and_keeps_its_place_as_others_move() {
        let (mut r, now) = (Recency::default(), Instant::now());
        observe(&mut r, &[("a", WORKING), ("b", IDLE)], now);
        observe(&mut r, &[("a", WORKING), ("b", WORKING)], now);
        assert_eq!(order(&r, &["a", "b"]), "ba");
        observe(&mut r, &[("a", Seen { at: 99, ..WORKING }), ("b", WORKING)], now);
        assert_eq!(order(&r, &["a", "b"]), "ba", "news from a working row doesn't reorder them");
    }

    #[test]
    fn a_row_between_two_turns_keeps_its_place() {
        let (mut r, now) = (Recency::default(), Instant::now());
        observe(&mut r, &[("a", at(9)), ("b", WORKING)], now);
        assert!(observe(&mut r, &[("a", at(9)), ("b", IDLE)], now), "asks to be observed again");
        assert!(!observe(&mut r, &[("a", at(9)), ("b", IDLE)], now + GRACE / 2), "once");
        assert_eq!(order(&r, &["a", "b"]), "ba");
        observe(&mut r, &[("a", at(9)), ("b", WORKING)], now + GRACE / 2);
        observe(&mut r, &[("a", at(9)), ("b", WORKING)], now + GRACE * 2);
        assert_eq!(order(&r, &["a", "b"]), "ba");
    }

    #[test]
    fn a_row_whose_agent_stopped_joins_the_rest_after_a_moment() {
        let (mut r, now) = (Recency::default(), Instant::now());
        observe(&mut r, &[("a", at(9)), ("b", WORKING)], now);
        observe(&mut r, &[("a", at(9)), ("b", IDLE)], now);
        observe(&mut r, &[("a", at(9)), ("b", IDLE)], now + GRACE);
        assert_eq!(order(&r, &["a", "b"]), "ab");
    }

    #[test]
    fn a_row_that_asks_or_failed_leaves_the_working_ones_at_once() {
        let (mut r, now) = (Recency::default(), Instant::now());
        observe(&mut r, &[("a", at(9)), ("b", WORKING)], now);
        assert!(!observe(&mut r, &[("a", at(9)), ("b", STUCK)], now));
        assert_eq!(order(&r, &["a", "b"]), "ab");
    }

    #[test]
    fn a_projects_own_local_is_told_from_the_project() {
        let mut r = Recency::default();
        r.observe([(Key::Project("/p".into()), WORKING), (Key::Tree("/p".into()), IDLE), (Key::Tree("/wt".into()), WORKING)].into(), Instant::now());
        let mut rows = vec!["/p", "/wt"];
        r.sort(&mut rows, |r| Key::Tree(r.to_string()));
        assert_eq!(rows, ["/wt", "/p"]);
    }

    #[test]
    fn a_tree_no_session_ran_in_goes_by_when_it_was_made_and_the_main_one_does_not_move_its_project() {
        let tree = |path: &str, main, secs| git::Worktree {
            path: path.into(),
            branch: "b".into(),
            main,
            made: false,
            created: Some(SystemTime::UNIX_EPOCH + Duration::from_secs(secs)),
        };
        let (project, used) = (Key::Project("p".into()), Key::Tree("/used".into()));
        let mut seen = HashMap::from([(project.clone(), at(5)), (used.clone(), at(5))]);
        note_made(&mut seen, &project, tree("/used", false, 9));
        note_made(&mut seen, &project, tree("/p", true, 9));
        assert_eq!((seen[&used], seen[&project]), (at(5), at(5)));
        note_made(&mut seen, &project, tree("/new", false, 7));
        assert_eq!((seen[&Key::Tree("/new".into())], seen[&project]), (at(7000), at(7000)));
    }
}
