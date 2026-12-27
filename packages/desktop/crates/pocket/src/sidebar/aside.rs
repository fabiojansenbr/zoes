use super::facts::Fact;
use super::fold;
use super::rail::{Rail, bottom_bar};
use super::reorder::{DragRow, List, Size};
use super::row_menu::{MenuEvent, MenuFrame, menu_button, open_on_right_click};
use super::sections::{Section, emoji_mark, lane_name, section_head};
use super::topics;
use super::tree_card::{self, WAIT, project_row};
use super::{Kind, Sidebar, done_name, row_name, with_sub};
use crate::desktop::chrome::{Column, RailToggle, RowMenu, drag_area, id, seam_grip};
use crate::desktop::chrome::{HEADER, TOGGLE};
use crate::inbox::{Inbox, hung};
use crate::sidebar::rail::inbox_button;
use crate::sidebar::rail::slot;
use crate::star::Star;
use crate::updates::{Update, release_url};
use crate::util::{LOCAL_ICON, WORKTREE_ICON};
use git::github::Pr;
use gpui_kit::component::input::Input;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::time::Instant;
use store::sections::Lane;
use theme::*;
use ui::{self, icon_button_sized};
use workspace::tree::Axis;

#[derive(PartialEq)]
pub(crate) struct ProjectFrame {
    pub(crate) ix: usize,
    pub(crate) path: String,
    pub(crate) name: String,
    pub(crate) mark: ui::Mark,
    pub(super) color: u32,
    pub(super) machine: Option<String>,
    pub(super) expanded: bool,
    pub(super) latest: Option<String>,
    pub(super) working: usize,
    pub(crate) git: bool,
    pub(crate) open: bool,
    pub(crate) preview: bool,
    pub(crate) setting_up: bool,
    pub(crate) selected: bool,
    /// While folded, its trees' most urgent state and how many are in it.
    pub(crate) rolled: Option<(ui::State, usize)>,
    pub(crate) offline: bool,
    pub(crate) lit: bool,
    pub(crate) flashed: bool,
    pub(crate) section: Section,
    pub(crate) manual: bool,
    /// Shown while hovered, only in the sidebar with the bottom bar.
    pub(crate) card: Option<Box<CardFrame>>,
    pub(crate) rows: Vec<TreeFrame>,
}

#[derive(PartialEq)]
pub(crate) struct MachineMark {
    pub(crate) glyph: &'static str,
    pub(crate) tint: Option<u32>,
    pub(crate) name: String,
    pub(crate) offline: bool,
}

#[derive(Debug, PartialEq)]
enum Lead {
    Status,
    Machine,
    Pr,
    Glyph,
}

fn lead(status: bool, machine: bool, pr: bool) -> Lead {
    if status {
        Lead::Status
    } else if machine {
        Lead::Machine
    } else if pr {
        Lead::Pr
    } else {
        Lead::Glyph
    }
}

#[derive(PartialEq)]
pub(crate) enum RowMark {
    Failed,
    Setting,
    Status,
}

#[derive(PartialEq)]
pub(crate) struct CardFrame {
    pub(crate) pr: Option<Pr>,
    pub(crate) when: Option<String>,
    /// The ticket that runs in the tree, with the bot that filed it.
    pub(crate) ticket: Option<String>,
    /// Where it is and what runs in it, which the bottom bar's sidebar says in place of the branch alone.
    pub(crate) facts: Vec<Fact>,
}

