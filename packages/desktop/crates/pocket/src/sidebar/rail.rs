use crate::desktop::Desktop;
use crate::desktop::chrome::{HAS_LIGHTS, HEADER, Layout, RAIL, RailToggle, Screen, TOGGLE, TOGGLE_AT, drag_area, rail_rule, rail_toggle};
use crate::desktop::pages;
use crate::updates::Update;
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

/// A button on the global rail, sized so its selection reads from across the window.
pub(crate) const NAV_SLOT: f32 = 36.;

pub(crate) fn slot(id: impl Into<ElementId>, active: bool, side: f32) -> Stateful<Div> {
    ui::control(div().id(id))
        .relative()
        .size(px(side))
        .flex()
        .flex_none()
        .items_center()
        .justify_center()
        .rounded(px(side / 4.))
        .cursor_pointer()
        .when(active, |d| d.bg(FILL_3))
        .when(!active, |d| d.hover(|s| s.bg(FILL_2)))
}

fn button(id: impl Into<ElementId>, name: &str, active: bool, side: f32) -> Stateful<Div> {
    slot(id, active, side).child(icon(name, if side > 32. { 18. } else { 17. }, if active { TEXT } else { TEXT_2 }))
}

pub(crate) fn tipped(button: Stateful<Div>, tip: impl Into<SharedString>) -> Stateful<Div> {
    let tip: SharedString = tip.into();
    let tip = SharedString::from(i18n::t(&tip).to_string());
    button.tooltip(move |window, cx| Tooltip::new(tip.clone()).build(window, cx))
}

pub(crate) fn inbox_button(
    id: &'static str,
    side: f32,
    unseen: usize,
    open: bool,
    press: impl Fn(&MouseDownEvent, &mut Window, &mut App) + 'static,
) -> Stateful<Div> {
    let button = button(id, "inbox", open, side).when(unseen > 0, |d| d.child(ui::count_badge(unseen).top(px(-3.)).right(px(-3.))));
    ui::popover_trigger(button, open, press)
}

pub(crate) enum RailEvent {
    Page(Screen),
    Settings,
    RestartToUpdate,
    NewSession,
    ToggleSidebar,
}

impl EventEmitter<RailEvent> for Rail {}

#[derive(PartialEq)]
pub(crate) struct RailFrame {
    /// The title bar's rule across the rail's stretch, left out of the drawer's top strip where it holds only the
    /// traffic lights.
    pub(crate) rule: bool,
    pub(crate) screen: Screen,
    update_ready: Option<String>,
    /// Each page's name, icon and screen, and whether its button carries the amber dot (Bots: a bot needs you).
    pub(crate) pages: Vec<(&'static str, &'static str, Screen, bool)>,
    /// Drawn as a bar under the sidebar's list, rather than as a column.
    pub(crate) bottom: bool,
    width: f32,
    /// The sidebar toggle in the title bar's stretch above the rail, where no traffic lights hold it.
    pub(crate) toggle: Option<RailToggle>,
}

/// How tall the page buttons' bar under the sidebar's list is.
const BAR: f32 = 46.;

/// The page buttons as a bar the sidebar's width.
pub(crate) fn bottom_bar(rail: &Entity<Rail>) -> AnyElement {
    crate::region::cached(rail, StyleRefinement::default().w_full().flex_none().h(px(BAR)))
}

/// A button's side in the bottom bar, so that `count` of them fit the narrowest sidebar.
fn bar_slot(count: usize) -> f32 {
    match count {
        7.. => 26.,
        6 => 30.,
        _ => NAV_SLOT,
    }
}

/// The global rail at the window's left in every layout but Focus and on every screen but Settings: global pages,
/// updates and Settings. It starts under the title bar, which runs across the window above it.
#[derive(Default)]
pub(crate) struct Rail {
    frame: Option<RailFrame>,
    pub(super) update_open: bool,
}

impl Rail {
    pub(crate) fn set(&mut self, frame: RailFrame, cx: &mut Context<Self>) {
        if self.frame.as_ref() != Some(&frame) {
            self.update_open &= frame.update_ready.is_some();
            self.frame = Some(frame);
            crate::region::notify_after_draw(cx);
        }
    }

    pub(super) fn shut(&mut self, cx: &mut Context<Self>) {
        if self.update_open {
            self.update_open = false;
            cx.notify();
        }
    }

