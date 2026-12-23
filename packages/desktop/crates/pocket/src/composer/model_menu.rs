use super::effort_menu::{Effort, choice_menu};
use super::effort_slider::{self, effort_slider};
use super::{Composer, ComposerEvent, Draft, Drafted, Held, Menu, launch};
use crate::desktop::Desktop;
use crate::modals::new_session::picker::menu_input;
use crate::models::{by_upstream, couldnt_list, effort_label, listed_agents, model_options, model_or_default, not_found};
use crate::pick_menu::{Line, Memo, checked, grouped, pick_list};
use agents::providers;
use agents::{ListedModel, ModelSetting};
use gpui_kit::component::input::InputState;
use gpui_kit::component::scroll::ScrollableElement as _;
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::hash::Hash;
use std::rc::Rc;
use store::LaunchPick;
use store::prefs::agents::{Agents, Provider, RECENT};
use theme::*;

pub(crate) const ROW: f32 = 34.;
pub(crate) const GAP: f32 = 2.;
pub(crate) const PAD: f32 = 5.;
const PANEL_WIDTH: f32 = 340.;
const SIDE_WIDTH: f32 = 288.;
const SIDE_GAP: f32 = 6.;
const TITLE_HEIGHT: f32 = 38.;
const LIST_HEIGHT: f32 = 264.;
const SEARCH_HEIGHT: f32 = 44.;
/// One height whatever the panel shows: it hangs above the pill, so growing would slide the rail under a still pointer
/// and point it at another agent.
const PANEL_HEIGHT: f32 = SEARCH_HEIGHT + LIST_HEIGHT;
const TAB: f32 = 36.;
const TAB_GAP: f32 = 4.;
const RAIL_PAD: f32 = 6.;
/// The tabs the rail shows before it scrolls: as many whole ones as the search over a full list has room for. Ten agents
/// then make the panel no taller than a long list does, so it still hangs clear of the pill that opened it.
const RAIL_TABS: usize = ((SEARCH_HEIGHT + LIST_HEIGHT - 2. * RAIL_PAD + TAB_GAP) / (TAB + TAB_GAP)) as usize;
const RAIL_HEIGHT: f32 = rail_extent(RAIL_TABS);
/// Room beside the tabs for the scrollbar's thumb, so it doesn't sit on the tab in use.
const RAIL_BAR: f32 = 10.;
const ROW_GROUP: &str = "model-row";
/// The rail's first entry; `Draft::viewing` holds it where it would an agent.
pub(crate) const FAVORITES: &str = "favorites";

/// The pill's model and effort: the ones picked, else Settings'; with neither, the agent's name stands for its own default
/// model, and the model's own default effort for the effort.
fn pill_label(agent: &str, pick: &LaunchPick, app: &Provider, efforts: &[String], names: &[ListedModel]) -> (String, Option<String>) {
    let model = [&pick.model, &app.model].into_iter().find(|m| !m.is_empty());
    (model.map_or_else(|| agent.to_string(), |m| listed_name(m, names)), effort_shown(pick, app, efforts, names).map(|e| effort_label(e)))
}

/// The effort a launch runs on, as far as the app knows: picked, else Settings', else the model's own.
fn effort_shown<'a>(pick: &'a LaunchPick, app: &'a Provider, efforts: &[String], names: &'a [ListedModel]) -> Option<&'a String> {
    let model = [&pick.model, &app.model].into_iter().find(|m| !m.is_empty());
    let default = model.and_then(|m| names.iter().find(|n| n.value == *m)).map(|n| &n.default_effort);
    [&pick.effort, &app.effort].into_iter().chain(default).find(|e| efforts.contains(e))
}

/// What the pill says of the `settings` picked off the model's own: a switch by its name, any other by its choice's.
fn settings_shown(pick: &LaunchPick, settings: &[ModelSetting]) -> Vec<String> {
    let shown = |s: &ModelSetting| {
        let value = pick.options.get(&s.id).filter(|v| **v != s.default)?;
        let (_, label) = s.choices.iter().find(|(v, _)| v == value)?;
        Some(match value.as_str() {
            "true" => s.name.clone(),
            "false" => i18n::tf("{} off", &[&s.name]),
            _ => label.clone(),
        })
    };
    settings.iter().filter_map(shown).collect()
}

/// The provider's icon, the model and, after it, the effort and settings it runs on.
pub(crate) fn model_effort_pill(provider: &str, model: String, effort: Option<String>) -> Div {
    super::pill()
        .max_w(px(248.))
        .min_w_0()
        .flex_shrink(1.)
        .child(provider_icon(provider, 16., TEXT_2))
        .child(div().truncate().font_weight(FontWeight::MEDIUM).text_color(TEXT).child(model))
        .children(effort.map(|e| div().flex_none().whitespace_nowrap().text_color(TEXT_3).child(e)))
}

/// A model the panel lists; the favorites mix providers.
#[derive(Clone, Default)]
pub(crate) struct Entry {
    pub(crate) provider: String,
    pub(crate) value: String,
    pub(crate) label: String,
    /// Who serves it, where its agent's list says; it tells apart two models of one name.
    pub(crate) upstream: String,
    /// Its agent isn't installed, so it's listed but can't be picked.
    pub(crate) missing: bool,
    pub(crate) starred: bool,
    pub(crate) effort: String,
}

pub(crate) enum Preview {
    Row(Entry),
    Running(Entry),
}

impl Entry {
    fn previewed(&self, draft: &Draft) -> bool {
        matches!(&draft.preview, Some(Preview::Row(e)) if e.provider == self.provider && e.value == self.value && e.effort == self.effort)
    }

    fn preferred_effort(&self, agents: &Agents, levels: &[String]) -> Option<String> {
        std::iter::once(&self.effort).chain(agents.model_effort(&self.provider, &self.value)).find(|level| levels.contains(level)).cloned()
    }
}

/// What the panel lists, models under who serves them, and the line of the model in use.
pub(crate) struct Listed {
    pub(crate) lines: Vec<Line<Entry>>,
    pub(crate) on: Option<usize>,
}

/// The panel's `Listed`, kept from one frame to the next.
pub(crate) type KeptList = Memo<Listed>;

pub(crate) enum Selection {
    Row,
    Slider(String),
}

pub(crate) type Choose<V = Desktop> = Rc<dyn Fn(&mut V, &Entry, Selection, &mut Context<V>)>;

pub(crate) type Star<V = Desktop> = Rc<dyn Fn(&mut V, &Entry, &mut Context<V>)>;

