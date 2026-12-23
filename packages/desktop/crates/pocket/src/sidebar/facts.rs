//! What a hovered row's card says past its name: its project, the machine and folder it runs in, its branch, and its
//! sessions.

use crate::desktop::Desktop;
use crate::sidebar::aside::CardFrame;
use crate::sidebar::sections::{Kind, TreeRow};
use crate::sidebar::tree_place;
use crate::spaces::space_of;
use crate::status::{Card, Status};
use crate::util::{ago_long, now_ms, tilde};
use gpui_kit::App;
use std::cmp::Reverse;

/// How many sessions a card names before it only counts them.
const SESSIONS: usize = 3;
/// How much of a folder's path fits the card's width.
const PATH: usize = 36;

#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Glyph {
    Icon(&'static str, Option<u32>),
    Provider(String),
}

/// One line of a card.
#[derive(Clone, Debug, PartialEq)]
pub(crate) struct Fact {
    pub(crate) glyph: Glyph,
    pub(crate) text: String,
    /// Said at the line's end.
    pub(crate) note: Option<String>,
    /// Said dimmed on a line of its own below.
    pub(crate) under: Option<String>,
    /// A path or a branch.
    pub(crate) code: bool,
}

impl Fact {
    fn new(glyph: Glyph, text: impl Into<String>) -> Self {
        Self { glyph, text: text.into(), note: None, under: None, code: false }
    }

    fn code(name: &'static str, text: String) -> Self {
        Self { code: true, ..Self::new(Glyph::Icon(name, None), text) }
    }
}

/// `path` with its middle left out where it is longer than `max`, as its ends tell folders apart.
fn cut_middle(path: &str, max: usize) -> String {
    let chars: Vec<char> = path.chars().collect();
    if chars.len() <= max {
        return path.to_string();
    }
    let head = (max - 1) / 3;
    let tail = max - 1 - head;
    chars[..head].iter().chain(&['…']).chain(&chars[chars.len() - tail..]).collect()
}

/// A line for each of `cards` the card has room for, those at work first and then the last to move, and how many more
/// there are. A session named as the row, `titled`, goes by its model.
fn sessions(mut cards: Vec<Card>, titled: &str) -> Vec<Fact> {
    cards.sort_by_key(|c| (c.status != Status::Working, Reverse(c.at)));
    let more = cards.len().saturating_sub(SESSIONS);
    let mut lines: Vec<Fact> = cards
        .into_iter()
        .take(SESSIONS)
        .map(|c| {
            let model = if c.model.is_empty() { theme::provider_name(&c.provider).to_string() } else { c.model };
            let (text, under) = if c.title.is_empty() || c.title == titled { (model, None) } else { (c.title, Some(model)) };
            let note = (c.status != Status::Idle).then(|| i18n::t(c.status.label()).to_string());
            Fact { note, under, ..Fact::new(Glyph::Provider(c.provider), text) }
        })
        .collect();
    if more > 0 {
        lines.push(Fact::new(Glyph::Icon("agent", None), i18n::tf("+{} more", &[&more.to_string()])));
    }
    lines
}

/// The last of `cards` to move, as the card says it.
pub(super) fn last_moved(cards: &[Card]) -> Option<String> {
    cards.iter().map(|c| c.at).max().map(|at| ago_long(at, now_ms())).filter(|w| !w.is_empty())
}

impl Desktop {
    /// The machine `project` is on.
    fn machine_fact(&self, project: &str) -> Fact {
        let space = space_of(project);
        let offline = self.space_offline(&space).then(|| i18n::t("Offline").to_string());
        Fact { note: offline, ..Fact::new(Glyph::Icon(self.space_glyph(&space), self.space_colour(&space)), self.space_name(&space)) }
    }

    /// `cards` in `project` without the work a machine that can't be reached no longer does.
    fn cards_now(&self, project: &str, mut cards: Vec<Card>) -> Vec<Card> {
        if self.space_offline(&space_of(project)) {
            cards.iter_mut().filter(|c| c.status == Status::Working).for_each(|c| c.status = Status::Idle);
        }
        cards
    }