#[derive(PartialEq)]
pub(crate) struct TreeFrame {
    pub(super) topics: Vec<topics::Topic>,
    pub(crate) project: String,
    pub(crate) key: String,
    pub(crate) label: String,
    pub(crate) tip: String,
    pub(crate) kind: Kind,
    pub(crate) ix: usize,
    pub(crate) sub: Option<String>,
    pub(crate) machine: Option<MachineMark>,
    pub(crate) selected: bool,
    pub(crate) state: Option<ui::State>,
    pub(crate) mark: RowMark,
    pub(crate) pr: Option<(&'static str, Token)>,
    pub(crate) diff: Option<(usize, usize)>,
    /// Whether a Bot's session runs in this checkout, which marks its row.
    pub(crate) bot: bool,
    pub(crate) was: Option<(String, Instant)>,
    pub(crate) lit: bool,
    pub(crate) renames: bool,
    pub(crate) menus: bool,
    pub(crate) card: Option<CardFrame>,
}

pub(crate) enum PinnedItem {
    Project(Box<ProjectFrame>),
    Tree { key: String, row: Option<Box<TreeFrame>> },
}

impl PartialEq for PinnedItem {
    fn eq(&self, other: &Self) -> bool {
        match (self, other) {
            (Self::Project(a), Self::Project(b)) => a == b,
            (Self::Tree { key: a, row: x }, Self::Tree { key: b, row: y }) => a == b && x == y,
            _ => false,
        }
    }
}

#[derive(PartialEq)]
pub(crate) struct PinnedFrame {
    pub(crate) open: bool,
    pub(crate) items: Vec<PinnedItem>,
}

#[derive(PartialEq)]
pub(crate) enum GroupBody {
    Hidden,
    Hint,
    Blocks(Vec<ProjectFrame>),
}

#[derive(PartialEq)]
pub(crate) struct GroupFrame {
    pub(crate) id: u32,
    pub(crate) name: String,
    pub(crate) icon: Option<String>,
    pub(crate) open: bool,
    pub(crate) body: GroupBody,
}

/// The sessions in one status; `rows` is empty while the lane is folded, `count` how many it holds.
#[derive(PartialEq)]
pub(crate) struct LaneFrame {
    pub(crate) lane: Lane,
    pub(crate) open: bool,
    pub(crate) count: usize,
    pub(crate) rows: Vec<TreeFrame>,
}

/// What the list shows under Pinned and the groups.
#[derive(PartialEq)]
pub(crate) enum Tail {
    None,
    NoMatch(String),
    Other { blocks: Vec<ProjectFrame>, headed: bool },
    Lanes(Vec<LaneFrame>),
    Flat(Vec<TreeFrame>),
}

#[derive(PartialEq)]
pub(crate) struct SectionsFrame {
    pub(crate) pinned_open: bool,
    pub(crate) pinned: Option<PinnedFrame>,
    pub(crate) groups: Vec<GroupFrame>,
    pub(crate) tail: Tail,
    /// Whether the projects sit in the order the user gave them, so one dropped in a section lands where it's let go.
    pub(crate) manual: bool,
}

#[derive(PartialEq)]
pub(crate) enum Body {
    Empty(String),
    Sections(SectionsFrame),
}

#[derive(PartialEq)]
pub(crate) enum ScratchRow {
    Loose {
        path: String,
        title: String,
        folder: String,
        selected: bool,
        state: Option<ui::State>,
        was: Option<(String, Instant)>,
        card: Option<CardFrame>,
    },
    Folder {
        ix: usize,
        path: String,
        name: String,
        selected: bool,
        state: Option<ui::State>,
        was: Option<(String, Instant)>,
        renames: bool,
        card: Option<CardFrame>,
    },
}

#[derive(PartialEq)]
pub(crate) struct ScratchFrame {
    pub(crate) open: bool,
    pub(crate) roll: Option<ui::State>,
    pub(crate) count: usize,
    pub(crate) rows: Vec<ScratchRow>,
    pub(super) topics: std::collections::HashMap<String, Vec<topics::Topic>>,
}

#[derive(PartialEq)]
pub(crate) struct Tools {
    pub(crate) unseen: usize,
    pub(crate) inbox: Option<Entity<Inbox>>,
}

#[derive(PartialEq)]
pub(crate) struct AsideFrame {
    pub(crate) width: f32,
    pub(crate) right_pad: f32,
    pub(crate) seam: bool,
    /// The title bar's sidebar toggle, gone where the rail holds it.
    pub(crate) toggle: Option<RailToggle>,
    /// The page buttons, in a bar under the list; `None` where the rail holds them.
    pub(crate) pages: Option<Entity<Rail>>,
    /// Rows are listed by recency, so dragging one doesn't reorder them.
    pub(crate) by_recency: bool,
    pub(super) focus_projects: bool,
    pub(super) answering: Option<String>,
    /// The title bar's rule, gone from the drawer's top strip where the traffic lights hold it.
    pub(crate) rule: bool,
    /// The title bar's left padding: past the traffic lights and the toggle, or close to the edge where the rail holds the toggle.
    pub(crate) head_pad: f32,
    pub(crate) tools: Option<Tools>,
    pub(crate) new_keys: Option<String>,
    pub(crate) reduce_motion: bool,
    pub(crate) scratch: Option<ScratchFrame>,
    pub(crate) body: Body,
    pub(crate) update: Update,
    pub(crate) star: Option<Entity<Star>>,
    pub(crate) menu: Option<MenuFrame>,
    /// Bots shows its list in the aside's place: only the aside's stretch of the title bar is drawn, over the list.
    pub(crate) head_only: bool,
}

#[derive(Clone)]
pub(crate) enum SidebarEvent {
    Bell,
    ToggleFocus,
    OpenTopic(String),
    AnswerTopic(String),
    Collapse,
    SelectTree { project: String, tree: Option<String>, progress: bool },
    NewPlace(String),
    ToggleProject(String),
    OpenChanges,
    Rename(String),
    Renamed { tree: String, title: String },
    GroupRenamed { group: u32, name: String },
    DropTree { project: String, from: String, to: String },
    DropInto { path: String, section: Section, beside: Option<(String, bool)> },
    TogglePins,
    ToggleGroup(u32),
    NewSession,
    ToggleLane(Lane),
    ToggleScratch,
    NewScratch,
    DropScratch { from: String, to: String },
    Menu(MenuEvent),
    DismissWhatsNew,
    OpenFolder,
    CloneProject,
    Drag(Column, f32),
    ResetWidth(Column),
}

impl EventEmitter<SidebarEvent> for Sidebar {}

const HEAD: &str = "aside-scratch-head";
/// Past this the section scrolls, so a long list can't squeeze Projects out.
const MAX_ROWS: f32 = 8.5;

impl Sidebar {
    pub(crate) fn set_frame(&mut self, frame: AsideFrame, cx: &mut Context<Self>) {
        if self.frame.as_ref() != Some(&frame) {
            self.frame = Some(frame);
            crate::region::notify_after_draw(cx);
        }
    }

    fn send(&mut self, ev: MenuEvent, _: &mut Window, cx: &mut Context<Self>) {
        cx.emit(SidebarEvent::Menu(ev));
    }