pub(crate) type View<V = Desktop> = Rc<dyn Fn(&mut V, &'static str, &mut Context<V>)>;

pub(crate) struct RailTab {
    pub(crate) id: &'static str,
    pub(crate) name: String,
    pub(crate) dim: bool,
}

pub(crate) fn popup<V: Drafted>(id: &'static str, panel: Div, close: fn(&mut V, &mut Context<V>), cx: &mut Context<V>) -> Div {
    let menu = div()
        .id(id)
        // Menus hang over the page. Without this a click also lands on what the menu covers.
        .occlude()
        .child(panel)
        .on_hover(cx.listener(|this, over: &bool, _, cx| {
            let draft = this.draft();
            if !over && !draft.slider.borrow().dragging() && draft.preview.take().is_some() {
                cx.notify();
            }
        }))
        .on_mouse_down_out(cx.listener(move |this, _: &MouseDownEvent, _, cx| close(this, cx)));
    // Reserve room when snapping to the window so opening the slider never shifts the row under the pointer.
    div().w(px(PANEL_WIDTH + SIDE_GAP + SIDE_WIDTH)).flex().child(menu)
}

/// The model panel shares its side space between effort and setting choices.
pub(crate) fn panel(rail: Div, search: &Entity<InputState>, list: Div, note: Option<String>, effort: Option<Div>, settings: Vec<Effort>) -> Div {
    let (rows, lists): (Vec<_>, Vec<_>) = settings.into_iter().map(|e| (e.row, e.list)).unzip();
    let levels = lists.into_iter().flatten().next();
    let row = (!rows.is_empty()).then(|| div().flex_none().p(px(PAD)).flex().flex_col().gap(px(GAP)).border_t(px(0.5)).border_color(SEPARATOR).children(rows));
    let note = note.map(|n| div().flex_none().px(px(PAD + 10.)).pb(px(10.)).text_size(px(12.)).line_height(px(16.)).text_color(TEXT_3).child(n));
    let column = div().flex_1().min_w_0().flex().flex_col().child(menu_input("search", search)).child(list).children(note).children(row);
    let panel = ui::pop(div()).w(px(PANEL_WIDTH)).h(px(PANEL_HEIGHT)).flex_none().flex().overflow_hidden().child(rail).child(column);
    // The list sits inside this box, not over its edge: a press outside the box closes the menu, and the box keeps the list on screen.
    div().flex().items_end().gap(px(SIDE_GAP)).child(panel).children(levels.or(effort))
}

/// What the panel says where its list would be.
pub(crate) fn empty_list(note: String) -> Div {
    div().flex_grow(1.).p(px(PAD)).child(div().px(px(10.)).py(px(8.)).text_size(px(13.)).line_height(px(18.)).text_color(TEXT_3).child(note))
}

/// The panel's list. An agent can list hundreds of models, so only the lines in view are built: `mixed` is whether each
/// row names its agent, and `choose` what a click on a model does.
pub(crate) fn model_list<V: Drafted>(
    id: &'static str,
    listed: Rc<Listed>,
    mixed: bool,
    effort: Option<&EffortData>,
    scroll: &UniformListScrollHandle,
    (choose, star): (Choose<V>, Star<V>),
    cx: &mut Context<V>,
) -> Div {
    let star_target = effort.map(|e| e.entry.clone());
    let pitch = ROW + GAP;
    let count = listed.lines.len();
    let line = move |this: &mut V, i: usize, cx: &mut Context<V>| {
        let line = div().w_full().h(px(pitch));
        match &listed.lines[i] {
            Line::Heading(name) => line.child(header(name)),
            Line::Pick(entry) => {
                let preview = entry.previewed(this.draft());
                let target = if preview { star_target.as_ref().unwrap_or(entry) } else { entry };
                let row = model_row(id, i, target, listed.on == Some(i), mixed, star.clone(), cx).when(preview, |d| d.bg(FILL_2));
                let (choose, hovered, picked) = (choose.clone(), listed.clone(), listed.clone());
                let row = row.on_mouse_move(cx.listener(move |this, _: &MouseMoveEvent, _, cx| {
                    let draft = this.draft();
                    if !preview && !draft.slider.borrow().dragging() {
                        let Line::Pick(model) = &hovered.lines[i] else { return };
                        draft.preview = Some(Preview::Row(model.clone()));
                        draft.reset_slider();
                        cx.notify();
                    }
                }));
                line.child(row.when(!entry.missing, |row| {
                    row.on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                        if let Line::Pick(entry) = &picked.lines[i] {
                            choose(this, entry, Selection::Row, cx);
                        }
                    }))
                }))
            }
        }
    };
    // The last row's gap stands in for part of the padding under it.
    let fit = |list: UniformList| list.size_full().px(px(PAD)).pt(px(PAD)).pb(px(PAD - GAP));
    pick_list("model-list", count, scroll, div().flex_1().min_h_0(), fit, line, cx)
}

/// What the models under it share, small and in capitals.
fn header(name: &str) -> Div {
    div()
        .h(px(ROW))
        .px(px(10.))
        .pb(px(5.))
        .flex()
        .items_end()
        .text_size(px(10.))
        .font_weight(FontWeight::MEDIUM)
        .text_color(TEXT_4)
        .child(i18n::t(name).to_string())
}

/// A model's row, checked if it's the one in use, its star showing if set, on the row in use, or under the pointer.
/// The favorites mix providers, so `mixed` names the row's. One whose agent isn't installed is dimmed and says why.
pub(crate) fn model_row<V: 'static>(id: &'static str, i: usize, entry: &Entry, on: bool, mixed: bool, star: Star<V>, cx: &mut Context<V>) -> Stateful<Div> {
    let starred = entry.starred;
    let picked = entry.clone();
    let toggle = (!entry.value.is_empty()).then(|| {
        div()
            .id(("model-star", i))
            .size(px(22.))
            .flex()
            .flex_none()
            .items_center()
            .justify_center()
            .rounded(px(6.))
            .hover(|s| s.bg(FILL_3))
            .when(!on && !starred, |d| d.opacity(0.).group_hover(ROW_GROUP, |s| s.opacity(1.)))
            .child(icon(if starred { "star-fill" } else { "star" }, 14., if starred { WAITING_DOT } else { TEXT_3 }))
            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                cx.stop_propagation();
                star(this, &picked, cx);
            }))
    });
    let label = div().flex_1().min_w_0().truncate().font_weight(FontWeight::MEDIUM).child(entry.label.clone());
    let detail =
        (mixed && starred && !entry.effort.is_empty()).then(|| div().flex_none().text_color(TEXT_3).child(i18n::t(&effort_label(&entry.effort)).to_string()));
    let lead = mixed.then(|| provider_icon(&entry.provider, 14., TEXT_3));
    if entry.missing {
        let why = not_found(&entry.provider);
        // Only the name dims: the star still takes the favorite off.
        let dimmed = div().flex_1().min_w_0().flex().items_center().gap(px(8.)).opacity(0.3).children(lead).child(label).children(detail);
        return row((id, i), on)
            .group(ROW_GROUP)
            .pr(px(6.))
            .cursor_default()
            .child(dimmed)
            .child(check(on))
            .children(toggle)
            .tooltip(move |window, cx| Tooltip::new(why.clone()).build(window, cx));
    }
    row((id, i), on).group(ROW_GROUP).pr(px(6.)).children(lead).child(label).children(detail).child(check(on)).children(toggle)
}

/// Empties the panel's search and gives it the keys.
pub(crate) fn focus_search(search: &Entity<InputState>, window: &mut Window, cx: &mut App) {
    search.update(cx, |s, cx| {
        s.set_value("", window, cx);
        s.focus(window, cx);
    });
}

/// The agent's listed name for the model, else the model's label.
pub(crate) fn listed_name(model: &str, names: &[ListedModel]) -> String {
    names.iter().find(|m| m.value == model).map_or_else(|| model_or_default(model), |m| m.name.clone())
}