    fn update_button(&self, side: f32, cx: &mut Context<Self>) -> Stateful<Div> {
        let arrow = div().rounded_full().border(px(1.5)).border_color(ACCENT_FILL).child(icon("arrow-up", 16., ACCENT_FILL));
        let button = slot("rail-update", self.update_open, side).child(arrow).when(!self.update_open, |b| tipped(b, "Update ready"));
        ui::popover_trigger(
            button,
            self.update_open,
            cx.listener(|this, _, _, cx| {
                this.update_open = true;
                cx.notify();
            }),
        )
    }

    /// The menu of the update button, hung beside the rail or above the bottom bar.
    fn update_menu(&self, version: &str, bottom: bool, cx: &mut Context<Self>) -> Div {
        let title = div()
            .flex()
            .flex_col()
            .child(div().font_weight(FontWeight::SEMIBOLD).text_size(px(13.)).text_color(TEXT).child(i18n::t("Update ready")))
            .child(format!("Zoes {version}"));
        let later = ui::button("rail-update-later", ui::Variant::Secondary, None, i18n::t("Later"))
            .h(px(28.))
            .text_size(px(12.))
            .on_click(cx.listener(|this, _, _, cx| this.shut(cx)));
        let restart =
            ui::button("rail-restart-update", ui::Variant::Accent, None, i18n::t("Restart now")).shadow(Vec::new()).h(px(28.)).text_size(px(12.)).on_click(
                cx.listener(|this, _, _, cx| {
                    this.shut(cx);
                    cx.emit(RailEvent::RestartToUpdate);
                }),
            );
        let menu = ui::pop(div().id("rail-update-menu"))
            .occlude()
            .w(px(268.))
            .p(px(14.))
            .flex()
            .flex_col()
            .gap(px(12.))
            .text_size(px(12.))
            .text_color(TEXT_2)
            .child(div().flex().items_center().gap(px(10.)).child(crate::mascot::app_icon(30.)).child(title))
            .child(i18n::t("Restart Zoes to install the update, or it will install when you quit."))
            .child(div().flex().justify_end().gap(px(6.)).child(later).child(restart))
            .on_mouse_down_out(cx.listener(|this, _, _, cx| this.shut(cx)));
        div()
            .absolute()
            .map(|d| if bottom { d.left_0().bottom(px(NAV_SLOT + 6.)) } else { d.left(px(RAIL)).bottom_0() })
            .child(deferred(anchored().anchor(Anchor::BottomLeft).snap_to_window_with_margin(px(8.)).child(menu)).with_priority(1))
    }
}

impl Rail {
    /// Each page's button, then Settings'.
    fn buttons(&self, f: &RailFrame, side: f32, cx: &mut Context<Self>) -> (Vec<Stateful<Div>>, Stateful<Div>) {
        let pages = f
            .pages
            .iter()
            .map(|&(name, icon, screen, needs_you)| {
                tipped(button(SharedString::from(format!("nav-{}", name.to_lowercase())), icon, f.screen == screen, side), name)
                    .when(needs_you, |d| d.relative().child(ui::dot(7., WAITING).absolute().top(px(4.)).right(px(4.))))
                    .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(RailEvent::Page(screen))))
            })
            .collect();
        let settings =
            tipped(button("nav-settings", "settings", false, side), "Settings").on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(RailEvent::Settings)));
        (pages, settings)
    }

    fn bar(&self, f: &RailFrame, cx: &mut Context<Self>) -> Div {
        let n = 1 + f.pages.len() + usize::from(f.update_ready.is_some());
        let side = bar_slot(n + 1);
        let wide = f.width >= 154. + n as f32 * (side + 5.);
        let new = ui::button("aside-new-session", ui::Variant::Primary, Some("plus"), if wide { i18n::t("New session") } else { "" })
            .rounded(px(9.))
            .h(px(side.min(32.)))
            .px(px(if wide { 10. } else { 0. }))
            .justify_center()
            .when(!wide, |b| b.w(px(side)).gap_0())
            .text_size(px(ui::SIDEBAR_META_TEXT))
            .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(RailEvent::NewSession)));
        let (pages, settings) = self.buttons(f, side, cx);
        let update = f.update_ready.as_deref().map(|version| {
            let button = self.update_button(side, cx);
            div().relative().ml_auto().child(button).when(self.update_open, |d| d.child(self.update_menu(version, true, cx)))
        });
        div()
            .relative()
            .size_full()
            .pt(px(BAR - NAV_SLOT))
            .px(px(2.))
            .flex()
            .items_center()
            .gap(px(5.))
            .child(div().absolute().top_0().left(px(6.)).right(px(6.)).h(px(1.)).bg(SEPARATOR))
            .child(settings)
            .children(pages)
            .children(update)
            .child(div().ml_auto().child(tipped(new, "New session")))
    }
}

