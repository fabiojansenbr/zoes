//! Sandboxes: sessions on Instabox machines this Mac's pocketd makes, which they share. Such a machine is never a Space.

pub(crate) mod kind;
mod page;
pub(crate) mod seats;
mod state;
pub(crate) mod tray;

pub(crate) use state::{Ask, Blocker, Part, State, Unmade, agents_working, blocker, kept_line, login_name, next_does, no_room, work_line};

use crate::desktop::Desktop;
use crate::desktop::chrome::Confirm;
use crate::modals::new_machine::NewMachine;
use crate::settings::Section;
use crate::status::Status;
use agents::hosts::Link;
use agents::sandbox::{Login, Picked, Reply, Sandbox, State as Stage};
use gpui_kit::component::input::{InputEvent, InputState};
use gpui_kit::*;
use serde_json::Value;
use state::Then;
use std::collections::HashMap;
use std::path::PathBuf;

const TREE: &str = "sandbox:";

/// The sidebar row a session stands at while it isn't listed.
pub(crate) fn tree(request: &str) -> String {
    format!("{TREE}{request}")
}

pub(crate) fn is_tree(tree: &str) -> bool {
    tree.starts_with(TREE)
}

/// What that row is called: its branch, else what it was asked.
fn row_name(s: &Sandbox) -> String {
    s.branch.clone().unwrap_or_else(|| asked(s))
}

/// The first line of what the session was asked.
pub(crate) fn asked(s: &Sandbox) -> String {
    s.prompt.as_deref().and_then(|p| p.lines().find(|l| !l.trim().is_empty())).map_or_else(|| "New session".into(), |l| l.trim().to_string())
}

/// What a press on a sandbox's tray, chip or page asks for.
#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Act {
    Wake(String),
    /// Opens this page in the browser.
    Open(String),
    /// Goes to this agent's session.
    Show(String),
    /// Goes to the page of a session that has no agent yet.
    Page(String),
    Retry(String),
    SignIn(String),
    /// Asks before closing the session.
    Close(String),
    /// Leaves open a session that was to close once pushed.
    StayOpen(String),
    /// Forgets a session whose machine is gone.
    Dismiss(String),
    /// Starts New session on its branch.
    Again(String),
    Push(String),
}

const PUSH: &str = "Commit your work and push the branch, so nothing here is only on this machine.";

pub(crate) struct Sandboxes {
    /// What the open part of the setup is given.
    pub field: Entity<InputState>,
    pub state: State,
    /// The dialog that makes a machine by hand.
    pub new_machine: Entity<NewMachine>,
    /// The starting session's steps are unfolded.
    pub steps_open: bool,
    /// Where the GitHub account's picture is saved, with the address it came from.
    pub avatar: Option<(String, PathBuf)>,
}

impl Sandboxes {
    pub fn new(window: &mut Window, cx: &mut Context<Desktop>) -> (Self, Vec<Subscription>) {
        let field = cx.new(|cx| InputState::new(window, cx));
        let new_machine = cx.new(NewMachine::new);
        let made = cx.subscribe_in(&new_machine, window, Desktop::on_new_machine_event);
        let typed = cx.subscribe_in(&field, window, |this, _, ev: &InputEvent, _, cx| match ev {
            InputEvent::PressEnter { .. } => this.save_sandbox_part(cx),
            InputEvent::Change => {
                this.fleet.sandboxes.state.error = None;
                cx.notify();
            }
            _ => {}
        });
        (Self { field, state: State::default(), new_machine, steps_open: false, avatar: None }, vec![made, typed])
    }

    fn clear_field(&self, window: &mut Window, cx: &mut Context<Desktop>) {
        self.field.update(cx, |f, cx| f.set_value("", window, cx));
    }
}

impl Desktop {
    pub(crate) fn sandbox_status(&mut self) {
        if self.agents.sandboxes_offered() {
            let message = self.outbox.local.sandbox_status();
            self.fleet.sandboxes.state.ask(message, Ask::Status);
        }
    }

    /// Sends what was pasted into the open part of the setup.
    fn save_sandbox_part(&mut self, cx: &mut Context<Self>) {
        let sandboxes = &mut self.fleet.sandboxes;
        let pasted = sandboxes.field.read(cx).value().trim().to_string();
        let (state, out) = (&mut sandboxes.state, &self.outbox.local);
        if pasted.is_empty() || state.busy() {
            return;
        }
        match state.form {
            Some(Part::Key) => state.ask(out.sandbox_connect(&pasted), Ask::Connect),
            Some(Part::Github) => state.ask(out.sandbox_github(&pasted), Ask::Github),
            Some(Part::Claude) if state.wants_code() => state.claude_code(out.sandbox_claude_code(&pasted)),
            _ => {}
        }
        cx.notify();
    }

