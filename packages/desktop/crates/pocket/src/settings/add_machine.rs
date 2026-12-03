use super::route_menu::{SYNCS, route_options};
use super::{HostsAct, Settings, SettingsEvent};
use agents::cloud::{Fleet, Machine, Route};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::time::Duration;
use theme::*;

const INSTALL: &str = "curl -fsSL https://zoes.dev/install | sh && pocketd login";
const DOWNLOAD_MAC: &str = "https://zoes.dev/download/mac";
/// How often the open sheet reads the account's machines, to see one join.
const POLL: Duration = Duration::from_secs(3);

/// The Add machine sheet: which system the new machine runs, and how to reach it once it joins.
#[derive(Debug, Default, PartialEq)]
pub(crate) struct AddMachine {
    pub(crate) linux: bool,
    /// The machines listed when the sheet first saw the list; none until it did.
    known: Option<Vec<String>>,
    pub(crate) route: Option<Route>,
}

impl AddMachine {
    /// Takes in the account's list: the first one seen is what was there before.
    pub(crate) fn saw(&mut self, fleet: Option<&Fleet>) {
        if self.known.is_none()
            && let Some(f) = fleet
        {
            self.known = Some(f.machines.iter().map(|m| m.host_id.clone()).collect());
        }
    }

    /// Treats `host` as one that joined after the sheet opened.
    pub(crate) fn forget(&mut self, host: &str) {
        if let Some(known) = &mut self.known {
            known.retain(|h| h != host);
        }
    }

    /// The machine that signed in since the sheet opened.
    pub(crate) fn joined<'a>(&self, fleet: Option<&'a Fleet>) -> Option<&'a Machine> {
        agents::cloud::relay::joined(self.known.as_ref()?, fleet?)
    }
}

fn segment(value: bool, label: &'static str) -> ui::Segment<bool> {
    ui::Segment { icon: None, value, label: label.into(), badge: None }
}

fn option_card(id: &'static str, on: bool) -> Stateful<Div> {
    div()
        .id(id)
        .p(px(14.))
        .flex()
        .gap(px(12.))
        .rounded(px(12.))
        .bg(FILL_1)
        .when(on, |d| d.border(px(1.5)).border_color(TEXT_2))
        .when(!on, |d| d.border(px(0.5)).border_color(SEPARATOR).cursor_pointer().hover(|d| d.bg(FILL_2)))
}

fn title_and_line(title: &'static str, line: &'static str) -> Div {
    div()
        .flex()
        .flex_col()
        .gap(px(2.))
        .child(div().text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(title))
        .child(div().text_size(px(12.)).text_color(TEXT_2).child(line))
}

impl Settings {
    pub(crate) fn open_add_machine(&mut self, cx: &mut Context<Self>) {
        let mut sheet = AddMachine::default();
        sheet.saw(self.cloud.fleet().and_then(Result::ok));
        let poll = cx.spawn(async move |this, cx| {
            loop {
                cx.background_executor().timer(POLL).await;
                // A list still on its way would be dropped by asking again.
                let asked = this.update(cx, |this, cx| {
                    if !this.cloud.awaiting_list() {
                        cx.emit(SettingsEvent::ListCloud);
                    }
                });
                if asked.is_err() {
                    break;
                }
            }
        });
        self.add_machine = Some((sheet, poll));
        cx.emit(SettingsEvent::ListCloud);
        cx.notify();
    }

    /// Shuts the relay dialog and the Add machine sheet.
    pub(crate) fn close_sheets(&mut self, cx: &mut Context<Self>) {
        self.relay_full = None;
        self.close_add_machine(cx);
    }

    pub(super) fn close_add_machine(&mut self, cx: &mut Context<Self>) {
        self.add_machine = None;
        cx.notify();
    }

