use super::cloud_machines::dot_color;
use super::{Settings, SettingsEvent};
use agents::cloud::relay::{Full, holder_line};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

impl Settings {
    /// "Both relay slots are in use": move the relay from a machine that holds a slot, or reach this one on the network.
    pub(super) fn relay_full_dialog(&self, full: &Full, cx: &mut Context<Self>) -> Div {
        let small = |text: String| div().text_size(px(12.)).line_height(px(16.)).text_color(TEXT_3).child(text);
        let rows = full.holders.iter().enumerate().map(|(i, (host, name))| {
            let row = self.side.cloud_hosts.iter().find(|r| &r.machine.host_id == host);
            let (dot, line) = holder_line(row.and_then(|r| r.reach.as_ref()), row.and_then(|r| r.sessions));
            let on = full.picked.as_ref() == Some(host);
            let host = host.clone();
            div()
                .id(("relay-holder", i))
                .px(px(12.))
                .py(px(8.))
                .flex()
                .items_center()
                .gap(px(10.))
                .cursor_pointer()
                .when(i > 0, |d| d.border_t(px(0.5)).border_color(SEPARATOR))
                .when(on, |d| d.bg(FILL_2))
                .hover(|d| d.bg(FILL_1))
                .child(ui::radio(on))
                .child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(1.))
                        .child(div().text_size(px(13.)).font_weight(FontWeight::MEDIUM).text_color(TEXT).child(name.clone()))
                        .child(div().flex().items_center().gap(px(6.)).text_size(px(12.)).text_color(TEXT_3).child(ui::dot(6., dot_color(dot))).child(line)),
                )
                .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                    if let Some(f) = &mut this.relay_full {
                        f.pick(&host);
                    }
                    cx.notify();
                }))
        });
        let list = div().rounded(px(9.)).border(px(0.5)).border_color(SEPARATOR_STRONG).overflow_hidden().flex().flex_col().children(rows.collect::<Vec<_>>());
        let network = full.use_network();
        let use_network = ui::button("relay-use-network", ui::Variant::Secondary, None, "Use your network").h(px(28.)).w_full().justify_center().on_click(
            cx.listener(move |this, _: &ClickEvent, _, cx| {
                this.relay_full = None;
                cx.emit(SettingsEvent::CloudSend(network.clone()));
                cx.notify();
            }),
        );
        let body = div()
            .p(px(20.))
            .flex()
            .flex_col()
            .gap(px(12.))
            .child(div().text_size(px(14.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(full.title()))
            .child(div().mt(px(-4.)).text_size(px(13.)).line_height(px(19.)).text_color(TEXT_2).child(full.lead()))
            .child(list)
            .child(small(full.note()))
            .child(small("End-to-end encrypted. The relay can\u{2019}t read your sessions.".into()))
            .child(use_network);
        let cancel = ui::button("relay-cancel", ui::Variant::Secondary, None, "Cancel").h(px(28.)).on_click(cx.listener(|this, _: &ClickEvent, _, cx| {
            this.relay_full = None;
            cx.notify();
        }));
        let move_here = full.move_here();
        let go = ui::button("relay-move", ui::Variant::Primary, None, "Move relay here").h(px(28.)).when(move_here.is_none(), |b| b.opacity(0.5)).when_some(
            move_here,
            |b, ask| {
                b.on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                    this.relay_full = None;
                    cx.emit(SettingsEvent::CloudSend(ask.clone()));
                    cx.notify();
                }))
            },
        );
        let foot = div().px(px(16.)).py(px(12.)).flex().justify_end().gap(px(8.)).border_t(px(0.5)).border_color(SEPARATOR).child(cancel).child(go);
        let dialog = ui::pop(div().w(px(466.)).flex().flex_col()).rounded(px(R_DIALOG)).occlude().child(body).child(foot);
        div()
            .absolute()
            .inset_0()
            .child(ui::backdrop("relay-full-backdrop", 0x66))
            .child(div().absolute().inset_0().flex().items_center().justify_center().child(dialog))
    }
}
