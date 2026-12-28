//! The dialog that makes an Instabox machine by hand: what it runs, how big it is and what that costs.

use crate::desktop::Desktop;
use crate::desktop::chrome::{Overlay, Screen};
use crate::sandbox::Unmade;
use crate::sandbox::kind::{dollars, glyph, gpus, kind_name, model_name, size_label, tint};
use agents::sandbox::{Account, Kind, Machine, Offer, Order, Picked};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use i18n::{t, tf};
use std::time::Duration;
use theme::*;

const WIDTH: f32 = 460.;
const TOP: f32 = 72.;
const HEAD_H: f32 = 22.;
const ROW_H: f32 = 33.;
const COUNT_H: f32 = 42.;
const KINDS: [Kind; 4] = [Kind::Linux, Kind::Gpu, Kind::Mac, Kind::Windows];

/// Why `kind` can't be made on this account.
fn locked(account: &Account, kind: Kind) -> Option<&'static str> {
    match kind {
        Kind::Gpu if account.free => Some("Needs a paid plan"),
        Kind::Mac | Kind::Windows if account.free => Some("Needs the Pro plan"),
        _ => account.offers_of(kind).is_empty().then_some("Not offered right now"),
    }
}

/// What a card says under its kind.
fn card_line(account: &Account, kind: Kind) -> String {
    if let Some(why) = locked(account, kind) {
        return t(why).into();
    }
    match account.offers_of(kind).first() {
        _ if account.free => t("Included in Free").into(),
        Some(Offer { hourly, hours: Some(hours), .. }) => tf("{} for the first {} hours", &[&dollars(hourly * f64::from(*hours)), &hours.to_string()]),
        Some(o) => tf("From {} an hour", &[&dollars(o.hourly)]),
        None => String::new(),
    }
}

/// When a machine of `offer` stops costing money.
fn stops_line(offer: &Offer) -> String {
    match (offer.kind(), offer.hours) {
        (Kind::Mac, Some(hours)) => tf("At least {}, and it can\u{2019}t pause", &[&dollars(offer.hourly * f64::from(hours))]),
        (Kind::Gpu, _) => t("Pauses 10 minutes after its agents and GPU go idle").into(),
        _ => t("Pauses after 10 idle minutes").into(),
    }
}

/// The machine picked: a row of its kind's table, with how many GPUs.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
struct Pick {
    kind: Kind,
    row: usize,
    gpus: u32,
}

impl Pick {
    /// Linux starts on the size new machines get.
    fn of(kind: Kind, account: &Account) -> Self {
        let size = account.size().filter(|_| kind == Kind::Linux);
        let row = size.and_then(|s| account.offers_of(kind).iter().position(|o| (o.vcpus, o.mem_mib) == (s.vcpus, s.mem_mib)));
        Self { kind, row: row.unwrap_or(0), gpus: 1 }
    }

    fn row(self, row: usize) -> Self {
        Self { row, gpus: 1, ..self }
    }

    /// Where an arrow key moves it: up and down the table, left and right through the kinds not locked.
    fn step(self, key: &str, account: &Account) -> Option<Self> {
        let open: Vec<Kind> = KINDS.into_iter().filter(|k| locked(account, *k).is_none()).collect();
        let at = open.iter().position(|k| *k == self.kind)?;
        match key {
            "up" => self.row.checked_sub(1).map(|row| self.row(row)),
            "down" => Some(self.row(self.row + 1)).filter(|p| p.row < account.offers_of(self.kind).len()),
            "left" => at.checked_sub(1).map(|i| Self::of(open[i], account)),
            "right" => open.get(at + 1).map(|k| Self::of(*k, account)),
            _ => None,
        }
    }

    fn offer(self, account: &Account) -> Option<Offer> {
        account.offers_of(self.kind).into_iter().nth(self.row)
    }

    fn table_height(self, account: &Account) -> f32 {
        HEAD_H + ROW_H * account.offers_of(self.kind).len() as f32 + if self.kind == Kind::Gpu { COUNT_H } else { 0. }
    }
}

#[derive(Debug, PartialEq)]
enum Made {
    /// Says it is there, as shutting the dialog didn't call it off.
    Tell,
    /// Shuts the dialog and picks it for the new session.
    Pick,
    Shut,
}