/// The entries whose model name or who serves it holds `query`, any case. Where the list is `mixed`, their agent's name
/// counts too; in an agent's own list it would match every model.
fn matching(entries: Vec<Entry>, query: &str, mixed: bool) -> Vec<Entry> {
    let query = query.trim().to_lowercase();
    if query.is_empty() {
        return entries;
    }
    let agent = |e: &Entry| if mixed { provider_name(&e.provider) } else { "" };
    entries.into_iter().filter(|e| format!("{} {} {}", e.label, e.upstream, agent(e)).to_lowercase().contains(&query)).collect()
}

/// `provider`'s `models` as the panel lists them, after a `current` one the list lacks.
fn entries(provider: &str, models: &[ListedModel], current: &str) -> Vec<Entry> {
    model_options(models, current)
        .map(|(value, label, upstream)| Entry {
            provider: provider.into(),
            value: value.into(),
            label: label.into(),
            upstream: upstream.into(),
            missing: false,
            starred: false,
            effort: String::new(),
        })
        .collect()
}

/// The `saved` models of the agents `shown`, under the names their agents' `models` give them.
fn saved_entries<'a, 'm>(saved: impl Iterator<Item = (&'a str, &'a str, &'a str)>, shown: &[&str], models: impl Fn(&str) -> &'m [ListedModel]) -> Vec<Entry> {
    saved
        .filter(|(provider, _, _)| shown.contains(provider))
        .map(|(provider, model, effort)| {
            let listed = models(provider).iter().find(|m| m.value == model);
            let (label, upstream) = listed.map_or_else(|| (model_or_default(model), String::new()), |m| (m.name.clone(), m.upstream.clone()));
            Entry { provider: provider.into(), value: model.into(), label, upstream, missing: false, starred: false, effort: effort.into() }
        })
        .collect()
}

/// `entries` as the lines `viewed` lists: under who serves each, where `by_upstream` groups them.
fn lines(viewed: &str, entries: Vec<Entry>) -> Vec<Line<Entry>> {
    grouped(by_upstream(viewed, entries, |e| &e.upstream))
}

/// What Favorites lists: the starred models, then under Recent the last `RECENT` picked that have no star.
fn favorite_lines(favorites: Vec<Entry>, recent: Vec<Entry>) -> Vec<Line<Entry>> {
    let recent: Vec<_> = recent.into_iter().filter(|r| !favorites.iter().any(|f| (&f.provider, &f.value) == (&r.provider, &r.value))).take(RECENT).collect();
    let heading = (!recent.is_empty()).then(|| Line::Heading("RECENT".into()));
    favorites.into_iter().map(Line::Pick).chain(heading).chain(recent.into_iter().map(Line::Pick)).collect()
}

/// What `viewed`, named `name`, says with nothing to list.
fn empty_note(viewed: &str, name: &str, searching: bool, installed: bool, loading: bool) -> String {
    match viewed {
        FAVORITES if !searching => i18n::t("No favorite or recent models").into(),
        agent if agent != FAVORITES && !installed => not_found(agent),
        _ if searching => i18n::t("No matching models").into(),
        _ if loading => i18n::tf("Loading {} models\u{2026}", &[name]),
        _ => couldnt_list(name, ""),
    }
}

pub(crate) fn model_checked(lines: &[Line<Entry>], matches_model: impl Fn(&Entry) -> bool, effort: Option<&str>) -> Option<usize> {
    let exact = effort.and_then(|level| checked(lines, |e| e.effort == level && matches_model(e)));
    exact.or_else(|| checked(lines, |e| e.effort.is_empty() && matches_model(e)))
}

/// The line of the model a launch of `pick` runs: the one picked, else `settings`' for its agent.
fn launching_line(lines: &[Line<Entry>], pick: &LaunchPick, settings: &str, effort: Option<&str>) -> Option<usize> {
    let runs = if pick.model.is_empty() { settings } else { &pick.model };
    model_checked(lines, |e| e.provider == pick.provider && e.value == runs, effort)
}

/// Where `agent`'s tab sits in the rail that lists the `offered` agents and `current` under Favorites.
fn rail_tab(offered: &[&'static str], current: &str, agent: &str) -> Option<usize> {
    listed_agents(offered, &[current]).iter().position(|p| *p == agent).map(|at| at + 1)
}

/// How tall the rail is with `tabs` tabs, unscrolled.
const fn rail_extent(tabs: usize) -> f32 {
    tabs as f32 * (TAB + TAB_GAP) - TAB_GAP + 2. * RAIL_PAD
}

/// How far the rail scrolls, in whole tabs, to show its `tab`'th entry.
fn rail_offset(tab: usize) -> f32 {
    (tab + 1).saturating_sub(RAIL_TABS) as f32 * (TAB + TAB_GAP)
}

/// Scrolls `rail` to its `tab`'th entry. A rail that just opened has no layout yet for `ScrollHandle::scroll_to_item`
/// to go by, so the offset is worked out from the tabs' fixed size.
pub(crate) fn show_rail_tab(rail: &ScrollHandle, tab: usize) {
    rail.set_offset(point(px(0.), px(-rail_offset(tab))));
}

pub(crate) fn row(id: impl Into<ElementId>, selected: bool) -> Stateful<Div> {
    div()
        .id(id)
        .h(px(ROW))
        .px(px(10.))
        .flex()
        .flex_none()
        .items_center()
        .gap(px(8.))
        .rounded(px(6.))
        .cursor_pointer()
        .text_size(px(13.))
        .when(selected, |d| d.bg(FILL_2))
        .when(!selected, |d| d.hover(|s| s.bg(FILL_2)))
}

pub(crate) fn rows(id: &'static str, rows: Vec<Stateful<Div>>) -> Stateful<Div> {
    div().id(id).flex().flex_col().gap(px(GAP)).children(rows)
}

pub(crate) fn check(on: bool) -> Div {
    div().w(px(16.)).flex().flex_none().justify_end().when(on, |d| d.child(icon("check", 14., TEXT)))
}

pub(crate) struct Launch {
    pub(crate) pick: LaunchPick,
    pub(crate) project: Option<String>,
    pub(crate) model: String,
    pub(crate) detail: Option<String>,
    pub(crate) panel: Option<PanelData>,
}

pub(crate) struct PanelData {
    viewed: String,
    tabs: Vec<RailTab>,
    models: Models,
    effort: Option<EffortData>,
    settings: Vec<ModelSetting>,
    note: Option<String>,
}

pub(crate) enum Models {
    Listed(Rc<Listed>),
    Nothing(String),
}

impl Listed {
    fn preview(&self, draft: &Draft) -> Option<usize> {
        draft.preview.as_ref()?;
        checked(&self.lines, |e| e.previewed(draft))
    }

    pub(crate) fn hovered<'a>(&'a self, draft: &'a Draft) -> Option<Hovered<'a>> {
        if let Some(Preview::Running(entry)) = &draft.preview {
            return Some(Hovered { entry, current: true, center: SEARCH_HEIGHT + ROW / 2. });
        }
        let i = self.preview(draft)?;
        let Line::Pick(entry) = &self.lines[i] else { return None };
        let offset = f32::from(draft.scroll.0.borrow().base_handle.offset().y);
        let center = SEARCH_HEIGHT + PAD + i as f32 * (ROW + GAP) + ROW / 2. + offset;
        (!entry.missing).then_some(Hovered { entry, current: self.on == Some(i), center })
    }
}

pub(crate) struct Hovered<'a> {
    pub(crate) entry: &'a Entry,
    pub(crate) current: bool,
    center: f32,
}

impl Hovered<'_> {
    pub(crate) fn effort_data(self, agents: &Agents, draft: &Draft, levels: Vec<String>, on: Option<String>) -> Option<EffortData> {
        let Self { entry, current, center } = self;
        if levels.is_empty() {
            return None;
        }
        let mut entry = entry.clone();
        let on = if current { on } else { entry.preferred_effort(agents, &levels).or(on) };
        if !entry.starred {
            entry.effort = draft.slider.borrow().picked.clone().or_else(|| on.clone()).unwrap_or_default();
            entry.starred = agents.is_favorite(&entry.provider, &entry.value, &entry.effort);
        }
        Some(EffortData { entry, current, center, levels, on })
    }
}

