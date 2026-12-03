use super::ssh_hosts::{HOST_MENU, buttons, host_row};
use super::{Section, Settings, SettingsEvent, dropdown};
use crate::desktop::chrome::Confirm;
use crate::fleet::cloud::CloudRow;
use crate::handoff::THIS_MAC;
use crate::spaces::header::tile;
use crate::util::now_ms;
use agents::cloud::relay::{Dot, device_of_machine, machine_line, relay_header};
use agents::cloud::{Machine, Relay};
use agents::direct::Via;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::ops::Not as _;
use theme::*;

pub(super) fn dot_color(dot: Dot) -> Token {
    match dot {
        Dot::Live => SUCCESS,
        Dot::Waiting => WAITING_DOT,
        Dot::Off => TEXT_4,
    }
}

pub(super) fn machine_icon(m: &Machine) -> &'static str {
    if m.os.as_deref().is_some_and(|os| os.starts_with("macOS")) { crate::util::LOCAL_ICON } else { "server" }
}

/// What a machine's ⋯ menu offers.
#[derive(Clone, Debug, PartialEq)]
pub(super) enum MachineAction {
    Reconnect,
    ChangeRoute,
    CopyAddress(String),
    /// Signs the machine out of the account, through the device it signed in as.
    SignOut {
        device: String,
    },
    /// Signs this Mac in to the account.
    SignIn,
}

impl MachineAction {
    fn label(&self) -> &'static str {
        match self {
            Self::Reconnect => "Reconnect",
            Self::ChangeRoute => "Change how it\u{2019}s reached",
            Self::CopyAddress(_) => "Copy address",
            Self::SignOut { .. } => "Sign out and remove\u{2026}",
            Self::SignIn => "Sign in this machine",
        }
    }
}

/// The actions of an account machine this Mac dials, given every machine's name and the signed-in devices.
pub(super) fn machine_actions(row: &CloudRow, names: &[&str], devices: &[agents::cloud::Device]) -> Vec<MachineAction> {
    let m = &row.machine;
    let reconnect = (m.route.is_some()).then_some(MachineAction::Reconnect);
    let address = m.addresses.first().map(|a| MachineAction::CopyAddress(a.clone()));
    let sign_out = device_of_machine(&m.name, names, devices).map(|d| MachineAction::SignOut { device: d.id.clone() });
    reconnect.into_iter().chain([MachineAction::ChangeRoute]).chain(address).chain(sign_out).collect()
}

impl Settings {
    /// "Zoes relay · 1 of 2 slots used · Phones don't use a slot" and a segment lit per slot in use.
    pub(super) fn relay_head(&self) -> Option<Div> {
        let relay = self.cloud.fleet()?.ok()?.relay;
        (relay.limit > 0).then(|| {
            div().flex().items_center().gap(px(8.)).text_size(px(12.)).font_weight(FontWeight::NORMAL).text_color(TEXT_3).child(relay_header(relay)).child(
                div()
                    .flex()
                    .gap(px(3.))
                    .children((0..relay.limit).map(|i| div().w(px(14.)).h(px(5.)).rounded(px(3.)).bg(if i < relay.used { TEXT_2 } else { FILL_3 }))),
            )
        })
    }

    pub(super) fn relay(&self) -> Relay {
        self.cloud.fleet().and_then(Result::ok).map(|f| f.relay).unwrap_or_default()
    }