fn once_made(dialog_open: bool, in_settings: bool) -> Made {
    match (dialog_open, in_settings) {
        (false, _) => Made::Tell,
        (true, true) => Made::Shut,
        (true, false) => Made::Pick,
    }
}

/// Only GPUs and Macs have a line to wait in.
fn has_line(kind: Kind) -> bool {
    matches!(kind, Kind::Gpu | Kind::Mac)
}

/// What the machine could be called in "No L4 is free right now".
fn called(offer: &Offer) -> String {
    offer.model.as_deref().map_or_else(|| kind_name(offer.kind()).into(), |m| model_name(m).into())
}

fn cells(offer: &Offer, free: bool) -> [String; 3] {
    let size = size_label(offer.vcpus, offer.mem_mib);
    let [name, about] = match offer.kind() {
        Kind::Gpu => [called(offer), format!("{} GB", offer.gpu_mem_gib.unwrap_or_default())],
        Kind::Mac => [size, format!("{} GB", offer.disk_gib)],
        _ => [size, tf("{} agents", &[&offer.seats.to_string()])],
    };
    [name, about, if free { t("Free").into() } else { dollars(offer.hourly) }]
}

fn heads(kind: Kind) -> [&'static str; 3] {
    match kind {
        Kind::Gpu => ["GPU", "GPU memory", "Per hour"],
        Kind::Mac => ["Size", "Disk", "Per hour"],
        _ => ["Size", "Room for", "Per hour"],
    }
}

pub(crate) enum NewMachineEvent {
    Close,
    Make(Order, Box<Machine>),
}

pub(crate) struct NewMachine {
    account: Account,
    name: String,
    making: bool,
    pick: Pick,
    unmade: Option<Unmade>,
    /// The table's height before the last switch of kind, which it grows or shrinks from.
    from: f32,
    focus: FocusHandle,
}

impl EventEmitter<NewMachineEvent> for NewMachine {}

impl NewMachine {
    pub fn new(cx: &mut Context<Self>) -> Self {
        Self { account: Account::default(), name: String::new(), making: false, pick: Pick::default(), unmade: None, from: 0., focus: cx.focus_handle() }
    }

    fn reset(&mut self, account: Account) {
        self.pick = Pick::of(Kind::Linux, &account);
        (self.from, self.unmade) = (self.pick.table_height(&account), None);
        self.account = account;
    }

    /// `glide` grows or shrinks the table to the new kind's.
    fn choose(&mut self, pick: Pick, glide: bool, cx: &mut Context<Self>) {
        if self.making || pick == self.pick {
            return;
        }
        self.from = if glide { self.pick } else { pick }.table_height(&self.account);
        (self.pick, self.unmade) = (pick, None);
        cx.notify();
    }

    fn waits(&self) -> bool {
        self.unmade == Some(Unmade::NoneFree) && has_line(self.pick.kind)
    }

    fn submit(&mut self, cx: &mut Context<Self>) {
        if self.making {
            return;
        }
        if let Some(offer) = self.pick.offer(&self.account) {
            let (order, machine) = offer.order(self.pick.gpus, self.waits());
            self.unmade = None;
            cx.emit(NewMachineEvent::Make(order, Box::new(machine)));
        }
    }

    fn on_key(&mut self, ev: &KeyDownEvent, cx: &mut Context<Self>) {
        let key = ev.keystroke.key.as_str();
        match key {
            "enter" => self.submit(cx),
            "up" | "down" | "left" | "right" => {
                if let Some(pick) = self.pick.step(key, &self.account) {
                    self.choose(pick, false, cx);
                }
            }
            _ => return,
        }
        cx.stop_propagation();
    }