pub(crate) struct EffortData {
    pub(crate) entry: Entry,
    pub(crate) current: bool,
    pub(crate) center: f32,
    pub(crate) levels: Vec<String>,
    pub(crate) on: Option<String>,
}

impl EffortData {
    pub(crate) fn side<V: 'static>(&self, id: &'static str, draft: &Draft, pick: launch::Pick<V>, cx: &mut Context<V>) -> Div {
        let word = providers::known(&self.entry.provider).effort_word;
        draft.slider.borrow_mut().commit_unchanged = !self.current;
        let slider = effort_slider(id, word, (&self.levels, self.on.as_ref()), &draft.slider, pick, cx);
        let title = div()
            .h(px(TITLE_HEIGHT))
            .px(px(14.))
            .flex()
            .items_center()
            .gap(px(7.))
            .text_size(px(13.))
            .font_weight(FontWeight::MEDIUM)
            .child(provider_icon(&self.entry.provider, 15., TEXT_2))
            .child(div().truncate().child(self.entry.label.clone()));
        let height = TITLE_HEIGHT + effort_slider::HEIGHT;
        let bottom = (PANEL_HEIGHT - self.center - height / 2.).clamp(0., PANEL_HEIGHT - height);
        ui::pop(div()).w(px(SIDE_WIDTH)).mb(px(bottom)).flex_none().flex().flex_col().child(title).child(slider)
    }
}

impl Composer {
    pub(crate) fn model_pill(&mut self, launch: &Launch, cx: &mut Context<Self>) -> Div {
        let open = self.draft.menu == Some(Menu::Model);
        let (provider, project) = (launch.pick.provider.clone(), launch.project.clone());
        let chip = ui::popover_trigger(
            super::picker(model_effort_pill(&launch.pick.provider, launch.model.clone(), launch.detail.clone()), "composer-model", open),
            open,
            cx.listener(move |this, _: &MouseDownEvent, window, cx| this.toggle_model(&provider, project.as_deref(), window, cx)),
        );
        let menu = launch.panel.as_ref().map(|data| {
            let menu = popup("composer-model-menu", self.model_panel(launch, data, cx), |this, cx| _ = this.shut_menu(cx), cx);
            ui::dropdown(36., ui::menu_in("composer-model-menu-in", menu))
        });
        div().relative().child(chip).children(menu)
    }

    pub(crate) fn toggle_model(&mut self, provider: &str, project: Option<&str>, window: &mut Window, cx: &mut Context<Self>) {
        if self.toggle(Menu::Model, cx) {
            focus_search(&self.search, window, cx);
            cx.emit(ComposerEvent::ModelsOpened { provider: provider.into(), project: project.map(Into::into) });
        }
    }

    fn model_panel(&self, launch: &Launch, data: &PanelData, cx: &mut Context<Self>) -> Div {
        let (pick, project) = (&launch.pick, &launch.project);
        let (search, view) = (self.search.clone(), self.draft.view_of());
        let rail = model_rail(&data.viewed, &data.tabs, &view.rail, Rc::new(|_: &mut Self, entry, cx| cx.emit(ComposerEvent::Viewed(entry))), cx);
        let (from, repo) = (pick.clone(), project.clone());
        let choose: Choose<Self> = Rc::new(move |_, entry, selection, cx| {
            cx.emit(ComposerEvent::Picked { entry: entry.clone(), selection, from: from.clone(), project: repo.clone() })
        });
        let list = match &data.models {
            Models::Nothing(note) => empty_list(note.clone()),
            Models::Listed(listed) => {
                let star: Star<Self> = Rc::new(|_, entry, cx| cx.emit(ComposerEvent::Starred(entry.clone())));
                model_list("composer-model-row", listed.clone(), data.viewed == FAVORITES, data.effort.as_ref(), &view.scroll, (choose.clone(), star), cx)
            }
        };
        let effort = data.effort.as_ref().map(|e| {
            let entry = e.entry.clone();
            e.side("composer-effort", &self.draft, Rc::new(move |this, effort, cx| choose(this, &entry, Selection::Slider(effort), cx)), cx)
        });
        let hidden = effort.is_none().then(|| effort_slider::hand_back(&view.slider, search.read(cx).focus_handle(cx))).flatten();
        let settings = data.settings.iter().enumerate().map(|(i, s)| {
            let (current, project, id) = (pick.clone(), project.clone(), s.id.clone());
            let choose: launch::Pick<Self> = Rc::new(move |this, value, cx| this.adjusted(project.clone(), current.with_option(&id, value), cx));
            let on = pick.options.get(&s.id).unwrap_or(&s.default);
            choice_menu(("composer-setting", i), s.name.clone().into(), (&s.choices, Some(on)), &view.effort, |c, _, f| f(&mut c.draft.effort), choose, cx)
        });
        panel(rail, &search, list, data.note.clone(), effort, settings.collect()).children(hidden)
    }

    fn adjusted(&mut self, project: Option<String>, pick: LaunchPick, cx: &mut Context<Self>) {
        self.draft.adjust(project, pick);
        cx.notify();
    }
}

