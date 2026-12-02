use super::catalog::Setting;
use super::{Settings, SettingsEvent, row};
use crate::desktop::Desktop;
use agents::cloud::{self, Machine, Reply, Stage, Verb};
use agents::direct::Via;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

pub(super) const ROWS: &[Setting] = &[
    Setting::custom("cloud-account", "This Mac", "Zoes Cloud", |s, setting, cx| s.cloud_row(setting, cx)),
    Setting::custom("cloud-machines", "Your machines", "Your machines", |s, _, _| s.cloud_machines_rows()).shown_while(cloud::Account::signed_in),
];

fn addresses(m: &Machine) -> String {
    if m.addresses.is_empty() { "No addresses reported yet".into() } else { m.addresses.join(" \u{b7} ") }
}

fn note(text: impl Into<SharedString>) -> Div {
    div().text_size(px(12.)).line_height(px(16.)).text_color(TEXT_3).child(text.into())
}

fn error_line(text: &str) -> Div {
    div().text_size(px(12.)).line_height(px(16.)).text_color(FAILED_TEXT).child(text.to_string())
}

impl Settings {
    fn cloud_row(&mut self, setting: &'static Setting, cx: &mut Context<Self>) -> Div {
        let account = &self.cloud;
        let waiting = account.waiting();
        let error = account.error().map(error_line);
        let button = |id: &'static str, variant, label: &'static str, verb: Verb| {
            ui::button(id, variant, None, label).h(px(28.)).on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(SettingsEvent::Cloud(verb))))
        };
        let busy = |label: &'static str| note(label).into_any_element();
        let (hint, control): (Option<String>, AnyElement) = match account.stage() {
            _ if self.side.link_down => (None, busy("Checking\u{2026}")),
            _ if !self.side.cloud_offered => (Some(agents::OUTDATED.into()), div().into_any_element()),
            Stage::Unknown => (None, busy("Checking\u{2026}")),
            Stage::SignedOut if waiting == Some(Verb::Login) => (None, busy("Signing in\u{2026}")),
            Stage::SignedOut => (
                Some("Sign this Mac in to reach your other machines".into()),
                button("cloud-sign-in", ui::Variant::Primary, "Sign in", Verb::Login).into_any_element(),
            ),
            Stage::Pending(p) => return self.cloud_code_row(setting, p.clone(), waiting, error, cx),
            Stage::SignedIn { .. } if waiting == Some(Verb::Logout) => (None, busy("Signing out\u{2026}")),
            Stage::SignedIn { api, device } => (
                Some(format!("This Mac is device {device} on {api}")),
                button("cloud-sign-out", ui::Variant::Secondary, "Sign out", Verb::Logout).into_any_element(),
            ),
        };
        let title = match account.stage() {
            Stage::SignedIn { .. } => "Signed in",
            _ => setting.label,
        };
        div().flex().flex_col().child(row(title, hint.as_deref(), control)).children(error.map(|e| e.px(px(14.)).pb(px(10.))))
    }

    fn cloud_code_row(&mut self, setting: &'static Setting, p: cloud::Pending, waiting: Option<Verb>, error: Option<Div>, cx: &mut Context<Self>) -> Div {
        let link = p.link().to_string();
        let open = ui::button("cloud-open", ui::Variant::Primary, Some("external"), "Open sign-in page")
            .h(px(28.))
            .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.open_url(&link)));
        let cancel = if waiting == Some(Verb::Cancel) {
            note("Cancelling\u{2026}").into_any_element()
        } else {
            ui::button("cloud-cancel", ui::Variant::Secondary, None, "Cancel")
                .h(px(28.))
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SettingsEvent::Cloud(Verb::Cancel))))
                .into_any_element()
        };
        let code =
            div().font_family(MONO).text_size(px(28.)).line_height(px(34.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(p.user_code.clone());
        div()
            .flex()
            .flex_col()
            .child(row(setting.label, Some("Confirm this code in the browser to sign this Mac in"), div()))
            .child(div().px(px(14.)).pb(px(12.)).flex().items_center().gap(px(16.)).child(code).child(div().flex_1()).child(open).child(cancel))
            .children(error.map(|e| e.px(px(14.)).pb(px(10.))))
    }

    fn cloud_machines_rows(&mut self) -> Div {
        let empty = |text: &str| div().px(px(14.)).py(px(12.)).child(note(text.to_string()));
        let list = match self.cloud.machines() {
            None => return empty("Loading\u{2026}"),
            Some(Err(e)) => return div().px(px(14.)).py(px(12.)).child(error_line(e)),
            Some(Ok([])) => return empty("No machines yet."),
            Some(Ok(list)) => list,
        };
        let rows = list.iter().enumerate().map(|(i, m)| {
            let tile = div().size(px(28.)).flex().flex_none().items_center().justify_center().rounded(px(7.)).bg(FILL_2).child(icon("server", 14., TEXT_2));
            let reached = self.side.cloud_hosts.iter().find(|(r, _)| r.host_id == m.host_id);
            let second = match reached {
                Some((r, line)) => div()
                    .flex()
                    .items_center()
                    .gap(px(6.))
                    .text_size(px(12.))
                    .text_color(TEXT_3)
                    .child(ui::dot(7., if r.via == Via::Direct { super::ssh_hosts::reach_color(r.reach.as_ref()) } else { TEXT_4 }))
                    .child(div().truncate().child(line.clone())),
                None => div().truncate().font_family(MONO).text_size(px(11.5)).text_color(TEXT_3).child(addresses(m)),
            };
            let text = div()
                .flex_1()
                .min_w_0()
                .flex()
                .flex_col()
                .gap(px(1.))
                .child(div().truncate().text_size(px(13.)).font_weight(FontWeight::MEDIUM).text_color(TEXT).child(m.name.clone()))
                .child(second);
            div().px(px(14.)).py(px(9.)).flex().items_center().gap(px(12.)).when(i > 0, |r| r.border_t(px(0.5)).border_color(SEPARATOR)).child(tile).child(text)
        });
        div().flex().flex_col().children(rows)
    }
}

