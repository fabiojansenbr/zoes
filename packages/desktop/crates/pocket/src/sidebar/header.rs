use super::filter::{FIELD_H, Filter};
use super::sections::section_head;
use crate::terminal_view::context::thousands;
use gpui_kit::component::input::{Input, InputEvent};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use store::sections::{GroupBy, QuietAfter, Sort};
use theme::*;
use ui::{self, icon_button_sized};

const FILTER_IN: std::time::Duration = std::time::Duration::from_millis(220);
/// How long a submenu outlasts the pointer leaving it, as a diagonal path to it can cross another row first.
const SUBMENU_LINGER: std::time::Duration = std::time::Duration::from_millis(180);

#[derive(Clone, Copy, PartialEq)]
pub(crate) enum HeaderMenu {
    Add,
    Organize,
}

#[derive(Clone, Copy, Default, PartialEq, Debug)]
enum OrganizeMenu {
    #[default]
    Main,
    GroupBy,
    Sort,
    QuietAfter,
}

#[derive(Clone, Copy)]
enum Spot {
    Menu,
    Row(OrganizeMenu),
    Options,
}

/// The open organize menu: what it shows, and where the pointer is on it.
#[derive(Default)]
struct OrganizeState {
    shown: OrganizeMenu,
    /// What the last row under the pointer shows.
    row: OrganizeMenu,
    on_menu: bool,
    on_options: bool,
}

impl OrganizeState {
    /// Notes the pointer on or off `spot`; true when that opened a submenu at once.
    fn point(&mut self, spot: Spot, on: bool) -> bool {
        match spot {
            Spot::Menu => self.on_menu = on,
            Spot::Options => {
                self.on_options = on;
                if on {
                    self.row = self.shown;
                }
            }
            Spot::Row(to) if on => {
                self.row = to;
                if self.shown == OrganizeMenu::Main {
                    self.shown = to;
                    return to != OrganizeMenu::Main;
                }
            }
            Spot::Row(_) => {}
        }
        false
    }

    /// Shows what the pointer has come to rest on, and no submenu once it is off both; true when that changed.
    fn settle(&mut self) -> bool {
        if self.on_options {
            return false;
        }
        if !self.on_menu {
            self.row = OrganizeMenu::Main;
        }
        let changed = self.shown != self.row;
        self.shown = self.row;
        changed
    }
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum SessionView {
    Active,
    All,
    Focus,
}

impl SessionView {
    pub(super) fn offers_focus(store: &store::Store) -> bool {
        store.sidebar.pages == store::prefs::sidebar::Pages::Bottom && store.sections.group_by == GroupBy::Project
    }

    pub(super) fn selected(store: &store::Store) -> Self {
        if store.sections.active_only {
            Self::Active
        } else if store.sidebar.focus_projects && Self::offers_focus(store) {
            Self::Focus
        } else {
            Self::All
        }
    }

    pub(super) fn apply(self, store: &mut store::Store) {
        store.sections.active_only = self == Self::Active;
        store.sidebar.focus_projects = self == Self::Focus;
    }
}

#[derive(Clone, Copy)]
pub(crate) enum HeaderEvent {
    Menu(HeaderMenu),
    OpenFilter,
    FilterKey(&'static str),
    Filtered,
    FilterClosed,
    NewGroup,
    Sort(Sort),
    GroupBy(GroupBy),
    View(SessionView),
    QuietAfter(QuietAfter),
    FoldAll(bool),
    OpenFolder,
    CloneProject,
}

impl EventEmitter<HeaderEvent> for ProjectsHeader {}

#[derive(PartialEq)]
pub(crate) struct HeaderFrame {
    pub(crate) sort: Sort,
    pub(crate) offers_focus: bool,
    pub(crate) show_counts: bool,
    pub(crate) group_by: GroupBy,
    pub(crate) view: SessionView,
    pub(crate) quiet_after: QuietAfter,
    pub(crate) tally: (usize, usize),
    pub(crate) host: Option<String>,
}

pub(crate) struct ProjectsHeader {
    pub(crate) filter: Filter,
    add_menu: bool,
    organize_menu: Option<OrganizeState>,
    submenu_timer: Option<Task<()>>,
    frame: Option<HeaderFrame>,
    _sub: Subscription,
}

impl ProjectsHeader {
    pub(crate) fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let filter = Filter::new(window, cx);
        let _sub = cx.subscribe_in(&filter.input, window, |this, _, ev: &InputEvent, window, cx| match ev {
            InputEvent::Change => cx.emit(HeaderEvent::Filtered),
            // A typed query stays, so its rows can still be clicked.
            InputEvent::Blur if this.filter.query(cx).is_empty() => this.close_filter(window, cx),
            _ => {}
        });
        Self { filter, add_menu: false, organize_menu: None, submenu_timer: None, frame: None, _sub }
    }

