//! Running the new session on Instabox: its row in the machine menu, what it does to which machine, and what still stands
//! in the way.

use super::side::Side;
use super::{NewForm, NewFormEvent, Source};
use crate::desktop::Desktop;
use crate::modals::new_session::machine::{button, note};
use crate::sandbox::kind::{condition, glyph, in_line, price, size_label, trait_of};
use crate::sandbox::{Blocker, agents_working, blocker, login_name, next_does, no_room, seats};
use agents::sandbox::{Account, Action, Login, Machine, Machines, Picked};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use i18n::{t, tf};
use theme::*;

pub(crate) struct SandboxSide {
    pub(crate) on: bool,
    /// The machine picked; None for the one the session would go to.
    pub(crate) picked: Option<Picked>,
    pub(crate) account: Option<Account>,
    /// The machines there are, and the one the session would go to.
    pub(crate) machines: Machines,
    /// Why the session can't start there.
    pub(crate) blocker: Option<Blocker>,
}

impl SandboxSide {
    /// Whether Instabox is one of the machines to pick.
    fn listed(&self) -> bool {
        !matches!(self.blocker, Some(Blocker::Checking | Blocker::Connect | Blocker::SignIn(_)))
    }

    /// What the menu offers while a part of the setup is left.
    fn setup(&self) -> Option<&'static str> {
        let a = self.account.as_ref()?;
        match () {
            _ if !a.connected => Some("Set up Instabox\u{2026}"),
            _ => (!a.claude || a.github.is_none()).then_some("Finish setting up Instabox\u{2026}"),
        }
    }

    /// The price of a machine made for the session; none on a free account.
    fn price(&self) -> Option<String> {
        let a = self.account.as_ref().filter(|a| !a.free)?;
        a.size().map(|s| price(s.hourly))
    }

    /// What `Automatic` does.
    fn auto_line(&self) -> String {
        let next = &self.machines.next;
        match next.action {
            Action::Join => tf("joins {}", &[&next.name]),
            Action::Wake => tf("wakes {}", &[&next.name]),
            Action::Make => std::iter::once(t("new machine").to_string()).chain(self.price()).collect::<Vec<_>>().join(", "),
            Action::Full => t("no room left").into(),
        }
    }

    /// Whether a free account already has the one machine it may.
    fn has_its_one(&self) -> bool {
        !self.account.as_ref().is_some_and(|a| a.takes_more(self.machines.machines.len()))
    }

    /// The machine picked, unless it is gone.
    fn machine(&self) -> Option<&Machine> {
        self.machines.get(&self.picked.as_ref()?.id)
    }

    /// The machine's icon and name on the form.
    pub(super) fn chip(&self) -> (&'static str, String) {
        match &self.picked {
            Some(m) => (self.machine().map_or("cloud", |m| glyph(m.kind())), m.name.clone()),
            None => ("cloud", "Instabox".into()),
        }
    }

    /// The seats on the machine the session joins, with its own; none for one that isn't up yet.
    fn seats(&self) -> Option<Div> {
        let m = match &self.picked {
            Some(_) => self.machine().filter(|m| !m.starting && !m.failed)?,
            None => self.machines.named(&self.machines.next.name)?,
        };
        seats::seats(m, !m.full())
    }

    /// What a start does on `m`, the machine picked.
    fn picked_line(&self, m: &Machine) -> String {
        match m.queue {
            Some(place) => return tf("{} is {}. It costs nothing until it starts, and you can send now.", &[&m.name, &in_line(place)]),
            None if m.starting => return tf("Starting {}, you can send now.", &[&m.name]),
            None => {}
        }
        let does = if m.paused { "Wakes {}" } else { "Joins {}" };
        let free = self.account.as_ref().is_some_and(|a| a.free);
        let more = if m.paused && !free { price(m.hourly) } else { agents_working(m) };
        format!("{}, {more}.", tf(does, &[&m.name]))
    }

    /// The line under the composer: what the start does, or what it still needs, with whether Settings fixes that.
    fn line(&self, agent: &str) -> (String, Option<&'static str>) {
        let names = |logins: &[Login]| match logins {
            [a, b] => tf("{} and {}", &[login_name(*a), login_name(*b)]),
            _ => logins.iter().map(|l| login_name(*l)).collect(),
        };
        let next = &self.machines.next;
        match &self.blocker {
            Some(Blocker::Gone(name)) => (tf("{} is gone. Pick another machine.", &[name]), None),
            Some(Blocker::Unreachable(name)) => (tf("Zoes can\u{2019}t reach {}. Pick another machine.", &[name]), None),
            Some(Blocker::Full) if let Some(m) = self.machine() => {
                (format!("{}, {}. {}", tf("{} is full", &[&m.name]), agents_working(m), t("Pick another machine.")), None)
            }
            None if let Some(m) = self.machine() => (self.picked_line(m), None),
            None | Some(Blocker::Full) => {
                let size = || self.account.as_ref().and_then(Account::size).map(|s| size_label(s.vcpus, s.mem_mib));
                let more = match self.machines.named(&next.name) {
                    Some(m) => vec![agents_working(m)],
                    None => size().into_iter().chain(self.price()).collect(),
                };
                let line = format!("{}.", std::iter::once(next_does(next)).chain(more).collect::<Vec<_>>().join(", "));
                (if self.blocker.is_some() { format!("{line} {}", t("The Free plan has one machine.")) } else { line }, None)
            }
            Some(Blocker::Checking) => (t("Checking your Instabox account\u{2026}").into(), None),
            Some(Blocker::Connect) => (t("Instabox isn\u{2019}t set up yet.").into(), Some("Set up in Settings")),
            Some(Blocker::SignIn(logins)) => (tf("Instabox still needs you to sign in to {}.", &[&names(logins)]), Some("Finish in Settings")),
            Some(Blocker::Agent) => (tf("{} can\u{2019}t run on Instabox yet. Pick Claude Code or Codex.", &[agent]), None),
            Some(Blocker::Project) => (tf("Pick a project on {} to run on Instabox.", &[t(channel::this_machine!())]), None),
            Some(Blocker::Attachments) => (t("Files can\u{2019}t be attached to a session on Instabox yet.").into(), None),
        }
    }
}

