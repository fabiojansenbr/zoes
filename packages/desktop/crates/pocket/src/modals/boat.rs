//! The Run on Boat sheet: sign in with Boat in the browser, then name, size and make a machine.

use crate::boat::{Ask, SHEET_SIZES, on_trial, size_label, size_spec, usable_size};
use crate::desktop::Desktop;
use gpui_kit::component::input::Input;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;
use ui::Variant;

const MAY: [(&str, &str); 3] = [
    ("server", "Create, wake, stop and delete machines it made"),
    ("terminal", "Run Zoes and your agents on them over SSH"),
    ("eye", "Read your plan and balance"),
];

fn note(text: impl Into<SharedString>) -> Div {
    div().text_size(px(13.)).line_height(px(19.)).text_color(TEXT_2).child(text.into())
}

fn small_note(text: impl Into<SharedString>) -> Div {
    div().text_size(px(12.)).line_height(px(17.)).text_color(TEXT_3).child(text.into())
}

fn error(text: String) -> Div {
    div().text_size(px(12.5)).text_color(FAILED_TEXT).child(text)
}

fn section(label: &'static str, rows: Vec<AnyElement>) -> Div {
    div().flex().flex_col().gap(px(8.)).child(ui::field_label(label)).children(rows)
}

/// What Zoes may do on the account.
fn may_do() -> Div {
    let rows = MAY
        .iter()
        .map(|(glyph, text)| {
            div().flex().items_center().gap(px(10.)).text_size(px(13.)).text_color(TEXT_2).child(icon(glyph, 14., TEXT_3)).child(*text).into_any_element()
        })
        .collect();
    section("What Zoes may do on your Boat account", rows)
}

/// The trial's catch, in the amber of a warning.
fn trial_warning() -> Div {
    div()
        .flex()
        .items_start()
        .gap(px(8.))
        .text_size(px(12.5))
        .line_height(px(18.))
        .text_color(WAITING_TEXT)
        .child(div().flex_none().mt(px(2.)).child(icon("warning", 13., WAITING)))
        .child(
            div().flex_1().min_w_0().child("On Boat\u{2019}s free trial a machine stops 2 hours after each wake, even mid-task. Ending the trial lifts this."),
        )
}

