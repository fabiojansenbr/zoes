use super::topics;
use crate::desktop::Desktop;
use crate::desktop::chrome::Screen;
use crate::sidebar::aside::{
    Body, GroupBody, GroupFrame, LaneFrame, PinnedFrame, PinnedItem, ProjectFrame, RowMark, SectionsFrame, SidebarEvent, Tail, TreeFrame,
};
use crate::sidebar::filter::FIELD_H;
use crate::sidebar::fold::Fold;
use crate::sidebar::header::{HeaderFrame, ProjectsHeader, SessionView};
use crate::sidebar::more::{More, Part, ShelfFrame, Shelved};
use crate::sidebar::quiet::Stand;
use crate::sidebar::recency::{Key, made_ms};
use crate::sidebar::rename::rename_field;
use crate::sidebar::row_details::RowDetails;
use crate::sidebar::{ProjectRow, Sidebar, rolled, rolled_state, setting_up, tree_label, tree_place};
use crate::status::{self, Card, Rank, Status};
use gpui_kit::component::input::InputState;
use gpui_kit::*;
use std::collections::HashMap;
use std::time::Instant;
use store::prefs::sidebar::SessionSort;
use store::sections::{GroupBy, Lane, Pin, Sort};

#[derive(Default)]
pub(crate) struct Organize {
    pub(crate) rename: Option<GroupRename>,
}

pub(crate) struct GroupRename {
    pub(crate) group: u32,
    pub(crate) input: Entity<InputState>,
    _sub: Subscription,
}

/// A section header's row, as tall as the filter's field so opening that doesn't push the list down.
pub(super) fn section_head() -> Div {
    div().pt(px(10.)).pb(px(4.)).pr(px(10.)).h(px(10. + FIELD_H + 4.)).flex().flex_none().items_center().gap(px(2.))
}

/// Where a project row sits, and so what dropping a project on it does.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub(crate) enum Section {
    Pinned,
    Group(u32),
    Other,
    /// The Active list's shelf of quiet projects, which takes no drop.
    Quiet,
}

/// What a project block lists: `only` holds the tree keys the filter lets through, `None` unfiltered.
pub(crate) struct Block {
    pub(crate) ix: usize,
    pub(crate) project: String,
    pub(crate) only: Option<Vec<String>>,
    /// The project's own name matches the filter.
    pub(crate) named: bool,
}

pub(crate) enum Item {
    Project(Block),
    Tree { project: String, key: String },
}

/// The sidebar's projects, sectioned.
pub(crate) struct Listed {
    pub(crate) pinned: Vec<Item>,
    pub(crate) groups: Vec<(u32, Vec<Block>)>,
    pub(crate) other: Vec<Block>,
}

/// The kind of row a tree has under its project.
#[derive(Clone, Copy, PartialEq)]
pub(crate) enum Kind {
    /// The project's own Local, keyed by its main worktree's path; listed only while it has a terminal or tab open.
    Own,
    Local,
    Worktree,
}

/// A tree row under a project: its key, label and hover tip.
pub(crate) struct TreeRow {
    pub(crate) key: String,
    pub(crate) label: String,
    pub(crate) tip: String,
    pub(crate) kind: Kind,
    /// Its place among its project's rows.
    pub(crate) ix: usize,
    pub(crate) made_ms: i64,
}

/// Takes the projects that are `quiet` out of `listed`, and with them the groups they leave empty.
fn take_quiet(listed: &mut Listed, quiet: impl Fn(&str) -> bool) -> Vec<Block> {
    let mut taken = Vec::new();
    listed.groups.retain_mut(|(_, blocks)| {
        let before = taken.len();
        taken.extend(blocks.extract_if(.., |b| quiet(&b.project)));
        taken.len() == before || !blocks.is_empty()
    });
    taken.extend(listed.other.extract_if(.., |b| quiet(&b.project)));
    taken.sort_by_key(|b| b.ix);
    taken
}

/// A session's row in a list that isn't by project.
struct SessionRow {
    name: String,
    at: i64,
    /// The checkout it is in, or the project's id where `tree` is `None`.
    project: String,
    tree: Option<TreeRow>,
}

impl SessionRow {
    fn key(&self) -> Key {
        self.tree.as_ref().map_or_else(|| Key::Project(self.project.clone()), |t| Key::Tree(t.key.clone()))
    }
}

pub(super) fn matches(text: &str, query: &str) -> bool {
    text.to_lowercase().contains(query)
}

/// The keys of `trees` (key, label) a project named `name` lists under `query`: all when the name matches, else those whose label does; `None` when nothing matches.
fn shown(query: &str, name: &str, trees: &[(String, String)]) -> Option<Vec<String>> {
    let all = query.is_empty() || matches(name, query);
    let keys: Vec<String> = trees.iter().filter(|(_, label)| all || matches(label, query)).map(|(k, _)| k.clone()).collect();
    (all || !keys.is_empty()).then_some(keys)
}