impl Render for Rail {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let root = div().size_full().flex().flex_col();
        let Some(f) = self.frame.as_ref() else { return root };
        if f.bottom {
            return root.child(self.bar(f, cx));
        }
        let (pages, settings) = self.buttons(f, NAV_SLOT, cx);
        let foot = div()
            .relative()
            .flex_none()
            .mt_auto()
            .pt(px(6.))
            .flex()
            .flex_col()
            .gap(px(6.))
            .when_some(f.update_ready.as_deref(), |d, version| {
                d.child(self.update_button(NAV_SLOT, cx)).when(self.update_open, |d| d.child(self.update_menu(version, false, cx)))
            })
            .child(settings);
        let fill = div().absolute().inset_0().bg(nav_fill());
        let toggle = f.toggle.map(|toggle| {
            let button = slot("rail-sidebar-toggle", false, TOGGLE)
                .child(icon(toggle.icon(), 17., TEXT_2))
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(RailEvent::ToggleSidebar)));
            div().absolute().top(px((HEADER - TOGGLE) / 2.)).left(px(TOGGLE_AT)).child(button)
        });
        root.child(
            div()
                .relative()
                .w(px(RAIL))
                .flex_none()
                .h_full()
                .child(fill)
                .child(
                    drag_area(div())
                        .relative()
                        .size_full()
                        .pt(px(HEADER + 8.))
                        .pb(px(12.))
                        .flex()
                        .flex_col()
                        .items_center()
                        .gap(px(6.))
                        .children(pages)
                        .child(foot),
                )
                // Over the drag area, so a press on it is the toggle's, not the window's.
                .children(toggle),
        )
    }
}

impl Desktop {
    pub(crate) fn sync_rail(&self, cx: &mut Context<Self>) {
        let needs_you = self.bots_waiting() > 0;
        let frame = RailFrame {
            rule: rail_rule(HAS_LIGHTS, self.sidebar.read(cx).drawer.open),
            screen: self.screen,
            update_ready: match &self.updates.update {
                Update::Ready { version } => Some(version.clone()),
                _ => None,
            },
            bottom: !self.has_rail(),
            width: self.aside_width(),
            pages: pages::offered(&self.agents).map(|p| (p.name, p.icon, p.screen, p.screen == Screen::Bots && needs_you)).collect(),
            toggle: rail_toggle(HAS_LIGHTS, self.layout),
        };
        self.sidebar.read(cx).rail.clone().update(cx, |r, cx| r.set(frame, cx));
    }

    /// Whether search and the inbox sit in the sidebar: in Sidebars, while the page still slides over it on the way to
    /// Focus, and in the drawer.
    pub(crate) fn tools_in_aside(&self, cx: &App) -> bool {
        let s = self.sidebar.read(cx);
        self.layout == Layout::Sidebars || s.lead.at() > 0. || s.drawer.open
    }

    pub(crate) fn on_rail_event(&mut self, _: &Entity<Rail>, ev: &RailEvent, window: &mut Window, cx: &mut Context<Self>) {
        match ev {
            RailEvent::Page(screen) => self.toggle_screen(*screen, window, cx),
            RailEvent::NewSession => self.start_session_action(window, cx),
            RailEvent::Settings => self.open_settings(&crate::actions::OpenSettings, window, cx),
            RailEvent::RestartToUpdate => self.restart_to_update(cx),
            RailEvent::ToggleSidebar => self.toggle_sidebar(&crate::actions::ToggleSidebar, window, cx),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::bar_slot;

    #[test]
    fn every_button_the_bottom_bar_can_hold_fits_the_narrowest_sidebar() {
        // 240pt less the sidebar's padding and the bar's.
        assert!((1..=7).all(|n| bar_slot(n) * n as f32 + 5. * (n - 1) as f32 <= 220.));
    }
}