    fn hover_tree(&mut self, tree: &str, over: bool, y: f32, cx: &mut Context<Self>) {
        let now = Instant::now();
        // Rows reserve their trail by `Hover::on`, so redraw even when no card shows or hides.
        cx.notify();
        if !over {
            self.hover.leave(tree, now);
            return;
        }
        if self.hover.enter(tree, now, y) {
            return;
        }
        let tree = tree.to_string();
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(WAIT).await;
            this.update(cx, |s, cx| {
                if s.hover.waited(&tree, Instant::now()) {
                    cx.notify();
                }
            })
            .ok();
        })
        .detach();
    }

    /// `label`, reading `text`, scrolling through its cut-off end while `tree`'s card shows.
    fn scrolling(&self, tree: &str, text: String, label: AnyElement, reduce_motion: bool, cx: &mut Context<Self>) -> AnyElement {
        if reduce_motion || self.hover.shows(tree).is_none() {
            return label;
        }
        let (this, row) = (cx.weak_entity(), tree.to_string());
        ui::marquee(id(format!("aside-marquee:{tree}")), text.into(), self.hover.label(tree), label, move |width, overflow, cx| {
            this.update(cx, |this, cx| {
                if this.hover.measured(&row, width, overflow) {
                    cx.notify();
                }
            })
            .ok();
        })
        .into_any_element()
    }

    /// Tells the project or thread row `path` it is pointed at, and shows its card where it has one, `by_recency`.
    /// A `collapsed` project row also previews its sessions while pointed at.
    #[expect(clippy::too_many_arguments, reason = "a view helper takes each part it draws")]
    fn pointed(
        &self,
        row: Stateful<Div>,
        path: &str,
        name: &str,
        card: Option<&CardFrame>,
        collapsed: bool,
        rf: &AsideFrame,
        cx: &mut Context<Self>,
    ) -> Stateful<Div> {
        let (key, path, by_recency) = (project_row(path), path.to_string(), rf.by_recency);
        let row = if by_recency { Self::with_press(row, self.card_of(&key, name, "", card, rf.reduce_motion), cx) } else { row };
        row.on_hover(cx.listener(move |this, over: &bool, window, cx| {
            this.hover.point_project(&path, *over);
            if this.preview.point(&path, *over && collapsed && !cx.has_active_drag()) {
                this.update_preview(cx);
            }
            if by_recency {
                this.hover_tree(&key, *over, window.mouse_position().y.into(), cx);
            } else {
                cx.notify();
            }
        }))
    }

    /// Shows `card` off `tree`'s row once the pointer rests there.
    fn with_card(row: Stateful<Div>, tree: &str, card: Option<Div>, cx: &mut Context<Self>) -> Stateful<Div> {
        let key = tree.to_string();
        Self::with_press(row, card, cx)
            .on_hover(cx.listener(move |this, over: &bool, window, cx| this.hover_tree(&key, *over, window.mouse_position().y.into(), cx)))
    }

    /// `row` with `card` hung from it, which a press on the row hides.
    fn with_press(row: Stateful<Div>, card: Option<Div>, cx: &mut Context<Self>) -> Stateful<Div> {
        row.relative()
            .on_any_mouse_down(cx.listener(|this, _: &MouseDownEvent, _, cx| {
                if this.hover.press() {
                    cx.notify();
                }
            }))
            .children(card)
    }

    fn card_of(&self, row: &str, title: &str, branch: &str, card: Option<&CardFrame>, reduce_motion: bool) -> Option<Div> {
        self.hover.shows(row).zip(card).map(|(fades, card)| {
            let slide = self.hover.slide().filter(|_| !reduce_motion);
            tree_card::hung(title.to_string(), branch.to_string(), card, fades && !reduce_motion, slide)
        })
    }

    fn name(&self, f: &TreeFrame, rf: &AsideFrame, cx: &mut Context<Self>) -> AnyElement {
        match self.rename.as_ref().filter(|r| r.tree == f.key) {
            Some(r) => Input::new(&r.input).appearance(false).p_0().text_size(px(ui::SIDEBAR_ROW_TEXT)).into_any_element(),
            None => done_name(
                self.scrolling(
                    &f.key,
                    f.label.clone(),
                    row_name(f.was.as_ref(), &f.key, f.label.clone(), f.state, f.selected, rf.reduce_motion),
                    rf.reduce_motion,
                    cx,
                ),
                f.state,
            ),
        }
    }

    pub(super) fn tree_mark(f: &TreeFrame) -> Option<AnyElement> {
        let key = f.key.as_str();
        let status = match f.mark {
            RowMark::Failed => ui::indicator(id(format!("aside-failed:{key}")), Some(ui::State::Failed)),
            RowMark::Setting => Some(dot_spinner(id(format!("aside-setup:{key}")), 11., TEXT_4).into_any_element()),
            RowMark::Status => ui::indicator(id(format!("aside-spin:{key}")), f.state),
        };
        match lead(status.is_some(), f.machine.is_some(), f.pr.is_some()) {
            Lead::Status => status,
            Lead::Machine => f.machine.as_ref().map(|m| icon(m.glyph, 13., m.tint.map_or(TEXT_3.into(), |c| Hsla::from(rgb(c)))).into_any_element()),
            Lead::Pr => f.pr.map(|(name, color)| icon(name, 13., color).into_any_element()),
            Lead::Glyph => None,
        }
    }

    /// `f`'s row; `at` its place among the rows of the project `list`, where it can be dragged to another, except while renamed so its field's text stays selectable.
    fn tree_row(&self, f: &TreeFrame, at: Option<usize>, list: &str, rf: &AsideFrame, cx: &mut Context<Self>) -> AnyElement {
        let worktree = f.kind == Kind::Worktree;
        let menu = if worktree {
            RowMenu::Tree { project: f.project.clone(), tree: f.key.clone() }
        } else {
            RowMenu::Local { project: f.project.clone(), local: f.key.clone() }
        };
        let key = f.key.as_str();
        if !f.topics.is_empty() && !self.renaming(key) && !matches!(f.mark, RowMark::Setting | RowMark::Failed) {
            let mut topics = div().id(id(format!("aside-tree:{key}"))).flex().flex_col().flex_none().min_w_0();
            for (index, topic) in f.topics.iter().enumerate() {
                let line = self
                    .topic(topic, rf, cx)
                    .id(id(format!("topic-line:{}", topic.agent())))
                    .when(f.lit, |d| d.bg(FILL_3))
                    .when(f.menus, |d| d.on_mouse_down(MouseButton::Right, open_on_right_click(menu.clone(), Self::send, cx)));
                let line = if index == 0 {
                    let line = if f.menus {
                        let open = rf.menu.as_ref().is_some_and(|m| m.menu == menu);
                        let more = div()
                            .absolute()
                            .top(px(4.))
                            .right(px(4.))
                            .rounded(px(6.))
                            .bg(WINDOW_SOLID)
                            .when(!open, |d| d.invisible().group_hover("topic-menu", |s| s.visible()))
                            .child(menu_button(key, menu.clone(), rf.menu.as_ref(), f.renames, Self::send, cx));
                        line.group("topic-menu").relative().child(more)
                    } else {
                        line
                    };
                    let card = if rf.answering.is_none() { self.card_of(key, &f.label, &f.tip, f.card.as_ref(), rf.reduce_motion) } else { None };
                    Self::with_card(line, key, card, cx)
                } else {
                    line
                };
                topics = topics.child(line);
            }
            return topics.into_any_element();
        }
        let mark = Self::tree_mark(f);
        let label = with_sub(self.name(f, rf, cx), f.sub.clone(), self.renaming(key));
        let open = rf.menu.as_ref().is_some_and(|m| m.menu == menu) || self.hover.on(key);
        let button = menu_button(key, menu.clone(), rf.menu.as_ref(), f.renames, Self::send, cx);
        let bot = f.bot.then(|| icon("bot", 13., TEXT_3).into_any_element());
        let trail = if worktree {
            let diff = f.diff.map(|(added, removed)| {
                ui::meta_diff(added, removed, ui::SIDEBAR_META_TEXT)
                    .id(id(format!("aside-diff:{key}")))
                    .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::OpenChanges)))
                    .into_any_element()
            });
            Some(ui::row_trail(beside(bot, diff), vec![button], open))
        } else {
            (f.menus || f.bot).then(|| ui::row_trail(bot, vec![button], open))
        };
        let glyph = if worktree { WORKTREE_ICON } else { LOCAL_ICON };
        let (target, path, renames, kind) = (f.project.clone(), f.key.clone(), f.renames, f.kind);
        let row = ui::worktree_row(id(format!("aside-tree:{key}")), glyph, label, f.selected, mark)
            .children(trail)
            .on_click(cx.listener(move |this, ev: &ClickEvent, _, cx| {
                // The rename input sits inside the row; its clicks must not restart or leave it.
                if this.renaming(&path) {
                    return;
                }
                if ev.click_count() > 1 && renames {
                    return cx.emit(SidebarEvent::Rename(path.clone()));
                }
                let tree = (kind != Kind::Own).then(|| path.clone());
                cx.emit(SidebarEvent::SelectTree { project: target.clone(), tree, progress: kind == Kind::Worktree });
            }))
            .when(f.sub.is_some() && at.is_none(), |row| row.pl(px(6.)))
            .when(f.lit, |row| row.bg(FILL_3))
            .when(f.machine.as_ref().is_some_and(|m| m.offline), |row| row.opacity(0.5))
            .when(f.menus, |row| row.on_mouse_down(MouseButton::Right, open_on_right_click(menu, Self::send, cx)));
        let row = match at.filter(|_| !rf.by_recency && f.sub.is_none() && !self.renaming(key)) {
            Some(ix) => self.holds(row, List::Trees(list.to_string()), ix, true, cx),
            None => row,
        };
        Self::with_card(row, key, self.card_of(key, &f.label, &f.tip, f.card.as_ref(), rf.reduce_motion), cx).into_any_element()
    }

    /// `p`'s block, item `at` of its section's. The last block in a box drops its rows' bottom pad, so the box's own padding is all that sits under them.
    fn project_block(&self, p: &ProjectFrame, at: usize, ends_box: bool, rf: &AsideFrame, cx: &mut Context<Self>) -> (AnyElement, f32) {
        let (i, path) = (p.ix, p.path.as_str());
        let latest = p.latest.clone();
        let chevron = p.git.then(|| {
            let project = p.path.clone();
            ui::chevron(("aside-chevron", i), p.expanded).when(latest.is_some(), |chevron| {
                chevron.on_click(cx.listener(move |_, _: &ClickEvent, _, cx| {
                    cx.stop_propagation();
                    cx.emit(SidebarEvent::ToggleProject(project.clone()));
                }))
            })
        });
        let menu = RowMenu::Project(path.to_string());
        let mut buttons = Vec::new();
        if p.git {
            let target = path.to_string();
            buttons.push(
                icon_button_sized(id(format!("aside-plus:{path}")), "plus", 22., TEXT_3)
                    .rounded(px(6.))
                    .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| {
                        cx.stop_propagation();
                        cx.emit(SidebarEvent::NewPlace(target.clone()));
                    }))
                    .into_any_element(),
            );
        }
        buttons.push(menu_button(path, menu.clone(), rf.menu.as_ref(), false, Self::send, cx));
        let setup = p.setting_up.then(|| ui::busy(id(format!("aside-setup:{path}")), i18n::t("Setting up…")).into_any_element());
        let working = (p.working > 0).then(|| {
            let label = i18n::t("Working");
            div()
                .flex()
                .items_center()
                .gap(px(6.))
                .text_color(GOAL_TEXT)
                .text_size(px(ui::SIDEBAR_META_TEXT))
                .when(rf.reduce_motion, |d| d.child(icon("state-working", 14., GOAL_TEXT)))
                .when(!rf.reduce_motion, |d| d.child(spinner(id(format!("working:{path}")), 14., GOAL_TEXT)))
                .when(rf.width >= 300. || p.working > 1, |d| d.child(if p.working > 1 { format!("{} {label}", p.working) } else { label.to_string() }))
                .into_any_element()
        });
        let mark = setup.or(working).or_else(|| p.rolled.and_then(|(s, n)| ui::tally(id(format!("aside-roll:{path}")), s, n)));
        let trail = ui::row_trail(mark, buttons, rf.menu.as_ref().is_some_and(|m| m.menu == menu) || self.hover.on_project(path));
        let (target, git) = (path.to_string(), p.git);
        // By recency the row's card says what the project holds, so it doesn't also open a preview.
        let collapsed = git && !p.open && rf.menu.is_none() && !rf.by_recency;
        let head_h = p.header_height(rf.by_recency);
        let row = if rf.by_recency {
            ui::project_row(("aside-repo", i), chevron, &p.name, topics::chip(&p.mark, p.color), p.selected)
                .h(px(head_h))
                .font_weight(FontWeight::SEMIBOLD)
                .children(p.machine.as_ref().map(|m| {
                    div()
                        .max_w(px(rf.width * 0.34))
                        .truncate()
                        .font_weight(FontWeight::NORMAL)
                        .text_size(px(ui::SIDEBAR_META_TEXT))
                        .text_color(TEXT_3)
                        .child(m.clone())
                }))
        } else {
            ui::repo_row(("aside-repo", i), chevron, &p.name, &p.mark, p.selected)
        };
        let row = row
            .child(trail)
            .when(p.preview && !p.selected, |row| row.bg(FILL_2))
            .when(p.offline, |row| row.opacity(0.5))
            .when(p.lit, |row| row.bg(FILL_3))
            .when(p.flashed, |row| row.bg(ACCENT_BG))
            .on_any_mouse_down(cx.listener(|this, _: &MouseDownEvent, _, _| this.preview = Default::default()))
            .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| {
                if let Some(agent) = &latest {
                    cx.emit(SidebarEvent::OpenTopic(agent.clone()));
                } else if git {
                    cx.emit(SidebarEvent::ToggleProject(target.clone()));
                } else {
                    cx.emit(SidebarEvent::SelectTree { project: target.clone(), tree: None, progress: false });
                }
            }))
            .on_mouse_down(MouseButton::Right, open_on_right_click(menu, Self::send, cx));
        let row = self.pointed(row, path, &p.name, p.card.as_deref(), collapsed, rf, cx);
        let (section, manual) = (p.section, p.manual);
        let row = self.holds(row, List::Projects(section), at, manual && section != Section::Pinned, cx);
        let trees = List::Trees(path.to_string());
        let inline = if p.preview { &[][..] } else { &p.rows[..] };
        let out: Vec<AnyElement> = inline.iter().enumerate().map(|(ix, r)| self.placed(self.tree_row(r, Some(ix), path, rf, cx), &trees, ix)).collect();
        let bottom = if ends_box { 0. } else { ROWS_PAD };
        let height = if out.is_empty() { 0. } else { 1. + fold::stacked(inline.iter().map(TreeFrame::height), 1.) + bottom };
        let rows = fold::springing(
            id(format!("aside-fold:{path}")),
            p.open,
            height,
            div()
                .child(self.tracks(trees, div().id("rows")).flex().flex_col().gap(px(1.)).when(!out.is_empty(), |d| d.pt(px(1.)).pb(px(bottom))).children(out)),
        );
        let block = div()
            .relative()
            .flex()
            .flex_col()
            .when(matches!(section, Section::Group(_)), |d| d.pl(px(16.)))
            .child(row)
            .child(rows)
            .when(p.preview && rf.menu.is_none() && !cx.has_active_drag(), |d| d.child(self.project_preview(p, cx)));
        (self.placed(block.into_any_element(), &List::Projects(section), at), head_h + if p.open { height } else { 0. })
    }

    /// `section`'s box, taking a project carried over it and lit while one is.
    fn section_box(
        &self,
        id: impl Into<ElementId>,
        fold_id: impl Into<ElementId>,
        section: Section,
        open: bool,
        head: Stateful<Div>,
        rows: Vec<(AnyElement, f32)>,
    ) -> AnyElement {
        let carried = self.carried_over(section);
        let room = self.room(section);
        let pad = BOX_PAD / 2.;
        let height = if rows.is_empty() { 0. } else { 2. * pad + fold::stacked(rows.iter().map(|r| r.1), 2.) + room };
        let body = self.tracks(List::Projects(section), div().id("rows"));
        let body = body.flex().flex_col().gap(px(2.)).when(!rows.is_empty(), |d| d.py(px(pad))).children(rows.into_iter().map(|r| r.0));
        let body = div().flex().flex_col().child(roomy(body, room));
        self.takes(section, ui::group_box().id(id))
            .mb(px(8. - SECTION_GAP))
            .py(px(pad))
            .gap_0()
            .when(!open && !carried, |d| d.bg(transparent_black()).hover(|s| s.bg(FILL_1)))
            .when(carried, |d| d.bg(FILL_2))
            .child(head)
            .child(body.with_spring(fold_id, SpringAnimation::new(fold::BOUNCE).to(open), move |d, t| fold::reveal(d, height, t.0)))
            .into_any_element()
    }

    fn lane_box(&self, l: &LaneFrame, rf: &AsideFrame, cx: &mut Context<Self>) -> AnyElement {
        let (lane, at) = (l.lane, l.lane as usize);
        let state = match lane {
            Lane::NeedsYou => ui::State::NeedsYou,
            Lane::Failed => ui::State::Failed,
            Lane::Working => ui::State::Working,
            Lane::Idle => ui::State::Idle(0, 0),
        };
        let mark = ui::indicator(("aside-lane-mark", at), Some(state)).unwrap_or_else(|| icon("state-idle", 13., TEXT_4).into_any_element());
        let name = div().flex().items_center().gap(px(8.)).child(i18n::t(lane_name(lane))).child(ui::group_count(l.count));
        let head = ui::section_head(("aside-lane", at), mark, name, l.open, None, false)
            .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::ToggleLane(lane))));
        let rows: Vec<AnyElement> = l.rows.iter().map(|r| self.tree_row(r, None, "", rf, cx)).collect();
        let height = if rows.is_empty() { 0. } else { 2. + fold::stacked(l.rows.iter().map(TreeFrame::height), 1.) };
        let body = div().flex().flex_col().gap(px(1.)).when(!rows.is_empty(), |d| d.pt(px(2.))).children(rows);
        ui::group_box()
            .id(("aside-lane-box", at))
            .gap_0()
            .child(head)
            .child(fold::springing(("aside-lane-fold", at), l.open, height, div().child(body)))
            .into_any_element()
    }

    fn sections(&self, s: &SectionsFrame, rf: &AsideFrame, cx: &mut Context<Self>) -> Vec<AnyElement> {
        let mut out = Vec::new();
        self.clear_areas();
        if let Some(pinned) = &s.pinned {
            let open = pinned.open;
            let last = pinned.items.iter().rposition(|item| !matches!(item, PinnedItem::Tree { row: None, .. }));
            let head = ui::section_head("aside-pinned", icon("pin", 14., TEXT), div().child(i18n::t("Pinned")), open, None, false)
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::TogglePins)));
            let rows: Vec<(AnyElement, f32)> = pinned
                .items
                .iter()
                .enumerate()
                .map(|(at, item)| match item {
                    PinnedItem::Project(b) => self.project_block(b, at, Some(at) == last, rf, cx),
                    PinnedItem::Tree { key, row } => {
                        let h = row.as_ref().map_or(ui::SIDEBAR_ROW_H, |r| r.height());
                        let row = row.as_ref().map(|r| self.tree_row(r, None, "", rf, cx));
                        let open = row.is_some();
                        let height = if open { h } else { 0. };
                        let row = fold::springing(id(format!("aside-pin-fold:{key}")), open, h, div().children(row)).into_any_element();
                        (self.placed(row, &List::Projects(Section::Pinned), at), height)
                    }
                })
                .collect();
            out.push(self.section_box("aside-pinned-box", "aside-pinned-fold", Section::Pinned, open, head, rows));
        }
        for g in &s.groups {
            let (gid, open) = (g.id, g.open);
            let name = match self.organize.rename.as_ref().filter(|r| r.group == gid) {
                Some(r) => div().flex_1().child(Input::new(&r.input).appearance(false).p_0().text_size(px(ui::SIDEBAR_ROW_TEXT))),
                None => div().child(g.name.clone()),
            };
            let menu = RowMenu::Group(gid);
            let more = menu_button(&format!("group:{gid}"), menu.clone(), rf.menu.as_ref(), false, Self::send, cx);
            let head = ui::section_head(
                ("aside-group", gid as usize),
                g.icon.clone().map(emoji_mark).unwrap_or_else(|| div().child(icon("folder-group", 18., TEXT))),
                name,
                open,
                Some(more),
                rf.menu.as_ref().is_some_and(|m| m.menu == menu),
            )
            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                if this.organize.rename.as_ref().is_some_and(|r| r.group == gid) {
                    return;
                }
                cx.emit(SidebarEvent::ToggleGroup(gid));
            }))
            .on_mouse_down(MouseButton::Right, open_on_right_click(menu, Self::send, cx));
            let rows: Vec<(AnyElement, f32)> = match &g.body {
                GroupBody::Hidden => vec![],
                GroupBody::Hint => vec![(
                    div()
                        // The project carried over the group takes the hint's place.
                        .when(self.carried_over(Section::Group(gid)), |d| d.invisible())
                        .h(px(ui::SIDEBAR_ROW_H))
                        .pl(px(ui::SIDEBAR_LABEL_X))
                        .pr(px(10.))
                        .flex()
                        .items_center()
                        .text_size(px(ui::SIDEBAR_META_TEXT))
                        .text_color(TEXT_4)
                        .child(i18n::t("Drag projects here"))
                        .into_any_element(),
                    ui::SIDEBAR_ROW_H,
                )],
                GroupBody::Blocks(blocks) => blocks.iter().enumerate().map(|(at, b)| self.project_block(b, at, at + 1 == blocks.len(), rf, cx)).collect(),
            };
            out.push(self.section_box(("aside-group-box", gid as usize), ("aside-group-fold", gid as usize), Section::Group(gid), open, head, rows));
        }
        let blocks = match &s.tail {
            Tail::None => return out,
            Tail::NoMatch(text) => {
                out.push(
                    div()
                        .px(px(10.))
                        .py(px(12.))
                        .text_size(px(ui::SIDEBAR_META_TEXT))
                        .text_color(TEXT_3)
                        .child(format!("No projects or worktrees match “{text}”."))
                        .into_any_element(),
                );
                return out;
            }
            Tail::Lanes(lanes) => {
                out.extend(lanes.iter().map(|l| self.lane_box(l, rf, cx)));
                return out;
            }
            Tail::Flat(rows) => {
                out.push(
                    div().px(px(BOX_PAD)).flex().flex_col().gap(px(1.)).children(rows.iter().map(|r| self.tree_row(r, None, "", rf, cx))).into_any_element(),
                );
                return out;
            }
            Tail::Other { blocks, headed } => (blocks, *headed),
        };
        let (blocks, headed) = blocks;
        let rows: Vec<AnyElement> = blocks.iter().enumerate().map(|(at, b)| self.project_block(b, at, false, rf, cx).0).collect();
        let other = div().id("aside-other").flex().flex_col().gap(px(1.)).when(headed && (!rows.is_empty() || cx.has_active_drag()), |d| {
            d.child(
                div()
                    .h(px(28.))
                    .px(px(6.))
                    .flex()
                    .flex_none()
                    .items_center()
                    .gap(px(8.))
                    .child(ui::section_label(i18n::t("Other")))
                    .child(ui::group_count(rows.len())),
            )
        });
        let rows = self.tracks(List::Projects(Section::Other), div().id("rows")).px(px(BOX_PAD)).flex().flex_col().gap(px(1.)).children(rows);
        out.push(self.takes(Section::Other, other.flex_grow(1.)).child(roomy(rows, self.room(Section::Other))).into_any_element());
        out
    }

    fn scratch_section(&self, s: &ScratchFrame, rf: &AsideFrame, cx: &mut Context<Self>) -> Div {
        let open = s.open;
        let roll = (!open).then(|| ui::indicator(id("aside-scratch-roll".to_string()), s.roll)).flatten();
        let chevron = div().when(open, |d| d.invisible().group_hover(HEAD, |s| s.visible())).child(icon(
            if open { "chevron-down" } else { "chevron-right" },
            11.,
            TEXT_4,
        ));
        let toggle = div()
            .id(HEAD)
            .group(HEAD)
            .flex_1()
            .min_w_0()
            .h_full()
            .flex()
            .items_center()
            .gap(px(4.))
            .cursor_pointer()
            .child(ui::section_label(i18n::t("Chats")))
            .child(chevron)
            .children(roll)
            .when(!open && s.count > 0, |d| d.child(ui::group_count(s.count)))
            .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::ToggleScratch)));
        let new = icon_button_sized("aside-scratch-new", "plus", 22., TEXT_3)
            .rounded(px(6.))
            .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::NewScratch)));
        let head = section_head().pl(px(6.)).child(toggle).child(new);
        let height = if rf.by_recency {
            // A long inline answer scrolls inside Chats, leaving the project list reachable.
            let total = s.rows.iter().map(|r| {
                let path = match r {
                    ScratchRow::Loose { path, .. } | ScratchRow::Folder { path, .. } => path,
                };
                s.topics.get(path).map_or(ui::SIDEBAR_ROW_H, |rows| topics::HEIGHT * rows.len() as f32)
            });
            if rf.answering.as_ref().is_some_and(|agent| s.topics.values().flatten().any(|t| t.agent() == agent)) {
                ui::SIDEBAR_ROW_H * MAX_ROWS
            } else {
                fold::stacked(total, 1.).min(ui::SIDEBAR_ROW_H * MAX_ROWS)
            }
        } else {
            fold::stacked((0..s.count).map(|_| ui::SIDEBAR_ROW_H), 1.).min(ui::SIDEBAR_ROW_H * MAX_ROWS)
        };
        let (mut folders, mut loose) = (Vec::new(), Vec::new());
        for r in &s.rows {
            let path = match r {
                ScratchRow::Loose { path, .. } | ScratchRow::Folder { path, .. } => path,
            };
            if let Some(rows) = s.topics.get(path).filter(|_| !self.renaming(path)) {
                let mut group = div().flex().flex_col().flex_none().children(rows.iter().map(|topic| self.topic(topic, rf, cx)));
                if matches!(r, ScratchRow::Folder { .. }) {
                    let menu = RowMenu::Scratch(path.clone());
                    let shown = rf.menu.as_ref().is_some_and(|m| m.menu == menu);
                    let more = div()
                        .absolute()
                        .right(px(4.))
                        .top(px(4.))
                        .rounded(px(6.))
                        .bg(WINDOW_SOLID)
                        .when(!shown, |d| d.invisible().group_hover("topic-menu", |s| s.visible()))
                        .child(menu_button(path, menu.clone(), rf.menu.as_ref(), false, Self::send, cx));
                    group = group.relative().child(more);
                }
                loose.push(group.id(id(format!("scratch-topics:{path}"))).group("topic-menu").into_any_element());
                continue;
            }
            match r {
                ScratchRow::Loose { path, title, folder, selected, state, was, card } => {
                    let row = self.loose_row(path, title, folder, *selected, *state, was.as_ref(), rf, cx);
                    loose.push(if rf.by_recency { self.pointed(row, path, title, card.as_ref(), false, rf, cx) } else { row }.into_any_element());
                }
                ScratchRow::Folder { ix, path, name, selected, state, was, renames, card } => {
                    let row = self.scratch_row(path, name, *selected, *state, was.as_ref(), *renames, rf, cx);
                    if rf.by_recency {
                        // By recency folders and loose threads mix, and none is put in place by hand.
                        loose.push(self.pointed(row, path, name, card.as_ref(), false, rf, cx).into_any_element());
                        continue;
                    }
                    let row = self.holds(row, List::Threads, *ix, true, cx);
                    folders.push(self.placed(self.pointed(row, path, name, None, false, rf, cx).into_any_element(), &List::Threads, *ix));
                }
            }
        }
        // Folders come before loose threads, and only folders move, unless recency orders them.
        let folders = (!folders.is_empty()).then(|| self.tracks(List::Threads, div().id("folders")).flex().flex_col().gap(px(1.)).children(folders));
        let list = div()
            .id("aside-scratch-rows")
            .track_scroll(&self.reorder.threads)
            .max_h(px(height))
            .overflow_y_scroll()
            .flex()
            .flex_col()
            .gap(px(1.))
            .children(folders)
            .children(loose);
        let list = div().px(px(BOX_PAD)).child(list);
        // Each head keeps room above it for the rows before; with no chats, that room would stack up between two bare heads.
        let after = if s.count == 0 { -8. } else { 0. };
        div().flex().flex_col().flex_none().mt(px(-2.)).mb(px(after)).child(head).child(fold::springing("aside-scratch-fold", open, height, list))
    }

    #[expect(clippy::too_many_arguments, reason = "a view helper takes each part it draws")]
    fn loose_row(
        &self,
        path: &str,
        title: &str,
        folder: &str,
        selected: bool,
        state: Option<ui::State>,
        was: Option<&(String, Instant)>,
        rf: &AsideFrame,
        cx: &mut Context<Self>,
    ) -> Stateful<Div> {
        let mark = ui::indicator(id(format!("aside-spin:{path}")), state);
        let label = with_sub(done_name(row_name(was, path, title.to_string(), state, selected, rf.reduce_motion), state), Some(folder.to_string()), false);
        let key = path.to_string();
        ui::worktree_row(id(format!("aside-tree:{path}")), "terminal", label, selected, mark)
            .pl(px(6.))
            .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::SelectTree { project: key.clone(), tree: None, progress: false })))
    }

    #[expect(clippy::too_many_arguments, reason = "a view helper takes each part it draws")]
    fn scratch_row(
        &self,
        path: &str,
        name: &str,
        selected: bool,
        state: Option<ui::State>,
        was: Option<&(String, Instant)>,
        renames: bool,
        rf: &AsideFrame,
        cx: &mut Context<Self>,
    ) -> Stateful<Div> {
        let mark = ui::indicator(id(format!("aside-spin:{path}")), state);
        let label = match self.rename.as_ref().filter(|r| r.tree == path) {
            Some(r) => Input::new(&r.input).appearance(false).p_0().text_size(px(ui::SIDEBAR_ROW_TEXT)).into_any_element(),
            None => done_name(row_name(was, path, name.to_string(), state, selected, rf.reduce_motion), state),
        };
        let menu = RowMenu::Scratch(path.to_string());
        let open = rf.menu.as_ref().is_some_and(|m| m.menu == menu) || self.hover.on_project(path);
        let trail = ui::row_trail(None, vec![menu_button(path, menu.clone(), rf.menu.as_ref(), false, Self::send, cx)], open);
        let key = path.to_string();
        ui::worktree_row(id(format!("aside-tree:{path}")), "folder", label, selected, mark)
            .pl(px(6.))
            .child(trail)
            .on_click(cx.listener(move |this, ev: &ClickEvent, _, cx| {
                // The rename input sits inside the row; its clicks must not restart or leave it.
                if this.renaming(&key) {
                    return;
                }
                if ev.click_count() > 1 && renames {
                    return cx.emit(SidebarEvent::Rename(key.clone()));
                }
                cx.emit(SidebarEvent::SelectTree { project: key.clone(), tree: None, progress: false });
            }))
            .on_mouse_down(MouseButton::Right, open_on_right_click(menu, Self::send, cx))
    }

    fn empty_space(&self, name: &str, cx: &mut Context<Self>) -> AnyElement {
        let open = ui::button("space-empty-open", ui::Variant::Secondary, None, i18n::t("Open folder\u{2026}"))
            .h(px(26.))
            .text_size(px(12.5))
            .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::OpenFolder)));
        let clone = ui::button("space-empty-clone", ui::Variant::Secondary, None, i18n::t("Clone\u{2026}"))
            .h(px(26.))
            .text_size(px(12.5))
            .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::CloneProject)));
        div()
            .mx(px(8.))
            .my(px(20.))
            .flex()
            .flex_col()
            .items_center()
            .gap(px(8.))
            .text_center()
            .text_size(px(12.5))
            .text_color(TEXT_3)
            .child(icon("folder", 22., TEXT_4))
            .child(div().font_weight(FontWeight::MEDIUM).text_color(TEXT).child(i18n::tf("No projects on {} yet", &[name])))
            .child(i18n::t("Open a folder that's already there, or clone a repository onto it."))
            .child(div().flex().gap(px(6.)).child(open).child(clone))
            .into_any_element()
    }

    fn notice(&self, frame: &AsideFrame, cx: &mut Context<Self>) -> Option<AnyElement> {
        match &frame.update {
            Update::Idle => frame.star.clone().map(|s| s.into_any_element()),
            Update::Ready { .. } => None,
            Update::WhatsNew { version } => {
                let url = release_url(version);
                let dismiss = div()
                    .id("aside-whats-new-dismiss")
                    .size(px(20.))
                    .flex()
                    .flex_none()
                    .items_center()
                    .justify_center()
                    .rounded(px(5.))
                    .hover(|s| s.bg(FILL_3))
                    .child(icon("x", 12., TEXT_3))
                    .on_click(cx.listener(|_, _: &ClickEvent, _, cx| {
                        cx.stop_propagation();
                        cx.emit(SidebarEvent::DismissWhatsNew);
                    }));
                Some(
                    div()
                        .id("aside-whats-new")
                        .mt(px(8.))
                        .mx(px(2.))
                        .py(px(8.))
                        .pl(px(10.))
                        .pr(px(6.))
                        .flex()
                        .items_center()
                        .gap(px(8.))
                        .rounded(px(12.))
                        .bg(SIDE_NOTICE)
                        .shadow(vec![ui::ring(FILL_3, 0.5)])
                        .text_size(px(12.))
                        .text_color(TEXT)
                        .cursor_pointer()
                        .child(icon("sparkle", 12., TEXT_2))
                        .child(div().flex_1().min_w_0().truncate().child(format!("What's new in {version}")))
                        .child(dismiss)
                        .on_click(move |_: &ClickEvent, _: &mut Window, cx: &mut App| cx.open_url(&url))
                        .into_any_element(),
                )
            }
        }
    }

    fn resizable(&self, d: Div, seam: bool, cx: &mut Context<Self>) -> Div {
        if !seam {
            return d;
        }
        let col = Column::Projects;
        let handle = seam_grip(("resize-column", col as usize), Axis::Row, move |_: &mut Self, cx| cx.emit(SidebarEvent::ResetWidth(col)), cx)
            .right(px(-crate::desktop::chrome::SEAM / 2.))
            .on_drag(col, |_, _, _, cx| {
                cx.stop_propagation();
                cx.new(|_| EmptyView)
            });
        // Deferred so the handle straddles the edge: `column()` clips its children.
        d.relative().child(deferred(handle)).on_drag_move(cx.listener(move |_, e: &DragMoveEvent<Column>, _, cx| {
            if *e.drag(cx) == col {
                cx.emit(SidebarEvent::Drag(col, f32::from(e.event.position.x - e.bounds.left())));
            }
        }))
    }
}