/// Sorts `items` as the sidebar sorts; `recent` is an item's last activity.
fn sort_listed<T>(items: &mut [T], sort: Sort, name: impl Fn(&T) -> String, recent: impl Fn(&T) -> i64) {
    match sort {
        Sort::Manual => {}
        Sort::Name => items.sort_by_cached_key(|p| name(p).to_lowercase()),
        Sort::Recent => items.sort_by_cached_key(|p| std::cmp::Reverse(recent(p))),
    }
}

/// The status a session row is listed under when the sidebar groups by status.
pub(super) fn lane_of(state: Option<ui::State>, mark: &RowMark) -> Lane {
    match (mark, state) {
        (RowMark::Failed, _) | (_, Some(ui::State::Failed)) => Lane::Failed,
        (RowMark::Setting, _) | (_, Some(ui::State::Working | ui::State::Sent | ui::State::Moving)) => Lane::Working,
        (_, Some(ui::State::NeedsYou)) => Lane::NeedsYou,
        _ => Lane::Idle,
    }
}

pub(crate) fn lane_name(lane: Lane) -> &'static str {
    match lane {
        Lane::NeedsYou => "Needs you",
        Lane::Failed => "Failed",
        Lane::Working => "Working",
        Lane::Idle => "Idle",
    }
}

/// `rows` split by lane, in lane order, keeping their order within each; empty lanes are left out.
pub(super) fn by_lane<T>(rows: Vec<T>, lane: impl Fn(&T) -> Lane) -> Vec<(Lane, Vec<T>)> {
    let mut lanes: Vec<(Lane, Vec<T>)> = Vec::new();
    for row in rows {
        let l = lane(&row);
        match lanes.iter_mut().find(|(at, _)| *at == l) {
            Some((_, rows)) => rows.push(row),
            None => lanes.push((l, vec![row])),
        }
    }
    lanes.sort_by_key(|(l, _)| *l);
    lanes
}

pub(crate) fn emoji_mark(e: String) -> Div {
    div().text_size(px(13.)).line_height(px(16.)).child(ui::emoji(&e, 18.))
}

impl Desktop {
    /// `p`'s trees, less those being deleted, plus those being made; `None` until git lists them.
    pub(super) fn trees_shown(&self, p: &str, cx: &App) -> Option<Vec<git::Worktree>> {
        let in_flight = &self.handoff.read(cx).in_flight;
        let staging = |w: &git::Worktree| {
            self.agents.moves.values().any(|m| {
                in_flight.contains(&m.request_id)
                    && (w.path.ends_with(&format!("/move-{}", m.request_id)) || !m.new_path.is_empty() && w.path.ends_with(&m.new_path))
            })
        };
        self.listed_trees(p).map(|w| {
            let trees = self.removals.hide(self.creates.read(cx).trees(p, &w)).into_iter().filter(|w| !staging(w));
            trees.chain(self.sandbox_trees(p, cx)).collect()
        })
    }

    /// The rows under the checkout `p`: its own Local while in use, the Locals added to it, then its worktrees.
    pub(super) fn tree_rows(&self, p: &str, trees: &[git::Worktree], cx: &App) -> Vec<TreeRow> {
        if trees.is_empty() {
            return vec![];
        }
        let main = self.tree_of(p, cx).unwrap_or_else(|| p.to_string());
        let tip = trees.iter().find(|w| w.main).map(tree_place).unwrap_or_default();
        let mut rows = Vec::new();
        if self.in_use(&main, cx) {
            rows.push(TreeRow { label: self.local_name(&main), key: main, tip: tip.clone(), kind: Kind::Own, ix: 0, made_ms: 0 });
        }
        rows.extend(self.agents.locals_in(p).map(|l| TreeRow {
            key: l.id.clone(),
            label: self.local_name(&l.id),
            tip: tip.clone(),
            kind: Kind::Local,
            ix: 0,
            made_ms: 0,
        }));
        rows.extend(trees.iter().filter(|w| !w.main).map(|w| {
            let (label, tip) = tree_label(w, &self.agents);
            TreeRow { key: w.path.clone(), label, tip, kind: Kind::Worktree, ix: 0, made_ms: made_ms(w.created) }
        }));
        rows
    }

    pub(super) fn shown_checkouts(&self, id: &str) -> impl Iterator<Item = &String> {
        self.aside.merges.checkouts(id).iter().filter(|c| self.admits_key(c))
    }