    pub(crate) fn set(&mut self, frame: HeaderFrame, cx: &mut Context<Self>) {
        if self.frame.as_ref() != Some(&frame) {
            self.frame = Some(frame);
            crate::region::notify_after_draw(cx);
        }
    }

    pub(crate) fn menu_open(&self) -> bool {
        self.add_menu || self.organize_menu.is_some()
    }

    pub(crate) fn show(&mut self, menu: HeaderMenu, cx: &mut Context<Self>) {
        match menu {
            HeaderMenu::Add => self.add_menu = true,
            HeaderMenu::Organize => self.organize_menu = Some(OrganizeState::default()),
        }
        cx.notify();
    }

    pub(crate) fn shut(&mut self, cx: &mut Context<Self>) {
        if self.menu_open() {
            self.submenu_timer = None;
            (self.add_menu, self.organize_menu) = (false, None);
            cx.notify();
        }
    }

    fn point_organize(&mut self, spot: Spot, on: bool, cx: &mut Context<Self>) {
        let Some(menu) = &mut self.organize_menu else { return };
        if menu.point(spot, on) {
            cx.notify();
        }
        self.submenu_timer = Some(cx.spawn(async move |this, cx| {
            cx.background_executor().timer(SUBMENU_LINGER).await;
            this.update(cx, |this, cx| {
                if this.organize_menu.as_mut().is_some_and(OrganizeState::settle) {
                    cx.notify();
                }
            })
            .ok();
        }));
    }

    pub(crate) fn open_filter(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.filter.open = true;
        self.filter.input.update(cx, |s, cx| s.focus(window, cx));
        cx.notify();
    }

    pub(crate) fn close_filter(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.filter.open = false;
        self.filter.lit = None;
        self.filter.input.update(cx, |s, cx| s.set_value("", window, cx));
        window.blur(cx);
        cx.emit(HeaderEvent::FilterClosed);
        cx.notify();
    }

    fn on_filter_key(&mut self, ev: &KeyDownEvent, window: &mut Window, cx: &mut Context<Self>) {
        match ev.keystroke.key.as_str() {
            "up" => cx.emit(HeaderEvent::FilterKey("up")),
            "down" => cx.emit(HeaderEvent::FilterKey("down")),
            "enter" => cx.emit(HeaderEvent::FilterKey("enter")),
            "escape" if self.filter.query(cx).is_empty() => self.close_filter(window, cx),
            "escape" => {
                self.filter.input.update(cx, |s, cx| s.set_value("", window, cx));
                self.filter.lit = None;
            }
            _ => return,
        }
        cx.stop_propagation();
        cx.notify();
    }

