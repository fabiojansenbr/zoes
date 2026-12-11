use super::{ChatBoxEvent, ComposerState};
use crate::composer::Menu;
use crate::desktop::Desktop;
use crate::spaces::Space;
use crate::spaces::header::tile;
use agents::Summary;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

const WIDTH: f32 = 288.;

pub(crate) struct HostChip {
    agent: String,
    here: String,
    mode: &'static str,
    status: Option<ui::Notice>,
    hosts: Vec<Dest>,
    /// The Boat group, while this Mac's pocketd makes Boat machines.
    boat: Option<BoatMenu>,
    /// The glyph of the machine the session is on.
    lead: &'static str,
}

struct BoatMenu {
    connected: bool,
    machines: Vec<BoatDest>,
}

struct BoatDest {
    id: String,
    name: String,
    state: &'static str,
    asleep: bool,
    reachable: bool,
}

struct Dest {
    id: String,
    name: String,
    address: String,
    glyph: &'static str,
    colour: Option<u32>,
}

#[derive(Clone)]
pub(crate) enum Move {
    To(String),
    ToBoat(String),
    Show,
    AddHost,
    AddBoat,
}

fn mode(tree: Option<&git::Worktree>) -> &'static str {
    if tree.is_some_and(|t| !t.main) { "Worktree" } else { "Local" }
}

impl Desktop {
    pub(super) fn chat_host_chip(&self, agent: &Summary, cx: &App) -> Option<HostChip> {
        if !self.can_hand_off() {
            return None;
        }
        let source = crate::handoff::machine_of(&agent.cwd).0;
        let hosts = self
            .destinations(source)
            .into_iter()
            .filter(|id| !self.is_boat(id))
            .map(|id| {
                let space = Space::on(crate::handoff::host_of(&id));
                Dest {
                    name: self.machine_label(&id),
                    address: self.fleet.hosts.list.iter().find(|h| h.id == id).map(|h| h.address()).unwrap_or_default(),
                    glyph: self.space_glyph(&space),
                    colour: self.space_colour(&space),
                    id,
                }
            })
            .collect();
        Some(HostChip {
            agent: agent.id.clone(),
            here: self.machine_label(source),
            mode: mode(self.worktree_of(&agent.cwd)),
            status: self.handoff_notice(&agent.id, cx),
            hosts,
            boat: self.boat_menu(source),
            lead: self.machine_glyph(source),
        })
    }

    /// The Boat machines a session on `source` can move to, and whether Boat is signed in; none while pocketd doesn't make them.
    fn boat_menu(&self, source: &str) -> Option<BoatMenu> {
        if !self.agents.boat_offered() {
            return None;
        }
        let connected = self.fleet.boat.state.account.as_ref().is_some_and(|a| a.connected);
        let machines = self
            .fleet
            .hosts
            .list
            .iter()
            .filter(|h| h.boat.is_some() && h.id != source)
            .map(|h| {
                let link = self.fleet.hosts.links.get(&h.id);
                let (_, working) = crate::boat::activity(&self.agents.list, &h.id);
                BoatDest {
                    id: h.id.clone(),
                    name: self.host_name(&h.id),
                    state: crate::boat::machine_state(link, working),
                    asleep: link == Some(&agents::hosts::Link::Asleep),
                    reachable: !matches!(link, Some(agents::hosts::Link::Retrying(_) | agents::hosts::Link::Failed(_) | agents::hosts::Link::Unknown) | None),
                }
            })
            .collect();
        Some(BoatMenu { connected, machines })
    }

