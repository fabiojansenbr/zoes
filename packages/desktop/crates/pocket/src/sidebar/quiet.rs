use super::fold::Fold;
use super::recency::{GRACE, Key};
use super::sections::Kind;
use crate::desktop::Desktop;
use crate::status::{Card, Rank, Status};
use git::github::PrState;
use gpui_kit::*;
use std::collections::{HashMap, HashSet};
use std::time::Instant;
use store::sections::Pin;

/// Where the Active list puts a row or a project.
#[derive(Clone, Copy, Debug, PartialEq)]
pub(super) enum Stand {
    Listed,
    Quiet,
}

/// What decides where a row stands.
#[derive(Clone, Copy)]
struct Look {
    /// The user pinned it or keeps it active.
    held: bool,
    /// It is the open one.
    open: bool,
    status: Status,
    merged: bool,
    /// When it last moved, in milliseconds; `None` when nothing tells.
    at: Option<i64>,
}

impl Look {
    fn stand(self, rule: &Rule) -> Stand {
        let still = self.merged || self.at.is_some_and(|at| rule.now_ms - at > rule.quiet_ms);
        if self.status == Status::Idle && still && !self.held && !self.open { Stand::Quiet } else { Stand::Listed }
    }
}

struct Row {
    key: String,
    look: Look,
    /// It is listed under Pinned rather than in its project.
    apart: bool,
}

struct Project {
    id: String,
    /// The user pinned it, or what it holds isn't known yet.
    held: bool,
    open: bool,
    /// The user moved it to Quiet or back to Active, overriding the activity rule.
    manual: Option<Stand>,
    /// Its sessions, when it has them and no rows to list them in.
    own: Option<Look>,
    rows: Vec<Row>,
}

impl Project {
    /// The open one stays in its place, unless what is open there is listed under Pinned.
    fn stays(&self) -> bool {
        self.held || self.open && !self.rows.iter().any(|r| r.apart && r.look.open)
    }
}

struct Rule {
    now_ms: i64,
    quiet_ms: i64,
    /// A row is being renamed or dragged or has its menu open, so none leaves.
    busy: bool,
}

/// Where every row stands, from what was last observed.
#[derive(Default)]
pub(crate) struct Quiet {
    /// Whether the sidebar shows only the active rows.
    on: bool,
    stands: HashMap<Key, Stand>,
    /// When each row still listed stopped being active.
    leaving: HashMap<Key, Instant>,
    /// The pointer is over the list, where a row leaving would move the ones under it.
    hovered: bool,
    pub(super) total: usize,
    open: HashSet<Fold>,
}

impl Quiet {
    /// Where `key` goes in the list as it is shown now.
    pub(super) fn stand(&self, key: &Key) -> Stand {
        if self.on { self.stands.get(key).copied().unwrap_or(Stand::Listed) } else { Stand::Listed }
    }

    pub(super) fn is_open(&self, fold: &Fold) -> bool {
        self.open.contains(fold)
    }

    /// Opens or shuts `fold`; true when that shut it.
    fn toggle(&mut self, fold: &Fold) -> bool {
        let shut = self.open.remove(fold);
        if !shut {
            self.open.insert(fold.clone());
        }
        shut
    }

    /// True when rows waited for the pointer to leave the list.
    pub(super) fn point(&mut self, over: bool) -> bool {
        self.hovered = over;
        !over && !self.leaving.is_empty()
    }

    /// Lets the next observation fold rows at once, as the user asked for the change.
    pub(super) fn settle_now(&mut self) {
        self.stands.clear();
        self.leaving.clear();
    }