    fn card(&self, i: usize, kind: Kind, cx: &mut Context<Self>) -> Stateful<Div> {
        let (on, off) = (self.pick.kind == kind, locked(&self.account, kind).is_some());
        let text = div().min_w_0().flex().flex_col().line_height(px(17.)).child(div().font_weight(FontWeight::MEDIUM).child(kind_name(kind)));
        let text = text.child(div().truncate().text_size(px(12.)).text_color(TEXT_3).child(card_line(&self.account, kind)));
        div()
            .id(("machine-kind", i))
            .flex_1()
            .min_w_0()
            .h(px(58.))
            .px(px(13.))
            .flex()
            .items_center()
            .gap(px(11.))
            .rounded(px(12.))
            .text_size(px(13.5))
            .shadow(vec![if on { ui::ring(TEXT, 1.5).inset() } else { ui::ring(SEPARATOR_STRONG, 1.).inset() }])
            .when(on, |d| d.bg(FILL_1))
            .child(icon(glyph(kind), 20., if on { tint(kind) } else { TEXT_3 }).flex_none())
            .child(text)
            .map(|d| {
                if off {
                    return d.opacity(0.42);
                }
                d.cursor_pointer().when(!on, |d| d.hover(|s| s.bg(FILL_1))).on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                    let pick = Pick::of(kind, &this.account);
                    this.choose(pick, true, cx);
                }))
            })
    }

    fn table(&self, cx: &mut Context<Self>) -> Div {
        let line = |[a, b, c]: [AnyElement; 3], end: Option<Svg>| {
            div()
                .px(px(10.))
                .flex()
                .items_center()
                .gap(px(12.))
                .child(div().flex_1().min_w_0().truncate().child(a))
                .child(div().w(px(84.)).flex().justify_end().child(b))
                .child(div().w(px(76.)).flex().justify_end().child(c))
                .child(div().w(px(13.)).children(end))
        };
        let head = line(heads(self.pick.kind).map(|h| t(h).into_any_element()), None).h(px(HEAD_H)).flex_none().text_size(px(11.5)).text_color(TEXT_3);
        let rows = self.account.offers_of(self.pick.kind).into_iter().enumerate().map(|(i, offer)| {
            let on = i == self.pick.row;
            let [name, about, cost] = cells(&offer, self.account.free);
            let tone = |d: Div, on: bool| d.text_color(if on { TEXT } else { TEXT_2 }).into_any_element();
            let cells = [name.into_any_element(), tone(div().child(about), false), tone(div().child(cost), on)];
            line(cells, on.then(|| icon("check", 13., TEXT)))
                .id(("machine-offer", i))
                .h(px(ROW_H - 1.))
                .mb(px(1.))
                .flex_none()
                .rounded(px(8.))
                .text_size(px(13.5))
                .cursor_pointer()
                .map(|d| if on { d.bg(FILL_3) } else { d.hover(|s| s.bg(FILL_1)) })
                .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.choose(this.pick.row(i), false, cx)))
        });
        let rows = div().id("machine-offers").flex_1().min_h_0().overflow_y_scroll().flex().flex_col().children(rows);
        div().flex_1().min_h_0().flex().flex_col().child(head).child(rows)
    }

    /// The size the picked GPUs come with, and how many there are.
    fn count(&self, offer: &Offer, cx: &mut Context<Self>) -> Div {
        let (n, all) = (self.pick.gpus, offer.times(self.pick.gpus));
        let with = tf("{} with {}", &[&gpus(&called(offer), n), &size_label(all.vcpus, all.mem_mib)]);
        let items = offer.counts.iter().map(|c| ui::Segment { icon: None, value: *c, label: format!("{c}\u{d7}").into(), badge: None }).collect();
        let pick = |this: &mut Self, gpus: u32, cx: &mut Context<Self>| this.choose(Pick { gpus, ..this.pick }, false, cx);
        let many = (offer.counts.len() > 1).then(|| ui::segmented(items, n, true, false, pick, cx));
        div()
            .h(px(COUNT_H))
            .pt(px(8.))
            .px(px(10.))
            .flex_none()
            .flex()
            .items_center()
            .justify_between()
            .text_size(px(13.))
            .text_color(TEXT_2)
            .child(with)
            .children(many)
    }

    fn unmade_note(&self, offer: &Offer) -> Option<Div> {
        let (title, line) = match self.unmade.as_ref()? {
            Unmade::NoneFree if has_line(offer.kind()) => {
                (tf("No {} is free right now", &[&called(offer)]), t("Pick another, or wait in line. It costs nothing until it starts.").to_string())
            }
            Unmade::NoneFree => (tf("No {} is free right now", &[&called(offer)]), t("Try again in a few minutes, or pick another.").to_string()),
            Unmade::Refused(why) => (t("The machine wasn\u{2019}t made").to_string(), t(why).to_string()),
        };
        let text = div().min_w_0().flex_1().child(div().font_weight(FontWeight::MEDIUM).text_color(WAITING_TEXT).child(title)).child(line);
        Some(
            div()
                .flex_none()
                .px(px(12.))
                .py(px(10.))
                .flex()
                .gap(px(10.))
                .rounded(px(10.))
                .bg(FILL_2)
                .text_size(px(12.5))
                .line_height(px(18.))
                .text_color(TEXT_2)
                .child(div().pt(px(2.)).child(icon("clock", 14., WAITING_TEXT)))
                .child(text),
        )
    }

    fn foot(&self, offer: &Offer, cx: &mut Context<Self>) -> Div {
        let hourly = offer.times(self.pick.gpus).hourly;
        let cost = if self.account.free { t("Free").to_string() } else { tf("{} an hour", &[&dollars(hourly)]) };
        let cost = div().text_size(px(14.)).line_height(px(19.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(cost);
        let label = t(if self.waits() { "Wait in line" } else { "Create machine" });
        let still = cx.reduce_motion();
        let button = |id, v, label: AnyElement| ui::button(id, v, None, label).h(px(30.)).px(px(14.));
        let make = if self.making {
            let wait = if still { icon("spinner", 13., ON_PRIMARY).into_any_element() } else { spinner("machine-making", 13., ON_PRIMARY).into_any_element() };
            let wait = div().absolute().inset_0().flex().items_center().justify_center().child(wait);
            button("machine-make", ui::Variant::Primary, div().relative().child(div().opacity(0.).child(label)).child(wait).into_any_element())
                .opacity(0.6)
                .cursor_default()
        } else {
            button("machine-make", ui::Variant::Primary, label.into_any_element()).on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.submit(cx)))
        };
        let cancel = button("machine-cancel", ui::Variant::Ghost, t("Cancel").into_any_element())
            .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(NewMachineEvent::Close)));
        div()
            .flex_none()
            .pt(px(14.))
            .border_t(px(0.5))
            .border_color(SEPARATOR)
            .flex()
            .items_center()
            .gap(px(6.))
            .child(div().flex_1().min_w_0().text_size(px(12.)).line_height(px(16.)).text_color(TEXT_3).child(cost).child(stops_line(offer)))
            .child(cancel)
            .child(make)
    }
}