    pub(super) fn add_machine_sheet(&self, sheet: &AddMachine, cx: &mut Context<Self>) -> Div {
        let fleet = self.cloud.fleet().and_then(Result::ok);
        let joined = sheet.joined(fleet).cloned();
        let login = self.cloud.holder().map(|h| h.login.clone()).unwrap_or_default();
        let close =
            ui::icon_button_sized("add-machine-close", "x", 24., TEXT_3).on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.close_add_machine(cx)));
        let head = div()
            .flex()
            .items_start()
            .child(
                div()
                    .flex_1()
                    .flex()
                    .flex_col()
                    .gap(px(2.))
                    .child(div().text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child("Add machine"))
                    .child(div().text_size(px(12.5)).text_color(TEXT_2).child(format!("New machines join @{login} and show up in this list."))),
            )
            .child(close);
        let systems = ui::segmented(
            vec![segment(false, "Mac"), segment(true, "Linux or server")],
            sheet.linux,
            true,
            false,
            |this: &mut Settings, linux, cx| {
                if let Some((s, _)) = &mut this.add_machine {
                    s.linux = linux;
                }
                cx.notify();
            },
            cx,
        );
        let how = if sheet.linux {
            let copy = ui::icon_button_sized("add-machine-copy", "copy", 26., TEXT_2)
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.write_to_clipboard(ClipboardItem::new_string(INSTALL.to_string()))));
            let command = div()
                .h(px(40.))
                .pl(px(12.))
                .pr(px(6.))
                .flex()
                .items_center()
                .rounded(px(8.))
                .bg(FILL_2)
                .child(div().flex_1().min_w_0().truncate().font_family(MONO).text_size(px(12.)).text_color(TEXT).child(INSTALL))
                .child(copy);
            let status = match &joined {
                None => div()
                    .pt(px(10.))
                    .border_t(px(0.5))
                    .border_color(SEPARATOR)
                    .flex()
                    .items_center()
                    .gap(px(8.))
                    .text_size(px(12.5))
                    .text_color(TEXT_2)
                    .child(spinner("add-machine-wait", 12., TEXT_3))
                    .child(div().flex_1().child("Waiting for a new machine…"))
                    .child(div().text_size(px(12.)).text_color(TEXT_3).child("Updates by itself")),
                Some(m) => self.joined_part(m, sheet.route, cx),
            };
            div()
                .flex()
                .flex_col()
                .gap(px(10.))
                .child(command)
                .child(div().text_size(px(12.)).text_color(TEXT_2).child("Open the link it prints and sign in. The machine appears here."))
                .child(status)
        } else {
            let download = ui::button("add-machine-download", ui::Variant::Secondary, None, "Download for Mac")
                .h(px(28.))
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SettingsEvent::OpenUrl(DOWNLOAD_MAC.into()))));
            let line = div()
                .flex()
                .items_center()
                .gap(px(10.))
                .child(div().flex_1().text_size(px(12.)).text_color(TEXT_2).child("Download Zoes for Mac and sign in with the same account."));
            match &joined {
                None => line.child(download),
                Some(m) => div().flex().flex_col().gap(px(10.)).child(line.child(download)).child(self.joined_part(m, sheet.route, cx)),
            }
        };
        let sign_in = option_card("add-machine-sign-in", true).child(ui::radio(true).mt(px(1.))).child(
            div()
                .flex_1()
                .min_w_0()
                .flex()
                .flex_col()
                .gap(px(12.))
                .child(title_and_line("Sign in on the new machine", "Install Zoes there and sign in with the same account."))
                .child(div().flex().child(systems))
                .child(how),
        );
        let ssh = option_card("add-machine-ssh", false)
            .items_center()
            .child(ui::radio(false))
            .child(div().flex_1().child(title_and_line("Over SSH", "For machines you already reach over SSH")))
            .child(icon("chevron-right", 13., TEXT_3))
            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| {
                this.close_add_machine(cx);
                cx.emit(SettingsEvent::Hosts(HostsAct::OpenAdd));
            }));
        let buttons: Vec<Stateful<Div>> = match joined {
            None => vec![
                ui::button("add-machine-cancel", ui::Variant::Secondary, None, "Cancel")
                    .h(px(28.))
                    .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.close_add_machine(cx))),
            ],
            Some(m) => {
                let later = ui::button("add-machine-later", ui::Variant::Secondary, None, "Choose later")
                    .h(px(28.))
                    .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.close_add_machine(cx)));
                let done = ui::button("add-machine-done", ui::Variant::Primary, None, "Done").h(px(28.)).when_some(sheet.route, |b, route| {
                    let host = m.host_id.clone();
                    b.on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                        this.close_add_machine(cx);
                        cx.emit(SettingsEvent::CloudRoute { host: host.clone(), route });
                    }))
                });
                vec![later, done.when(sheet.route.is_none(), |b| b.opacity(0.5))]
            }
        };
        let foot = div().px(px(20.)).py(px(12.)).flex().justify_end().gap(px(8.)).border_t(px(0.5)).border_color(SEPARATOR).children(buttons);
        let body = div().p(px(20.)).flex().flex_col().gap(px(14.)).child(head).child(sign_in).child(ssh);
        let sheet = ui::pop(div().w(px(604.)).flex().flex_col()).rounded(px(R_DIALOG)).occlude().child(body).child(foot);
        div()
            .absolute()
            .inset_0()
            .child(ui::backdrop("add-machine-backdrop", 0x66).on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.close_add_machine(cx))))
            .child(div().absolute().top(px(62.)).left_0().right_0().flex().justify_center().child(sheet))
    }

    /// "● devbox-2 joined · Ubuntu 24.04" and how Zoes should reach it.
    fn joined_part(&self, m: &Machine, route: Option<Route>, cx: &mut Context<Self>) -> Div {
        let os = m.os.as_ref().map(|os| div().text_size(px(12.)).text_color(TEXT_3).child(format!("\u{b7} {os}")));
        let head = div()
            .flex()
            .items_center()
            .gap(px(6.))
            .child(ui::seal(14.))
            .child(div().text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(format!("{} joined", m.name)))
            .children(os);
        let rows = route_options(self.relay()).into_iter().enumerate().map(|(i, (r, title, line, meta))| {
            div()
                .id(("add-machine-route", i))
                .px(px(12.))
                .py(px(8.))
                .flex()
                .gap(px(10.))
                .cursor_pointer()
                .when(i > 0, |d| d.border_t(px(0.5)).border_color(SEPARATOR))
                .hover(|d| d.bg(FILL_1))
                .child(ui::radio(route == Some(r)).mt(px(1.)))
                .child(
                    div()
                        .flex_1()
                        .flex()
                        .flex_col()
                        .gap(px(2.))
                        .child(
                            div()
                                .flex()
                                .child(div().flex_1().text_size(px(13.)).font_weight(FontWeight::MEDIUM).text_color(TEXT).child(title))
                                .children(meta.map(|m| div().text_size(px(12.)).text_color(TEXT_3).child(m))),
                        )
                        .child(div().text_size(px(12.)).text_color(TEXT_2).child(line)),
                )
                .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                    if let Some((s, _)) = &mut this.add_machine {
                        s.route = Some(r);
                    }
                    cx.notify();
                }))
        });
        div()
            .pt(px(10.))
            .border_t(px(0.5))
            .border_color(SEPARATOR)
            .flex()
            .flex_col()
            .gap(px(10.))
            .child(head)
            .child(div().text_size(px(13.)).text_color(TEXT).child(format!("How should Zoes reach {}?", m.name)))
            .child(div().rounded(px(9.)).border(px(0.5)).border_color(SEPARATOR_STRONG).flex().flex_col().children(rows.collect::<Vec<_>>()))
            .child(div().text_size(px(12.)).text_color(TEXT_3).child(SYNCS))
    }
}

#[cfg(test)]
mod tests {
    use super::AddMachine;
    use agents::cloud::{Fleet, Machine};

    fn fleet(ids: &[&str]) -> Fleet {
        let machine = |id: &&str| Machine {
            host_id: id.to_string(),
            name: id.to_string(),
            public_key: String::new(),
            addresses: Vec::new(),
            updated_at: 0,
            os: None,
            last_seen_at: None,
            route: None,
        };
        Fleet { machines: ids.iter().map(machine).collect(), ..Fleet::default() }
    }

    #[test]
    fn a_machine_joins_once_it_shows_up_after_the_list_the_sheet_first_saw() {
        let mut sheet = AddMachine::default();
        sheet.saw(None);
        assert_eq!(sheet.joined(Some(&fleet(&["studio"]))), None, "with no list seen yet every machine would look new");
        sheet.saw(Some(&fleet(&["studio"])));
        sheet.saw(Some(&fleet(&["studio", "devbox-2"])));
        assert_eq!(sheet.joined(Some(&fleet(&["studio"]))), None);
        assert_eq!(sheet.joined(Some(&fleet(&["studio", "devbox-2"]))).map(|m| m.name.as_str()), Some("devbox-2"));
    }
}