    /// Notes where every row stands `now`; true when one began leaving, after which the rows must be observed again.
    fn observe(&mut self, projects: &[Project], rule: &Rule, now: Instant) -> bool {
        let mut wanted: Vec<(Key, Stand)> = Vec::new();
        self.total = 0;
        for p in projects {
            let mut stands: Vec<Stand> = p.rows.iter().map(|r| r.look.stand(rule)).collect();
            if p.manual == Some(Stand::Listed) {
                stands.fill(Stand::Listed);
            }
            let mut active = match p.manual {
                Some(Stand::Listed) => true,
                Some(Stand::Quiet) => false,
                None => p.stays() || p.own.is_some_and(|look| look.stand(rule) == Stand::Listed),
            };
            for (row, stand) in p.rows.iter().zip(stands.iter().copied()) {
                if p.manual.is_none() {
                    active |= !row.apart && stand == Stand::Listed;
                }
                wanted.push((Key::Tree(row.key.clone()), stand));
            }
            wanted.push((Key::Project(p.id.clone()), if active { Stand::Listed } else { Stand::Quiet }));
            self.total += p.rows.len() + usize::from(p.own.is_some());
        }
        let was = std::mem::take(&mut self.stands);
        self.leaving.retain(|key, _| was.contains_key(key));
        let mut began = false;
        for (key, stand) in wanted {
            let leaves = stand != Stand::Listed && was.get(&key) == Some(&Stand::Listed);
            let stays = leaves && {
                let since = *self.leaving.entry(key.clone()).or_insert_with(|| {
                    began = true;
                    now
                });
                self.hovered || rule.busy || now - since < GRACE
            };
            if !stays {
                self.leaving.remove(&key);
            }
            self.stands.insert(key, if stays { Stand::Listed } else { stand });
        }
        began
    }
}

impl Desktop {
    /// Hands the sidebar where each row stands and how many rows the full list holds.
    pub(super) fn sync_quiet(&self, cx: &mut Context<Self>) {
        let sections = &self.store.sections;
        let rule = Rule {
            now_ms: crate::util::now_ms(),
            quiet_ms: sections.quiet_after.ms(),
            busy: self.row_menu.is_some() || self.sidebar.read(cx).rename.is_some() || cx.has_active_drag(),
        };
        let on = sections.active_only && self.sidebar.read(cx).query(cx).is_empty();
        let setups = self.setups_shown(cx);
        let ids = self.aside.merges.projects().iter().filter(|m| m.checkouts.iter().any(|c| self.admits_key(c))).map(|m| m.id.clone());
        let projects: Vec<Project> = ids.map(|id| self.observed(id, &setups, cx)).collect();
        let began = self.sidebar.update(cx, |s, _| {
            s.quiet.on = on;
            s.quiet.observe(&projects, &rule, Instant::now())
        });
        if began {
            super::recency::observe_again(cx);
        }
    }

    fn observed(&self, id: String, setups: &HashMap<String, String>, cx: &App) -> Project {
        let open = self.project.as_deref().filter(|p| self.aside.merges.id_of(p) == id);
        let place = open.and_then(|_| self.place(cx));
        let listed = self.project_rows(&id, cx);
        let mut cards = self.cards_by_row(&id, cx);
        let own = (listed.is_empty() && !cards.is_empty()).then(|| {
            let cards: Vec<Card> = cards.drain().flat_map(|(_, cards)| cards).collect();
            let offline = self.shown_checkouts(&id).all(|c| self.unreachable(c));
            self.quiet_look(&id, open.is_some(), Rank::new(0, &cards).marked(false, false, offline), &cards)
        });
        let rows: Vec<Row> = listed
            .into_iter()
            .map(|(checkout, row)| {
                let cards = cards.remove(&row.key).unwrap_or_default();
                let apart = self.tree_pinned(&checkout, &row.key);
                let here = open == Some(checkout.as_str()) && place.as_deref() == Some(row.key.as_str());
                let merged = row.kind == Kind::Worktree && self.prs.get(&row.key).is_some_and(|pr| pr.state == PrState::Merged);
                let rank = self.rank_of(&checkout, &row, &cards, setups, cx);
                // Its mark says it failed, which the sort's rank leaves out.
                let failed = self.sandbox_at(&row.key).is_some_and(|s| s.state == agents::sandbox::State::Failed);
                let look = Look { merged, ..self.quiet_look(&row.key, here, rank.marked(failed, false, false), &cards) };
                Row { key: row.key, look: Look { held: look.held || apart, ..look }, apart }
            })
            .collect();
        let pinned = self.store.sections.is_pinned(&Pin::Project(id.clone()));
        let unknown = rows.is_empty() && own.is_none() && self.shown_checkouts(&id).any(|c| self.listed_trees(c).is_none());
        let manual = if self.store.sections.project_active(&id) {
            Some(Stand::Listed)
        } else if self.store.sections.project_quiet(&id) {
            Some(Stand::Quiet)
        } else {
            None
        };
        Project { id, held: pinned || unknown, open: open.is_some(), manual, own, rows }
    }

