mod card;

use crate::desktop::Desktop;
use crate::modals::form::home;
use ::agents::providers::{self, ProviderInfo};
use ::agents::updates::{self, Version};
use gpui_kit::*;
use std::collections::BTreeSet;

const FIRST: [&str; 2] = ["claude", "codex"];

#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Job {
    Running,
    /// pocketd is reading its login shell again to find what the install put there.
    Finding(String),
    Done,
    Failed(String),
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum Row {
    Missing,
    Busy,
    Ready,
    Failed,
}

#[derive(Clone, Debug, PartialEq)]
pub(crate) struct Behind {
    pub id: &'static str,
    pub have: Version,
    pub latest: Version,
    pub command: String,
}

impl Behind {
    fn skip_key(&self) -> String {
        format!("{}@{}", self.id, dotted(self.latest))
    }
}

fn dotted((a, b, c): Version) -> String {
    format!("{a}.{b}.{c}")
}

pub enum AgentCliEvent {
    Find,
    Skip(Vec<String>),
}

#[derive(Default)]
pub struct AgentCli {
    providers_received: bool,
    installed: Vec<&'static str>,
    has_session: bool,
    pub(crate) installs: Vec<(&'static str, Job)>,
    set_closed: bool,
    more: bool,
    checked: bool,
    pub(crate) behind: Vec<Behind>,
    pub(crate) updates: Vec<(&'static str, Job)>,
    updates_closed: bool,
    pub(crate) open: bool,
    skipped: BTreeSet<String>,
}

fn job<'a>(jobs: &'a [(&'static str, Job)], id: &str) -> Option<&'a Job> {
    jobs.iter().find(|(i, _)| *i == id).map(|(_, j)| j)
}

pub(crate) fn set(jobs: &mut Vec<(&'static str, Job)>, id: &'static str, to: Job) {
    match jobs.iter_mut().find(|(i, _)| *i == id) {
        Some((_, j)) => *j = to,
        None => jobs.push((id, to)),
    }
}

fn failed(command: &str, output: &str) -> Job {
    Job::Failed(format!("$ {command}\n{output}"))
}

impl AgentCli {
    pub fn new(skipped: BTreeSet<String>) -> Self {
        Self { skipped, ..Default::default() }
    }

    /// Takes pocketd's reply on what is installed, settling the installs waiting on it; true for its first reply.
    fn found(&mut self, providers: &[ProviderInfo]) -> bool {
        if providers.is_empty() {
            return false;
        }
        self.installed = providers::IDS.into_iter().filter(|id| providers.iter().any(|p| p.id == *id && p.available)).collect();
        for (id, j) in self.installs.iter_mut() {
            let id: &'static str = id;
            if let Job::Finding(output) = j {
                let command = providers::known(id).install.command;
                *j = if self.installed.contains(&id) {
                    Job::Done
                } else {
                    failed(command, &format!("{output}\nInstalled, but pocketd doesn't find {} on its PATH.", providers::known(id).command))
                };
            }
        }
        let first = !self.providers_received;
        self.providers_received = true;
        first
    }

    fn shows_install(&self) -> bool {
        self.providers_received && !self.has_session && !self.set_closed && (self.installed.is_empty() || !self.installs.is_empty())
    }

    fn set_up(&self) -> bool {
        self.installs.iter().any(|(id, _)| self.installed.contains(id))
    }

    fn offered(&self) -> Vec<&'static str> {
        let others = providers::ALL.iter().filter(|b| !FIRST.contains(&b.id) && !b.install.command.is_empty()).map(|b| b.id);
        FIRST.into_iter().chain(others.filter(|_| self.more)).collect()
    }

    fn install_row(&self, id: &str) -> Row {
        match job(&self.installs, id) {
            Some(Job::Running | Job::Finding(_)) => Row::Busy,
            Some(Job::Failed(_)) => Row::Failed,
            _ if self.installed.contains(&id) => Row::Ready,
            _ => Row::Missing,
        }
    }

    fn listed(&self) -> Vec<&Behind> {
        self.behind.iter().filter(|b| !self.skipped.contains(&b.skip_key())).collect()
    }

    fn shows_updates(&self) -> bool {
        !self.shows_install() && !self.updates_closed && !self.listed().is_empty()
    }

    fn update_row(&self, id: &str) -> Row {
        match job(&self.updates, id) {
            Some(Job::Running | Job::Finding(_)) => Row::Busy,
            Some(Job::Failed(_)) => Row::Failed,
            Some(Job::Done) => Row::Ready,
            None => Row::Missing,
        }
    }

    fn update_summary(&self) -> String {
        let listed = self.listed();
        let rows: Vec<Row> = listed.iter().map(|b| self.update_row(b.id)).collect();
        let count = |r: Row| rows.iter().filter(|x| **x == r).count();
        let started = rows.len() - count(Row::Missing);
        match (count(Row::Busy), count(Row::Failed)) {
            (0, 0) if started == rows.len() => "All updated".into(),
            (0, 0) if rows.len() == 1 => "1 update available".into(),
            (0, 0) => format!("{} updates available", rows.len()),
            (busy, _) if busy > 0 => format!("Updating {} of {}\u{2026}", started - busy + 1, rows.len()),
            (_, failed) => format!("{failed} failed"),
        }
    }

    fn error(&self, id: &str) -> Option<String> {
        match job(&self.installs, id).into_iter().chain(job(&self.updates, id)).last() {
            Some(Job::Failed(e)) => Some(e.clone()),
            _ => None,
        }
    }

    fn skip(&mut self) -> Vec<String> {
        let keys: Vec<String> = self.listed().iter().filter(|b| self.update_row(b.id) == Row::Missing).map(|b| b.skip_key()).collect();
        self.skipped.extend(keys.iter().cloned());
        self.open = false;
        keys
    }

    fn close_set(&mut self) {
        self.set_closed = true;
    }

    fn close_updates(&mut self) {
        self.updates_closed = true;
        self.open = false;
    }

    fn install(&mut self, id: &'static str, cx: &mut Context<Self>) {
        if !matches!(self.install_row(id), Row::Missing | Row::Failed) {
            return;
        }
        let command = providers::known(id).install.command;
        set(&mut self.installs, id, Job::Running);
        cx.notify();
        cx.spawn(async move |this, cx| {
            let ran = cx.background_executor().spawn(async move { run(&["/bin/bash", "-o", "pipefail", "-c", command]) }).await;
            this.update(cx, |a, cx| {
                set(&mut a.installs, id, ran.map_or_else(|e| failed(command, &e), Job::Finding));
                if matches!(job(&a.installs, id), Some(Job::Finding(_))) {
                    cx.emit(AgentCliEvent::Find);
                }
                cx.notify();
            })
        })
        .detach();
    }

    fn update(&mut self, id: &'static str, cx: &mut Context<Self>) {
        let Some(command) = self.behind.iter().find(|b| b.id == id).map(|b| b.command.clone()) else { return };
        if matches!(self.update_row(id), Row::Busy | Row::Ready) {
            return;
        }
        set(&mut self.updates, id, Job::Running);
        cx.notify();
        cx.spawn(async move |this, cx| {
            let script = command.clone();
            let ran = cx.background_executor().spawn(async move { run(&["/bin/bash", "-o", "pipefail", "-c", &script]) }).await;
            this.update(cx, |a, cx| {
                set(&mut a.updates, id, ran.map_or_else(|e| failed(&command, &e), |_| Job::Done));
                cx.notify();
            })
        })
        .detach();
    }

    fn update_all(&mut self, cx: &mut Context<Self>) {
        let ids: Vec<&'static str> = self.listed().iter().map(|b| b.id).collect();
        for id in ids {
            self.update(id, cx);
        }
    }

    fn skip_versions(&mut self, cx: &mut Context<Self>) {
        let keys = self.skip();
        cx.emit(AgentCliEvent::Skip(keys));
        cx.notify();
    }

    fn check(&mut self, command: impl Fn(&str) -> String, cx: &mut Context<Self>) {
        if self.checked {
            return;
        }
        self.checked = true;
        let ids: Vec<(&'static str, String)> =
            self.installed.iter().copied().filter(|id| updates::latest_url(id).is_some()).map(|id| (id, command(id))).collect();
        cx.spawn(async move |this, cx| {
            let behind =
                cx.background_executor().spawn(async move { ids.into_iter().filter_map(|(id, program)| behind(id, &program)).collect::<Vec<_>>() }).await;
            this.update(cx, |a, cx| {
                a.behind = behind;
                cx.notify();
            })
        })
        .detach();
    }
}

/// `argv` under the login shell, on the `PATH` pocketd finds agents on, as an installer may add its folder only in `.zshrc`.
fn run(argv: &[&str]) -> Result<String, String> {
    let path = daemon::pocketd_login_path().map(|p| ("PATH".to_string(), p)).into_iter().collect();
    daemon::run_login_env(argv, &home(), "", path)
}

/// `program` is what Settings runs `id` with, so the check reads the install sessions use.
fn behind(id: &'static str, program: &str) -> Option<Behind> {
    let have = updates::version(&run(&[program, "--version"]).ok()?)?;
    let latest = updates::latest(&run(&["curl", "-fsSL", "--max-time", "15", &updates::latest_url(id)?]).ok()?)?;
    let path = run(&["/bin/sh", "-c", "realpath \"$(command -v \"$0\")\"", program]).ok()?;
    let command = updates::update_command(id, &path)?;
    (latest > have).then_some(Behind { id, have, latest, command })
}

impl EventEmitter<AgentCliEvent> for AgentCli {}

impl Desktop {
    pub(crate) fn on_agent_cli_event(&mut self, _: &Entity<AgentCli>, ev: &AgentCliEvent, _: &mut Window, cx: &mut Context<Self>) {
        match ev {
            AgentCliEvent::Find => self.outbox.local.providers_fresh(),
            AgentCliEvent::Skip(keys) => {
                self.store.agent_skips.extend(keys.iter().cloned());
                self.save_soon(cx);
            }
        }
        cx.notify();
    }

    /// Hands the card whether a session exists and, on pocketd's `providers` reply, what it found.
    pub(crate) fn sync_agent_cli(&mut self, providers: bool, cx: &mut Context<Self>) {
        // Every install and update command is a POSIX shell pipeline.
        if cfg!(windows) {
            return;
        }
        let has_session = !self.agents.list.is_empty();
        let (found, capturing, prefs) = (self.agents.providers.clone(), self.capturing, self.store.agents.clone());
        self.sidebar.read(cx).agent_cli.clone().update(cx, |a, cx| {
            a.has_session = has_session;
            if providers && a.found(&found) && !capturing {
                a.check(|id| prefs.command(id), cx);
            }
            cx.notify();
        });
    }
}

#[cfg(test)]
mod tests {
    use super::{AgentCli, Behind, Job, Row, set};
    use ::agents::providers::ProviderInfo;

    fn found(ids: &[&str]) -> Vec<ProviderInfo> {
        ["claude", "codex", "pi"].map(|id| ProviderInfo { id: id.into(), available: ids.contains(&id), ..Default::default() }).to_vec()
    }

    fn sync(a: &mut AgentCli, providers: &[ProviderInfo], has_session: bool) -> bool {
        a.has_session = has_session;
        a.found(providers)
    }

    fn behind(id: &'static str) -> Behind {
        Behind { id, have: (1, 0, 0), latest: (1, 1, 0), command: format!("{id} update") }
    }

    #[test]
    fn the_install_card_waits_for_pocketd_and_shows_only_when_no_agent_is_installed() {
        let mut a = AgentCli::default();
        assert!(!sync(&mut a, &[], false));
        assert!(!a.shows_install(), "pocketd hasn't said yet");
        assert!(sync(&mut a, &found(&[]), false));
        assert!(a.shows_install());
        assert!(!sync(&mut a, &found(&["pi"]), false), "the check starts once");
        assert!(!a.shows_install());
    }

    #[test]
    fn an_install_is_ready_once_pocketd_finds_the_agent_and_failed_if_it_does_not() {
        let mut a = AgentCli::default();
        sync(&mut a, &found(&[]), false);
        set(&mut a.installs, "claude", Job::Finding("ok".into()));
        set(&mut a.installs, "codex", Job::Finding("ok".into()));
        assert_eq!(a.install_row("claude"), Row::Busy);
        sync(&mut a, &found(&["claude"]), false);
        assert_eq!((a.install_row("claude"), a.install_row("codex")), (Row::Ready, Row::Failed));
        assert!(a.error("codex").unwrap().starts_with("$ curl -fsSL https://chatgpt.com/codex/install.sh | sh\nok\n"));
        assert!(a.shows_install() && a.set_up(), "it stays to say the Mac is set");
    }

    #[test]
    fn the_install_card_goes_once_closed_or_once_a_session_starts() {
        let mut a = AgentCli::default();
        sync(&mut a, &found(&[]), false);
        set(&mut a.installs, "claude", Job::Done);
        sync(&mut a, &found(&["claude"]), true);
        assert!(!a.shows_install());
        sync(&mut a, &found(&["claude"]), false);
        a.close_set();
        assert!(!a.shows_install());
    }

    #[test]
    fn other_agents_fold_under_the_first_two() {
        let mut a = AgentCli::default();
        assert_eq!(a.offered(), ["claude", "codex"]);
        a.more = true;
        assert!(a.offered().len() > 2 && a.offered().contains(&"hermes"));
    }

    #[test]
    fn the_updates_summary_counts_what_runs_what_failed_and_what_is_done() {
        let mut a = AgentCli::default();
        sync(&mut a, &found(&["claude", "codex"]), true);
        a.behind = vec![behind("claude"), behind("codex")];
        assert!(a.shows_updates());
        assert_eq!(a.update_summary(), "2 updates available");
        set(&mut a.updates, "claude", Job::Running);
        set(&mut a.updates, "codex", Job::Running);
        assert_eq!(a.update_summary(), "Updating 1 of 2\u{2026}");
        set(&mut a.updates, "claude", Job::Done);
        assert_eq!(a.update_summary(), "Updating 2 of 2\u{2026}");
        set(&mut a.updates, "codex", Job::Failed("$ codex update\nboom".into()));
        assert_eq!((a.update_summary(), a.update_row("codex")), ("1 failed".into(), Row::Failed));
        set(&mut a.updates, "codex", Job::Done);
        assert_eq!(a.update_summary(), "All updated");
    }

    #[test]
    fn skipped_versions_stay_hidden_until_a_newer_one_ships() {
        let mut a = AgentCli::default();
        sync(&mut a, &found(&["claude"]), true);
        a.behind = vec![behind("claude")];
        assert_eq!(a.skip(), ["claude@1.1.0"]);
        assert!(!a.shows_updates());
        let mut later = AgentCli::new(a.skipped.clone());
        sync(&mut later, &found(&["claude"]), true);
        later.behind = vec![Behind { latest: (1, 2, 0), ..behind("claude") }];
        assert!(later.shows_updates());
    }
}
