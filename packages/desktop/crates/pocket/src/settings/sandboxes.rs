//! Settings › Sandboxes: the Instabox account machines are made on, what they are signed in to, and the machines there are.

use super::catalog::Setting;
use super::cloud::{tile, tiled_row};
use super::machines::{Item, form_error, input, more, small};
use super::{SandboxAct, Section, Settings, SettingsEvent, card, footnote, row, segmented_control, titled_with};
use crate::desktop::chrome::Screen;
use crate::sandbox::kind::{condition, price, size_label, trait_of};
use crate::sandbox::{Part, agents_working, seats};
use agents::sandbox::{Account, Github, Machine};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use i18n::{t, tf};
use theme::*;

const DOCS: &str = "https://zoes.dev/docs/sandboxes";
const NEW_TOKEN: &str = "https://github.com/settings/personal-access-tokens/new?name=Zoes&contents=write&pull_requests=write";
const PROVIDER: &str = "Provider";
const SIGN_INS: &str = "Sign-ins";
const MACHINES: &str = "Machines";
const OLD_SERVICE: &str = "Update Zoes\u{2019}s background service to use sandboxes";
const NEVER_EXPIRES: &str = "This token never expires. A dated one is safer.";

pub(super) const ROWS: &[Setting] = &[
    Setting::custom("sandbox-instabox", PROVIDER, "Instabox", |d, _, cx| d.part_row(Part::Key, cx)).hint(words(Part::Key).hint),
    Setting::custom("sandbox-claude", SIGN_INS, "Claude Code", |d, _, cx| d.part_row(Part::Claude, cx)).hint(words(Part::Claude).hint),
    Setting::custom("sandbox-github", SIGN_INS, "GitHub", |d, _, cx| d.part_row(Part::Github, cx)).hint(words(Part::Github).hint),
    Setting::custom("sandbox-codex", SIGN_INS, "Codex", |_, s, _| codex_row(s)).hint("For now, sign in on each machine when a session asks."),
    Setting::custom("sandbox-size", MACHINES, "Size of new machines", |d, s, cx| d.sandbox_size_row(s, cx)),
];

/// How a part of the setup reads.
struct Words {
    id: &'static str,
    name: &'static str,
    hint: &'static str,
    /// The line in place of `hint` while its form is open.
    asks: &'static str,
    anchor: &'static str,
    begin: &'static str,
    save: &'static str,
    again: &'static str,
    forget: &'static str,
    done: &'static str,
}

const fn words(part: Part) -> Words {
    match part {
        Part::Key => Words {
            id: "key",
            name: "Instabox",
            hint: "Rents the machines and bills you directly.",
            asks: "Rents the machines and bills you directly.",
            anchor: "instabox",
            begin: "Add API key",
            save: "Connect",
            again: "Replace key\u{2026}",
            forget: "Disconnect",
            done: "Connected",
        },
        Part::Claude => Words {
            id: "claude",
            name: "Claude Code",
            hint: "Runs on your Claude plan.",
            asks: "Approve in your browser, then paste the code.",
            anchor: "claude",
            begin: "Sign in with Claude",
            save: "Check and save",
            again: "Sign in again\u{2026}",
            forget: "Sign out",
            done: "Signed in",
        },
        Part::Github => Words {
            id: "github",
            name: "GitHub",
            hint: "Clones your repos, pushes branches and opens pull requests.",
            asks: "Make a token at the link, then paste it.",
            anchor: "github",
            begin: "Add a token",
            save: "Check and save",
            again: "Replace token\u{2026}",
            forget: "Sign out",
            done: "Signed in",
        },
    }
}

fn mark(part: Part) -> AnyElement {
    match part {
        Part::Key => icon("instabox", 16., TEXT).into_any_element(),
        Part::Claude => provider_icon("claude", 14., TEXT),
        Part::Github => icon("github-mark", 14., TEXT).into_any_element(),
    }
}

/// The first part still to do, whose button leads.
fn next_part(account: Option<&Account>) -> Option<Part> {
    Part::ALL.into_iter().find(|p| !p.done(account))
}