    fn quiet_look(&self, key: &str, open: bool, rank: Rank, cards: &[Card]) -> Look {
        let held = cards.iter().any(|c| c.pinned) || self.store.sections.kept.contains(key);
        Look { held, open, status: rank.status, merged: false, at: Some(rank.at).filter(|at| *at > 0) }
    }

    /// The project's cards by the row they are listed in, each checkout's read once, as `tree_cards` reads them all again for every row.
    fn cards_by_row(&self, id: &str, cx: &App) -> HashMap<String, Vec<Card>> {
        let mut rows: HashMap<String, Vec<Card>> = HashMap::new();
        for checkout in self.shown_checkouts(id) {
            let listed = self.agents.projects.get(checkout).map(Vec::as_slice);
            for card in self.cards(checkout, cx) {
                rows.entry(self.row_key(&card, checkout, listed, cx).unwrap_or_default()).or_default().push(card);
            }
        }
        rows
    }

    pub(crate) fn settle_quiet(&self, cx: &mut Context<Self>) {
        self.sidebar.update(cx, |s, _| s.quiet.settle_now());
    }

    /// Whether `project` is in the Active list's Quiet shelf, by hand or by the activity rule.
    pub(super) fn project_quiet(&self, project: &str, cx: &App) -> bool {
        self.sidebar.read(cx).quiet.stand(&Key::Project(project.to_string())) == Stand::Quiet
    }

    /// Moves `project` to the Quiet shelf, or back to Active, by hand. The move is immediate and saved.
    pub(super) fn move_project_quiet(&mut self, project: &str, quiet: bool, cx: &mut Context<Self>) {
        self.store.sections.set_project_quiet(project, quiet);
        if quiet {
            // A pinned project stays above the shelf, so pinning it would fight the move.
            self.store.sections.pinned.retain(|pin| *pin != Pin::Project(project.to_string()));
        }
        self.store.save();
        self.sidebar.update(cx, |s, _| {
            s.quiet.settle_now();
            if quiet {
                s.quiet.open.insert(Fold::Shelf);
            }
        });
        self.sync_quiet(cx);
        cx.notify();
    }

    pub(crate) fn toggle_active_sessions(&mut self, _: &crate::actions::ToggleActiveSessions, _: &mut Window, cx: &mut Context<Self>) {
        self.store.sections.active_only = !self.store.sections.active_only;
        self.store.save();
        self.settle_quiet(cx);
        cx.notify();
    }

    pub(super) fn toggle_quiet_fold(&self, fold: &Fold, cx: &mut Context<Self>) {
        self.sidebar.update(cx, |s, cx| {
            if s.quiet.toggle(fold) {
                s.close(fold.clone(), cx);
            }
        });
        cx.notify();
    }
}

#[cfg(test)]
mod tests {
    use super::super::fold::Fold;
    use super::super::recency::{GRACE, Key};
    use super::{Look, Project, Quiet, Row, Rule, Stand};
    use crate::status::Status;
    use std::time::Instant;

    const DAY: i64 = 86_400_000;
    const NOW: i64 = 100 * DAY;
    const RULE: Rule = Rule { now_ms: NOW, quiet_ms: DAY, busy: false };
    const FRESH: Look = Look { held: false, open: false, status: Status::Idle, merged: false, at: Some(NOW) };
    const OLD: Look = Look { at: Some(NOW - 9 * DAY), ..FRESH };
    const WORKING: Look = Look { status: Status::Working, ..FRESH };

    fn project(id: &str, rows: &[(&str, Look)]) -> Project {
        let rows = rows.iter().map(|(key, look)| Row { key: key.to_string(), look: *look, apart: false }).collect();
        Project { id: id.into(), held: false, open: false, manual: None, own: None, rows }
    }

