use super::{Bots, BotsEvent, Menu, emitting};
use crate::automations::logic::columns;
use crate::automations::overview::CARD_MIN;
use crate::desktop::chrome::pill;
use crate::modals::new_session::NO_PROJECT;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;
use ui::Variant;

/// The widest the page's column grows, and its padding either side, as on Automations.
const PAGE_WIDTH: f32 = 1180.;
const PAGE_PAD: f32 = 28.;

impl Render for Bots {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let width = (f32::from(window.viewport_size().width) - self.frame.beside).min(PAGE_WIDTH) - 2. * PAGE_PAD;
        let cols = columns(width, CARD_MIN);
        let body: Vec<AnyElement> = if self.frame.sections.is_empty() {
            vec![self.empty(cx).into_any_element()]
        } else {
            (0..self.frame.sections.len()).map(|i| self.section(i, cols, cx).into_any_element()).collect()
        };
        div()
            .id("bots-page")
            .flex_1()
            .min_h_0()
            .overflow_y_scroll()
            .child(div().max_w(px(PAGE_WIDTH)).mx_auto().pt(px(22.)).px(px(PAGE_PAD)).pb(px(64.)).flex().flex_col().children(body))
    }
}

impl Bots {
    /// The screen's title and Create software house: the primary pill once a team exists, the flat one before, as on
    /// Automations.
    pub(crate) fn bar(&mut self, cx: &mut Context<Self>) -> (Div, Div) {
        let title = div().flex_1().min_w_0().font_weight(FontWeight::SEMIBOLD).child("Bots");
        let v = if self.frame.sections.is_empty() { Variant::Secondary } else { Variant::Primary };
        (title, div().flex().items_center().child(self.create("bots-create", Menu::Create, v, true, cx)))
    }

    /// No team yet: what a Software house is, laid out as Automations' hero, and the button that makes one.
    fn empty(&self, cx: &mut Context<Self>) -> Div {
        div()
            .max_w(px(640.))
            .mx_auto()
            .pt(px(30.))
            .pb(px(22.))
            .flex()
            .flex_col()
            .items_center()
            .child(icon("bot", 22., TEXT_2))
            .child(div().mt(px(12.)).mb(px(8.)).text_size(px(22.)).font_weight(FontWeight::BOLD).child("Hire a software team"))
            .child(
                div()
                    .text_center()
                    .text_size(px(13.5))
                    .line_height(px(21.))
                    .text_color(TEXT_2)
                    .child("A Software house is a team of six bots for one project. You talk only to its PM, who hires the others."),
            )
            .child(div().mt(px(18.)).child(self.create("bots-create-empty", Menu::CreateHere, Variant::Secondary, false, cx)))
    }

    /// Create software house, opening the project picker under it; `right` hangs the picker from its right edge. While
    /// the picker is open the pill holds its pressed look, as New session's project chip holds its open one.
    fn create(&self, id: &'static str, menu: Menu, v: Variant, right: bool, cx: &mut Context<Self>) -> Stateful<Div> {
        let open = self.menu.as_ref() == Some(&menu);
        let pill = pill(id, v, Some("plus"), "Create software house").when(open, |d| match v {
            Variant::Secondary => d.bg(FILL_4),
            _ => d.opacity(0.85),
        });
        let button = ui::popover_trigger(pill, open, cx.listener(move |_, _: &MouseDownEvent, _, cx| cx.emit(BotsEvent::ToggleMenu(menu.clone()))));
        let wrap = div().id(SharedString::from(format!("{id}-wrap"))).relative().child(button);
        wrap.when(open, |d| {
            let menu = self.picker(cx);
            d.child(if right { ui::dropdown_right(34., menu) } else { ui::dropdown(34., menu) })
        })
    }

    /// No project, then each project on this Mac, as New session's picker lists them.
    fn picker(&self, cx: &mut Context<Self>) -> AnimationElement<Stateful<Div>> {
        let none = ui::menu_pick("bots-project-none", icon("folder", 14., TEXT_3), NO_PROJECT, false).on_click(emitting(BotsEvent::Create(None), cx));
        let rows: Vec<Stateful<Div>> = self
            .frame
            .projects
            .iter()
            .enumerate()
            .map(|(i, (folder, place))| {
                ui::menu_pick(("bots-project", i), ui::repo_tile(&place.mark, 14., false), &place.name, false)
                    .on_click(emitting(BotsEvent::Create(Some(folder.clone())), cx))
            })
            .collect();
        let menu = self.popup("bots-create-menu", 260., cx).max_h(px(360.)).overflow_y_scroll().gap(px(2.)).child(none);
        ui::menu_in("bots-create-in", menu.when(!rows.is_empty(), |m| m.child(ui::menu_divider())).children(rows))
    }
}