    /// The glyph of the machine `id` names: a Boat machine's boat, or its moon while it sleeps, else a laptop.
    fn machine_glyph(&self, id: &str) -> &'static str {
        match crate::handoff::host_of(id) {
            Some(host) if self.is_boat(host) => {
                if self.fleet.hosts.links.get(host) == Some(&agents::hosts::Link::Asleep) {
                    "moon"
                } else {
                    "boat"
                }
            }
            Some(_) => "server",
            None => "laptop",
        }
    }

    pub(super) fn on_move(&mut self, agent: &str, m: &Move, window: &mut Window, cx: &mut Context<Self>) {
        match m {
            Move::To(host) => self.open_handoff(agent, Some(host.clone()), window, cx),
            Move::ToBoat(host) => self.move_to_boat(agent, host, window, cx),
            Move::Show => self.open_handoff(agent, None, window, cx),
            Move::AddHost => self.show_hosts(window, cx),
            Move::AddBoat => self.open_boat(Some(agent.to_string()), window, cx),
        }
    }
}

impl ComposerState {
    pub(super) fn host_chip(&self, chip: &HostChip, cx: &mut Context<Self>) -> Div {
        let open = self.draft.menu == Some(Menu::Host);
        let (lead, label, ink) = match &chip.status {
            Some(n) => {
                (icon(n.icon.unwrap_or("server"), 13., if n.warn { WAITING } else { TEXT_3 }), n.text.clone(), if n.warn { WAITING_TEXT } else { TEXT_2 })
            }
            None => (icon(chip.lead, 13., TEXT_3), chip.here.clone().into(), TEXT_2),
        };
        let trigger = ui::popover_trigger(
            div()
                .id("chat-host")
                .h(px(22.))
                .px(px(6.))
                .flex()
                .items_center()
                .gap(px(6.))
                .rounded(px(6.))
                .cursor_pointer()
                .hover(|d| d.bg(FILL_2))
                .when(open, |d| d.bg(FILL_2))
                .child(lead)
                .child(div().max_w(px(220.)).truncate().text_color(ink).child(label)),
            open,
            cx.listener(|this, _: &MouseDownEvent, _, cx| {
                this.draft.toggle(Menu::Host);
                cx.notify();
            }),
        );
        let menu = open.then(|| self.host_menu(chip, cx));
        div().relative().flex_none().ml(px(-6.)).child(trigger).children(menu)
    }

    fn host_menu(&self, chip: &HostChip, cx: &mut Context<Self>) -> Div {
        let act = |row: Stateful<Div>, to: Move, cx: &mut Context<Self>| {
            let agent = chip.agent.clone();
            row.on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                this.close_menu(cx);
                cx.emit(ChatBoxEvent::Move { agent: agent.clone(), to: to.clone() });
            }))
        };
        let head = div()
            .px(px(10.))
            .pt(px(6.))
            .pb(px(7.))
            .flex()
            .flex_col()
            .child(div().text_size(px(13.5)).text_color(TEXT).child(chip.here.clone()))
            .child(div().text_size(px(12.)).text_color(TEXT_3).child(chip.mode));
        let mut rows: Vec<AnyElement> = vec![head.into_any_element(), ui::menu_divider().into_any_element()];
        if chip.status.is_some() {
            rows.push(act(ui::menu_row("chat-host-show", "server", crate::handoff::menu_label(true), None), Move::Show, cx).into_any_element());
        } else {
            if !chip.hosts.is_empty() {
                rows.push(ui::menu_label("Move to").into_any_element());
            }
            for h in &chip.hosts {
                let row = div()
                    .id(SharedString::from(format!("chat-host-to-{}", h.id)))
                    .px(px(8.))
                    .py(px(6.))
                    .flex()
                    .items_center()
                    .gap(px(10.))
                    .rounded(px(8.))
                    .cursor_pointer()
                    .hover(|d| d.bg(FILL_2))
                    .child(tile(h.glyph, h.colour, 26.))
                    .child(
                        div()
                            .flex_1()
                            .min_w_0()
                            .flex()
                            .flex_col()
                            .child(div().truncate().text_size(px(13.5)).text_color(TEXT).child(h.name.clone()))
                            .when(!h.address.is_empty(), |d| d.child(div().truncate().text_size(px(12.)).text_color(TEXT_3).child(h.address.clone()))),
                    );
                rows.push(act(row, Move::To(h.id.clone()), cx).into_any_element());
            }
            if let Some(boat) = &chip.boat {
                if !chip.hosts.is_empty() {
                    rows.push(ui::menu_divider().into_any_element());
                }
                rows.push(ui::menu_label("Boat").into_any_element());
                for m in &boat.machines {
                    let row = if m.reachable { act(boat_row(m), Move::ToBoat(m.id.clone()), cx) } else { boat_row(m) };
                    rows.push(row.into_any_element());
                }
                rows.push(
                    match boat.connected {
                        true => act(ui::menu_row("chat-host-boat-new", "plus", "New Boat machine…", None), Move::AddBoat, cx),
                        false => act(boat_row_sign_in(), Move::AddBoat, cx),
                    }
                    .into_any_element(),
                );
            }
            rows.push(ui::menu_divider().into_any_element());
            rows.push(act(ui::menu_row("chat-host-add", "plus", "Add a host…", None), Move::AddHost, cx).into_any_element());
        }
        let pop = ui::pop(div().id("chat-host-menu")).w(px(WIDTH)).p(px(6.)).flex().flex_col().occlude().children(rows).on_mouse_down_out(cx.listener(
            |this, _: &MouseDownEvent, _, cx| {
                this.close_menu(cx);
            },
        ));
        div().absolute().top(px(-6.)).left_0().child(
            deferred(anchored().anchor(Anchor::BottomLeft).snap_to_window_with_margin(px(8.)).child(ui::menu_in("chat-host-menu-in", pop))).with_priority(1),
        )
    }
}