pub(crate) fn model_rail<V: 'static>(viewed: &str, tabs: &[RailTab], scroll: &ScrollHandle, view: View<V>, cx: &mut Context<V>) -> Div {
    let tab = |id: &'static str, glyph: AnyElement, name: String, cx: &mut Context<V>| {
        let (over, hover, click) = (id != viewed, view.clone(), view.clone());
        div()
            .id(id)
            .size(px(TAB))
            .flex()
            .flex_none()
            .items_center()
            .justify_center()
            .rounded(px(9.))
            .cursor_pointer()
            .when(id == viewed, |d| d.bg(FILL_3))
            .when(id != viewed, |d| d.hover(|s| s.bg(FILL_2)))
            .child(glyph)
            .tooltip(move |window, cx| Tooltip::new(name.clone()).build(window, cx))
            .on_hover(cx.listener(move |this, hovered: &bool, _, cx| {
                if *hovered && over {
                    hover(this, id, cx);
                }
            }))
            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| click(this, id, cx)))
    };
    let favorites = tab(FAVORITES, icon("star", 16., TEXT_2).into_any_element(), i18n::t("Favorites and recent").into(), cx);
    let agents: Vec<_> = tabs.iter().map(|t| tab(t.id, provider_icon(t.id, 16., TEXT), t.name.clone(), cx).when(t.dim, |d| d.opacity(0.4))).collect();
    let extent = rail_extent(agents.len() + 1);
    // The rail's height is fixed, so how far it scrolls is known before its first layout.
    let (offset, max) = (-f32::from(scroll.offset().y), (extent - RAIL_HEIGHT).max(0.));
    let bar = if extent > RAIL_HEIGHT { RAIL_BAR } else { 0. };
    let column = div()
        .id("model-rail")
        .size_full()
        .overflow_y_scroll()
        .track_scroll(scroll)
        .p(px(RAIL_PAD))
        .pr(px(RAIL_PAD + bar))
        .flex()
        .flex_col()
        .gap(px(TAB_GAP))
        .child(favorites)
        .children(agents);
    // Whole tabs only, and a line at an edge past which more of them scroll.
    let line = |more: bool| more.then(|| div().absolute().left_0().right_0().h(px(0.5)).bg(SEPARATOR));
    let tabs = div()
        .relative()
        .h(px(extent.min(RAIL_HEIGHT)))
        .child(column)
        .children(line(offset > 0.).map(|l| l.top_0()))
        .children(line(offset < max).map(|l| l.bottom_0()))
        .vertical_scrollbar(scroll);
    div().flex_none().w(px(TAB + 2. * RAIL_PAD + bar)).border_r(px(0.5)).border_color(SEPARATOR).child(tabs)
}

impl Desktop {
    /// The agent, model and effort a session starts with, and the panel that picks them.
    pub(crate) fn launch(&self, c: &Entity<Composer>, pick: &LaunchPick, project: Option<String>, cx: &App) -> Launch {
        let names = self.offered_models(&pick.provider);
        let levels = self.launch_efforts(&pick.provider, &pick.model);
        let (model, effort) = pill_label(&self.agent_name(&pick.provider), pick, &self.store.agents.provider(&pick.provider), &levels, names);
        let detail: Vec<String> = effort.into_iter().chain(settings_shown(pick, self.launch_settings(&pick.provider, &pick.model))).collect();
        let open = c.read(cx).draft.menu == Some(Menu::Model);
        let panel = open.then(|| self.launch_panel(c, pick, project.as_deref(), cx));
        Launch { pick: pick.clone(), project, model, detail: (!detail.is_empty()).then(|| detail.join(" \u{b7} ")), panel }
    }

    pub(crate) fn rail_tabs(&self, project: Option<&str>, current: &str) -> Vec<RailTab> {
        listed_agents(&self.offered_in(project), &[current]).into_iter().map(|p| RailTab { id: p, name: self.agent_name(p), dim: !self.installed(p) }).collect()
    }

    pub(crate) fn composer_event(&mut self, c: &Entity<Composer>, event: &ComposerEvent, window: &mut Window, cx: &mut Context<Self>) {
        let held = Held::Composer(c.clone());
        match event {
            ComposerEvent::Opened => {}
            ComposerEvent::ModelsOpened { provider, project } => self.models_opened(&held, provider, project.as_deref(), cx),
            ComposerEvent::Viewed(entry) => self.view_models(&held, entry, cx),
            ComposerEvent::Picked { entry, selection, from, project } => {
                let (provider, model) = (&entry.provider, &entry.value);
                let base = from.switched(provider);
                let levels = self.launch_efforts(provider, model);
                let effort =
                    self.picked_effort(entry, selection, &levels).or_else(|| levels.contains(&base.effort).then(|| base.effort.clone())).unwrap_or_default();
                self.model_used(provider, model, cx);
                let pick = LaunchPick { effort, ..base.on_model(model, self.launch_settings(provider, model)) };
                c.update(cx, |c, cx| {
                    if matches!(selection, Selection::Slider(_)) {
                        c.adjusted(project.clone(), pick, cx);
                    } else {
                        c.choose(project.clone(), pick, cx);
                    }
                });
                cx.notify();
            }
            ComposerEvent::Starred(entry) => self.star_model(entry, cx),
            ComposerEvent::Attach => {
                let c = c.clone();
                self.pick_path(false, window, cx, move |_, paths, _, cx| {
                    c.update(cx, |c, cx| {
                        c.draft.drop_files(&paths);
                        cx.notify();
                    })
                });
            }
            ComposerEvent::Unsaved(..) => {}
        }
    }

    pub(crate) fn picked_effort(&mut self, entry: &Entry, selection: &Selection, levels: &[String]) -> Option<String> {
        let effort = match selection {
            Selection::Slider(level) => level.clone(),
            Selection::Row => entry.preferred_effort(&self.store.agents, levels)?,
        };
        self.store.agents.remember_effort(&entry.provider, &entry.value, &effort);
        Some(effort)
    }

    pub(crate) fn star_model(&mut self, entry: &Entry, cx: &mut Context<Self>) {
        self.store.agents.toggle_favorite(&entry.provider, &entry.value, &entry.effort);
        self.store.save();
        cx.notify();
    }

    /// Lists `entry`'s models, asking an agent's CLI for them once. The favorites ask nobody: pointing at them would
    /// start every starred agent.
    pub(crate) fn view_models(&mut self, held: &Held, entry: &'static str, cx: &mut Context<Self>) {
        held.edit(self, cx, |d| d.view(entry));
        if entry != FAVORITES {
            self.load_models_of(entry, cx);
        }
        cx.notify();
    }

    /// `provider`'s `model` was picked and now runs, or will on launch: it goes first under Recent.
    pub(crate) fn model_used(&mut self, provider: &str, model: &str, cx: &mut Context<Self>) {
        self.store.agents.used(provider, model);
        self.save_soon(cx);
    }

    pub(crate) fn models_opened(&mut self, held: &Held, provider: &str, project: Option<&str>, cx: &mut Context<Self>) {
        self.models.retry();
        self.load_models_of(provider, cx);
        if let Some(tab) = rail_tab(&self.offered_in(project), provider, provider) {
            held.edit(self, cx, |d| show_rail_tab(&d.rail, tab));
        }
    }