impl Desktop {
    pub(super) fn new_sandbox_side(&self, cx: &App) -> Option<SandboxSide> {
        let f = self.new_form.read(cx);
        if !self.agents.sandboxes_offered() || f.here.is_some() || !f.tickets.is_empty() {
            return None;
        }
        let state = &self.fleet.sandboxes.state;
        let (account, machines) = (state.account.clone(), state.machines.clone());
        let on = f.draft.sandbox;
        let here = !f.draft.scratch && f.draft.repo.as_deref().is_some_and(|r| hosts::split(r).0.is_none());
        let attached = f.composer.read(cx).draft.has_attachments();
        let picked = f.draft.sandbox_on.clone();
        let blocker = blocker(account.as_ref(), no_room(&machines, picked.as_ref()), &self.new_form_pick(cx).provider, here, attached);
        Some(SandboxSide { on, picked, account, machines, blocker })
    }
}

impl NewForm {
    /// Runs the session on Instabox, on `machine` or the one pocketd picks, from a project on This Mac.
    pub(crate) fn in_sandbox(&mut self, machine: Option<Picked>, cx: &mut Context<Self>) {
        (self.draft.sandbox, self.draft.sandbox_on, self.draft.picker) = (true, machine, None);
        if matches!(self.draft.source, Source::Pr(_)) {
            self.draft.unlink_pr();
        }
        if !self.machine.is_empty() {
            cx.emit(NewFormEvent::Machine(String::new()));
        }
        self.composer.update(cx, |c, cx| c.shut_menu(cx));
        cx.notify();
    }

    /// A Board ticket's session never goes to Instabox.
    pub(crate) fn run_here(&mut self) {
        self.draft.sandbox = false;
    }

    /// On Instabox with `branch`, as one that went before was.
    pub(crate) fn in_sandbox_on(&mut self, branch: Option<String>, cx: &mut Context<Self>) {
        self.in_sandbox(None, cx);
        if let Some(branch) = branch {
            self.draft.open_branch(branch);
        }
    }

    /// Instabox's rows in the machine menu: the machine pocketd picks, then each one by name.
    pub(super) fn sandbox_rows(&self, side: &SandboxSide, cx: &mut Context<Self>) -> Vec<AnyElement> {
        if !side.listed() {
            return Vec::new();
        }
        let cloud = icon("cloud", 14., TEXT_2).into_any_element();
        let auto = side.on && side.picked.is_none();
        let auto = self.sandbox_row("machine-instabox".into(), cloud, None, side.auto_line(), None, auto, side.machines.next.action != Action::Full, cx);
        let machines = side.machines.machines.iter().map(|m| {
            let lead = match () {
                _ if m.starting => spinner(SharedString::from(format!("machine-starting-{}", m.id)), 14., TEXT_3).into_any_element(),
                _ => icon(if m.paused { "moon" } else { glyph(m.kind()) }, 14., TEXT_2).into_any_element(),
            };
            let about = trait_of(m, side.account.as_ref()).unwrap_or_else(|| size_label(m.vcpus, m.mem_mib));
            let picked = side.on && side.picked.as_ref().is_some_and(|p| p.id == m.id);
            let end = match condition(m) {
                Some(text) => Some(div().text_size(px(12.)).text_color(TEXT_3).child(text)),
                None => seats::seats(m, picked),
            };
            let id = SharedString::from(format!("machine-instabox-{}", m.id));
            self.sandbox_row(id, lead, Some(m.picked()), about, end, picked, !m.failed && !m.full(), cx)
        });
        let machines: Vec<AnyElement> = machines.collect();
        [ui::menu_divider().into_any_element(), ui::menu_label("Instabox").into_any_element(), auto].into_iter().chain(machines).collect()
    }