impl Render for NewMachine {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let Some(offer) = self.pick.offer(&self.account) else { return div() };
        let title = div()
            .flex_none()
            .flex()
            .items_baseline()
            .justify_between()
            .child(div().text_size(px(15.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(t("New Instabox machine")))
            .child(div().text_size(px(12.5)).text_color(TEXT_3).child(self.name.clone()));
        let mut cards = KINDS.into_iter().enumerate().map(|(i, kind)| self.card(i, kind, cx)).collect::<Vec<_>>().into_iter();
        let pair = |cards: &mut std::vec::IntoIter<Stateful<Div>>| div().flex().gap(px(8.)).children(cards.by_ref().take(2));
        let cards = div().flex_none().flex().flex_col().gap(px(8.)).children([pair(&mut cards), pair(&mut cards)]);
        let count = (self.pick.kind == Kind::Gpu).then(|| self.count(&offer, cx));
        let (from, to) = (self.from, self.pick.table_height(&self.account));
        let table = div().mx(px(-10.)).min_h(px(HEAD_H + ROW_H)).overflow_hidden().flex().flex_col().child(self.table(cx)).children(count);
        let table = if from == to || cx.reduce_motion() {
            table.h(px(to)).into_any_element()
        } else {
            let glide = Animation::new(Duration::from_millis(200)).with_easing(ease_out_quint());
            table.with_animation(("machine-table", self.pick.kind as usize), glide, move |d, at| d.h(px(from + (to - from) * at))).into_any_element()
        };
        let sheet = ui::sheet(div().w(px(WIDTH)).max_h_full().overflow_hidden().px(px(18.)).pt(px(18.)).pb(px(16.)).flex().flex_col().gap(px(14.)))
            .rounded(px(R_DIALOG))
            .occlude()
            .track_focus(&self.focus)
            .on_key_down(cx.listener(|this, ev: &KeyDownEvent, _, cx| this.on_key(ev, cx)))
            .child(title)
            .child(cards)
            .child(table)
            .children(self.unmade_note(&offer))
            .child(self.foot(&offer, cx));
        div().absolute().top(px(TOP)).bottom(px(24.)).left_0().right_0().flex().justify_center().items_start().child(sheet)
    }
}

impl Desktop {
    pub(crate) fn reset_new_machine(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let account = self.fleet.sandboxes.state.account.clone().unwrap_or_default();
        self.fleet.sandboxes.new_machine.update(cx, |m, cx| {
            m.reset(account);
            window.focus(&m.focus, cx);
        });
    }