    pub(super) fn project_rows(&self, id: &str, cx: &App) -> Vec<(String, TreeRow)> {
        let mut rows = Vec::new();
        for c in self.shown_checkouts(id) {
            let trees = self.trees_shown(c, cx).unwrap_or_default();
            rows.extend(self.tree_rows(c, &trees, cx).into_iter().map(|r| (c.clone(), r)));
        }
        let sections = &self.store.sections;
        let rows = sections.stand_in(sections.order_trees(id, rows, |(_, r)| r.key.as_str()), Vec::new(), |(_, r)| r.key.as_str());
        rows.into_iter().enumerate().map(|(ix, (c, r))| (c, TreeRow { ix, ..r })).collect()
    }

    /// The project's rows in the order the sidebar lists them.
    fn listed_rows(&self, id: &str, cx: &App) -> Vec<(String, TreeRow)> {
        let mut rows = self.project_rows(id, cx);
        match self.store.sidebar.sort {
            SessionSort::Manual if self.by_recency() => self.sidebar.read(cx).recency.sort(&mut rows, |(_, r)| Key::Tree(r.key.clone())),
            by => {
                let setups = self.creates.read(cx).setups(&self.terminals.read(cx).setups);
                status::sort_rows(&mut rows, by, |(_, r)| r.label.as_str(), |(c, r)| self.row_rank(c, r, &setups, cx));
            }
        }
        rows
    }

    fn row_rank(&self, p: &str, row: &TreeRow, setups: &HashMap<String, String>, cx: &App) -> Rank {
        self.rank_of(p, row, &self.tree_cards(p, &row.key, cx), setups, cx)
    }

    pub(super) fn rank_of(&self, p: &str, row: &TreeRow, cards: &[Card], setups: &HashMap<String, String>, cx: &App) -> Rank {
        let worktree = row.kind == Kind::Worktree;
        let (failed, setting) = (worktree && self.creates.read(cx).failed(&row.key), worktree && setting_up(setups, &row.key));
        Rank::new(row.made_ms, cards).marked(failed, setting, self.unreachable(p))
    }

    fn merged_trees(&self, id: &str, cx: &App) -> Option<Vec<git::Worktree>> {
        self.shown_checkouts(id).filter_map(|c| self.trees_shown(c, cx)).reduce(|mut all, more| {
            all.extend(more);
            all
        })
    }

    pub(super) fn project_cards(&self, id: &str, cx: &App) -> Vec<Card> {
        self.shown_checkouts(id).flat_map(|c| self.cards(c, cx)).collect()
    }

    fn checkout_offline(&self, project: &str) -> bool {
        self.space_offline(&crate::spaces::space_of(project))
    }

    pub(super) fn tree_pinned(&self, p: &str, key: &str) -> bool {
        self.store.sections.is_pinned(&Pin::Tree { project: p.into(), tree: key.into() })
    }

    pub(super) fn listed(&self, query: &str, cx: &App) -> Listed {
        let mut projects: Vec<String> =
            self.aside.merges.projects().iter().filter(|m| m.checkouts.iter().any(|c| self.admits_key(c))).map(|m| m.id.clone()).collect();
        let sections = &self.store.sections;
        if self.by_recency() {
            self.sidebar.read(cx).recency.sort_projects(&mut projects, self.focused_projects());
        } else {
            sort_listed(&mut projects, sections.sort, |p| self.repo_name(p), |p| self.project_cards(p, cx).iter().map(|c| c.at).max().unwrap_or(0));
        }
        let arranged = self.aside.merges.arrange(sections, &projects, |p| self.store.projects.iter().any(|k| k == p));
        let block = |ix: usize| {
            let p = &projects[ix];
            let only = if query.is_empty() {
                None
            } else {
                let trees: Vec<(String, String)> = self
                    .listed_rows(p, cx)
                    .into_iter()
                    .filter(|(c, r)| !self.tree_pinned(c, &r.key))
                    .map(|(c, r)| {
                        let mut text = r.label;
                        if !self.has_rail() {
                            for card in self.tree_cards(&c, &r.key, cx) {
                                text.push(' ');
                                text.push_str(&card.title);
                            }
                        }
                        (r.key, text)
                    })
                    .collect();
                Some(shown(query, &self.repo_name(p), &trees)?)
            };
            Some(Block { ix, project: p.clone(), only, named: !query.is_empty() && matches(&self.repo_name(p), query) })
        };
        let pinned = arranged
            .pinned
            .iter()
            .filter_map(|pin| match pin {
                Pin::Project(p) => block(projects.iter().position(|x| x == p)?).map(Item::Project),
                Pin::Tree { project, tree } => {
                    if !self.admits_key(project) {
                        return None;
                    }
                    // Kept shut until its project's trees are listed, so it springs open then.
                    let Some(trees) = self.trees_shown(project, cx) else {
                        return query.is_empty().then(|| Item::Tree { project: project.clone(), key: tree.clone() });
                    };
                    let row = self.tree_rows(project, &trees, cx).into_iter().find(|r| &r.key == tree)?;
                    let shows = query.is_empty()
                        || matches(&self.repo_name(project), query)
                        || matches(&row.label, query)
                        || (!self.has_rail() && self.tree_cards(project, tree, cx).iter().any(|card| matches(&card.title, query)));
                    shows.then(|| Item::Tree { project: project.clone(), key: row.key })
                }
            })
            .collect();
        let groups = arranged.groups.into_iter().map(|(id, ixs)| (id, ixs.into_iter().filter_map(block).collect())).collect();
        Listed { pinned, groups, other: arranged.other.into_iter().filter_map(block).collect() }
    }