    /// The filter's field, close button inside, growing leftwards out of the search button.
    fn filter_field(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let close = icon_button_sized("aside-filter-close", "x", 20., TEXT_3)
            .rounded(px(5.))
            .on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.close_filter(window, cx)));
        div()
            .ml_auto()
            .mr(px(2.))
            .flex_1()
            .min_w_0()
            .h(px(FIELD_H))
            .pl(px(8.))
            .pr(px(4.))
            .flex()
            .items_center()
            .gap(px(6.))
            .rounded(px(8.))
            .bg(FILL_2)
            // A click on the field's padding or icon would otherwise focus the window's root, blurring and so closing an empty filter.
            .track_focus(&self.filter.input.focus_handle(cx))
            .capture_key_down(cx.listener(Self::on_filter_key))
            .child(icon("search", 13., TEXT_3))
            .child(Input::new(&self.filter.input).appearance(false).p_0().text_size(px(ui::SIDEBAR_ROW_TEXT)))
            .child(close)
            .overflow_hidden()
            .with_animation("aside-filter-in", Animation::new(FILTER_IN).with_easing(|t: f32| 1. - (1. - t).powi(3)), |d, t| {
                d.min_w(px(28.)).max_w(relative(t)).opacity(t)
            })
    }

    /// The Projects add button and its menu: add a project, or clone one.
    fn add_menu(&self, cx: &mut Context<Self>) -> Div {
        let open = self.add_menu;
        let button = ui::popover_trigger(
            icon_button_sized("aside-add", "folder-plus", 22., TEXT_3).rounded(px(6.)),
            open,
            cx.listener(|_, _: &MouseDownEvent, _, cx| cx.emit(HeaderEvent::Menu(HeaderMenu::Add))),
        );
        div().relative().child(button).when(open, |d| {
            let host = self.frame.as_ref().and_then(|f| f.host.as_deref());
            let add = ui::menu_row("aside-add-project", "folder", &crate::spaces::on_host("Open folder", host), None)
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(HeaderEvent::OpenFolder)));
            let clone = ui::menu_row("aside-add-clone", "branch", &crate::spaces::on_host("Clone from URL", host), None)
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(HeaderEvent::CloneProject)));
            let menu = ui::pop(div().id("aside-add-menu"))
                .w(px(238.))
                .p(px(6.))
                .flex()
                .flex_col()
                .occlude()
                .on_mouse_down_out(cx.listener(|this, _: &MouseDownEvent, _, cx| {
                    this.add_menu = false;
                    cx.notify();
                }))
                .child(add)
                .child(clone);
            d.child(ui::dropdown_right(26., ui::menu_in("aside-add-menu-in", menu)))
        })
    }

    /// The header's sort button and its menu: what the list groups by, the sort, and by project a new group and folding every project.
    fn organize_menu(&self, cx: &mut Context<Self>) -> Div {
        const WIDTH: f32 = 220.;
        const GAP: f32 = 4.;
        let button = ui::popover_trigger(
            icon_button_sized("aside-organize", "arrow-down-wide-narrow", 22., TEXT_3).rounded(px(6.)),
            self.organize_menu.is_some(),
            cx.listener(|_, _: &MouseDownEvent, _, cx| cx.emit(HeaderEvent::Menu(HeaderMenu::Organize))),
        );
        div().relative().child(button).when_some(self.organize_menu.as_ref().map(|m| m.shown), |d, open| {
            let (sort, group_by, quiet_after) = self.frame.as_ref().map(|f| (f.sort, f.group_by, f.quiet_after)).unwrap_or_default();
            let by_project = group_by == GroupBy::Project;
            let hover = |spot| cx.listener(move |this, on: &bool, _, cx| this.point_organize(spot, *on, cx));
            let submenu = |id: &'static str, glyph: &str, label: &str, to| {
                ui::menu_row(id, glyph, label, None)
                    .when(open == to, |d| d.bg(FILL_2))
                    .child(icon("chevron-right", 12., TEXT_3))
                    .on_hover(hover(Spot::Row(to)))
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                        let Some(menu) = &mut this.organize_menu else { return };
                        if menu.point(Spot::Row(to), true) | menu.settle() {
                            cx.notify();
                        }
                    }))
            };
            let pick = |event: HeaderEvent| {
                cx.listener(move |this, _: &ClickEvent, _, cx| {
                    this.shut(cx);
                    cx.emit(event);
                })
            };
            let action = |id: &'static str, glyph: &str, label: &str, event| {
                ui::menu_row(id, glyph, label, None).on_hover(hover(Spot::Row(OrganizeMenu::Main))).on_click(pick(event))
            };
            let menu = ui::pop(div().id("aside-organize-menu"))
                .w(px(WIDTH))
                .p(px(6.))
                .flex()
                .flex_col()
                // Pressing a key would otherwise read as the pointer leaving.
                .hover_listener_mode(HoverListenerMode::InputModalityIndependent)
                .on_hover(hover(Spot::Menu))
                .child(submenu("aside-group-by", "metric-layers", "Group by", OrganizeMenu::GroupBy))
                .child(submenu("aside-sort", "arrow-down-wide-narrow", if by_project { "Sort projects" } else { "Sort sessions" }, OrganizeMenu::Sort))
                .child(submenu("aside-quiet-after", "moon", "Quiet after", OrganizeMenu::QuietAfter))
                .when(by_project, |d| {
                    d.child(ui::menu_divider())
                        .child(action("aside-new-group", "folder-plus", "New group", HeaderEvent::NewGroup))
                        .child(ui::menu_divider())
                        .child(action("aside-collapse-all", "chevron-right", "Collapse all projects", HeaderEvent::FoldAll(true)))
                        .child(action("aside-expand-all", "chevron-down", "Expand all projects", HeaderEvent::FoldAll(false)))
                });
            // Reaches over the gap, so resting there keeps the submenu.
            let reach = div()
                .id("aside-organize-options-hover")
                .absolute()
                .inset_0()
                .left(px(-GAP))
                .hover_listener_mode(HoverListenerMode::InputModalityIndependent)
                .on_hover(hover(Spot::Options));
            let panel = ui::pop(div().id("aside-organize-options")).min_w(px(112.)).p(px(6.)).flex().flex_none().flex_col().child(reach);
            let options =
                match open {
                    OrganizeMenu::Main => None,
                    OrganizeMenu::GroupBy => {
                        let groups = [(GroupBy::None, "None"), (GroupBy::Project, "Project"), (GroupBy::Status, "Status")];
                        Some(panel.children(groups.map(|(g, label)| {
                            ui::menu_pick_text(format!("aside-group-by-{label}"), i18n::t(label), g == group_by).on_click(pick(HeaderEvent::GroupBy(g)))
                        })))
                    }
                    OrganizeMenu::Sort => {
                        let sorts = [(Sort::Manual, "Manual"), (Sort::Name, "Name"), (Sort::Recent, "Recent activity")];
                        Some(panel.mt(px(32.)).children(sorts.map(|(s, label)| {
                            ui::menu_pick_text(format!("aside-sort-{label}"), i18n::t(label), s == sort).on_click(pick(HeaderEvent::Sort(s)))
                        })))
                    }
                    OrganizeMenu::QuietAfter => {
                        let limits =
                            [(QuietAfter::FourHours, "4 hours"), (QuietAfter::Day, "1 day"), (QuietAfter::ThreeDays, "3 days"), (QuietAfter::Week, "1 week")];
                        Some(panel.mt(px(64.)).children(limits.map(|(after, label)| {
                            ui::menu_pick_text(format!("aside-quiet-after-{label}"), i18n::t(label), after == quiet_after)
                                .on_click(pick(HeaderEvent::QuietAfter(after)))
                        })))
                    }
                };
            let body = div()
                .id("aside-organize-box")
                .flex()
                .items_start()
                .gap(px(GAP))
                .occlude()
                .on_mouse_down_out(cx.listener(|this, _: &MouseDownEvent, _, cx| this.shut(cx)))
                .child(menu)
                .children(options);
            d.child(div().absolute().top_0().right_0().w(px(WIDTH)).child(ui::dropdown(26., ui::menu_in("aside-organize-menu-in", body))))
        })
    }
}