    fn open_sandbox_part(&mut self, part: Part, window: &mut Window, cx: &mut Context<Self>) {
        let sandboxes = &mut self.fleet.sandboxes;
        if sandboxes.state.shut() {
            self.outbox.local.sandbox_claude_cancel();
        }
        sandboxes.state.open(part);
        if part == Part::Claude {
            sandboxes.state.claude_asked(self.outbox.local.sandbox_claude());
        }
        let hint = match part {
            Part::Key => i18n::t("Instabox API key"),
            Part::Claude => i18n::t("Code from Claude"),
            Part::Github => "github_pat_\u{2026}",
        };
        sandboxes.field.update(cx, |f, cx| {
            f.set_value("", window, cx);
            f.set_placeholder(hint, window, cx);
            f.set_masked(part != Part::Claude, window, cx);
            f.focus(window, cx);
        });
    }

    pub(crate) fn on_sandbox_settings(&mut self, act: &crate::settings::SandboxAct, window: &mut Window, cx: &mut Context<Self>) {
        use crate::settings::SandboxAct;
        let (sandboxes, out) = (&mut self.fleet.sandboxes, &self.outbox.local);
        match act {
            SandboxAct::Open(part) => self.open_sandbox_part(*part, window, cx),
            SandboxAct::Save => self.save_sandbox_part(cx),
            SandboxAct::Cancel => {
                if sandboxes.state.shut() {
                    out.sandbox_claude_cancel();
                }
                sandboxes.clear_field(window, cx);
            }
            SandboxAct::Forget(part) => {
                let message = match part {
                    Part::Key => out.sandbox_disconnect(),
                    Part::Claude => out.sandbox_sign_out(Login::Claude),
                    Part::Github => out.sandbox_sign_out(Login::Github),
                };
                sandboxes.state.just_ready = false;
                sandboxes.state.ask(message, Ask::Forget(*part));
            }
            SandboxAct::Size { vcpus, mem_mib } => {
                let message = out.sandbox_size(*vcpus, *mem_mib);
                sandboxes.state.ask(message, Ask::Size);
            }
            SandboxAct::NewMachine => return self.open_new_machine(window, cx),
            SandboxAct::DeleteMachine(id) => {
                out.sandbox_machine_check(id);
                self.ask(Confirm::DeleteMachine(id.clone()), cx);
            }
            SandboxAct::Use => {
                self.close_settings(cx);
                self.new_session(None, true, window, cx);
                self.new_form.update(cx, |f, cx| f.in_sandbox(None, cx));
                self.focus_prompt(window, cx);
            }
        }
        cx.notify();
    }

    /// Saves the picture of the GitHub account machines are signed in to, for Settings to show.
    fn fetch_sandbox_avatar(&mut self, cx: &mut Context<Self>) {
        let github = self.fleet.sandboxes.state.account.as_ref().and_then(|a| a.github.as_ref());
        let Some((url, login)) = github.and_then(|g| Some((g.avatar.clone()?, g.login.clone()))) else { return };
        if self.fleet.sandboxes.avatar.as_ref().is_some_and(|(from, _)| *from == url) {
            return;
        }
        let dir = self.store.home().join("avatars");
        let path = dir.join(format!("{login}.png"));
        let task = cx.background_executor().spawn(async move {
            let got = std::fs::create_dir_all(&dir).is_ok() && git::github::fetch_avatar(&url, &path);
            got.then_some((url, path))
        });
        cx.spawn(async move |this, cx| {
            let Some(saved) = task.await else { return };
            this.update(cx, |d, cx| {
                d.fleet.sandboxes.avatar = Some(saved);
                cx.notify();
            })
            .ok();
        })
        .detach();
    }