    #[expect(clippy::too_many_arguments, reason = "each is one part of the row")]
    fn sandbox_row(
        &self,
        id: SharedString,
        lead: AnyElement,
        machine: Option<Picked>,
        about: String,
        end: Option<Div>,
        picked: bool,
        open: bool,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let name = machine.as_ref().map_or_else(|| t("Automatic").into(), |m| m.name.clone());
        let text = div().flex_1().min_w_0().flex().items_baseline().gap(px(7.)).child(div().flex_none().child(name));
        let text = text.child(div().min_w_0().truncate().text_size(px(12.)).text_color(TEXT_3).child(about));
        let check = div().w(px(13.)).flex_none().children(picked.then(|| icon("check", 13., TEXT_2)));
        div()
            .id(id)
            .h(px(ui::MENU_ROW_H))
            .px(px(10.))
            .flex()
            .flex_none()
            .items_center()
            .gap(px(10.))
            .rounded(px(8.))
            .text_size(px(13.5))
            .child(div().w(px(14.)).flex().flex_none().justify_center().child(lead))
            .child(text)
            .children(end.map(|e| e.flex_none()))
            .child(check)
            .map(|d| {
                if !open {
                    return d.opacity(0.42);
                }
                d.cursor_pointer().hover(|s| s.bg(FILL_2)).on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.in_sandbox(machine.clone(), cx)))
            })
            .into_any_element()
    }

    /// The menu's last Instabox row: makes a machine, or finishes setting Instabox up.
    pub(super) fn sandbox_add_row(&self, side: &SandboxSide, cx: &mut Context<Self>) -> Option<AnyElement> {
        if let Some(label) = side.setup() {
            let row =
                ui::menu_pick("machine-instabox-setup", icon("cloud", 14., TEXT_3), t(label), false).on_click(cx.listener(|this, _: &ClickEvent, _, cx| {
                    this.draft.picker = None;
                    cx.emit(NewFormEvent::SandboxSettings);
                }));
            return Some(row.into_any_element());
        }
        side.listed().then(|| {
            let (lead, label) = (icon("plus", 14., TEXT_3), t("New Instabox machine\u{2026}"));
            if side.has_its_one() {
                let why = div().flex_none().text_size(px(12.)).text_color(TEXT_3).child(t("Free has one"));
                return ui::menu_pick_inert("machine-instabox-new", lead, label, false).child(why).opacity(0.42).into_any_element();
            }
            ui::menu_pick("machine-instabox-new", lead, label, false)
                .on_click(cx.listener(|this, _: &ClickEvent, _, cx| {
                    this.draft.picker = None;
                    cx.emit(NewFormEvent::NewMachine);
                }))
                .into_any_element()
        })
    }

    pub(super) fn sandbox_line(&self, side: &Side, sandbox: &SandboxSide, cx: &mut Context<Self>) -> Div {
        let (text, fix) = sandbox.line(provider_name(&side.agent));
        let lead = match sandbox.blocker {
            None if sandbox.machine().is_some_and(|m| m.starting) => spinner("form-sandbox-starting", 13., TEXT_3).into_any_element(),
            Some(Blocker::Checking) => spinner("form-sandbox-check", 13., TEXT_3).into_any_element(),
            _ => icon("cloud", 15., TEXT_3).into_any_element(),
        };
        let seats = matches!(sandbox.blocker, None | Some(Blocker::Full)).then(|| sandbox.seats()).flatten();
        let leave = sandbox.machine().filter(|m| m.queue.is_some()).map(|m| {
            let id = m.id.clone();
            button("form-sandbox-leave", None, t("Leave the line").into(), false).on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                this.draft.sandbox_on = None;
                cx.emit(NewFormEvent::LeaveLine(id.clone()));
                cx.notify();
            }))
        });
        note(lead, text, false).children(seats).children(leave).children(fix.map(|label| {
            button("form-sandbox-settings", None, i18n::t(label).into(), true)
                .on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(NewFormEvent::SandboxSettings)))
        }))
    }
}

#[cfg(test)]
mod tests {
    use super::SandboxSide;
    use crate::sandbox::{Blocker, no_room};
    use agents::sandbox::{Account, Action, Github, Login, Machine, Machines, Next, Picked, Size};