    pub(super) fn new_machine_view(&mut self, cx: &mut Context<Self>) -> Div {
        let state = &self.fleet.sandboxes.state;
        let (name, making) = (state.machines.new_name.clone(), state.is_making());
        self.fleet.sandboxes.new_machine.update(cx, |m, cx| {
            if (&m.name, m.making) != (&name, making) {
                (m.name, m.making) = (name, making);
                crate::region::notify_after_draw(cx);
            }
        });
        div().absolute().inset_0().child(self.fleet.sandboxes.new_machine.clone())
    }

    pub(crate) fn on_new_machine_event(&mut self, _: &Entity<NewMachine>, ev: &NewMachineEvent, window: &mut Window, cx: &mut Context<Self>) {
        match ev {
            NewMachineEvent::Close => self.close_overlay(window, cx),
            NewMachineEvent::Make(order, machine) => {
                let archives = hosts::dist_dir().map(|d| d.display().to_string());
                let message = self.outbox.local.sandbox_machine_create(order, archives.as_deref());
                self.fleet.sandboxes.state.make(message, (**machine).clone());
            }
        }
        cx.notify();
    }

    /// Opens the dialog, unless Instabox couldn't be asked which machines there are.
    pub(crate) fn open_new_machine(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.fleet.sandboxes.state.account.as_ref().is_none_or(|a| a.sizes.is_empty()) {
            self.sandbox_status();
            return self.fail(t("Zoes can\u{2019}t reach Instabox right now. Try again in a moment.").to_string(), cx);
        }
        self.open(Overlay::NewMachine, window, cx);
    }

    pub(crate) fn machine_made(&mut self, machine: Picked, window: &mut Window, cx: &mut Context<Self>) {
        let next = once_made(self.overlay == Some(Overlay::NewMachine), self.screen == Screen::Settings);
        if next == Made::Tell {
            return self.tell(tf("{} is starting. If you don\u{2019}t need it, delete it in Settings \u{203a} Sandboxes.", &[&machine.name]), cx);
        }
        self.close_overlay(window, cx);
        if next == Made::Pick {
            self.new_form.update(cx, |f, cx| f.in_sandbox(Some(machine), cx));
            self.focus_prompt(window, cx);
        }
    }