    pub(super) fn projects_header(&self, cx: &mut Context<Self>) -> Entity<ProjectsHeader> {
        let sections = &self.store.sections;
        let offers_focus = SessionView::offers_focus(&self.store);
        let frame = HeaderFrame {
            sort: if self.focused_projects() { Sort::Recent } else { sections.sort },
            offers_focus,
            show_counts: !offers_focus || self.aside_width() >= 310.,
            group_by: sections.group_by,
            view: SessionView::selected(&self.store),
            quiet_after: sections.quiet_after,
            tally: self.sidebar.read(cx).quiet.tally,
            host: self.space_host_name(&self.filtered_machine()),
        };
        let header = self.sidebar.read(cx).header.clone();
        header.update(cx, |h, cx| h.set(frame, cx));
        header
    }

    /// Adds a group, holding `project` if given, and names it in place.
    pub(super) fn new_group(&mut self, project: Option<String>, window: &mut Window, cx: &mut Context<Self>) {
        let sections = &mut self.store.sections;
        let id = sections.add_group("New group");
        if let Some(p) = project {
            sections.set_group(&p, Some(id));
        }
        self.store.save();
        self.start_group_rename(id, window, cx);
    }

    pub(super) fn start_group_rename(&mut self, group: u32, window: &mut Window, cx: &mut Context<Self>) {
        let Some(name) = self.store.sections.group(group).map(|g| g.name.clone()) else { return };
        self.row_menu = None;
        self.sidebar.update(cx, |s, cx| s.begin_group_rename(group, name, window, cx));
        cx.notify();
    }

    /// Moves the dragged project `path` into `to`, beside the project `beside` names, before or after it, while the order is the user's.
    pub(super) fn drop_into(&mut self, path: &str, to: Section, beside: Option<&(String, bool)>) {
        if let Some((key, after)) = beside.filter(|_| self.store.sections.sort == Sort::Manual) {
            self.store.put_project(self.aside.merges.checkouts(path), key, *after);
        }
        let sections = &mut self.store.sections;
        match to {
            Section::Pinned => sections.pin(Pin::Project(path.to_string())),
            Section::Group(g) => sections.set_group(path, Some(g)),
            Section::Other => sections.set_group(path, None),
            Section::Quiet => return,
        }
        sections.reveal(path, None);
        self.store.save();
    }

    /// The sessions of the projects `listed` shows outside Pinned, sorted as the sidebar sorts.
    fn session_rows(&self, listed: &Listed, cx: &App) -> Vec<SessionRow> {
        let by_recent = self.store.sections.sort == Sort::Recent;
        let recent = |cards: &dyn Fn() -> Vec<Card>| if by_recent { cards().iter().map(|c| c.at).max().unwrap_or(0) } else { 0 };
        let mut rows = Vec::new();
        for b in listed.groups.iter().flat_map(|(_, bs)| bs).chain(&listed.other) {
            let trees = self.project_rows(&b.project, cx);
            if trees.is_empty() {
                let at = recent(&|| self.project_cards(&b.project, cx));
                rows.push(SessionRow { name: self.repo_name(&b.project), at, project: b.project.clone(), tree: None });
            }
            for (c, row) in trees.into_iter().filter(|(c, r)| b.only.as_ref().is_none_or(|o| o.contains(&r.key)) && !self.tree_pinned(c, &r.key)) {
                // A checkout's own row shows its repository's name, so it sorts by that.
                let name = if row.kind == Kind::Own { self.repo_name(&c) } else { row.label.clone() };
                rows.push(SessionRow { name, at: recent(&|| self.tree_cards(&c, &row.key, cx)), project: c, tree: Some(row) });
            }
        }
        if self.by_recency() {
            self.sidebar.read(cx).recency.sort(&mut rows, SessionRow::key);
        } else {
            sort_listed(&mut rows, self.store.sections.sort, |r| r.name.clone(), |r| r.at);
        }
        rows
    }