/// "1 of 3 steps done"; none before pocketd answers or once all are.
fn progress(account: Option<&Account>) -> Option<String> {
    let done = Part::ALL.iter().filter(|p| p.done(account)).count();
    (account.is_some() && done < Part::ALL.len()).then(|| tf("{} of {} steps done", &[&done.to_string(), &Part::ALL.len().to_string()]))
}

/// Only a paid account has more than one size to pick.
fn picks_size(account: Option<&Account>) -> bool {
    account.is_some_and(|a| a.connected && a.sizes.len() > 1)
}

/// The GitHub row's name and line, and whether the line warns.
fn github_lines(g: &Github) -> (String, String, bool) {
    let login = format!("@{}", g.login);
    let name = g.name.as_ref().filter(|n| !n.is_empty()).map_or_else(|| login.clone(), |n| format!("{n} {login}"));
    let date = g.expires.and_then(chrono::DateTime::from_timestamp_millis).map(|d| d.with_timezone(&chrono::Local).format("%-d %b %Y").to_string());
    match date {
        Some(d) => (name, tf("Token expires {}", &[&d]), false),
        None => (name, t(NEVER_EXPIRES).into(), true),
    }
}

fn note(text: impl Into<SharedString>) -> AnyElement {
    div().text_size(px(12.)).text_color(TEXT_3).child(text.into()).into_any_element()
}

fn wait_spinner(id: &'static str, ink: Token, still: bool) -> AnyElement {
    if still { icon("spinner", 12., ink).into_any_element() } else { ui::own_view(id, move || spinner(id, 12., ink).into_any_element()).into_any_element() }
}

fn waiting(id: &'static str, text: &'static str, still: bool) -> AnyElement {
    div().flex().items_center().gap(px(6.)).child(wait_spinner(id, TEXT_3, still)).child(note(t(text))).into_any_element()
}

/// The button `label` was pressed on, as wide as it was so the field beside it doesn't move.
fn checking_button(label: &'static str, still: bool) -> AnyElement {
    let wait = div().absolute().inset_0().flex().items_center().justify_center().child(wait_spinner("sandbox-checking", ON_PRIMARY, still));
    let held = div().relative().child(div().opacity(0.).child(t(label))).child(wait);
    small("sandbox-save", ui::Variant::Primary, held).opacity(0.6).cursor_default().into_any_element()
}

fn codex_row(setting: &'static Setting) -> Div {
    tiled_row(tile(provider_icon("codex", 14., TEXT)), setting.label, t(setting.hint.unwrap_or_default()), [ui::tag(t("Later version")).into_any_element()])
}

/// "L4, 11 vCPU, 36 GB, no sessions".
fn machine_line(m: &Machine, account: Option<&Account>, sessions: usize) -> String {
    let sessions = match sessions {
        0 => t("no sessions").to_string(),
        1 => t("1 session").to_string(),
        n => tf("{} sessions", &[&n.to_string()]),
    };
    trait_of(m, account).into_iter().chain([size_label(m.vcpus, m.mem_mib), sessions]).collect::<Vec<_>>().join(", ")
}

impl Settings {
    pub(super) fn sandboxes_page(&mut self, cx: &mut Context<Self>) -> Div {
        let ready = self.side.sandbox.just_ready.then(|| self.ready_card(cx));
        let provider = self.setting_group(Section::Sandboxes, PROVIDER, cx);
        let sign_ins = self.setting_group(Section::Sandboxes, SIGN_INS, cx);
        let kept = footnote(tf(
            "Zoes keeps these on {} and sends them to a machine each time it connects, so a change here reaches every machine.",
            &[t(channel::this_machine!(lower))],
        ));
        let connected = self.side.sandbox.account.as_ref().is_some_and(|a| a.connected);
        let machines = connected.then(|| self.sandbox_machines(cx));
        div().flex().flex_col().gap(px(22.)).children(ready).children(provider).children(sign_ins).child(kept).children(machines.into_iter().flatten())
    }