    /// What the card of `row`, in the checkout `p`, says.
    pub(super) fn tree_facts(&self, p: &str, row: &TreeRow, cards: Vec<Card>, cx: &App) -> Vec<Fact> {
        let (glyph, folder) = match row.kind {
            Kind::Worktree => ("worktree", row.key.clone()),
            // A Local's key names it, not a folder.
            Kind::Own | Kind::Local => ("folder", self.tree_of(p, cx).unwrap_or_else(|| p.to_string())),
        };
        let mut facts = vec![Fact::new(Glyph::Icon("folder", None), self.repo_name(self.aside.merges.id_of(p))), self.machine_fact(p)];
        facts.extend((!row.tip.is_empty()).then(|| Fact::code("branch", row.tip.clone())));
        facts.push(Fact::code(glyph, shown_path(&folder)));
        facts.extend(sessions(self.cards_now(p, cards), &row.label));
        facts
    }

    /// The card of the project `id`: each machine it is on and where, its branch when that is one, and its sessions.
    pub(super) fn project_row_card(&self, id: &str, cx: &App) -> CardFrame {
        let checkouts: Vec<&String> = self.shown_checkouts(id).collect();
        let mut facts: Vec<Fact> = checkouts.iter().map(|c| Fact { under: Some(shown_path(c)), ..self.machine_fact(c) }).collect();
        if let [only] = checkouts[..] {
            let main = self.trees_shown(only, cx).and_then(|trees| trees.iter().find(|w| w.main).map(tree_place));
            facts.extend(main.map(|branch| Fact::code("branch", branch)));
        }
        let cards: Vec<Card> = checkouts.iter().flat_map(|c| self.cards_now(c, self.cards(c, cx))).collect();
        let when = last_moved(&cards);
        facts.extend(sessions(cards, ""));
        CardFrame { pr: None, when, ticket: None, facts }
    }

    /// The card of a thread without a project, which the sidebar calls `title`.
    pub(super) fn thread_card(&self, path: &str, title: &str, cx: &App) -> CardFrame {
        let cards = self.cards_now(path, self.cards(path, cx));
        let when = last_moved(&cards);
        let mut facts = vec![self.machine_fact(path), Fact::code("folder", shown_path(path))];
        facts.extend(sessions(cards, title));
        CardFrame { pr: None, when, ticket: None, facts }
    }
}

/// The folder a project or worktree key names, on whichever machine, as the card shows it.
fn shown_path(key: &str) -> String {
    let (host, path) = hosts::split(key);
    cut_middle(&if host.is_none() { tilde(path) } else { path.to_string() }, PATH)
}

#[cfg(test)]
mod tests {
    use super::{Fact, Glyph, cut_middle, sessions};
    use crate::status::{Card, Status};

    fn card(title: &str, status: Status, at: i64) -> Card {
        Card { title: title.into(), model: "Opus".into(), provider: "claude".into(), status, at, ..crate::status::card(&agents::Summary::default(), "/w") }
    }

    fn texts(facts: &[Fact]) -> Vec<&str> {
        facts.iter().map(|f| f.text.as_str()).collect()
    }

    #[test]
    fn a_card_names_the_working_session_first_then_the_last_to_move_and_counts_the_rest() {
        let cards = [("a", Status::Idle, 1), ("b", Status::Idle, 9), ("c", Status::Working, 2), ("d", Status::Done, 5), ("e", Status::Idle, 0)];
        let facts = sessions(cards.map(|(t, s, at)| card(t, s, at)).to_vec(), "");
        assert_eq!(texts(&facts), ["c", "b", "d", "+2 more"]);
        assert_eq!(facts.iter().map(|f| f.note.as_deref()).collect::<Vec<_>>(), [Some("Working"), None, Some("Done"), None]);
    }

    #[test]
    fn a_session_named_as_its_row_goes_by_its_model_and_any_other_says_its_model_below() {
        let facts = sessions(vec![card("Fix login", Status::Idle, 2), card("Review", Status::Idle, 1)], "Fix login");
        assert_eq!(texts(&facts), ["Opus", "Review"]);
        assert_eq!((facts[0].under.as_deref(), facts[1].under.as_deref()), (None, Some("Opus")));
        assert_eq!(facts[0].glyph, Glyph::Provider("claude".into()));
    }

    #[test]
    fn a_long_path_keeps_its_ends() {
        assert_eq!(cut_middle("~/code/app", 36), "~/code/app");
        let cut = cut_middle("~/.zoes/worktrees/coding-pocket/feat-sidebar-page-dock", 36);
        assert_eq!((cut.chars().count(), cut.starts_with("~/.zoes"), cut.ends_with("feat-sidebar-page-dock")), (36, true, true));
    }
}