    fn shown() -> Quiet {
        Quiet { on: true, ..Quiet::default() }
    }

    fn tree(key: &str) -> Key {
        Key::Tree(key.into())
    }

    fn stands(q: &Quiet, keys: &[&str]) -> Vec<Stand> {
        keys.iter().map(|k| q.stand(&tree(k))).collect()
    }

    #[test]
    fn a_row_is_quiet_only_once_it_has_not_moved_for_longer_than_the_limit() {
        let at = |at| Look { at, ..FRESH }.stand(&RULE);
        assert_eq!([at(Some(NOW - DAY)), at(Some(NOW - DAY - 1))], [Stand::Listed, Stand::Quiet]);
        assert_eq!([at(Some(NOW + 9 * DAY)), at(None)], [Stand::Listed; 2], "a clock ahead of ours, or no time at all, hides nothing");
    }

    #[test]
    fn a_row_that_says_something_is_never_quiet_however_old_or_merged() {
        for status in [Status::NeedsYou, Status::Failed, Status::Done, Status::Working] {
            assert_ne!(Look { status, merged: true, ..OLD }.stand(&RULE), Stand::Quiet, "{status:?}");
        }
    }

    #[test]
    fn a_merged_row_is_quiet_at_once_and_a_held_one_is_always_listed() {
        assert_eq!(Look { merged: true, ..FRESH }.stand(&RULE), Stand::Quiet);
        assert_eq!(Look { merged: true, held: true, ..OLD }.stand(&RULE), Stand::Listed);
        assert_eq!(Look { held: true, ..WORKING }.stand(&RULE), Stand::Listed);
        assert_eq!(Look { merged: true, open: true, ..OLD }.stand(&RULE), Stand::Listed);
    }

    #[test]
    fn working_rows_stay_visible_when_a_second_one_starts() {
        let mut q = shown();
        q.observe(&[project("p", &[("a", WORKING), ("b", FRESH)])], &RULE, Instant::now());
        assert_eq!(stands(&q, &["a", "b"]), [Stand::Listed; 2]);
        let rows = [project("p", &[("a", WORKING), ("b", WORKING), ("c", OLD)])];
        let now = Instant::now();
        q.observe(&rows, &RULE, now);
        q.observe(&rows, &RULE, now + GRACE);
        assert_eq!(stands(&q, &["a", "b", "c"]), [Stand::Listed, Stand::Listed, Stand::Quiet]);
    }

    #[test]
    fn a_project_is_quiet_when_every_row_is_and_it_is_not_held() {
        let mut q = shown();
        let held = Project { held: true, ..project("held", &[("c", OLD)]) };
        let pinned_apart = Project { rows: vec![Row { key: "d".into(), look: Look { held: true, ..OLD }, apart: true }], ..project("apart", &[]) };
        let folder = |id: &str, look| Project { own: Some(look), ..project(id, &[]) };
        let all = [
            project("live", &[("a", WORKING), ("b", WORKING)]),
            project("old", &[("e", OLD)]),
            project("bare", &[]),
            held,
            pinned_apart,
            folder("new", FRESH),
            folder("stale", OLD),
        ];
        q.observe(&all, &RULE, Instant::now());
        let quiet: Vec<&str> = all.iter().map(|p| p.id.as_str()).filter(|id| q.stand(&Key::Project(id.to_string())) == Stand::Quiet).collect();
        assert_eq!(quiet, ["old", "bare", "apart", "stale"]);
        assert_eq!(q.total, 7, "rows and folders with sessions, not projects");
        assert_eq!(stands(&q, &["a", "b", "c", "d", "e"]), [Stand::Listed, Stand::Listed, Stand::Quiet, Stand::Listed, Stand::Quiet]);
    }