impl Render for Sidebar {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        self.slide_rows(window, cx);
        let root = div().size_full().flex().flex_col();
        let Some(f) = self.frame.as_ref() else { return root };
        // The sidebar's stretch of the title bar: past the traffic lights, which overhang it from the rail, the sidebar
        // toggle, the space's name, and the inbox.
        let toggle = f.toggle.map(|toggle| {
            slot("aside-collapse", false, TOGGLE)
                .child(icon(toggle.icon(), 17., TEXT_2))
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::Collapse)))
        });
        let keys = f.new_keys.clone().map(|k| div().flex_none().pr(px(4.)).text_size(px(ui::SIDEBAR_META_TEXT)).text_color(TEXT_4).child(k));
        let new_session = ui::nav_row("aside-new-session", "compose", "New session", false)
            .mt(px(8.))
            .pl(px(3.))
            .pr(px(10.))
            .text_color(TEXT)
            .children(keys)
            .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::NewSession)));
        let focus = (f.by_recency && !f.head_only && self.header.read(cx).grouped_by_project()).then(|| {
            let tip = if f.focus_projects { "Show all sessions" } else { "Show current session, requests and new replies" };
            let button = slot("aside-focus", f.focus_projects, 28.)
                .child(icon("eye", 16., TEXT_2))
                .when(f.width >= 320., |b| b.w_auto().px(px(9.)).gap(px(6.)).text_color(TEXT_2).text_size(px(ui::SIDEBAR_META_TEXT)).child(i18n::t("Focus")));
            super::rail::tipped(button, tip).on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SidebarEvent::ToggleFocus)))
        });
        let tools = f.tools.as_ref().filter(|t| !f.by_recency || t.inbox.is_some()).map(|t| {
            let bell = inbox_button("aside-inbox", 28., t.unseen, t.inbox.is_some(), cx.listener(|_, _: &MouseDownEvent, _, cx| cx.emit(SidebarEvent::Bell)));
            div()
                .flex_none()
                .mt(px(6.))
                .h(px(34.))
                .flex()
                .items_center()
                .child(div().relative().child(bell).children(t.inbox.clone().map(|inbox| hung(32., -8., inbox))))
        });
        // The name and the tools each sit 6pt down a 40pt row of their own; lifting them centres them on the title bar.
        let head = div()
            .flex_1()
            .min_w_0()
            .mt(px(-6.))
            .flex()
            .gap(px(4.))
            .child(div().flex_1().min_w_0().mt(px(6.)).h(px(34.)).flex().items_center().child(self.machine_menu.clone()))
            .children(focus.map(|button| div().mt(px(9.)).child(button)))
            .children(tools);
        let top = drag_area(div())
            .h(px(HEADER))
            .flex_none()
            .ml(px(-8.))
            .mr(px(-f.right_pad))
            .pl(px(f.head_pad))
            .pr(px(8.))
            .flex()
            .items_center()
            .gap(px(4.))
            .children(toggle)
            .child(head);
        if f.head_only {
            let strip = ui::side(div()).bg(nav_fill());
            return root.child(strip.w(px(f.width)).h(px(HEADER)).flex_none().px(px(8.)).flex().flex_col().child(top));
        }
        let sections = match &f.body {
            Body::Empty(name) => vec![self.empty_space(name, cx)],
            Body::Sections(s) => self.sections(s, f, cx),
        };
        let list = div().flex().flex_col().flex_grow(1.).gap(px(SECTION_GAP)).children(sections);
        let body = div().id("aside-repos").track_scroll(&self.reorder.projects).flex_1().min_h_0().overflow_y_scroll().flex().flex_col().child(list);
        let scratch = f.scratch.as_ref().map(|s| self.scratch_section(s, f, cx));
        let aside = ui::side(div())
            .bg(nav_fill())
            .relative()
            .w(px(f.width))
            .flex_none()
            .h_full()
            .pl(px(8.))
            .pr(px(f.right_pad))
            .pb(px(10.))
            .flex()
            .flex_col()
            .child(top)
            .when(!f.by_recency, |d| d.child(new_session))
            .children(scratch)
            .child(self.header.clone())
            .child(body)
            .child(self.agent_cli.clone())
            .children(self.notice(f, cx))
            .children(f.pages.as_ref().map(bottom_bar))
            .on_drag_move(cx.listener(|this, e: &DragMoveEvent<DragRow>, _, cx| this.move_row(e, cx)))
            .capture_any_mouse_up(cx.listener(|this, e: &MouseUpEvent, _, cx| {
                if e.button == MouseButton::Left {
                    this.release_row(cx);
                }
            }))
            .on_mouse_up_out(MouseButton::Left, cx.listener(|this, _: &MouseUpEvent, _, cx| this.release_row(cx)));
        root.child(self.resizable(aside, f.seam, cx))
    }
}