/// A Boat machine's row: its name over how it is, and Move here at the end; one that can't connect can't be moved to.
fn boat_row(m: &BoatDest) -> Stateful<Div> {
    let row = div()
        .id(SharedString::from(format!("chat-host-to-{}", m.id)))
        .px(px(8.))
        .py(px(6.))
        .flex()
        .items_center()
        .gap(px(10.))
        .rounded(px(8.))
        .child(tile(if m.asleep { "moon" } else { "boat" }, None, 26.))
        .child(
            div()
                .flex_1()
                .min_w_0()
                .flex()
                .flex_col()
                .child(div().truncate().text_size(px(13.5)).text_color(TEXT).child(m.name.clone()))
                .child(div().truncate().text_size(px(12.)).text_color(TEXT_3).child(m.state)),
        );
    if m.reachable {
        row.cursor_pointer().hover(|d| d.bg(FILL_2)).child(div().flex_none().text_size(px(12.)).text_color(TEXT_3).child("Move here"))
    } else {
        row.opacity(0.5)
    }
}

/// The Boat group while signed out: one row that opens the sign-in.
fn boat_row_sign_in() -> Stateful<Div> {
    div()
        .id("chat-host-boat-sign-in")
        .px(px(8.))
        .py(px(6.))
        .flex()
        .items_center()
        .gap(px(10.))
        .rounded(px(8.))
        .cursor_pointer()
        .hover(|d| d.bg(FILL_2))
        .child(tile("boat", None, 26.))
        .child(
            div()
                .flex_1()
                .min_w_0()
                .flex()
                .flex_col()
                .child(div().truncate().text_size(px(13.5)).text_color(TEXT).child("Sign in with Boat\u{2026}"))
                .child(div().truncate().text_size(px(12.)).text_color(TEXT_3).child("Machines that sleep when idle \u{b7} from $0.018/h")),
        )
}

#[cfg(test)]
mod tests {
    use super::mode;

    fn tree(main: bool) -> git::Worktree {
        git::Worktree { path: "/code/app".into(), branch: "main".into(), main, made: false, created: None }
    }

    #[test]
    fn a_session_in_a_worktree_of_its_own_reads_worktree_and_one_in_the_projects_checkout_reads_local() {
        assert_eq!(mode(Some(&tree(false))), "Worktree");
        assert_eq!(mode(Some(&tree(true))), "Local");
        assert_eq!(mode(None), "Local", "a folder no tracked tree holds");
    }
}