    fn side(action: Action, name: &str, free: bool) -> SandboxSide {
        let size = Size { vcpus: 4, mem_mib: 8192, hourly: 0.034, chosen: true, seats: 8 };
        let account = Account { connected: true, claude: true, github: Some(Github::default()), free, sizes: vec![size], offers: Vec::new() };
        let machines = vec![Machine { name: "zoes-1".into(), seats: 8, working: 3, ..Machine::default() }];
        let machines = Machines { machines, next: Next { action, name: name.into() }, new_name: String::new() };
        SandboxSide { on: true, picked: None, account: Some(account), machines, blocker: None }
    }

    #[test]
    fn automatic_says_which_machine_it_goes_to_and_what_a_new_one_costs() {
        assert_eq!(side(Action::Join, "zoes-1", false).auto_line(), "joins zoes-1");
        assert_eq!(side(Action::Make, "zoes-2", false).auto_line(), "new machine, $0.034/h");
        assert_eq!(side(Action::Make, "zoes-2", true).auto_line(), "new machine");
        assert_eq!(side(Action::Full, "zoes-1", true).auto_line(), "no room left");
    }

    #[test]
    fn the_line_follows_the_machine_picked_whatever_the_next_one_is() {
        let on = |m: Machine| {
            let m = Machine { id: "m3".into(), name: "zoes-3".into(), seats: 4, hourly: 0.765, ..m };
            let mut s = SandboxSide { picked: Some(m.picked()), ..side(Action::Join, "zoes-1", false) };
            s.machines.machines.push(m);
            s.blocker = no_room(&s.machines, s.picked.as_ref());
            s.line("Claude Code").0
        };
        assert_eq!(on(Machine { working: 1, ..Machine::default() }), "Joins zoes-3, 1 of 4 agents working.");
        assert_eq!(on(Machine { paused: true, ..Machine::default() }), "Wakes zoes-3, $0.77/h.");
        assert_eq!(on(Machine { starting: true, ..Machine::default() }), "Starting zoes-3, you can send now.");
        assert!(on(Machine { starting: true, queue: Some(2), ..Machine::default() }).starts_with("zoes-3 is #2 in line."));
        assert_eq!(on(Machine { working: 4, ..Machine::default() }), "zoes-3 is full, 4 of 4 agents working. Pick another machine.");
        assert_eq!(on(Machine { failed: true, ..Machine::default() }), "Zoes can\u{2019}t reach zoes-3. Pick another machine.");
        let gone = SandboxSide {
            picked: Some(Picked { id: "m9".into(), name: "zoes-9".into() }),
            blocker: Some(Blocker::Gone("zoes-9".into())),
            ..side(Action::Join, "zoes-1", false)
        };
        assert_eq!(gone.line("Claude Code").0, "zoes-9 is gone. Pick another machine.");
    }

    #[test]
    fn the_line_says_what_a_start_does_or_what_settings_still_needs() {
        assert_eq!(side(Action::Join, "zoes-1", false).line("Claude Code"), ("Joins zoes-1, 3 of 8 agents working.".into(), None));
        assert_eq!(side(Action::Make, "zoes-2", false).line("Claude Code").0, "Creates zoes-2, 4 vCPU, 8 GB, $0.034/h.");
        let blocked = |blocker| SandboxSide { blocker: Some(blocker), ..side(Action::Full, "zoes-1", true) }.line("Cursor");
        assert_eq!(blocked(Blocker::Full).0, "zoes-1 is full, 3 of 8 agents working. The Free plan has one machine.");
        let wants = blocked(Blocker::SignIn(vec![Login::Claude, Login::Github]));
        assert_eq!(wants, ("Instabox still needs you to sign in to Claude Code and GitHub.".into(), Some("Finish in Settings")));
        assert_eq!(blocked(Blocker::Agent).1, None);
    }

    #[test]
    fn instabox_is_listed_once_it_can_run_the_agent_and_its_setup_until_every_part_is_done() {
        let mut s = side(Action::Join, "zoes-1", false);
        assert_eq!((s.listed(), s.setup()), (true, None));
        s.account = Some(Account { claude: false, ..s.account.unwrap() });
        assert_eq!((s.listed(), s.setup()), (true, Some("Finish setting up Instabox\u{2026}")), "Codex needs no Claude sign-in");
        s.blocker = Some(Blocker::SignIn(vec![Login::Claude]));
        assert!(!s.listed());
        (s.blocker, s.account) = (Some(Blocker::Connect), Some(Account::default()));
        assert_eq!((s.listed(), s.setup()), (false, Some("Set up Instabox\u{2026}")));
        (s.blocker, s.account) = (Some(Blocker::Checking), None);
        assert_eq!((s.listed(), s.setup()), (false, None));
    }
}