    /// What `model_lines` reads besides what it's given; lines built from it are stale once it changes.
    pub(crate) fn lines_from(&self, project: Option<&str>) -> impl Hash + '_ {
        let agents = &self.store.agents;
        (
            self.models.revision,
            &agents.favorites,
            &agents.effort_favorites,
            &agents.recent,
            &agents.disabled,
            self.store.hidden(project),
            LaunchPick::PROVIDERS.map(|p| self.installed(p)),
        )
    }

    /// What `viewed` lists that holds `query`: an agent's models after `current`, one of its own the list lacks, each
    /// under who serves it where `viewed` names them; or the favorite and recent models of the agents `project` shows,
    /// under the names their agents give them.
    pub(crate) fn model_lines(&self, viewed: &str, current: &str, query: &str, project: Option<&str>) -> Vec<Line<Entry>> {
        let found = |entries: Vec<Entry>| {
            matching(
                entries
                    .into_iter()
                    .map(|e| Entry { missing: !self.installed(&e.provider), starred: self.store.agents.is_favorite(&e.provider, &e.value, &e.effort), ..e })
                    .collect(),
                query,
                viewed == FAVORITES,
            )
        };
        if viewed != FAVORITES {
            return lines(viewed, found(entries(viewed, self.offered_models(viewed), current)));
        }
        let shown = self.store.agents.favored(&self.agents, self.store.hidden(project));
        let favorites = saved_entries(self.store.agents.favorites(), &shown, |p| self.offered_models(p));
        let recent = self.store.agents.recent.iter().map(|(p, m)| (p.as_str(), m.as_str(), ""));
        favorite_lines(found(favorites), found(saved_entries(recent, &shown, |p| self.offered_models(p))))
    }

    pub(crate) fn no_models_note(&self, viewed: &str, query: &str) -> String {
        empty_note(viewed, &self.agent_name(viewed), !query.trim().is_empty(), self.installed(viewed), self.models.loading(viewed))
    }

    /// What the panel says under `viewed`'s list: that its CLI listed no models, and why.
    pub(crate) fn models_note(&self, viewed: &str) -> Option<String> {
        self.models.failure(viewed).map(|why| couldnt_list(&self.agent_name(viewed), why))
    }

    fn launch_panel(&self, c: &Entity<Composer>, pick: &LaunchPick, project: Option<&str>, cx: &App) -> PanelData {
        let draft = &c.read(cx).draft;
        let viewed = draft.viewing.unwrap_or(&pick.provider);
        let query = c.read(cx).search.read(cx).value();
        // With no pick, the session starts on Settings' model.
        let app = self.store.agents.provider(&pick.provider);
        let settings = &app.model;
        let levels = self.launch_efforts(&pick.provider, &pick.model);
        let shown = effort_shown(pick, &app, &levels, self.offered_models(&pick.provider))
            .map(String::as_str)
            .or_else(|| (!pick.effort.is_empty() && levels.is_empty()).then_some(pick.effort.as_str()));
        let listed = draft.listed.get((viewed, &*query, &pick.provider, &pick.model, shown, settings, self.lines_from(project)), || {
            let lines = self.model_lines(viewed, if viewed == pick.provider { &pick.model } else { "" }, &query, project);
            Listed { on: launching_line(&lines, pick, settings, shown), lines }
        });
        let effort = listed.hovered(draft).and_then(|hover| {
            let entry = hover.entry;
            let levels = self.launch_efforts(&entry.provider, &entry.value);
            let preview = LaunchPick { model: entry.value.clone(), ..pick.switched(&entry.provider) };
            let on = effort_shown(&preview, &self.store.agents.provider(&entry.provider), &levels, self.offered_models(&entry.provider)).cloned();
            hover.effort_data(&self.store.agents, draft, levels, on)
        });
        let models = if listed.lines.is_empty() { Models::Nothing(self.no_models_note(viewed, &query)) } else { Models::Listed(listed) };
        let own = viewed == pick.provider;
        let settings = if own { self.launch_settings(&pick.provider, &pick.model).to_vec() } else { Vec::new() };
        PanelData { viewed: viewed.into(), tabs: self.rail_tabs(project, &pick.provider), models, effort, settings, note: self.models_note(viewed) }
    }
}

#[cfg(test)]
mod tests {
    use super::{
        Entry, FAVORITES, Line, RAIL_HEIGHT, RAIL_PAD, TAB, TAB_GAP, empty_note, entries, favorite_lines, launching_line, lines, matching, pill_label,
        rail_offset, rail_tab, saved_entries, settings_shown,
    };
    use agents::ListedModel;
    use store::LaunchPick;
    use store::prefs::agents::Provider;

    fn entry(provider: &str, value: &str, label: &str) -> Entry {
        let upstream = value.split_once('/').map_or("", |(who, _)| who).into();
        Entry { provider: provider.into(), value: value.into(), label: label.into(), upstream, missing: false, starred: false, effort: String::new() }
    }

    fn listed(upstream: &str, value: &str, name: &str) -> ListedModel {
        ListedModel { value: value.into(), name: name.into(), resolved: value.into(), upstream: upstream.into(), ..ListedModel::default() }
    }

    fn labels(entries: Vec<Entry>) -> Vec<String> {
        entries.into_iter().map(|e| e.label).collect()
    }

    #[test]
    fn the_preview_belongs_to_the_hovered_list_even_when_search_reuses_the_row() {
        use super::{Draft, Listed, Rc};
        let list = |name| Rc::new(Listed { lines: vec![Line::Pick(entry("claude", name, name))], on: None });
        let opus = list("opus");
        let mut draft = Draft { preview: Some(super::Preview::Row(entry("claude", "opus", "Opus"))), ..Default::default() };
        assert_eq!(opus.hovered(&draft).map(|h| (h.entry.value.as_str(), h.current)), Some(("opus", false)));
        assert!(list("opus").hovered(&draft).is_some(), "choosing an effort rebuilds the list");
        assert!(list("sonnet").hovered(&draft).is_none());
        draft.view("codex");
        assert!(opus.hovered(&draft).is_none());
    }

    #[test]
    fn a_filtered_out_agent_default_loses_its_slider() {
        let draft = super::Draft { preview: Some(super::Preview::Row(entry("pi", "", "Agent default"))), ..Default::default() };
        assert!(super::Listed { lines: vec![], on: None }.hovered(&draft).is_none());
    }

    #[test]
    fn preview_follows_the_model_when_recent_reorders() {
        let (a, b) = (entry("codex", "astra", "Astra"), entry("codex", "sol", "Sol"));
        let draft = super::Draft { preview: Some(super::Preview::Row(b.clone())), ..Default::default() };
        let after = super::Listed { lines: favorite_lines(vec![], vec![b, a]), on: None };
        assert_eq!(after.preview(&draft), Some(1));
    }

    #[test]
    fn an_exact_favorite_is_checked_over_an_older_pair() {
        let saved = saved_entries([("claude", "opus", ""), ("claude", "opus", "high")].into_iter(), &["claude"], |_| &[]);
        assert_eq!(launching_line(&favorite_lines(saved, vec![]), &pick("claude", "opus", "high"), "", Some("high")), Some(1));
    }

    #[test]
    fn returning_to_a_model_recalls_its_effort_unless_a_favorite_names_another() {
        let mut agents = super::Agents::default();
        agents.remember_effort("codex", "astra", "xhigh");
        agents.remember_effort("claude", "opus", "low");
        let mut astra = entry("codex", "astra", "Astra");
        let levels = ["low".into(), "high".into(), "xhigh".into()];
        assert_eq!(astra.preferred_effort(&agents, &levels).as_deref(), Some("xhigh"));
        assert_eq!(astra.preferred_effort(&agents, &levels[..2]), None);
        astra.effort = "high".into();
        assert_eq!(astra.preferred_effort(&agents, &levels).as_deref(), Some("high"));
    }

    #[test]
    fn favorites_of_one_model_check_only_the_selected_effort() {
        let favorites = [("claude", "opus", "high"), ("claude", "opus", "max")];
        let saved = saved_entries(favorites.into_iter(), &["claude"], |_| &[]);
        let lines = favorite_lines(saved, vec![entry("claude", "opus", "Opus")]);
        assert_eq!(lines.len(), 2);
        assert_eq!(launching_line(&lines, &pick("claude", "opus", "max"), "", Some("max")), Some(1));
        assert_eq!(launching_line(&lines, &pick("claude", "opus", "low"), "", Some("low")), None);
    }