    pub(super) fn sandbox_progress(&self) -> Option<AnyElement> {
        progress(self.side.sandbox.account.as_ref()).map(note)
    }

    fn sandbox_machines(&mut self, cx: &mut Context<Self>) -> [Div; 2] {
        let side = &self.side.sandbox;
        let machines = side.machines.iter().enumerate();
        let mut rows: Vec<Div> = machines.map(|(i, (m, sessions))| self.machine_row(i, m, *sessions, cx)).collect();
        let size = picks_size(side.account.as_ref()).then(|| ROWS.iter().find(|r| r.group == MACHINES)).flatten();
        rows.extend(size.map(|r| self.sandbox_size_row(r, cx)));
        if rows.is_empty() {
            rows.push(row(t("None yet"), Some("The first session makes one."), div()));
        }
        let foot = footnote(t(
            "A machine pauses after 10 idle minutes and is deleted after 12 idle hours if everything is pushed. One Zoes made is also deleted when its last session closes. A Mac can\u{2019}t pause, so it bills until it\u{2019}s deleted.",
        ));
        let side = &self.side.sandbox;
        let more = side.account.as_ref().is_some_and(|a| a.takes_more(side.machines.len()));
        let new = small("sandbox-new-machine", ui::Variant::Secondary, t("New machine"));
        let new = if more {
            new.on_click(cx.listener(|_, _: &ClickEvent, _, cx| cx.emit(SettingsEvent::Sandbox(SandboxAct::NewMachine))))
        } else {
            new.opacity(0.42).cursor_default()
        };
        [titled_with(MACHINES, Some(div().child(new)), card(rows)), foot]
    }

    fn machine_row(&self, i: usize, m: &Machine, sessions: usize, cx: &mut Context<Self>) -> Div {
        let id = m.id.clone();
        let delete = Item::new("Delete\u{2026}", move |this: &mut Settings, cx: &mut Context<Settings>| {
            this.menu = None;
            cx.emit(SettingsEvent::Sandbox(SandboxAct::DeleteMachine(id.clone())));
            cx.notify();
        });
        let menu = more(Part::ALL.len() + i, format!("sandbox-machine-{}", m.id), &m.name, vec![delete.danger().enabled(sessions == 0)], self, cx);
        let bars = (!m.starting && !m.failed).then(|| seats::seats(m, false)).flatten();
        let state = condition(m).filter(|_| !m.full()).unwrap_or_else(|| agents_working(m));
        let line = machine_line(m, self.side.sandbox.account.as_ref(), sessions);
        row(m.name.clone(), Some(&line), div().flex().items_center().gap(px(8.)).children(bars).child(note(state)).child(menu))
    }

    fn ready_card(&self, cx: &mut Context<Self>) -> Div {
        let label = if self.back_to() == Screen::Sessions { "Use it for your session" } else { "Start a session" };
        let go = self.sandbox_button("sandbox-use", ui::Variant::Primary, label, SandboxAct::Use, cx);
        let line = t("It\u{2019}s in the machine list when you start a session.");
        card(vec![tiled_row(icon("circle-check", 18., SUCCESS_TEXT), t("Instabox is ready"), line, [go])])
    }