impl Desktop {
    /// Run on Boat: its sign-in while signed out or waiting on the browser, its machine form once signed in.
    pub(super) fn boat_view(&mut self, cx: &mut Context<Self>) -> Div {
        let b = &self.fleet.boat;
        let (busy, error_text, account, url) = (b.state.busy(), b.state.error.clone(), b.state.account.clone(), b.state.url.is_some());
        let close = ui::icon_button("boat-close", "x").on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.close_overlay(window, cx)));
        let lead = note("A machine that sleeps when idle and wakes when you send. You pay Boat directly, by the minute.");
        let mut body = vec![lead.into_any_element()];
        match account {
            None => body.push(note("Checking your Boat account\u{2026}").into_any_element()),
            Some(a) if a.connected => body.extend(self.boat_machine_form(&a, busy == Some(Ask::Create), error_text, cx)),
            Some(_) if busy == Some(Ask::SignIn) => body.extend(self.boat_waiting(url, cx)),
            Some(_) => body.extend(self.boat_signed_out(error_text, cx)),
        }
        ui::modal("Run on Boat", 460., 96., close, body)
    }

    fn boat_signed_out(&mut self, error_text: Option<String>, cx: &mut Context<Self>) -> Vec<AnyElement> {
        let sign_in = ui::large(ui::button("boat-sign-in", Variant::Primary, Some("boat"), "Sign in with Boat"))
            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.boat_sign_in(cx)));
        let cancel =
            ui::button("boat-cancel", Variant::Ghost, None, "Cancel").on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.close_overlay(window, cx)));
        let start = div()
            .flex()
            .flex_col()
            .items_center()
            .gap(px(10.))
            .py(px(8.))
            .child(sign_in)
            .child(small_note("Opens boat.dev in your browser. GitHub, Google or an email code."))
            .children(error_text.map(error));
        vec![
            start.into_any_element(),
            may_do().into_any_element(),
            self.boat_foot("New to Boat? Signing in starts a 7-day trial; Boat asks for a card.", Some(cancel), None),
        ]
    }

    fn boat_waiting(&mut self, opened: bool, cx: &mut Context<Self>) -> Vec<AnyElement> {
        let open = ui::button("boat-open-again", Variant::Secondary, None, "Open again")
            .when(!opened, |b| b.opacity(0.5).cursor_default())
            .when(opened, |b| b.on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.boat_open_again(cx))));
        let cancel = ui::button("boat-cancel-sign-in", Variant::Ghost, None, "Cancel").on_click(cx.listener(|this, _: &ClickEvent, window, cx| {
            this.boat_cancel_sign_in(cx);
            this.close_overlay(window, cx);
        }));
        let wait = div()
            .flex()
            .flex_col()
            .items_center()
            .gap(px(8.))
            .py(px(8.))
            .child(
                div()
                    .flex()
                    .items_center()
                    .gap(px(10.))
                    .text_size(px(13.5))
                    .text_color(TEXT)
                    .child(spinner("boat-waiting", 14., TEXT_2))
                    .child("Finish signing in at boat.dev in your browser"),
            )
            .child(small_note("Allow Zoes there, then come back. The link works for 15 minutes."))
            .child(div().mt(px(4.)).flex().gap(px(8.)).child(open).child(cancel));
        vec![wait.into_any_element(), may_do().into_any_element()]
    }

    fn boat_machine_form(&mut self, account: &agents::boat::Account, making: bool, error_text: Option<String>, cx: &mut Context<Self>) -> Vec<AnyElement> {
        let b = &self.fleet.boat;
        let (trial, size, moves) = (account.trial, usable_size(b.size, account.trial), b.moves());
        let typed = b.name.read(cx).value().trim().to_string();
        let name = if typed.is_empty() { "a machine".to_string() } else { typed };
        let who = account.account.as_deref().map_or_else(|| "Signed in to Boat".to_string(), |a| format!("Signed in as {a}"));
        let signed = div()
            .h(px(38.))
            .px(px(12.))
            .flex()
            .items_center()
            .gap(px(8.))
            .rounded(px(11.))
            .bg(SUCCESS_BG)
            .text_size(px(13.))
            .text_color(TEXT)
            .child(icon("check", 14., SUCCESS))
            .child(who)
            .children(trial.then(|| ui::tag("Free trial")))
            .child(div().flex_1())
            .children(account.balance.map(|b| div().text_size(px(12.)).text_color(TEXT_3).child(format!("${b:.2} left"))));
        let field = div()
            .flex()
            .flex_col()
            .gap(px(6.))
            .child(ui::field_label("Machine"))
            .child(ui::field_box().child(div().flex_1().font_family(MONO).child(Input::new(&b.name).appearance(false).p_0().text_size(px(13.)))));
        let cards = SHEET_SIZES.iter().map(|s| self.boat_size_card(s, size == *s, trial && !on_trial(s), cx)).collect::<Vec<_>>();
        let sizes = div().flex().flex_col().gap(px(6.)).child(ui::field_label("Size")).child(div().flex().gap(px(8.)).children(cards));
        let cancel =
            ui::button("boat-cancel", Variant::Ghost, None, "Cancel").on_click(cx.listener(|this, _: &ClickEvent, window, cx| this.close_overlay(window, cx)));
        let label = match (making, moves) {
            (true, _) => "Creating\u{2026}".to_string(),
            (false, true) => format!("Create {name} & move"),
            (false, false) => format!("Create {name}"),
        };
        let create = ui::large(ui::button("boat-create", Variant::Primary, None, label))
            .when(making, |d| d.opacity(0.5).cursor_default())
            .when(!making, |d| d.on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.boat_create(cx))));
        let mut body = vec![signed.into_any_element(), field.into_any_element(), sizes.into_any_element()];
        body.extend(error_text.map(|e| error(e).into_any_element()));
        body.extend(trial.then(|| trial_warning().into_any_element()));
        body.push(self.boat_foot("Zoes keeps the sign-in on this Mac", Some(cancel), Some(create)));
        body
    }

    fn boat_size_card(&self, size: &'static str, picked: bool, locked: bool, cx: &mut Context<Self>) -> Stateful<Div> {
        let (spec, price) = size_spec(size);
        let detail = if locked { "Not on the trial".to_string() } else { price.map_or_else(|| spec.to_string(), |p| format!("{spec} \u{b7} {p}")) };
        div()
            .id(SharedString::from(format!("boat-size-{size}")))
            .flex_1()
            .min_w_0()
            .p(px(10.))
            .flex()
            .flex_col()
            .gap(px(2.))
            .rounded(px(10.))
            .bg(if picked { FILL_2 } else { FILL_1 })
            .shadow(vec![if picked { ui::ring(ACCENT_RING, 1.5).inset() } else { ui::ring(SEPARATOR, 0.5) }])
            .child(div().text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(if locked { TEXT_4 } else { TEXT }).child(size_label(size)))
            .child(div().text_size(px(11.5)).line_height(px(15.)).text_color(if locked { TEXT_4 } else { TEXT_3 }).child(detail))
            .when(locked, |d| d.cursor_default())
            .when(!locked, |d| d.cursor_pointer().on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.set_boat_size(size, cx))))
    }

    fn boat_foot(&self, note: &'static str, cancel: Option<Stateful<Div>>, submit: Option<Stateful<Div>>) -> AnyElement {
        div()
            .pt(px(4.))
            .flex()
            .items_center()
            .gap(px(8.))
            .child(div().flex_1().min_w_0().text_size(px(12.5)).line_height(px(17.)).text_color(TEXT_4).child(note))
            .children(cancel)
            .children(submit)
            .into_any_element()
    }
}