    fn framed(&self, rows: &[SessionRow], cx: &App) -> Vec<TreeFrame> {
        let setups = self.setups_shown(cx);
        let frame = |r: &SessionRow| {
            let Some(tree) = &r.tree else { return self.folder_frame(&r.project, cx) };
            let current = self.place(cx).filter(|_| self.screen == Screen::Sessions && self.project.as_deref() == Some(r.project.as_str()));
            self.tree_frame(&r.project, tree, current.as_deref(), &setups, Some(self.repo_name(&r.project)), cx)
        };
        rows.iter().map(frame).collect()
    }

    pub(super) fn session_frames(&self, listed: &Listed, cx: &App) -> Vec<TreeFrame> {
        self.framed(&self.session_rows(listed, cx), cx)
    }

    fn stand(&self, key: &Key, cx: &App) -> Stand {
        self.sidebar.read(cx).quiet.stand(key)
    }

    /// The Active list's shelf, holding `count` items and drawing `rows` of them while it is open; none with nothing on it.
    fn shelf_frame(&self, count: usize, rows: impl FnOnce() -> Shelved, cx: &App) -> Option<ShelfFrame> {
        let sidebar = self.sidebar.read(cx);
        let open = sidebar.quiet.is_open(&Fold::Shelf);
        let by_project = self.store.sections.group_by == GroupBy::Project;
        (count > 0).then(|| ShelfFrame { open, count, by_project, rows: sidebar.closing.drawn(&Fold::Shelf, open).then(rows) })
    }

    /// The row of a project with no row of its own, as a folder outside git or a repository with nothing open: listed by
    /// project it is its project's row.
    fn folder_frame(&self, p: &str, cx: &App) -> TreeFrame {
        let cards = self.calm_cards(p, cx);
        let name = self.repo_name(p);
        let selected = self.screen == Screen::Sessions && self.project.as_deref().is_some_and(|c| self.aside.merges.id_of(c) == p);
        let age = super::row_age::row_age(&cards, rolled_state(&cards), crate::util::now_ms());
        let RowDetails { under, age, .. } = RowDetails::new(self.store.sidebar.details, &name, "", &cards, None, age);
        TreeFrame {
            project: p.to_string(),
            key: p.to_string(),
            topics: self.topics(p, &cards),
            tip: name.clone(),
            label: name,
            kind: Kind::Own,
            ix: 0,
            sub: None,
            machine: self.shown_checkouts(p).next().and_then(|c| self.row_machine(c)),
            selected,
            state: rolled_state(&cards),
            mark: RowMark::Status,
            pr: None,
            under,
            diff: None,
            age,
            was: None,
            lit: self.sidebar.read(cx).lit(cx, p, Some(p)),
            renames: false,
            menus: false,
            card: None,
            sandbox: false,
            quiet: self.stand(&Key::Project(p.to_string()), cx) == Stand::Quiet,
        }
    }

    /// `rows`, flat or by status.
    fn sessions_tail(&self, rows: &[SessionRow], query: &str, above: bool, cx: &App) -> Tail {
        let frames = self.framed(rows, cx);
        if frames.is_empty() {
            let shown = self.sidebar.read(cx).header.read(cx).filter.input.read(cx).value().trim().to_string();
            return if query.is_empty() || above { Tail::None } else { Tail::NoMatch(shown) };
        }
        if self.store.sections.group_by == GroupBy::None {
            return Tail::Flat(frames);
        }
        let closing = &self.sidebar.read(cx).closing;
        let lanes = by_lane(frames, |f| lane_of(f.state, &f.mark)).into_iter().map(|(lane, rows)| {
            let open = !query.is_empty() || !self.store.sections.lane_folded(lane);
            let count = rows.len();
            LaneFrame { lane, open, count, rows: if closing.drawn(&Fold::Lane(lane), open) { rows } else { vec![] } }
        });
        Tail::Lanes(lanes.collect())
    }