    fn sandbox_button(&self, id: impl Into<ElementId>, v: ui::Variant, label: &'static str, act: SandboxAct, cx: &mut Context<Self>) -> AnyElement {
        small(id, v, t(label)).on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(SettingsEvent::Sandbox(act.clone())))).into_any_element()
    }

    fn part_row(&mut self, part: Part, cx: &mut Context<Self>) -> Div {
        let (side, w, still) = (&self.side.sandbox, words(part), cx.reduce_motion());
        let account = side.account.as_ref();
        let open = side.form == Some(part);
        let done = part.done(account);
        let github = account.and_then(|a| a.github.as_ref()).filter(|_| part == Part::Github);
        let line = |text: &str| div().child(text.to_string());
        let (title, line) = match (part, github) {
            _ if !side.offered => (w.name.to_string(), line(t(if part == Part::Key { OLD_SERVICE } else { w.hint }))),
            (_, Some(g)) => {
                let (name, about, warns) = github_lines(g);
                (name, line(&about).when(warns, |d| d.text_color(WAITING_TEXT)))
            }
            (Part::Key, _) if done && account.is_some_and(|a| a.free) => (w.name.to_string(), line(t("Free plan, one machine at a time."))),
            _ => (w.name.to_string(), line(t(if open { w.asks } else { w.hint }))),
        };
        let controls = match () {
            _ if !side.offered => vec![],
            _ if account.is_none() => vec![waiting("sandbox-account", "Checking\u{2026}", still)],
            _ if open => self.form_controls(part, w.anchor, cx),
            _ if side.forgetting == Some(part) => {
                let doing = if part == Part::Key { "Disconnecting\u{2026}" } else { "Signing out\u{2026}" };
                vec![waiting("sandbox-forget", doing, still)]
            }
            _ if done => vec![ui::tag(t(w.done)).gap(px(6.)).child(ui::dot(6., SUCCESS)).into_any_element(), self.part_more(part, &w, cx)],
            _ => {
                let leads = side.form.is_none() && next_part(account) == Some(part);
                let v = if leads { ui::Variant::Primary } else { ui::Variant::Secondary };
                vec![self.sandbox_button(SharedString::from(format!("sandbox-{}", w.id)), v, w.begin, SandboxAct::Open(part), cx)]
            }
        };
        let picture = github.and(side.avatar.clone()).map(|p| img(p).size(px(28.)).flex_none().rounded_full().into_any_element());
        let lead = picture.unwrap_or_else(|| tile(mark(part)).into_any_element());
        let form = open.then(|| self.part_form(part, w.save, cx));
        let error = side.error.clone().filter(|_| part == Part::Key && side.form.is_none());
        let error = error.map(|e| div().pl(px(54.)).pr(px(14.)).pb(px(10.)).child(form_error("sandbox-error", e)));
        div().flex().flex_col().child(tiled_row(lead, title, line, controls)).children(form).children(error)
    }

    fn form_controls(&self, part: Part, anchor: &str, cx: &mut Context<Self>) -> Vec<AnyElement> {
        let side = &self.side.sandbox;
        let page = match part {
            Part::Key => None,
            Part::Claude => side.claude_link.clone(),
            Part::Github => Some(NEW_TOKEN.to_string()),
        };
        let link = page.map(|url| {
            small("sandbox-link", ui::Variant::Secondary, t("Open link"))
                .child(icon("external", 11., TEXT_3))
                .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(SettingsEvent::OpenUrl(url.clone()))))
                .into_any_element()
        });
        let link =
            link.or_else(|| (part == Part::Claude && side.opening).then(|| waiting("sandbox-opening", "Opening your browser\u{2026}", cx.reduce_motion())));
        let url = format!("{DOCS}#{anchor}");
        let docs = small("sandbox-docs", ui::Variant::Ghost, t("Docs"))
            .child(icon("external", 11., TEXT_3))
            .on_click(cx.listener(move |_, _: &ClickEvent, _, cx| cx.emit(SettingsEvent::OpenUrl(url.clone()))));
        let cancel = if side.checking {
            small("sandbox-cancel", ui::Variant::Ghost, t("Cancel")).opacity(0.42).cursor_default().into_any_element()
        } else {
            self.sandbox_button("sandbox-cancel", ui::Variant::Ghost, "Cancel", SandboxAct::Cancel, cx)
        };
        link.into_iter().chain([docs.into_any_element(), cancel]).collect()
    }

    fn part_form(&self, part: Part, save: &'static str, cx: &mut Context<Self>) -> Div {
        let side = &self.side.sandbox;
        let Some(field) = &side.field else { return div() };
        let over = part == Part::Claude && !side.wants_code && !side.checking;
        let button = if side.checking {
            checking_button(save, cx.reduce_motion())
        } else if over {
            self.sandbox_button("sandbox-claude-again", ui::Variant::Primary, "Open claude.ai again", SandboxAct::Open(Part::Claude), cx)
        } else {
            self.sandbox_button("sandbox-save", ui::Variant::Primary, save, SandboxAct::Save, cx)
        };
        let line = div().flex().items_center().gap(px(8.)).child(div().flex_1().child(input(field, true, self.has_focus(field, cx)))).child(button);
        let error = side.error.clone().map(|e| form_error("sandbox-form-error", e));
        div().pl(px(54.)).pr(px(14.)).pb(px(12.)).flex().flex_col().gap(px(8.)).child(line).children(error)
    }

    fn part_more(&self, part: Part, w: &Words, cx: &mut Context<Self>) -> AnyElement {
        let press = |act: SandboxAct| {
            move |this: &mut Settings, cx: &mut Context<Settings>| {
                this.menu = None;
                cx.emit(SettingsEvent::Sandbox(act.clone()));
                cx.notify();
            }
        };
        let items = vec![Item::new(w.again, press(SandboxAct::Open(part))), Item::new(w.forget, press(SandboxAct::Forget(part))).danger()];
        more(part as usize, format!("sandbox-{}", w.id), w.name, items, self, cx).into_any_element()
    }

    fn sandbox_size_row(&mut self, setting: &'static Setting, cx: &mut Context<Self>) -> Div {
        let account = self.side.sandbox.account.as_ref().filter(|a| picks_size(Some(a)));
        let Some(a) = account else { return row(t(setting.label), setting.hint, div()) };
        let sizes = a.sizes.clone();
        let chosen = sizes.iter().position(|s| s.chosen).unwrap_or(0);
        let hint = a.size().map(|s| tf("{} while it runs, billed by Instabox.", &[&price(s.hourly)]));
        let labels = sizes.iter().map(|s| size_label(s.vcpus, s.mem_mib).into()).collect();
        let pick = move |_: &mut Settings, i: usize, cx: &mut Context<Settings>| {
            if let Some(s) = sizes.get(i) {
                cx.emit(SettingsEvent::Sandbox(SandboxAct::Size { vcpus: s.vcpus, mem_mib: s.mem_mib }));
            }
        };
        row(t(setting.label), hint.as_deref(), segmented_control("sandbox-size", labels, chosen, pick, cx))
    }
}

