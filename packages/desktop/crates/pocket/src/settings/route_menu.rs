use super::{Settings, SettingsEvent, dropdown};
use agents::cloud::relay::{relay_option_line, route_label, slots_used};
use agents::cloud::{Relay, Route};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

/// The menu that picks how a machine is reached.
pub(super) const ROUTE_MENU: &str = "route-menu";

/// The two ways to reach a machine, each with its small print; `relay` is the account's slots.
pub(super) fn route_options(relay: Relay) -> [(Route, &'static str, String, Option<String>); 2] {
    [
        (Route::Network, "On your network", "Tailscale, VPN or the same Wi-Fi. No relay slot.".to_string(), None),
        (Route::Relay, "Zoes relay", relay_option_line(relay), Some(slots_used(relay))),
    ]
}

pub(super) const SYNCS: &str = "Your choice syncs to every device on your account.";

impl Settings {
    /// "On your network ⌄": opens the menu of the ways to reach the machine `host`, now `route`.
    pub(super) fn route_button(&self, i: usize, host: &str, route: Option<Route>, relay: Relay, cx: &mut Context<Self>) -> Div {
        let open = self.route_menu_open(host);
        let owner = host.to_string();
        let button = div()
            .id(("route-button", i))
            .h(px(26.))
            .pl(px(10.))
            .pr(px(8.))
            .flex()
            .items_center()
            .gap(px(6.))
            .rounded(px(7.))
            .bg(FILL_2)
            .hover(|d| d.bg(FILL_3))
            .tab_index(0)
            .text_size(px(12.5))
            .text_color(if route.is_some() { TEXT } else { TEXT_3 })
            .child(route_label(route))
            .child(icon("chevron-down", 12., TEXT_3));
        let button = dropdown::trigger_with(button, open, move |this| (this.menu, this.projects.host_menu) = (Some(ROUTE_MENU), Some(owner.clone())), cx);
        let menu = open.then(|| {
            let rows = route_options(relay).into_iter().enumerate().map(|(n, (r, title, line, meta))| {
                let host = host.to_string();
                div()
                    .id(("route-option", i * 2 + n))
                    .px(px(8.))
                    .py(px(6.))
                    .flex()
                    .gap(px(6.))
                    .rounded(px(6.))
                    .cursor_pointer()
                    .when(route == Some(r), |d| d.bg(FILL_2))
                    .hover(|d| d.bg(FILL_2))
                    .child(div().w(px(14.)).pt(px(2.)).flex_none().when(route == Some(r), |d| d.child(icon("check", 13., TEXT))))
                    .child(
                        div()
                            .flex_1()
                            .min_w_0()
                            .flex()
                            .flex_col()
                            .gap(px(2.))
                            .child(
                                div()
                                    .flex()
                                    .gap(px(8.))
                                    .child(div().flex_1().text_size(px(13.)).font_weight(FontWeight::MEDIUM).text_color(TEXT).child(title))
                                    .children(meta.map(|m| div().text_size(px(12.)).text_color(TEXT_3).child(m))),
                            )
                            .child(div().text_size(px(12.)).line_height(px(16.)).text_color(TEXT_2).child(line)),
                    )
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                        this.menu = None;
                        cx.emit(SettingsEvent::CloudRoute { host: host.clone(), route: r });
                        cx.notify();
                    }))
            });
            let rows: Vec<_> = rows.collect();
            let foot = div().px(px(30.)).pt(px(8.)).pb(px(4.)).text_size(px(12.)).text_color(TEXT_3).child(SYNCS);
            ui::menu_in(
                SharedString::from(format!("route-menu-in-{i}")),
                dropdown::shuts(ui::pop(div()), ROUTE_MENU, cx).w(px(384.)).p(px(4.)).flex().flex_col().gap(px(2.)).children(rows).child(foot),
            )
        });
        div().relative().flex_none().child(button).children(menu.map(|m| ui::dropdown_right(30., m)))
    }

    fn route_menu_open(&self, host: &str) -> bool {
        self.menu == Some(ROUTE_MENU) && self.projects.host_menu.as_deref() == Some(host)
    }

    /// Opens the route menu of `host`, as "Change how it's reached" does.
    pub(crate) fn open_route_menu(&mut self, host: &str, cx: &mut Context<Self>) {
        (self.menu, self.projects.host_menu) = (Some(ROUTE_MENU), Some(host.to_string()));
        cx.notify();
    }
}