    pub(crate) fn on_sandbox(&mut self, reply: Reply, window: &mut Window, cx: &mut Context<Self>) {
        let account = matches!(reply, Reply::Account { .. });
        let before = self.fleet.sandboxes.state.list.clone();
        match self.fleet.sandboxes.state.apply(reply) {
            Then::Saved => self.fleet.sandboxes.clear_field(window, cx),
            Then::Open(url) => self.open_link(&url, cx),
            Then::Fail(message) => self.fail(message, cx),
            Then::Retry(requests) => requests.iter().for_each(|r| self.retry_sandbox(r)),
            Then::Kept(request) => self.tell_kept(&request, cx),
            Then::KeptMachine(id) => self.tell_machine_kept(&id, cx),
            Then::Close(request) => self.delete_sandbox(&request),
            Then::Made(machine) => self.machine_made(machine, window, cx),
            Then::NotMade(why) => self.machine_not_made(why, cx),
            Then::Nothing => {}
        }
        for pane in self.fleet.sandboxes.state.closed_panes() {
            self.close_pane(&pane, cx);
        }
        for (project, tree) in self.fleet.sandboxes.state.closed_since(&before, &self.agents.list) {
            if self.worktree.as_deref() == Some(&*tree) {
                self.select_tree(project, None, cx);
            }
            self.forget_tree(&tree, cx);
        }
        if account {
            self.fetch_sandbox_avatar(cx);
        }
        if self.worktree.as_deref().and_then(|t| t.strip_prefix(TREE)).is_some_and(|r| self.fleet.sandboxes.state.get(r).is_none()) {
            self.worktree = None;
        }
        cx.notify();
    }

    fn tell_kept(&mut self, request: &str, cx: &mut Context<Self>) {
        let Some(s) = self.fleet.sandboxes.state.get(request).filter(|_| self.store.notifications.banners && !self.capturing) else { return };
        let work = s.work.and_then(work_line).unwrap_or_else(|| "Work".into());
        cx.show_system_notification(SystemNotification {
            tag: format!("{TREE}{request}").into(),
            title: format!("{} \u{b7} {}", self.repo_name(&s.project), row_name(s)).into(),
            body: i18n::tf("{} not pushed after 12 hours idle", &[&work]).into(),
            actions: Vec::new(),
        });
    }

    fn tell_machine_kept(&mut self, id: &str, cx: &mut Context<Self>) {
        let Some(m) = self.fleet.sandboxes.state.machines.get(id).filter(|_| self.store.notifications.banners && !self.capturing) else { return };
        cx.show_system_notification(SystemNotification {
            tag: format!("{TREE}{id}").into(),
            title: format!("Instabox \u{b7} {}", m.name).into(),
            body: kept_line(m).into(),
            actions: Vec::new(),
        });
    }

    /// Starts `spec` on `on`, else on the machine pocketd named for it, and shows its progress.
    pub(crate) fn start_sandbox(&mut self, spec: Value, on: Option<Picked>, cx: &mut Context<Self>) {
        let sandbox = self.fleet.sandboxes.state.starting(agents::request_id(), &spec, on.as_ref());
        let (project, tree) = (sandbox.project.clone(), tree(&sandbox.request));
        self.track_session(crate::privacy::agent_of(&spec), cx);
        self.send_sandbox(sandbox, spec, on);
        self.select_tree(project, Some(tree), cx);
    }

    fn send_sandbox(&mut self, sandbox: Sandbox, spec: Value, on: Option<Picked>) {
        let archives = hosts::dist_dir().map(|d| d.display().to_string());
        let message = self.outbox.local.sandbox_start(&sandbox.request, spec.clone(), on.as_ref().map(|m| &*m.id), archives.as_deref());
        self.fleet.sandboxes.state.started(sandbox, message, spec, on);
    }

    pub(crate) fn retry_sandbox(&mut self, request: &str) {
        let state = &self.fleet.sandboxes.state;
        match (state.get(request).cloned(), state.refused(request)) {
            (Some(s), Some((spec, on))) => {
                let (spec, on) = (spec.clone(), on.cloned());
                self.send_sandbox(Sandbox { state: Stage::Starting, reason: None, ..s }, spec, on)
            }
            _ => _ = self.outbox.local.sandbox_retry(request),
        }
    }