const BOX_PAD: f32 = 4.;

const SECTION_GAP: f32 = 1.;

/// The pad under a project's open rows, which the last block in a box drops.
const ROWS_PAD: f32 = 6.;

impl TreeFrame {
    pub(super) fn height(&self) -> f32 {
        if self.topics.is_empty() { ui::SIDEBAR_ROW_H } else { topics::HEIGHT * self.topics.len() as f32 }
    }
}

impl ProjectFrame {
    fn header_height(&self, bottom: bool) -> f32 {
        if !bottom {
            ui::SIDEBAR_ROW_H
        } else if self.open {
            topics::HEADER
        } else {
            48.
        }
    }

    pub(super) fn size(&self, bottom: bool) -> Size {
        let header = self.header_height(bottom);
        if self.open && !self.rows.is_empty() {
            Size { bare: header + 1. + fold::stacked(self.rows.iter().map(TreeFrame::height), 1.), pad: ROWS_PAD }
        } else {
            Size { bare: header, pad: 0. }
        }
    }
}

/// `rows` drawn `room` taller than they are, or shorter: the box round them follows a project carried in or out.
fn roomy(rows: impl IntoElement, room: f32) -> Div {
    div().child(rows).when(room > 0., |d| d.pb(px(room))).when(room < 0., |d| d.mb(px(room)))
}

/// Two trail marks as one: `first`, then `second` after it, or whichever of them there is.
fn beside(first: Option<AnyElement>, second: Option<AnyElement>) -> Option<AnyElement> {
    match (first, second) {
        (Some(a), Some(b)) => Some(div().flex().items_center().gap(px(6.)).child(a).child(b).into_any_element()),
        (a, b) => a.or(b),
    }
}

#[cfg(test)]
mod tests {
    use super::{Lead, lead};

    #[test]
    fn a_status_takes_the_leading_slot_on_any_machine_else_an_other_machines_icon_else_the_pr_or_branch() {
        assert_eq!(lead(true, true, true), Lead::Status);
        assert_eq!(lead(true, false, false), Lead::Status);
        assert_eq!(lead(false, true, true), Lead::Machine);
        assert_eq!(lead(false, false, true), Lead::Pr);
        assert_eq!(lead(false, false, false), Lead::Glyph);
    }
}