    /// An account machine this Mac dials: how it's doing, how it's reached and its ⋯ menu, with advice under it when
    /// it can't be reached.
    pub(super) fn cloud_row(&self, i: usize, row: &CloudRow, cx: &mut Context<Self>) -> Div {
        let m = &row.machine;
        let line = machine_line(m, row.reach.as_ref(), row.sessions, now_ms());
        let devices = self.cloud.devices().and_then(Result::ok).unwrap_or_default();
        let names: Vec<&str> = self.side.cloud_hosts.iter().map(|r| r.machine.name.as_str()).collect();
        let actions = machine_actions(row, &names, devices);
        let controls = buttons([
            self.route_button(i, &m.host_id, m.route, self.relay(), cx).into_any_element(),
            self.machine_menu(i, &m.host_id, &m.name, &actions, cx).into_any_element(),
        ]);
        let top = host_row(i, tile(machine_icon(m), None, 28.), m.name.clone(), line.text, dot_color(line.dot)).child(controls);
        let advice = line.advice.map(|advice| {
            let host = m.host_id.clone();
            let change = ui::button(("route-change", i), ui::Variant::Secondary, None, "Change how it\u{2019}s reached")
                .h(px(26.))
                .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.open_route_menu(&host, cx)));
            div()
                .pl(px(54.))
                .pr(px(14.))
                .pb(px(12.))
                .mt(px(-4.))
                .flex()
                .flex_col()
                .items_start()
                .gap(px(8.))
                .child(div().text_size(px(12.)).text_color(TEXT_2).child(advice))
                .child(change)
        });
        div().flex().flex_col().child(top).children(advice)
    }

    /// This Mac's "Here", how the account reaches it, and its ⋯ menu.
    pub(super) fn this_mac_controls(&self, cx: &mut Context<Self>) -> Div {
        let here = ui::tag("Here").into_any_element();
        let Some(row) = self.side.cloud_hosts.iter().find(|r| r.via == Via::ThisMac).filter(|_| self.cloud.signed_in()) else {
            let menu = self.cloud.signed_in().not().then(|| self.machine_menu(0, THIS_MAC, "This Mac", &[MachineAction::SignIn], cx).into_any_element());
            return buttons([here].into_iter().chain(menu));
        };
        let m = &row.machine;
        let actions: Vec<MachineAction> =
            [MachineAction::ChangeRoute].into_iter().chain(m.addresses.first().map(|a| MachineAction::CopyAddress(a.clone()))).collect();
        buttons([
            here,
            self.route_button(0, &m.host_id, m.route, self.relay(), cx).into_any_element(),
            self.machine_menu(0, &m.host_id, "This Mac", &actions, cx).into_any_element(),
        ])
    }

    fn machine_menu(&self, i: usize, host: &str, name: &str, actions: &[MachineAction], cx: &mut Context<Self>) -> Div {
        let id = format!("cloud:{host}");
        let open = self.menu == Some(HOST_MENU) && self.projects.host_menu.as_deref() == Some(id.as_str());
        let button = ui::icon_button_sized(("cloud-more", i), "more", 26., TEXT_3).tab_index(0);
        let button = dropdown::trigger_with(button, open, move |this| (this.menu, this.projects.host_menu) = (Some(HOST_MENU), Some(id.clone())), cx);
        let menu = open.then(|| {
            let rows = actions.iter().enumerate().map(|(n, a)| {
                let danger = matches!(a, MachineAction::SignOut { .. });
                let sep = danger.then(|| div().h(px(0.5)).my(px(4.)).mx(px(4.)).bg(SEPARATOR));
                let (a, host, name) = (a.clone(), host.to_string(), name.to_string());
                let row = dropdown::pick_row(("cloud-action", i * 8 + n), false)
                    .when(danger, |d| d.text_color(FAILED_TEXT))
                    .child(a.label())
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.run_machine_action(&a, &host, &name, cx)));
                div().children(sep).child(row)
            });
            let rows: Vec<_> = rows.collect();
            ui::menu_in(
                SharedString::from(format!("cloud-menu-in-{i}")),
                dropdown::shuts(ui::pop(div()), HOST_MENU, cx).min_w(px(200.)).p(px(4.)).flex().flex_col().children(rows),
            )
        });
        div().relative().flex_none().child(button).children(menu.map(|m| ui::dropdown_right(30., m)))
    }

    fn run_machine_action(&mut self, action: &MachineAction, host: &str, name: &str, cx: &mut Context<Self>) {
        self.menu = None;
        match action {
            MachineAction::Reconnect => cx.emit(SettingsEvent::ReconnectCloud(host.to_string())),
            MachineAction::ChangeRoute => return self.open_route_menu(host, cx),
            MachineAction::CopyAddress(address) => cx.write_to_clipboard(ClipboardItem::new_string(address.clone())),
            MachineAction::SignOut { device } => cx.emit(SettingsEvent::Ask(Confirm::SignOutMachine { device: device.clone(), name: name.to_string() })),
            MachineAction::SignIn => {
                self.show_section(Section::Cloud, cx);
                cx.emit(SettingsEvent::Cloud(agents::cloud::Verb::Login));
            }
        }
        cx.notify();
    }
}

#[cfg(test)]
mod tests {
    use super::{MachineAction, machine_actions};
    use crate::fleet::cloud::CloudRow;
    use agents::cloud::{Device, Machine, Route};
    use agents::direct::Via;

    fn row(route: Option<Route>, addresses: &[&str]) -> CloudRow {
        let machine = Machine {
            host_id: "h".into(),
            name: "studio-mini".into(),
            public_key: String::new(),
            addresses: addresses.iter().map(|a| a.to_string()).collect(),
            updated_at: 0,
            os: None,
            last_seen_at: None,
            route,
        };
        CloudRow { machine, via: Via::Direct, reach: None, sessions: None }
    }

    #[test]
    fn a_machine_menu_offers_what_applies_to_it() {
        let devices = [Device { id: "d7".into(), kind: "desktop".into(), name: "studio-mini".into(), last_seen_at: 0, current: false }];
        assert_eq!(
            machine_actions(&row(Some(Route::Network), &["100.64.0.9:4518"]), &["studio-mini"], &devices),
            [
                MachineAction::Reconnect,
                MachineAction::ChangeRoute,
                MachineAction::CopyAddress("100.64.0.9:4518".into()),
                MachineAction::SignOut { device: "d7".into() }
            ]
        );
        assert_eq!(machine_actions(&row(None, &[]), &["studio-mini"], &[]), [MachineAction::ChangeRoute], "a machine not dialed has nothing to reconnect");
    }
}