    pub(super) fn body_frame(&self, query: &str, cx: &mut Context<Self>) -> Body {
        let filtering = !query.is_empty();
        let mut listed = self.listed(query, cx);
        let sections = &self.store.sections;
        let nothing = listed.pinned.is_empty() && listed.other.is_empty() && listed.groups.iter().all(|(_, blocks)| blocks.is_empty());
        if !filtering && nothing {
            return Body::Empty(self.space_name(&self.filtered_machine()));
        }
        let pinned_open = filtering || !sections.pins_folded;
        let pinned = (!listed.pinned.is_empty()).then(|| {
            let items = if self.sidebar.read(cx).closing.drawn(&Fold::Pinned, pinned_open) {
                listed
                    .pinned
                    .iter()
                    .map(|item| match item {
                        Item::Project(b) => PinnedItem::Project(Box::new(self.project_frame(b.ix, &b.project, b.only.as_deref(), Section::Pinned, cx))),
                        Item::Tree { project, key } => PinnedItem::Tree { key: key.clone(), row: self.pinned_tree_frame(project, key, cx).map(Box::new) },
                    })
                    .collect()
            } else {
                vec![]
            };
            PinnedFrame { open: pinned_open, items }
        });
        let manual = sections.sort == Sort::Manual && !self.by_recency();
        if sections.group_by != GroupBy::Project {
            let (quiet, rows): (Vec<_>, Vec<_>) = self.session_rows(&listed, cx).into_iter().partition(|r| self.stand(&r.key(), cx) == Stand::Quiet);
            let tail = self.sessions_tail(&rows, query, pinned.is_some(), cx);
            let shelf = self.shelf_frame(quiet.len(), || Shelved::Sessions(self.framed(&quiet, cx)), cx);
            return Body::Sections(SectionsFrame { pinned_open, pinned, groups: vec![], tail, shelf, manual });
        }
        let quiet = take_quiet(&mut listed, |p| self.stand(&Key::Project(p.to_string()), cx) == Stand::Quiet);
        let shelved = || quiet.iter().map(|b| self.project_frame(b.ix, &b.project, None, Section::Quiet, cx)).collect();
        let shelf = self.shelf_frame(quiet.len(), || Shelved::Projects(shelved()), cx);
        let mut groups = Vec::new();
        for (id, blocks) in &listed.groups {
            let Some(group) = sections.group(*id) else { continue };
            if filtering && blocks.is_empty() {
                continue;
            }
            let open = filtering || !group.folded;
            let body = match (self.sidebar.read(cx).closing.drawn(&Fold::Group(*id), open), blocks.is_empty()) {
                (false, _) => GroupBody::Hidden,
                (true, true) => GroupBody::Hint,
                (true, false) => {
                    GroupBody::Blocks(blocks.iter().map(|b| self.project_frame(b.ix, &b.project, b.only.as_deref(), Section::Group(*id), cx)).collect())
                }
            };
            groups.push(GroupFrame { id: *id, name: group.name.clone(), icon: group.icon.clone(), open, body });
        }
        let above = pinned.is_some() || !groups.is_empty();
        let tail = if filtering && listed.other.is_empty() {
            if above { Tail::None } else { Tail::NoMatch(self.sidebar.read(cx).header.read(cx).filter.input.read(cx).value().trim().to_string()) }
        } else {
            let blocks = listed.other.iter().map(|b| self.project_frame(b.ix, &b.project, b.only.as_deref(), Section::Other, cx)).collect();
            Tail::Other { blocks, headed: above || !listed.groups.is_empty() }
        };
        Body::Sections(SectionsFrame { pinned_open, pinned, groups, tail, shelf, manual })
    }

    /// A pinned tree's row, naming its project; `None` once the tree is gone.
    fn pinned_tree_frame(&self, p: &str, key: &str, cx: &App) -> Option<TreeFrame> {
        let trees = self.trees_shown(p, cx)?;
        let row = self.tree_rows(p, &trees, cx).into_iter().find(|r| r.key == key)?;
        let current = self.place(cx).filter(|_| self.screen == Screen::Sessions && self.project.as_deref() == Some(p));
        Some(self.tree_frame(p, &row, current.as_deref(), &self.setups_shown(cx), Some(self.repo_name(p)), cx))
    }

    pub(crate) fn row_keys(&self, p: &str, cx: &App) -> Vec<String> {
        let id = self.aside.merges.id_of(p);
        self.project_rows(id, cx).into_iter().filter(|(c, r)| !self.tree_pinned(c, &r.key)).map(|(_, r)| r.key).collect()
    }