    #[test]
    fn favorites_list_only_enabled_agents_under_their_own_names() {
        let favorites = [("claude", "opus", ""), ("codex", "sol", ""), ("claude", "claude-gone-9", "")];
        let models = [listed("", "opus", "Opus")];
        let found = |query: &str| labels(matching(saved_entries(favorites.into_iter(), &["claude"], |_| &models), query, true));
        assert_eq!(found(""), [("Opus".to_string()), super::model_or_default("claude-gone-9")]);
        assert_eq!(found("opu"), ["Opus"]);
    }

    fn pick(provider: &str, model: &str, effort: &str) -> LaunchPick {
        LaunchPick { provider: provider.into(), model: model.into(), effort: effort.into(), ..LaunchPick::default() }
    }

    #[test]
    fn the_pill_names_the_pick_else_settings_else_the_agent() {
        let none = Provider::default();
        let settings = Provider { model: "sonnet".into(), effort: "xhigh".into(), ..Provider::default() };
        let efforts = &agents::providers::builtin_info("claude").efforts;
        assert_eq!(pill_label("Claude Code", &pick("claude", "", ""), &none, efforts, &[]), ("Claude Code".into(), None));
        assert_eq!(pill_label("Claude Code", &pick("claude", "", ""), &settings, efforts, &[]), ("Sonnet".into(), Some("Extra high".into())));
        assert_eq!(pill_label("Claude Code", &pick("claude", "opus", "high"), &settings, efforts, &[]), ("Opus".into(), Some("High".into())));
    }

    #[test]
    fn a_codex_pill_shows_the_listed_name_and_no_effort() {
        let settings = Provider { effort: "high".into(), ..Provider::default() };
        let names =
            [agents::ListedModel { value: "gpt-6-astra".into(), name: "GPT-6-Astra".into(), resolved: "gpt-6-astra".into(), ..agents::ListedModel::default() }];
        assert_eq!(pill_label("Codex", &pick("codex", "gpt-6-astra", ""), &settings, &[], &names), ("GPT-6-Astra".into(), None));
        assert_eq!(pill_label("Codex", &pick("codex", "gpt-5", ""), &settings, &[], &names).0, "gpt-5");
    }

    #[test]
    fn with_no_effort_picked_the_pill_shows_the_models_own() {
        let efforts = ["low".to_string(), "high".to_string()];
        let names =
            [agents::ListedModel { value: "gpt-6-sol".into(), name: "GPT-6-Sol".into(), default_effort: "low".into(), ..agents::ListedModel::default() }];
        let none = Provider::default();
        assert_eq!(pill_label("Codex", &pick("codex", "gpt-6-sol", ""), &none, &efforts, &names), ("GPT-6-Sol".into(), Some("Low".into())));
        assert_eq!(pill_label("Codex", &pick("codex", "gpt-6-sol", "high"), &none, &efforts, &names).1.as_deref(), Some("High"));
        assert_eq!(pill_label("Codex", &pick("codex", "", ""), &none, &efforts, &names), ("Codex".into(), None));
        let lacking = Provider { effort: "ultra".into(), ..Provider::default() };
        assert_eq!(pill_label("Codex", &pick("codex", "gpt-6-sol", ""), &lacking, &efforts, &names).1.as_deref(), Some("Low"));
    }

    #[test]
    fn the_pill_names_the_settings_picked_off_the_models_own() {
        let setting = |id: &str, name: &str, choices: &[(&str, &str)]| agents::ModelSetting {
            id: id.into(),
            name: name.into(),
            choices: choices.iter().map(|(v, l)| (v.to_string(), l.to_string())).collect(),
            default: choices[0].0.into(),
        };
        let settings = [
            setting("fast", "Fast", &[("false", "Off"), ("true", "On")]),
            setting("thinking", "Thinking", &[("true", "On"), ("false", "Off")]),
            setting("mode", "Agent", &[("build", "Build"), ("review", "Review")]),
        ];
        let picked = |options: &[(&str, &str)]| {
            settings_shown(
                &LaunchPick { options: options.iter().map(|(k, v)| (k.to_string(), v.to_string())).collect(), ..pick("cursor", "gpt-5.4", "") },
                &settings,
            )
        };
        assert_eq!(picked(&[]), Vec::<String>::new());
        assert_eq!(picked(&[("fast", "true"), ("thinking", "false"), ("mode", "review")]), ["Fast", "Thinking off", "Review"]);
        assert_eq!(
            picked(&[("fast", "false"), ("thinking", "true"), ("mode", "build"), ("gone", "x"), ("mode", "nope")]),
            Vec::<String>::new(),
            "its own, or one it lacks"
        );
    }

    #[test]
    fn a_search_keeps_the_models_whose_name_holds_it() {
        let choices = |names: &[&str]| names.iter().map(|n| entry("codex", &n.to_lowercase(), n)).collect::<Vec<_>>();
        assert_eq!(labels(matching(choices(&["Default", "GPT-6-Sol", "GPT-6-Astra", "GPT-5.6-Sol"]), " sol ", false)), ["GPT-6-Sol", "GPT-5.6-Sol"]);
        assert_eq!(matching(choices(&["Default", "Opus"]), "", false).len(), 2);
    }

    #[test]
    fn a_search_also_finds_a_model_by_its_agent_or_by_who_serves_it() {
        let mixed = || {
            vec![
                entry("claude", "opus", "Opus"),
                entry("opencode", "anthropic/claude-sonnet-4-6", "Sonnet 4.6"),
                entry("opencode", "zai/glm-5", "GLM 5"),
                entry("hermes", "kimi", "Kimi K2.5"),
            ]
        };
        assert_eq!(labels(matching(mixed(), "anthropic", true)), ["Sonnet 4.6"]);
        assert_eq!(labels(matching(mixed(), "OpenCode", true)), ["Sonnet 4.6", "GLM 5"]);
        assert_eq!(labels(matching(mixed(), "hermes agent", true)), ["Kimi K2.5"]);
        assert_eq!(labels(matching(mixed(), "claude", true)), ["Opus"], "the id serving a model is not its name");
    }

    #[test]
    fn in_an_agent_s_own_list_its_name_matches_no_model() {
        let omp = || {
            vec![
                entry("omp", "anthropic/claude-opus-4-5", "Claude Opus 4.5"),
                entry("omp", "zai/glm-5", "GLM 5"),
                entry("omp", "google/gemini-3-pro", "Gemini 3 Pro"),
            ]
        };
        assert_eq!(labels(matching(omp(), "omp", false)), Vec::<String>::new());
        assert_eq!(labels(matching(omp(), "opus", false)), ["Claude Opus 4.5"]);
        assert_eq!(labels(matching(omp(), "zai", false)), ["GLM 5"], "who serves it still does");
        assert_eq!(labels(matching(omp(), "omp", true)).len(), 3, "among the favorites, where agents mix");
    }