    pub(crate) fn on_sandbox_act(&mut self, act: &Act, window: &mut Window, cx: &mut Context<Self>) {
        match act {
            Act::Wake(host) => self.wake_host(host),
            Act::Open(url) => self.open_link(url, cx),
            Act::Show(agent) => self.focus_agent(agent, window, cx),
            Act::Page(request) => {
                let Some(project) = self.fleet.sandboxes.state.get(request).map(|s| s.project.clone()) else { return };
                self.select_tree(project, Some(tree(request)), cx);
            }
            Act::Retry(request) => self.retry_sandbox(request),
            Act::SignIn(request) => {
                let Some((host, provider)) = self.fleet.sandboxes.state.get(request).and_then(|s| Some((s.host.clone()?, s.provider.clone()))) else { return };
                let message = self.outbox.local.host_agent_login(&host, &provider);
                self.fleet.sandboxes.state.signing_in(host, message);
            }
            Act::Close(request) => self.ask_close_sandbox(request, cx),
            Act::StayOpen(request) => self.fleet.sandboxes.state.stay_open(request),
            Act::Dismiss(request) => self.delete_sandbox(request),
            Act::Again(request) => self.start_again(request, window, cx),
            Act::Push(agent) => self.ask_to_push(agent, cx),
        }
        cx.notify();
    }

    fn ask_to_push(&mut self, agent: &str, cx: &mut Context<Self>) {
        self.wake_for(agent);
        self.chat_command(agent, chat::Command::Send(PUSH.into()), cx);
    }

    /// Has the agent push its work, then closes the session once nothing is left that isn't on GitHub.
    pub(crate) fn push_then_close(&mut self, request: &str, cx: &mut Context<Self>) {
        let Some(agent) = self.fleet.sandboxes.state.get(request).and_then(|s| s.agent.clone()) else { return };
        self.fleet.sandboxes.state.push_asked(request.to_string());
        self.ask_to_push(&agent, cx);
        cx.notify();
    }

    /// Looks at what is still on no remote for each session whose agent just ended the turn it was asked to push in.
    pub(crate) fn follow_pushes(&mut self) {
        for request in self.fleet.sandboxes.state.pushing() {
            let state = &mut self.fleet.sandboxes.state;
            let agent = state.get(&request).and_then(|s| s.agent.as_deref()).and_then(|a| self.agents.get(a));
            let working = agent.and_then(Status::of).is_some_and(|s| matches!(s, Status::Working | Status::NeedsYou));
            if state.push_turn(&request, working) {
                let message = self.outbox.local.sandbox_check(&request);
                state.push_checked(request, message);
            }
        }
    }

    /// Asks before closing, and has pocketd look at what the session holds that is on no remote meanwhile.
    pub(crate) fn ask_close_sandbox(&mut self, request: &str, cx: &mut Context<Self>) {
        if self.fleet.sandboxes.state.get(request).is_some_and(|s| s.state == Stage::Started) {
            self.outbox.local.sandbox_check(request);
            self.fleet.sandboxes.state.looking(request);
        }
        self.ask(Confirm::CloseSandbox(request.to_string()), cx);
        cx.notify();
    }

    pub(crate) fn delete_sandbox(&mut self, request: &str) {
        if self.fleet.sandboxes.state.drop_refused(request) {
            self.worktree.take_if(|t| *t == tree(request));
            return;
        }
        let message = self.outbox.local.sandbox_delete(request);
        let agent = self.fleet.sandboxes.state.get(request).and_then(|s| self.agents.get(s.agent.as_deref()?));
        let pane = agent.map(|a| a.terminal_id.clone());
        self.fleet.sandboxes.state.deleting(request.to_string(), message, pane);
    }

    fn start_again(&mut self, request: &str, window: &mut Window, cx: &mut Context<Self>) {
        let Some(s) = self.fleet.sandboxes.state.get(request).cloned() else { return };
        self.new_session(None, true, window, cx);
        self.pick_repo_in(s.project, true, window, cx);
        self.new_form.update(cx, |f, cx| f.in_sandbox_on(s.branch, cx));
    }

    pub(crate) fn show_sandbox_settings(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.open_settings(&crate::actions::OpenSettings, window, cx);
        self.show_section(Section::Sandboxes, cx);
    }

    /// The session on a shared machine that `agent` is, or works beside in the same folder.
    pub(crate) fn sandbox_of(&self, agent: &str) -> Option<&Sandbox> {
        let host = hosts::session::untag(agent).0?;
        let state = &self.fleet.sandboxes.state;
        state.of_agent(agent).or_else(|| state.working_in(host, hosts::split(&self.agents.get(agent)?.cwd).1))
    }

    pub(crate) fn is_sandbox(&self, host: &str) -> bool {
        self.fleet.hosts.list.iter().any(|h| h.id == host && h.sandbox.is_some())
    }

    pub(crate) fn wake_host(&mut self, id: &str) {
        self.outbox.local.host_wake(id);
    }