    /// `only` holds the trees the filter lets through, unfolding it; `section` is where it sits, so where a project dropped on it goes.
    fn project_frame(&self, ix: usize, p: &str, only: Option<&[String]>, section: Section, cx: &App) -> ProjectFrame {
        let current = self.place(cx).filter(|_| self.screen == Screen::Sessions && self.project.as_deref().is_some_and(|c| self.aside.merges.id_of(c) == p));
        let trees = self.merged_trees(p, cx);
        let setups = self.setups_shown(cx);
        let sidebar = self.sidebar.read(cx);
        let bottom = !self.has_rail();
        let focus = self.focused_projects() && only.is_none();
        let compact = focus && sidebar.expanded_project.as_deref() != Some(p);
        let shelved = section == Section::Quiet;
        let row_fold = if shelved { Fold::Shelved(p.to_string()) } else { Fold::Project(p.to_string()) };
        let folded = if shelved { !sidebar.quiet.is_open(&row_fold) } else { self.store.collapsed.contains(p) };
        let collapsed = !focus && only.is_none() && folded;
        let fold = ProjectRow::new(trees.as_deref(), collapsed, &setups);
        let selected = fold.selected(current.as_deref());
        let ProjectRow { git, open, setting_up } = fold;
        let lead = if open { None } else { rolled(&self.calm_cards(p, cx)).filter(|_| !setting_up) };
        let name = self.repo_name(p);
        let offline = self.shown_checkouts(p).all(|c| self.checkout_offline(c));
        let drawn = sidebar.closing.drawn(&row_fold, open);
        let preview = git && !drawn && sidebar.preview.path.as_deref() == Some(p);
        let frames =
            |rows: &[(String, TreeRow)]| rows.iter().map(|(c, row)| self.tree_frame(c, row, current.as_deref(), &setups, None, cx)).collect::<Vec<_>>();
        let mut listed = if drawn || preview || bottom { self.listed_rows(p, cx) } else { vec![] };
        listed.retain(|(c, r)| only.is_none_or(|o| o.contains(&r.key)) && !self.tree_pinned(c, &r.key));
        let mut more = More::default();
        if drawn && !shelved && self.store.sections.active_only {
            let mut part = |stand: Stand, fold: Fold| {
                let rows: Vec<_> = listed.extract_if(.., |(_, r)| sidebar.quiet.stand(&Key::Tree(r.key.clone())) == stand).collect();
                let open = sidebar.quiet.is_open(&fold);
                Part { count: rows.len(), open, rows: if sidebar.closing.drawn(&fold, open) { frames(&rows) } else { vec![] } }
            };
            more = More { working: part(Stand::Working, Fold::Working(p.to_string())), quiet: part(Stand::Quiet, Fold::Quiet(p.to_string())) };
        }
        let mut rows = frames(&listed);
        // Focusing never writes to the manual fold set. Keep every actionable session, even on a shared checkout.
        let mut visible = open;
        let mut expandable = git;
        let mut working = 0;
        if bottom {
            if !git && rows.is_empty() {
                let row = self.folder_frame(p, cx);
                if !row.topics.is_empty() {
                    expandable = true;
                    rows.push(row);
                }
            }
            if compact {
                working = rows.iter().flat_map(|r| &r.topics).filter(|t| t.background_work()).count();
            }
            // A folder can have sessions without any Git worktrees. Its manual fold works the same way.
            if compact || collapsed {
                rows.retain_mut(|row| {
                    let visible = compact && row.selected;
                    let empty = row.topics.is_empty();
                    row.topics.retain(|t| if compact { t.visible_in_focus() } else { t.urgent() });
                    !row.topics.is_empty() || (empty && (visible || matches!(row.mark, RowMark::Failed | RowMark::Setting)))
                });
            }
            visible = !rows.is_empty() || (open && !more.is_empty());
        }
        let machine = if bottom && !visible {
            let mut shown = self.shown_checkouts(p);
            shown.next().filter(|_| shown.next().is_none()).map(|c| self.space_name(&crate::spaces::space_of(c)))
        } else {
            None
        };
        ProjectFrame {
            ix,
            machine,
            working,
            expandable,
            color: topics::accent(&name, self.store.repos.get(p).map_or(0, |r| r.color)),
            path: p.to_string(),
            mark: self.project_mark(p, if bottom { crate::util::initials(&name) } else { ui::mark_letter(&name) }),
            name,
            git,
            open: visible,
            expanded: expandable && !compact && !collapsed,
            preview,
            setting_up,
            selected,
            rolled: lead.filter(|_| !visible),
            offline,
            lit: self.sidebar.read(cx).lit(cx, p, None),
            flashed: self.aside.flashed.lit(p, Instant::now()),
            section,
            manual: self.store.sections.sort == Sort::Manual && !self.by_recency(),
            rows,
            more,
        }
    }

    fn calm_cards(&self, p: &str, cx: &App) -> Vec<Card> {
        self.shown_checkouts(p)
            .flat_map(|c| {
                let offline = self.checkout_offline(c);
                self.cards(c, cx).into_iter().filter(move |card| !(offline && card.status == Status::Working))
            })
            .collect()
    }
}

impl Sidebar {
    pub(crate) fn begin_group_rename(&mut self, group: u32, name: String, window: &mut Window, cx: &mut Context<Self>) {
        let (input, sub) = rename_field(name, window, cx, Self::finish_group_rename);
        self.organize.rename = Some(GroupRename { group, input, _sub: sub });
        cx.notify();
    }

    fn finish_group_rename(&mut self, cx: &mut Context<Self>) {
        if let Some(r) = self.organize.rename.take() {
            let name = r.input.read(cx).value().to_string();
            cx.emit(SidebarEvent::GroupRenamed { group: r.group, name });
        }
        cx.notify();
    }
}