#[cfg(test)]
mod tests {
    use super::{github_lines, next_part, picks_size, progress};
    use crate::sandbox::Part;
    use agents::sandbox::{Account, Github, Size};

    #[test]
    fn the_setup_leads_through_the_key_then_both_sign_ins() {
        let mut a = Account::default();
        assert_eq!((next_part(Some(&a)), progress(Some(&a)).as_deref()), (Some(Part::Key), Some("0 of 3 steps done")));
        (a.connected, a.github) = (true, Some(Github::default()));
        assert_eq!((next_part(Some(&a)), progress(Some(&a)).as_deref()), (Some(Part::Claude), Some("2 of 3 steps done")));
        a.claude = true;
        assert_eq!((next_part(Some(&a)), progress(Some(&a)), progress(None)), (None, None, None));
    }

    #[test]
    fn a_github_token_says_whose_it_is_and_warns_when_it_never_expires() {
        let mut g = Github { login: "octo".into(), name: Some("Octo Dev".into()), expires: Some(1_806_000_000_000), ..Github::default() };
        let (name, line, warns) = github_lines(&g);
        assert_eq!((name.as_str(), warns), ("Octo Dev @octo", false));
        assert!(line.starts_with("Token expires ") && line.ends_with("2027"), "{line}");
        (g.name, g.expires) = (None, None);
        let (name, _, warns) = github_lines(&g);
        assert_eq!((name.as_str(), warns), ("@octo", true));
    }

    #[test]
    fn a_free_account_has_no_size_to_pick() {
        let with = |n| Account { connected: true, sizes: vec![Size::default(); n], ..Account::default() };
        assert!(!picks_size(Some(&with(1))));
        assert!(picks_size(Some(&with(3))));
    }
}
