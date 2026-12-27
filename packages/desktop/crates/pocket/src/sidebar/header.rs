use super::filter::{FIELD_H, Filter};
use super::sections::section_head;
use gpui_kit::component::input::{Input, InputEvent};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use store::sections::{GroupBy, Sort};
use theme::*;
use ui::{self, icon_button_sized};

const FILTER_IN: std::time::Duration = std::time::Duration::from_millis(220);

#[derive(Clone, Copy, PartialEq)]
pub(crate) enum HeaderMenu {
    Add,
    Organize,
}

#[derive(Clone, Copy, PartialEq)]
enum OrganizeMenu {
    Main,
    GroupBy,
    Sort,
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
    FoldAll(bool),
    OpenFolder,
    CloneProject,
}

impl EventEmitter<HeaderEvent> for ProjectsHeader {}

#[derive(PartialEq)]
pub(crate) struct HeaderFrame {
    /// How the user has the list sorted; `None` where the sidebar sorts it itself.
    pub(crate) sort: Option<Sort>,
    pub(crate) group_by: GroupBy,
    pub(crate) host: Option<String>,
}

pub(crate) struct ProjectsHeader {
    pub(crate) filter: Filter,
    add_menu: bool,
    organize_menu: Option<OrganizeMenu>,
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

    pub(super) fn grouped_by_project(&self) -> bool {
        self.frame.as_ref().is_some_and(|f| f.group_by == GroupBy::Project)
    }

    pub(crate) fn menu_open(&self) -> bool {
        self.add_menu || self.organize_menu.is_some()
    }

    pub(crate) fn show(&mut self, menu: HeaderMenu, cx: &mut Context<Self>) {
        match menu {
            HeaderMenu::Add => self.add_menu = true,
            HeaderMenu::Organize => self.organize_menu = Some(OrganizeMenu::Main),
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
        let button = ui::popover_trigger(
            icon_button_sized("aside-organize", "arrow-down-wide-narrow", 22., TEXT_3).rounded(px(6.)),
            self.organize_menu.is_some(),
            cx.listener(|_, _: &MouseDownEvent, _, cx| cx.emit(HeaderEvent::Menu(HeaderMenu::Organize))),
        );
        div().relative().child(button).when_some(self.organize_menu, |d, open| {
            let (sort, group_by) = self.frame.as_ref().map(|f| (f.sort, f.group_by)).unwrap_or_default();
            let by_project = group_by == GroupBy::Project;
            let hover = |to| {
                cx.listener(move |this, hovered: &bool, _, cx| {
                    if !*hovered {
                        return;
                    }
                    this.submenu_timer = None;
                    let Some(current) = this.organize_menu.filter(|menu| *menu != to) else { return };
                    if current == OrganizeMenu::Main {
                        this.organize_menu = Some(to);
                        cx.notify();
                        return;
                    }
                    // A diagonal path to a submenu can cross another row first.
                    this.submenu_timer = Some(cx.spawn(async move |this, cx| {
                        cx.background_executor().timer(std::time::Duration::from_millis(180)).await;
                        this.update(cx, |this, cx| {
                            this.organize_menu = Some(to);
                            cx.notify();
                        })
                        .ok();
                    }));
                })
            };
            let submenu = |id: &'static str, glyph: &str, label: &str, to| {
                ui::menu_row(id, glyph, label, None).when(open == to, |d| d.bg(FILL_2)).child(icon("chevron-right", 12., TEXT_3)).on_hover(hover(to)).on_click(
                    cx.listener(move |this, _: &ClickEvent, _, cx| {
                        this.submenu_timer = None;
                        this.organize_menu = Some(to);
                        cx.notify();
                    }),
                )
            };
            let pick = |event: HeaderEvent| {
                cx.listener(move |this, _: &ClickEvent, _, cx| {
                    this.shut(cx);
                    cx.emit(event);
                })
            };
            let action = |id: &'static str, glyph: &str, label: &str, event| {
                ui::menu_row(id, glyph, label, None).on_hover(hover(OrganizeMenu::Main)).on_click(pick(event))
            };
            let menu = ui::pop(div().id("aside-organize-menu"))
                .w(px(WIDTH))
                .p(px(6.))
                .flex()
                .flex_col()
                .child(submenu("aside-group-by", "metric-layers", "Group by", OrganizeMenu::GroupBy))
                .when(sort.is_some(), |d| {
                    d.child(submenu("aside-sort", "arrow-down-wide-narrow", if by_project { "Sort projects" } else { "Sort sessions" }, OrganizeMenu::Sort))
                })
                .when(by_project, |d| {
                    d.child(ui::menu_divider())
                        .child(action("aside-new-group", "folder-plus", "New group", HeaderEvent::NewGroup))
                        .child(ui::menu_divider())
                        .child(action("aside-collapse-all", "chevron-right", "Collapse all projects", HeaderEvent::FoldAll(true)))
                        .child(action("aside-expand-all", "chevron-down", "Expand all projects", HeaderEvent::FoldAll(false)))
                });
            let panel = ui::pop(div().id("aside-organize-options")).min_w(px(112.)).p(px(6.)).flex().flex_none().flex_col().on_hover(cx.listener(
                |this, over: &bool, _, _| {
                    if *over {
                        this.submenu_timer = None;
                    }
                },
            ));
            let options =
                match open {
                    OrganizeMenu::Main => None,
                    OrganizeMenu::GroupBy => {
                        let groups = [(GroupBy::None, "None"), (GroupBy::Project, "Project"), (GroupBy::Status, "Status")];
                        Some(panel.children(groups.map(|(g, label)| {
                            ui::menu_pick_text(format!("aside-group-by-{label}"), i18n::t(label), g == group_by).on_click(pick(HeaderEvent::GroupBy(g)))
                        })))
                    }
                    OrganizeMenu::Sort => sort.map(|sort| {
                        let sorts = [(Sort::Manual, "Manual"), (Sort::Name, "Name"), (Sort::Recent, "Recent activity")];
                        panel.mt(px(32.)).children(sorts.map(|(s, label)| {
                            ui::menu_pick_text(format!("aside-sort-{label}"), i18n::t(label), s == sort).on_click(pick(HeaderEvent::Sort(s)))
                        }))
                    }),
                };
            let body = div()
                .id("aside-organize-box")
                .flex()
                .items_start()
                .gap(px(4.))
                .occlude()
                .on_mouse_down_out(cx.listener(|this, _: &MouseDownEvent, _, cx| this.shut(cx)))
                .child(menu)
                .children(options);
            d.child(div().absolute().top_0().right_0().w(px(WIDTH)).child(ui::dropdown(26., ui::menu_in("aside-organize-menu-in", body))))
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
            let title = if self.frame.as_ref().is_some_and(|f| f.sort.is_none() && f.group_by == GroupBy::Project) { "Projects" } else { "Sessions" };
            section_head().pl(px(6.)).child(ui::section_label(i18n::t(title)).flex_1()).child(search)
        };
        header.child(self.organize_menu(cx)).child(self.add_menu(cx))
    }
}