    #[test]
    fn a_manual_move_outranks_the_activity_rule_and_an_open_or_pinned_project() {
        let mut q = shown();
        let quiet = Project { manual: Some(Stand::Quiet), held: true, open: true, own: Some(FRESH), ..project("quiet", &[("a", WORKING)]) };
        let active = Project { manual: Some(Stand::Listed), ..project("active", &[("b", OLD)]) };
        q.observe(&[quiet, active], &RULE, Instant::now());
        assert_eq!(q.stand(&Key::Project("quiet".into())), Stand::Quiet);
        assert_eq!(q.stand(&Key::Project("active".into())), Stand::Listed);
        assert_eq!(stands(&q, &["b"]), [Stand::Listed], "moving a stale project back shows its rows at once");
    }

    #[test]
    fn the_open_project_stays_unless_its_open_row_is_the_pinned_one() {
        let open = |apart| {
            let rows = vec![Row { key: "a".into(), look: Look { open: true, ..OLD }, apart }, Row { key: "b".into(), look: OLD, apart: false }];
            Project { open: true, rows, ..project("p", &[]) }.stays()
        };
        assert_eq!([open(false), open(true)], [true, false]);
        assert!(Project { open: true, ..project("nothing in it yet", &[]) }.stays());
    }

    #[test]
    fn a_row_turning_quiet_stays_a_moment_and_while_the_pointer_is_on_the_list() {
        let (mut q, now) = (shown(), Instant::now());
        let (before, after) = ([project("p", &[("a", FRESH), ("b", FRESH)])], [project("p", &[("a", OLD), ("b", FRESH)])]);
        assert!(!q.observe(&before, &RULE, now));
        assert!(q.observe(&after, &RULE, now), "asks to be observed again");
        assert!(!q.observe(&after, &RULE, now + GRACE / 2), "once");
        assert_eq!(q.stand(&tree("a")), Stand::Listed);
        assert!(!q.point(true));
        q.observe(&after, &RULE, now + GRACE * 3);
        assert_eq!(q.stand(&tree("a")), Stand::Listed);
        assert!(q.point(false), "the row waited for the pointer");
        q.observe(&after, &Rule { busy: true, ..RULE }, now + GRACE * 3);
        assert_eq!(q.stand(&tree("a")), Stand::Listed);
        q.observe(&after, &RULE, now + GRACE * 3);
        assert_eq!(q.stand(&tree("a")), Stand::Quiet);
        q.observe(&before, &RULE, now + GRACE * 3);
        assert_eq!(q.stand(&tree("a")), Stand::Listed, "it comes back at once");
    }

    #[test]
    fn a_row_active_again_before_it_left_starts_its_moment_over() {
        let (mut q, now) = (shown(), Instant::now());
        let (before, after) = ([project("p", &[("a", FRESH)])], [project("p", &[("a", OLD)])]);
        q.observe(&before, &RULE, now);
        q.observe(&after, &RULE, now);
        q.observe(&before, &RULE, now + GRACE / 2);
        assert!(q.observe(&after, &RULE, now + GRACE * 2));
        assert_eq!(q.stand(&tree("a")), Stand::Listed);
    }

    #[test]
    fn a_change_the_user_asked_for_folds_at_once() {
        let (mut q, now) = (shown(), Instant::now());
        q.observe(&[project("p", &[("a", FRESH)])], &RULE, now);
        q.settle_now();
        q.observe(&[project("p", &[("a", OLD)])], &RULE, now);
        assert_eq!(q.stand(&tree("a")), Stand::Quiet);
    }

    #[test]
    fn the_whole_list_shows_and_counts_even_the_quiet_rows() {
        let mut q = Quiet::default();
        q.observe(&[project("p", &[("a", OLD), ("b", FRESH)])], &RULE, Instant::now());
        assert_eq!(q.total, 2);
        assert_eq!(q.stand(&Key::Project("p".into())), Stand::Listed);
        assert_eq!(stands(&q, &["a", "b"]), [Stand::Listed; 2]);
        q.on = true;
        assert_eq!(stands(&q, &["a", "b"]), [Stand::Quiet, Stand::Listed]);
    }

    #[test]
    fn a_fold_opens_and_says_when_it_shuts() {
        let (mut q, fold) = (Quiet::default(), Fold::Project("p".into()));
        assert!(!q.toggle(&fold) && q.is_open(&fold));
        assert!(q.toggle(&fold) && !q.is_open(&fold));
    }
}