    /// Wakes `host` if it is a paused sandbox, as opening it or sending to it is using it.
    pub(crate) fn wake_if_asleep(&mut self, host: &str) {
        if self.fleet.hosts.links.get(host) == Some(&Link::Asleep) {
            self.wake_host(host);
        }
    }

    pub(crate) fn wake_for(&mut self, agent: &str) {
        if let Some(host) = hosts::session::untag(agent).0 {
            self.wake_if_asleep(host);
        }
    }

    /// The line a session's card says of the machine it shares, with a moon while that is paused.
    pub(crate) fn sandbox_notice(&self, agent: &str) -> Option<ui::Notice> {
        let host = hosts::session::untag(agent).0.filter(|h| self.is_sandbox(h))?;
        let name = self.host_name(host);
        let asleep = self.fleet.hosts.links.get(host) == Some(&Link::Asleep);
        let (icon, text) = if asleep { ("moon", i18n::tf("{} is paused", &[&name])) } else { ("cloud", name) };
        Some(ui::Notice { icon: Some(icon), text: text.into(), warn: false })
    }

    /// Whether the session of `s` is on screen's lists, so its own row stands for it.
    fn sandbox_listed(&self, s: &Sandbox, cx: &App) -> bool {
        let terminal = s.agent.as_deref().and_then(|a| self.agents.get(a)).map(|a| &a.terminal_id);
        s.state == Stage::Started && terminal.is_some_and(|t| self.terminals.read(cx).sessions.get(t).is_some())
    }

    /// Whether the sidebar has the worktree its session runs in. Until then the session stands in the main checkout, and
    /// would leave that empty once the worktree is listed.
    fn sandbox_placed(&self, s: &Sandbox, cx: &App) -> bool {
        let cwd = s.agent.as_deref().and_then(|a| self.cwd_of(a, cx));
        self.sandbox_listed(s, cx) && cwd.and_then(|c| self.worktree_of(&c)).is_some_and(|w| !w.main)
    }

    /// Each project on a shared machine with the one here it is a copy of.
    pub(crate) fn sandbox_copies(&self) -> Vec<(String, String)> {
        let of = |key: &String| {
            let (host, path) = hosts::split(key);
            Some((key.clone(), self.fleet.sandboxes.state.copied_from(host?, path)?.to_string()))
        };
        self.store.projects.iter().filter_map(of).collect()
    }

    /// The rows of `project`'s sessions there that aren't listed: starting, failed or deleted ones.
    pub(crate) fn sandbox_trees(&self, project: &str, cx: &App) -> Vec<git::Worktree> {
        let rows = self.fleet.sandboxes.state.list.iter().filter(|s| s.project == project && !self.sandbox_listed(s, cx));
        rows.map(|s| git::Worktree { path: tree(&s.request), branch: row_name(s), main: false, made: true, created: None }).collect()
    }

    pub(crate) fn sandbox_at(&self, tree: &str) -> Option<&Sandbox> {
        self.fleet.sandboxes.state.get(tree.strip_prefix(TREE)?)
    }

    /// The session whose worktree or whose start `tree` is.
    pub(crate) fn sandbox_on(&self, tree: &str) -> Option<&Sandbox> {
        let (host, path) = hosts::split(tree);
        self.sandbox_at(tree).or_else(|| self.fleet.sandboxes.state.working_in(host?, path))
    }

    /// `terminals`' setups and the creates and sandboxes under way, each by the worktree whose row shows it.
    pub(crate) fn setups_shown(&self, cx: &App) -> HashMap<String, String> {
        let starting = self.fleet.sandboxes.state.list.iter().filter(|s| s.state == Stage::Starting).map(|s| (s.request.clone(), tree(&s.request)));
        self.creates.read(cx).setups(&self.terminals.read(cx).setups).into_iter().chain(starting).collect()
    }
}

#[cfg(test)]
mod tests {
    use super::row_name;
    use agents::sandbox::Sandbox;

    #[test]
    fn a_row_is_named_by_its_branch_else_by_what_was_asked() {
        let asked = Sandbox { prompt: Some("\n  Fix the login\nplease".into()), ..Sandbox::default() };
        assert_eq!(row_name(&asked), "Fix the login");
        assert_eq!(row_name(&Sandbox { branch: Some("fix".into()), ..asked }), "fix");
        assert_eq!(row_name(&Sandbox::default()), "New session");
    }
}