impl ProjectsHeader {
    /// Active filters whole rows. Focus picks individual conversations within each project.
    fn title(&self, cx: &mut Context<Self>) -> Div {
        const PAD: f32 = 6.;
        let title = div().flex_1().min_w_0();
        let Some(f) = self.frame.as_ref() else { return title };
        let projects = f.offers_focus;
        if f.tally.1 == 0 {
            return title.child(ui::section_label(i18n::t(if projects { "Projects" } else { "Sessions" })));
        }
        let side = |id: &'static str, label: &'static str, count: Option<usize>, view: SessionView| {
            let on = f.view == view;
            div()
                .id(id)
                .h(px(22.))
                .px(px(PAD))
                .flex()
                .flex_none()
                .items_center()
                .gap(px(5.))
                .rounded(px(6.))
                .whitespace_nowrap()
                .text_size(px(ui::SIDEBAR_META_TEXT))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(if on { TEXT } else { TEXT_4 })
                .cursor_pointer()
                .hover(|s| s.text_color(TEXT))
                .child(i18n::t(label))
                .children(
                    count
                        .filter(|_| f.show_counts)
                        .map(|n| div().font_weight(FontWeight::MEDIUM).when(on, |d| d.text_color(TEXT_3)).child(thousands(n as u64))),
                )
                .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(HeaderEvent::View(view))))
        };
        title
            .ml(px(-PAD))
            .flex()
            .items_center()
            .child(side("aside-active", "Active", Some(f.tally.0), SessionView::Active))
            .child(side("aside-all", "All", Some(f.tally.1), SessionView::All))
            .when(projects, |d| {
                d.child(super::rail::tipped(side("aside-focus", "Focus", None, SessionView::Focus), "Show current session, requests and new replies"))
            })
    }
}