#[cfg(test)]
mod tests {
    use super::{Block, Listed, by_lane, lane_of, shown, sort_listed, take_quiet};
    use crate::sidebar::aside::RowMark;
    use store::sections::{Lane, Sort};

    fn trees() -> Vec<(String, String)> {
        [("/p", "Local"), ("/wt/a", "fix-login"), ("/wt/b", "feat-search")].map(|(k, l)| (k.to_string(), l.to_string())).to_vec()
    }

    #[test]
    fn a_matching_project_lists_all_its_trees_and_otherwise_only_the_matching_ones() {
        assert_eq!(shown("pock", "coding-pocket", &trees()), Some(vec!["/p".into(), "/wt/a".into(), "/wt/b".into()]));
        assert_eq!(shown("login", "coding-pocket", &trees()), Some(vec!["/wt/a".into()]));
        assert_eq!(shown("nothing", "coding-pocket", &trees()), None);
    }

    #[test]
    fn a_project_without_trees_shows_when_its_name_matches() {
        assert_eq!(shown("pock", "coding-pocket", &[]), Some(vec![]));
        assert_eq!(shown("x", "coding-pocket", &[]), None);
    }

    #[test]
    fn sorting_by_name_ignores_case_and_by_recent_puts_the_latest_first() {
        let mut ps = vec!["/b".to_string(), "/a".into(), "/c".into()];
        let name = |p: &String| match p.as_str() {
            "/a" => "beta".to_string(),
            "/b" => "Alpha".into(),
            _ => "gamma".into(),
        };
        sort_listed(&mut ps, Sort::Name, name, |_| 0);
        assert_eq!(ps, ["/b", "/a", "/c"]);
        sort_listed(&mut ps, Sort::Recent, name, |p| if p == "/c" { 9 } else { 1 });
        assert_eq!(ps, ["/c", "/b", "/a"]);
        sort_listed(&mut ps, Sort::Manual, name, |_| 0);
        assert_eq!(ps, ["/c", "/b", "/a"]);
    }

    #[test]
    fn a_session_is_listed_under_its_status_and_everything_finished_or_unstarted_counts_as_idle() {
        let lane = |state, mark| lane_of(state, &mark);
        assert_eq!(lane(Some(ui::State::Working), RowMark::Status), Lane::Working);
        assert_eq!(lane(Some(ui::State::Sent), RowMark::Status), Lane::Working);
        assert_eq!(lane(None, RowMark::Setting), Lane::Working);
        assert_eq!(lane(Some(ui::State::NeedsYou), RowMark::Status), Lane::NeedsYou);
        assert_eq!(lane(Some(ui::State::Failed), RowMark::Status), Lane::Failed);
        assert_eq!(lane(None, RowMark::Failed), Lane::Failed);
        assert_eq!(lane(Some(ui::State::Done(0, 0)), RowMark::Status), Lane::Idle);
        assert_eq!(lane(Some(ui::State::Idle(0, 0)), RowMark::Status), Lane::Idle);
        assert_eq!(lane(None, RowMark::Status), Lane::Idle);
    }

    #[test]
    fn lanes_come_most_pressing_first_keep_their_rows_order_and_drop_when_empty() {
        let rows = vec![("a", Lane::Idle), ("b", Lane::Working), ("c", Lane::Idle), ("d", Lane::NeedsYou)];
        let lanes: Vec<(Lane, Vec<&str>)> = by_lane(rows, |r| r.1).into_iter().map(|(l, rs)| (l, rs.into_iter().map(|r| r.0).collect())).collect();
        assert_eq!(lanes, [(Lane::NeedsYou, vec!["d"]), (Lane::Working, vec!["b"]), (Lane::Idle, vec!["a", "c"])]);
    }

    #[test]
    fn quiet_projects_leave_their_sections_in_the_lists_order_and_take_the_groups_they_empty() {
        let block = |ix: usize| Block { ix, project: ix.to_string(), only: None, named: false };
        let mut listed =
            Listed { pinned: vec![], groups: vec![(1, vec![block(3)]), (2, vec![block(1), block(4)]), (3, vec![])], other: vec![block(0), block(2)] };
        let ids = |blocks: &[Block]| blocks.iter().map(|b| b.ix).collect::<Vec<_>>();
        let taken = take_quiet(&mut listed, |p| ["0", "3", "4"].contains(&p));
        assert_eq!(ids(&taken), [0, 3, 4]);
        assert_eq!(listed.groups.iter().map(|(id, blocks)| (*id, ids(blocks))).collect::<Vec<_>>(), [(2, vec![1]), (3, vec![])]);
        assert_eq!(ids(&listed.other), [2]);
    }
}