    pub(crate) fn machine_not_made(&mut self, why: Unmade, cx: &mut Context<Self>) {
        match why {
            why if self.overlay == Some(Overlay::NewMachine) => self.fleet.sandboxes.new_machine.update(cx, |m, cx| {
                m.unmade = Some(why);
                cx.notify();
            }),
            Unmade::NoneFree => self.fail(t("None of those machines is free right now").to_string(), cx),
            Unmade::Refused(message) => self.fail(message, cx),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{Kind, Made, Pick, card_line, cells, locked, once_made, stops_line};
    use agents::sandbox::{Account, Offer, Size};

    fn account() -> Account {
        let size = |vcpus, hourly, chosen| Size { vcpus, mem_mib: vcpus * 2048, hourly, chosen, seats: vcpus * 2 };
        let gpu = |id: &str, hourly, counts: &[u32]| Offer {
            gpu: Some(id.into()),
            model: Some(format!("NVIDIA {}", id.to_uppercase())),
            gpu_mem_gib: Some(24),
            counts: counts.into(),
            vcpus: 11,
            mem_mib: 36864,
            hourly,
            seats: 4,
            ..Offer::default()
        };
        let mac = Offer { os: Some("macos".into()), vcpus: 12, mem_mib: 24576, disk_gib: 256, hourly: 0.5, hours: Some(24), seats: 24, ..Offer::default() };
        let offers = vec![gpu("l4", 0.765, &[1, 2]), gpu("t4", 0.57, &[1, 2, 4]), mac];
        Account { connected: true, sizes: vec![size(2, 0.017, false), size(4, 0.034, true)], offers, ..Account::default() }
    }

    #[test]
    fn linux_opens_on_the_size_new_machines_get_and_gpus_on_the_cheapest() {
        let a = account();
        assert_eq!(Pick::of(Kind::Linux, &a).offer(&a).unwrap().vcpus, 4);
        assert_eq!(Pick::of(Kind::Gpu, &a).offer(&a).unwrap().gpu.as_deref(), Some("t4"));
    }

    #[test]
    fn arrows_move_through_the_table_and_skip_kinds_that_cannot_be_made() {
        let a = account();
        let linux = Pick::of(Kind::Linux, &a);
        assert_eq!(linux.step("up", &a).map(|p| p.row), Some(0));
        assert_eq!(linux.step("down", &a), None, "the last row");
        assert_eq!(linux.step("left", &a), None);
        assert_eq!(linux.step("right", &a).map(|p| p.kind), Some(Kind::Gpu));
        let mac = Pick::of(Kind::Mac, &a);
        assert_eq!(mac.step("right", &a), None, "Windows isn't offered");
        assert_eq!(linux.step("right", &Account { free: true, ..a }), None);
    }

    #[test]
    fn each_kind_says_what_it_costs_at_least_or_the_plan_it_needs() {
        let a = account();
        assert_eq!([Kind::Linux, Kind::Gpu].map(|k| card_line(&a, k)), ["From $0.017 an hour", "From $0.57 an hour"]);
        assert_eq!([Kind::Mac, Kind::Windows].map(|k| card_line(&a, k)), ["$12 for the first 24 hours", "Not offered right now"]);
        let free = Account { free: true, offers: Vec::new(), ..a };
        assert_eq!(card_line(&free, Kind::Linux), "Included in Free");
        assert_eq!([Kind::Gpu, Kind::Mac].map(|k| locked(&free, k)), [Some("Needs a paid plan"), Some("Needs the Pro plan")]);
    }

    #[test]
    fn a_mac_says_the_least_it_costs_as_it_never_pauses() {
        let a = account();
        let line = |k| stops_line(&Pick::of(k, &a).offer(&a).unwrap());
        assert_eq!(line(Kind::Mac), "At least $12, and it can\u{2019}t pause");
        assert_eq!(line(Kind::Linux), "Pauses after 10 idle minutes");
        assert_eq!(cells(&Pick::of(Kind::Mac, &a).offer(&a).unwrap(), false), ["12 vCPU, 24 GB", "256 GB", "$0.50"]);
    }

    #[test]
    fn a_machine_made_is_picked_only_where_its_dialog_was_opened_for_a_session() {
        assert_eq!([once_made(true, false), once_made(true, true)], [Made::Pick, Made::Shut]);
        assert_eq!([once_made(false, false), once_made(false, true)], [Made::Tell, Made::Tell]);
    }

    #[test]
    fn a_machine_with_more_gpus_is_that_many_times_the_offer() {
        let a = account();
        let (order, machine) = Pick::of(Kind::Gpu, &a).offer(&a).unwrap().order(2, true);
        assert_eq!((order.gpu.as_deref(), order.gpus, order.wait), (Some("t4"), 2, true));
        assert_eq!((machine.vcpus, machine.mem_mib, machine.seats, machine.hourly), (22, 73728, 8, 1.14));
        let (order, machine) = Pick::of(Kind::Linux, &a).offer(&a).unwrap().order(1, false);
        assert_eq!((order.gpu, order.gpus, order.vcpus, machine.seats, machine.starting), (None, 0, 4, 8, true));
    }
}