impl Desktop {
    pub(crate) fn on_cloud(&mut self, reply: Reply, cx: &mut Context<Self>) {
        if self.settings.update(cx, |s, cx| {
            cx.notify();
            s.cloud.apply(reply)
        }) {
            self.list_cloud_machines(cx);
        }
        self.cloud_machines_changed(cx);
    }

    fn list_cloud_machines(&mut self, cx: &mut Context<Self>) {
        let id = self.outbox.local.cloud(Verb::Machines);
        self.settings.update(cx, |s, _| s.cloud.listing(id));
    }

    pub(crate) fn cloud_connected(&mut self, cx: &mut Context<Self>) {
        self.settings.update(cx, |s, _| s.cloud.reset());
    }

    pub(crate) fn cloud_ask(&mut self, verb: Verb, cx: &mut Context<Self>) {
        let id = self.outbox.local.cloud(verb);
        self.settings.update(cx, |s, cx| {
            s.cloud.asked(verb, id);
            cx.notify();
        });
    }

    /// The account's machines report from wherever they are, so the list is read again each time the page opens.
    pub(crate) fn refresh_cloud_machines_on_open(&mut self, cx: &mut Context<Self>) {
        if self.settings.read(cx).cloud.signed_in() {
            self.list_cloud_machines(cx);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::addresses;
    use agents::cloud::Machine;

    #[test]
    fn a_machine_lists_its_addresses_or_says_it_has_none_yet() {
        let m = |addresses: &[&str]| Machine {
            host_id: "h".into(),
            name: "Studio".into(),
            public_key: String::new(),
            addresses: addresses.iter().map(|a| a.to_string()).collect(),
            updated_at: 0,
        };
        assert_eq!(addresses(&m(&["100.64.0.5", "192.168.1.20"])), "100.64.0.5 \u{b7} 192.168.1.20");
        assert_eq!(addresses(&m(&[])), "No addresses reported yet");
    }
}