impl Render for ProjectsHeader {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let header = if self.filter.open {
            section_head().child(self.filter_field(cx))
        } else {
            let search = icon_button_sized("aside-filter", "search", 22., TEXT_3)
                .rounded(px(6.))
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(HeaderEvent::OpenFilter)));
            section_head().pl(px(6.)).child(self.title(cx)).child(search)
        };
        header.child(self.organize_menu(cx)).child(self.add_menu(cx))
    }
}

#[cfg(test)]
mod tests {
    use super::{OrganizeMenu, OrganizeState, SessionView, Spot};
    use store::prefs::sidebar::Pages;
    use store::sections::{GroupBy, Sort};

    #[test]
    fn focus_and_active_never_filter_each_other_or_change_manual_folds_and_sort() {
        let mut store = store::Store::default();
        store.sections.sort = Sort::Name;
        store.collapsed.insert("project".into());
        assert_eq!(SessionView::selected(&store), SessionView::All);
        for view in [SessionView::Active, SessionView::Focus, SessionView::Active, SessionView::All] {
            view.apply(&mut store);
            assert_eq!(SessionView::selected(&store), view);
            assert_eq!(store.sections.active_only, view == SessionView::Active);
            assert_eq!(store.sidebar.focus_projects, view == SessionView::Focus);
            assert!(store.collapsed.contains("project"));
            assert_eq!(store.sections.sort, Sort::Name);
        }
    }

    #[test]
    fn focus_only_applies_to_projects_in_the_bottom_layout() {
        let mut store = store::Store::default();
        SessionView::Focus.apply(&mut store);
        store.sidebar.pages = Pages::Rail;
        assert_eq!(SessionView::selected(&store), SessionView::All);
        store.sidebar.pages = Pages::Bottom;
        store.sections.group_by = GroupBy::Status;
        assert_eq!(SessionView::selected(&store), SessionView::All);
        store.sections.group_by = GroupBy::Project;
        assert_eq!(SessionView::selected(&store), SessionView::Focus);
        store.sections.active_only = true;
        assert_eq!(SessionView::selected(&store), SessionView::Active);
    }

    fn group_by_open() -> OrganizeState {
        let mut menu = OrganizeState::default();
        menu.point(Spot::Menu, true);
        assert!(menu.point(Spot::Row(OrganizeMenu::GroupBy), true));
        menu
    }

    fn on_its_options() -> OrganizeState {
        let mut menu = group_by_open();
        menu.point(Spot::Menu, false);
        menu.point(Spot::Options, true);
        menu
    }

    #[test]
    fn a_submenu_hides_once_the_pointer_leaves_its_options() {
        let mut menu = on_its_options();
        assert!(!menu.settle());
        menu.point(Spot::Options, false);
        assert!(menu.settle());
        assert_eq!(menu.shown, OrganizeMenu::Main);
    }

    #[test]
    fn a_submenu_hides_once_the_pointer_leaves_the_menu() {
        let mut menu = group_by_open();
        menu.point(Spot::Menu, false);
        assert!(menu.settle());
        assert_eq!(menu.shown, OrganizeMenu::Main);
    }

    #[test]
    fn crossing_another_row_on_the_way_to_the_options_keeps_them() {
        let mut menu = group_by_open();
        menu.point(Spot::Row(OrganizeMenu::Sort), true);
        menu.point(Spot::Menu, false);
        menu.point(Spot::Options, true);
        assert!(!menu.settle());
        assert_eq!(menu.shown, OrganizeMenu::GroupBy);
    }

    #[test]
    fn a_jump_from_the_options_to_another_row_shows_that_rows_in_any_event_order() {
        let moves = [(Spot::Options, false), (Spot::Menu, true), (Spot::Row(OrganizeMenu::Sort), true)];
        for order in [[0, 1, 2], [0, 2, 1], [1, 0, 2], [1, 2, 0], [2, 0, 1], [2, 1, 0]] {
            let mut menu = on_its_options();
            for i in order {
                menu.point(moves[i].0, moves[i].1);
            }
            assert!(menu.settle(), "{order:?}");
            assert_eq!(menu.shown, OrganizeMenu::Sort, "{order:?}");
        }
    }

    #[test]
    fn coming_back_to_the_menu_between_rows_opens_nothing() {
        let mut menu = group_by_open();
        menu.point(Spot::Menu, false);
        menu.settle();
        menu.point(Spot::Menu, true);
        assert!(!menu.settle());
        assert_eq!(menu.shown, OrganizeMenu::Main);
    }
}