    #[test]
    fn a_model_is_listed_under_who_its_agent_says_serves_it() {
        let hermes =
            [listed("ChatGPT or Codex Subscription", "openai-codex:gpt-6-sol", "GPT 6 Sol"), listed("DeepSeek", "deepseek:deepseek-flash", "Deepseek Flash")];
        let found = entries("hermes", &hermes, "moa:gone");
        assert_eq!(
            found.iter().map(|e| (e.label.as_str(), e.upstream.as_str())).collect::<Vec<_>>(),
            [("moa:gone", ""), ("GPT 6 Sol", "ChatGPT or Codex Subscription"), ("Deepseek Flash", "DeepSeek")]
        );
        assert_eq!(labels(matching(found, "chatgpt", false)), ["GPT 6 Sol"]);
    }

    fn shown(viewed: &str, entries: Vec<Entry>) -> Vec<String> {
        named(lines(viewed, entries))
    }

    fn named(lines: Vec<Line<Entry>>) -> Vec<String> {
        lines
            .into_iter()
            .map(|l| match l {
                Line::Heading(name) => format!("# {name}"),
                Line::Pick(e) => e.label,
            })
            .collect()
    }

    #[test]
    fn the_agents_that_run_other_makers_models_sit_them_under_who_serves_each_and_the_others_list_theirs_flat() {
        let listed = || {
            vec![
                entry("opencode", "opencode/big-pickle", "Big Pickle"),
                entry("opencode", "github-copilot/gpt-5.4", "GPT 5.4"),
                entry("opencode", "opencode/glm-5", "GLM 5"),
                entry("opencode", "local", "Local"),
            ]
        };
        assert_eq!(shown("opencode", listed()), ["# OPENCODE", "Big Pickle", "GLM 5", "Local", "# GITHUB COPILOT", "GPT 5.4"]);
        assert_eq!(shown("pi", listed()), ["# OPENCODE", "Big Pickle", "GLM 5", "# GITHUB COPILOT", "GPT 5.4", "# PI", "Local"]);
        assert_eq!(shown("cursor", listed()), ["Big Pickle", "GPT 5.4", "GLM 5", "Local"]);
        assert_eq!(shown(FAVORITES, listed()).len(), 4);
    }

    #[test]
    fn favorites_come_first_then_the_models_picked_lately_that_have_no_star() {
        let favorites = || vec![entry("claude", "opus", "Opus"), entry("codex", "sol", "Sol")];
        let recent = || vec![entry("pi", "sol", "Pi Sol"), entry("claude", "opus", "Opus"), entry("claude", "haiku", "Haiku")];
        assert_eq!(named(favorite_lines(favorites(), recent())), ["Opus", "Sol", "# RECENT", "Pi Sol", "Haiku"]);
        assert_eq!(named(favorite_lines(vec![], recent())), ["# RECENT", "Pi Sol", "Opus", "Haiku"]);
        assert_eq!(named(favorite_lines(favorites(), vec![entry("claude", "opus", "Opus")])), ["Opus", "Sol"], "no heading over nothing");
        assert!(favorite_lines(vec![], vec![]).is_empty());
    }

    #[test]
    fn recent_lists_six_models_that_have_no_star_however_many_starred_ones_were_picked_since() {
        let models = |names: std::ops::Range<usize>| names.map(|n| entry("pi", &n.to_string(), &n.to_string())).collect::<Vec<_>>();
        let lines = named(favorite_lines(models(0..5), models(0..12)));
        assert_eq!(lines[5..], ["# RECENT", "5", "6", "7", "8", "9", "10"]);
    }

    #[test]
    fn two_models_of_one_name_sit_under_different_makers() {
        let pi = vec![
            entry("pi", "amazon-bedrock/claude-opus-4-5", "Claude Opus 4.5"),
            entry("pi", "anthropic/claude-opus-4-5", "Claude Opus 4.5"),
            entry("pi", "anthropic/claude-sonnet-4-5", "Claude Sonnet 4.5"),
        ];
        assert_eq!(shown("pi", pi), ["# AMAZON BEDROCK", "Claude Opus 4.5", "# ANTHROPIC", "Claude Opus 4.5", "Claude Sonnet 4.5"]);
    }

    #[test]
    fn an_agent_s_own_default_sits_under_no_heading() {
        assert_eq!(shown("hermes", vec![entry("hermes", "", "Agent default")]), ["Agent default"]);
    }

    #[test]
    fn an_empty_list_says_why() {
        let note = |viewed: &str, searching: bool, installed: bool, loading: bool| empty_note(viewed, "Hermes Agent", searching, installed, loading);
        assert_eq!(note(FAVORITES, false, true, false), "No favorite or recent models");
        assert_eq!(note(FAVORITES, true, true, false), "No matching models");
        assert_eq!(note("hermes", false, true, true), "Loading Hermes Agent models\u{2026}");
        assert_eq!(note("hermes", true, true, true), "No matching models");
        assert_eq!(note("hermes", true, true, false), "No matching models");
        assert_eq!(note("hermes", false, true, false), "Couldn't list Hermes Agent's models", "nothing was typed, so nothing failed to match");
        assert_eq!(
            note("omp", false, false, true),
            "omp not found (curl -fsSL https://omp.sh/install | sh). Install it, or restart Zoes if it is already installed."
        );
    }

    #[test]
    fn the_line_checked_is_the_model_a_launch_runs() {
        let listed = lines("claude", vec![entry("claude", "haiku", "Haiku"), entry("claude", "opus", "Opus")]);
        assert_eq!(launching_line(&listed, &pick("claude", "opus", ""), "haiku", None), Some(1));
        assert_eq!(launching_line(&listed, &pick("claude", "", ""), "haiku", None), Some(0), "with none picked, Settings' model");
        assert_eq!(launching_line(&listed, &pick("codex", "opus", ""), "", None), None, "another agent's list");
        let own_default = lines("hermes", vec![entry("hermes", "", "Agent default")]);
        assert_eq!(launching_line(&own_default, &pick("hermes", "", ""), "", None), Some(0));
    }

    #[test]
    fn the_rail_holds_favorites_then_each_agent_on_offer_and_the_one_in_use() {
        assert_eq!(rail_tab(&["claude", "codex", "hermes"], "hermes", "hermes"), Some(3));
        assert_eq!(rail_tab(&["claude", "hermes"], "pi", "hermes"), Some(3), "Pi is in use though not on offer, and comes before Hermes");
        assert_eq!(rail_tab(&["claude"], "claude", "pi"), None);
    }

    #[test]
    fn an_opened_rail_scrolls_in_whole_tabs_just_far_enough_to_show_the_agent_in_use() {
        assert_eq!(rail_offset(0), 0.);
        assert_eq!(rail_offset(6), 0., "the seventh tab fits unscrolled");
        let pitch = TAB + TAB_GAP;
        for tab in 0..11 {
            let top = RAIL_PAD + tab as f32 * pitch;
            let offset = rail_offset(tab);
            assert!(top >= offset && top + TAB + RAIL_PAD <= offset + RAIL_HEIGHT, "tab {tab} at {top} shows with the rail scrolled {offset}");
            assert_eq!(offset % pitch, 0., "tab {tab}: the top tab shows whole");
        }
        assert_eq!(super::RAIL_TABS, 7, "the rail holds seven whole tabs");
        assert_eq!(rail_offset(7), pitch);
    }
}
