//! Handing a session off from the machine it runs on, this Mac or a host, to another: the code, and the conversation
//! where it can move.

mod cheer;
mod view;

use crate::desktop::Desktop;
use crate::desktop::chrome::{Confirm, Overlay};
use crate::removal::Removal;
use crate::spaces::Space;
use crate::util::basename;
use futures::StreamExt;
use futures::channel::mpsc;
use gpui_kit::component::input::TextareaState;
use gpui_kit::*;
use handoff::Step;
use handoff::checks::{Probe, Problem, Wanted};
use handoff::pack::Pack;
use handoff::place::Placed;
use handoff::prepare::Cloned;
use serde_json::json;
use std::collections::HashMap;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{Duration, Instant};
use store::LaunchPick;

/// How often, and how many times, a session moved in place is looked for before it is shown.
const FOCUS_EVERY: Duration = Duration::from_millis(200);
const FOCUS_TRIES: usize = 50;
/// How long the agent's turn may take to stop.
const STOP: Duration = Duration::from_secs(20);
/// How long the host's agent may take to show up, then to name its conversation.
const START: Duration = Duration::from_secs(60);
const POLL: Duration = Duration::from_millis(500);
/// How many polls a connected host's pocketd gets to answer before it reads as not ready.
const CONNECT_TRIES: usize = 20;
const FORK_HISTORY_CAP: &str = "fork.history.v1";
/// What a host's pocketd needs to take part in a handoff, from either end.
const HANDOFF_NEEDS: [&str; 2] = [hosts::remote::PORTABLE, "fs.append.v1"];

/// The session handed off, as it was when the sheet opened.
#[derive(Clone, Debug, Default)]
pub(crate) struct Source {
    pub agent: String,
    pub cwd: String,
    pub title: String,
    pub provider: String,
    pub agent_name: String,
    /// Its agent's own session id; `None` when Anywhere didn't start it.
    pub session: Option<String>,
    pub model: String,
    pub effort: String,
    pub working: bool,
    /// The project's folder name on its machine.
    pub repo: String,
    /// The project's checkout on its machine.
    pub project: String,
    pub branch: String,
    pub files: usize,
    pub added: usize,
    pub removed: usize,
    pub commits: usize,
    pub messages: usize,
    /// Why its conversation can't move; `None` when it can.
    pub why_not: Option<String>,
}

impl Source {
    pub fn conversation(&self) -> bool {
        self.why_not.is_none()
    }

    pub fn machine(&self) -> &str {
        machine_of(&self.cwd).0
    }

    /// Whether the host's session is checked for this one's messages. Only a pocketd with `caps` naming fork history
    /// shows it before the first prompt, and Codex forks in its TUI.
    pub fn awaits_history(&self, caps: &[String]) -> bool {
        caps.iter().any(|c| c == FORK_HISTORY_CAP) && self.provider == "claude" && self.messages > 0
    }
}

/// What a host row says of that host.
#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum Tag {
    Checking,
    Ready,
    NotReady,
    SummaryOnly,
}

/// `prepares`: the host is a Boat machine, whose Prepare step fixes what it can.
pub(crate) fn tag(probe: Option<&Probe>, conversation: bool, prepares: bool) -> Tag {
    match probe {
        None => Tag::Checking,
        Some(p) if !p.ready_for(prepares) => Tag::NotReady,
        Some(_) if conversation => Tag::Ready,
        Some(_) => Tag::SummaryOnly,
    }
}

/// The session whose conversation a pressed handoff waits for, and the host picked for it: its sheet opens once the
/// timeline's newest page is here.
#[derive(Default, Debug)]
pub(crate) struct Awaiting(Option<(String, Option<String>)>);

impl Awaiting {
    pub fn press(&mut self, id: &str, loaded: bool, host: Option<String>) -> bool {
        self.0 = (!loaded).then(|| (id.to_string(), host));
        loaded
    }

    /// The host picked for `id`'s handoff, once its page is the one waited for.
    pub fn arrived(&mut self, id: &str) -> Option<Option<String>> {
        self.0.take_if(|(waiting, _)| waiting == id).map(|(_, host)| host)
    }

    pub fn waiting(&self) -> bool {
        self.0.is_some()
    }

    pub fn cancel(&mut self) {
        self.0 = None;
    }
}

/// The pick sheet's main button.
#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum Primary {
    HandOff,
    CheckAgain,
    ReviewSummary,
    WriteSummary,
    /// The host is still being checked.
    Waiting,
}

/// `drafted`: the desktop had a conversation to draft the summary from.
pub(crate) fn primary(tag: Tag, drafted: bool) -> Primary {
    match tag {
        Tag::Checking => Primary::Waiting,
        Tag::NotReady => Primary::CheckAgain,
        Tag::Ready => Primary::HandOff,
        Tag::SummaryOnly if drafted => Primary::ReviewSummary,
        Tag::SummaryOnly => Primary::WriteSummary,
    }
}

/// Of a run's destination and, when its step runs there, its source, the first that `online` says isn't connected.
pub(crate) fn gone<'a>(destination: &'a str, source: Option<&'a str>, online: impl Fn(&str) -> bool) -> Option<&'a str> {
    std::iter::once(destination).chain(source).find(|m| !online(m))
}

/// Whether a host's pocketd with `caps` can take part in a handoff.
fn up_to_date(caps: &[String]) -> bool {
    HANDOFF_NEEDS.iter().all(|need| caps.iter().any(|c| c == need))
}

/// A step's result.
#[derive(Debug)]
pub(crate) enum Landed {
    Stopped,
    Packed(Pack),
    Sent(String),
    Placed(Placed),
    Cloned(Cloned),
    /// A Prepare step that had something to do, and did it.
    Prepared,
    /// A Prepare step with nothing to do: its line leaves the card.
    Nothing,
    /// The agent isn't signed in on the machine; the step waits for the user.
    LoginNeeded,
    /// The conversation carried, by id.
    Carried(String),
    /// The host's agent, by id.
    Started(String),
    Checked,
}

/// Where the sign-in step is: it checks first, and asks the user only when the machine has no login.
#[derive(Clone, Debug, Default, PartialEq)]
pub(crate) enum Login {
    #[default]
    Checking,
    Needed,
    /// The user asked; the request's id.
    Asked(String),
}

/// A handoff underway, or stopped at a failed step.
#[derive(Debug)]
pub(crate) struct Run {
    pub steps: Vec<Step>,
    pub at: usize,
    pub failed: Option<String>,
    pub pack: Option<Pack>,
    pub bundle: Option<String>,
    pub placed: Option<Placed>,
    pub started: Option<String>,
    /// The conversation carried to the host, which the started agent forks.
    pub carried: Option<String>,
    /// Bytes of the conversation on the host, of its whole.
    pub sent: Option<(usize, usize)>,
    /// The project cloned or seeded on the machine by this run.
    pub project: Option<String>,
    /// The machine has the project but can't push to its origin.
    pub cant_push: bool,
    pub login: Login,
}

impl Run {
    pub fn new(prepare: &[Step], in_worktree: &[Step], working: bool, conversation: bool) -> Self {
        Self {
            steps: handoff::steps(prepare, in_worktree, working, conversation),
            at: 0,
            failed: None,
            pack: None,
            bundle: None,
            placed: None,
            started: None,
            carried: None,
            sent: None,
            project: None,
            cant_push: false,
            login: Login::default(),
        }
    }

    pub fn step(&self) -> Option<Step> {
        self.steps.get(self.at).copied()
    }

    /// Takes a step's result; `false` when the run stays at the step, waiting on the user.
    pub fn land(&mut self, l: Landed) -> bool {
        match l {
            Landed::Packed(p) => self.pack = Some(p),
            Landed::Sent(b) => self.bundle = Some(b),
            Landed::Placed(p) => self.placed = Some(p),
            Landed::Started(id) => self.started = Some(id),
            Landed::Carried(id) => self.carried = Some(id),
            Landed::Cloned(c) => (self.project, self.cant_push) = (Some(c.path), !c.pushes),
            Landed::Nothing => {
                self.steps.remove(self.at);
                return true;
            }
            Landed::LoginNeeded => {
                self.login = Login::Needed;
                return false;
            }
            Landed::Stopped | Landed::Prepared | Landed::Checked => {}
        }
        self.at += 1;
        true
    }

    /// A retry starts again at the failed step; making the worktree uses up the bundle, so it is sent again first.
    pub fn retry(&mut self) {
        self.failed = None;
        self.sent = None;
        self.login = Login::Checking;
        if self.step() == Some(Step::Worktree) {
            self.at -= 1;
        }
    }

    /// Whether the run already stopped the agent's turn on the source.
    pub fn stopped_turn(&self) -> bool {
        self.steps.iter().position(|s| *s == Step::Stop).is_some_and(|stop| self.at > stop)
    }

    /// Whether the step it's at runs on the source, so the source going offline stops it.
    pub fn uses_source(&self) -> bool {
        matches!(self.step(), Some(Step::CloneProject | Step::CopyFiles | Step::Stop | Step::Pack | Step::Conversation))
    }

    /// Cancelling is offered until the host's agent starts.
    pub fn cancellable(&self) -> bool {
        self.failed.is_none() && !matches!(self.step(), Some(Step::Start | Step::Check) | None)
    }
}

#[derive(Debug, PartialEq)]
pub(crate) enum Stage {
    Pick,
    Summary,
    Moving,
    Done,
}

fn next_generation() -> u64 {
    static LAST: AtomicU64 = AtomicU64::new(0);
    LAST.fetch_add(1, Ordering::Relaxed) + 1
}

/// One handoff, from the sheet opening to its last step.
pub(crate) struct Handoff {
    pub source: Source,
    pub host: Option<String>,
    pub probes: HashMap<String, Probe>,
    pub stage: Stage,
    pub run: Option<Run>,
    /// Set anew by each check and step, so a result for an older one, of this handoff or another, is dropped.
    pub generation: u64,
    /// Each click on the mascot cheers again.
    pub cheers: usize,
    /// What each probed host's pocketd can do.
    pub caps: HashMap<String, Vec<String>>,
}

impl Handoff {
    pub fn new(source: Source, host: Option<String>) -> Self {
        Self { source, host, probes: HashMap::new(), stage: Stage::Pick, run: None, generation: 0, cheers: 0, caps: HashMap::new() }
    }

    pub fn probe(&self) -> Option<&Probe> {
        self.probes.get(self.host.as_deref()?)
    }

    /// Whether the run stopped while handing off from or to `host`, so it goes on once that host is back.
    pub fn stopped_on(&self, host: &str) -> bool {
        let Some(run) = self.run.as_ref().filter(|r| r.failed.is_some()) else { return false };
        self.host.as_deref() == Some(host) || (self.source.machine() == host && run.uses_source())
    }

    /// Whether a check found `host` needs an update, so it is checked again once it is back.
    pub fn awaits_update(&self, host: &str) -> bool {
        self.stage == Stage::Pick && self.probes.values().any(|p| p.problems.iter().any(|q| matches!(q, Problem::Outdated { id, .. } if id == host)))
    }

    /// Picks the first host in `online` unless the picked one still is.
    pub fn keep_host(&mut self, online: &[String]) {
        if !self.host.as_ref().is_some_and(|h| online.contains(h)) {
            self.host = online.first().cloned();
        }
    }
}

/// The menu row that opens the sheet, or brings back the handoff `underway`.
pub(crate) fn menu_label(underway: bool) -> &'static str {
    if underway { "Show move" } else { "Move to a host…" }
}

/// How a session reads while it's handed off, and after.
#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Mark {
    /// Underway to a machine, by id.
    Moving(String),
    /// Stopped at a failed step; the session is still here.
    Stopped,
}

impl Mark {
    pub fn host(&self) -> Option<&str> {
        match self {
            Mark::Moving(h) => Some(h),
            Mark::Stopped => None,
        }
    }

    /// The line under its card's title, the host called `host`.
    pub fn notice(&self, host: &str) -> ui::Notice {
        let (icon, text, warn) = match self {
            Mark::Moving(_) => ("server", format!("Moving to {host}…"), false),
            Mark::Stopped => ("warning", "Move stopped · still here".into(), true),
        };
        ui::Notice { icon: Some(icon), text: text.into(), warn }
    }

    /// What its locked composer says. A stopped handoff keeps it locked, as a retry sends the code packed before.
    pub fn composer(&self) -> &'static str {
        match self {
            Mark::Stopped => "Prompts wait until you retry or close the move",
            _ => "Prompts wait until the move finishes",
        }
    }
}

/// How session `agent` reads, given the handoff open. Once the handoff is done it reads as before: its conversation
/// goes on here too, apart from the host's copy.
pub(crate) fn mark(open: Option<&Handoff>, agent: &str) -> Option<Mark> {
    let h = open.filter(|h| h.source.agent == agent && h.stage == Stage::Moving)?;
    Some(if h.run.as_ref()?.failed.is_some() { Mark::Stopped } else { Mark::Moving(h.host.clone()?) })
}

pub(crate) enum HandoffEvent {
    Close,
    AddHost,
    Check,
    Start,
    OpenShell(String),
    UpdateHost(String),
    Cancel,
    Retry,
    SignIn,
    OpenHandedOff,
}

pub(crate) struct HostRow {
    pub id: String,
    /// A Boat machine, which the handoff prepares itself.
    pub boat: bool,
    pub name: String,
    pub address: String,
    pub glyph: &'static str,
    pub colour: Option<u32>,
    pub online: bool,
}

pub(crate) struct HandoffState {
    pub open: Option<Handoff>,
    pub awaiting: Awaiting,
    pub summary: Entity<TextareaState>,
    hosts: Vec<HostRow>,
    names: HashMap<String, String>,
    capturing: bool,
    _subs: Vec<Subscription>,
}

impl EventEmitter<HandoffEvent> for HandoffState {}

impl HandoffState {
    pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let summary = cx.new(|cx| TextareaState::new(window, cx).placeholder("What were you doing, what's done, what's next?").auto_grow(7, 14));
        let subs = vec![cx.observe(&summary, |_, _, cx| cx.notify())];
        Self { open: None, awaiting: Awaiting::default(), summary, hosts: Vec::new(), names: HashMap::new(), capturing: false, _subs: subs }
    }

    pub fn show(&mut self, hosts: Vec<HostRow>, names: HashMap<String, String>, capturing: bool) {
        (self.hosts, self.names, self.capturing) = (hosts, names, capturing);
    }

    /// Whether a handoff of agent `id` is underway.
    pub fn moving(&self, id: &str) -> bool {
        self.open.as_ref().is_some_and(|h| h.source.agent == id && h.stage == Stage::Moving)
    }

    fn name(&self, id: &str) -> String {
        self.hosts.iter().find(|h| h.id == id).map(|h| h.name.clone()).or_else(|| self.names.get(id).cloned()).unwrap_or_else(|| id.to_string())
    }

    fn online(&self, id: &str) -> bool {
        self.hosts.iter().any(|h| h.id == id && h.online)
    }

    /// Machine `id`'s name mid-sentence, where this Mac's reads in lower case.
    fn sentence_name(&self, id: &str) -> String {
        if id == THIS_MAC { channel::this_machine!(lower).into() } else { self.name(id) }
    }
}

pub(crate) fn free_to_close(name: &str, machine: &str) -> String {
    if machine == THIS_MAC { concat!("You can close ", channel::this_machine!(lower), ".").into() } else { format!("{name} can be shut down.") }
}

/// What `next_step` reads of the handoff before running its step, so the step runs with the sheet's `Entity` free.
struct Now {
    step: Option<Step>,
    generation: u64,
    source: Source,
    caps: Vec<String>,
    pack: Option<Pack>,
    bundle: Option<String>,
    placed: Option<Placed>,
    started: Option<String>,
    carried: Option<String>,
    project: Option<String>,
    /// Where the missing project goes on the host, and the origin the source had.
    missing: Option<(String, Option<String>)>,
    host: String,
}

/// The id a handoff gives this Mac among the hosts, as a source or a destination. A host's id is a slug, never this.
pub(crate) const THIS_MAC: &str = "@this-mac";

/// A key is a path on this Mac, or a host's path under `//<id>`.
pub(crate) fn machine_of(key: &str) -> (&str, &str) {
    match hosts::split(key) {
        (Some(id), path) => (id, path),
        (None, path) => (THIS_MAC, path),
    }
}

fn key_on(id: &str, path: &str) -> String {
    if id == THIS_MAC { path.to_string() } else { hosts::place(id, path) }
}

pub(crate) fn host_of(id: &str) -> Option<&str> {
    (id != THIS_MAC).then_some(id)
}

/// `None` while a host isn't connected.
fn machine(id: &str) -> Option<Arc<dyn handoff::Host>> {
    if id == THIS_MAC {
        return Some(Arc::new(handoff::Local {
            home: crate::modals::form::home(),
            shared: crate::modals::form::shared(),
            var: |name| std::env::var(name).ok(),
        }));
    }
    hosts::remote::connected(id).map(|c| c as Arc<dyn handoff::Host>)
}

/// The worktree a session in `cwd` leaves when it moves away, unless it is project `project`'s own checkout.
fn left_tree<'a>(cwd: &'a str, project: &str) -> Option<&'a str> {
    (cwd != project).then_some(cwd)
}

/// Whether a move from machine `from` to `to` leaves one session in place rather than a second beside the first.
fn in_place(from: &str, to: &str, is_boat: impl Fn(&str) -> bool) -> bool {
    is_boat(from) || is_boat(to)
}

/// This machine first, then the hosts in `online`; never `source`, the machine the session is on.
fn destinations(source: &str, online: Vec<String>) -> Vec<String> {
    std::iter::once(THIS_MAC.to_string()).chain(online).filter(|id| id != source).collect()
}

/// Whether the host's session shows the conversation: open under its id, and holding its messages when they're awaited.
fn shows_conversation(opened: bool, awaits: bool, items: usize) -> bool {
    opened && (!awaits || items > 0)
}

impl Desktop {
    /// Whether a session can be handed off: only from a desktop that may start sessions.
    pub(crate) fn can_hand_off(&self) -> bool {
        !self.agents.observe_only()
    }

    pub(crate) fn destinations(&self, source: &str) -> Vec<String> {
        let online = self.fleet.hosts.list.iter().filter(|h| self.fleet.hosts.links.online(&h.id)).map(|h| h.id.clone()).collect();
        destinations(source, online)
    }

    pub(crate) fn is_boat(&self, id: &str) -> bool {
        self.fleet.hosts.list.iter().any(|h| h.id == id && h.boat.is_some())
    }

    pub(crate) fn machine_label(&self, id: &str) -> String {
        self.space_name(&Space::on(host_of(id)))
    }

    pub(crate) fn handoff_view(&mut self, cx: &mut Context<Self>) -> Div {
        let row = |id: &str, address: String, online: bool| {
            let space = Space::on(host_of(id));
            HostRow {
                id: id.to_string(),
                boat: self.is_boat(id),
                name: self.machine_label(id),
                address,
                glyph: self.space_glyph(&space),
                colour: self.space_colour(&space),
                online,
            }
        };
        let mut hosts = vec![row(THIS_MAC, String::new(), true)];
        hosts.extend(self.fleet.hosts.list.iter().map(|h| row(&h.id, h.address(), self.fleet.hosts.links.online(&h.id))));
        let (names, capturing) = (self.store.sidebar.space_names.clone(), self.capturing);
        self.handoff.update(cx, |h, _| h.show(hosts, names, capturing));
        div().absolute().inset_0().child(self.handoff.clone())
    }

    pub(crate) fn on_handoff_event(&mut self, _: &Entity<HandoffState>, ev: &HandoffEvent, window: &mut Window, cx: &mut Context<Self>) {
        match ev {
            HandoffEvent::Close => self.close_overlay(window, cx),
            HandoffEvent::AddHost => {
                self.close_overlay(window, cx);
                self.show_hosts(window, cx);
            }
            HandoffEvent::Check => self.check_hosts(cx),
            HandoffEvent::Start => self.start_handoff(cx),
            HandoffEvent::OpenShell(id) => self.open_host_shell(id, window, cx),
            HandoffEvent::UpdateHost(id) => self.update_from_handoff(id, cx),
            HandoffEvent::Cancel => self.cancel_handoff(window, cx),
            HandoffEvent::Retry => self.retry_handoff(cx),
            HandoffEvent::SignIn => self.sign_in_on_host(cx),
            HandoffEvent::OpenHandedOff => self.open_handed_off(window, cx),
        }
    }

    /// Opens the sheet for agent `id`, on `host` when one was picked, or brings back the handoff of it underway.
    pub(crate) fn open_handoff(&mut self, id: &str, host: Option<String>, window: &mut Window, cx: &mut Context<Self>) {
        // One handoff runs at a time: a session's menu brings back the one underway rather than dropping it.
        if self.handoff.read(cx).open.as_ref().is_some_and(|h| h.run.is_some() && (h.source.agent == id || h.stage == Stage::Moving)) {
            return self.open(Overlay::Handoff, window, cx);
        }
        if self.agents.get(id).is_none() || !self.can_hand_off() {
            return;
        }
        let loaded = self.agents.loaded.contains(id);
        if !self.handoff.update(cx, |h, _| h.awaiting.press(id, loaded, host.clone())) {
            self.outbox.timeline(id);
            return self.open(Overlay::Handoff, window, cx);
        }
        self.open_handoff_sheet(id, host, window, cx);
    }

    pub(crate) fn handoff_paged(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
        if let Some(host) = self.handoff.update(cx, |h, _| h.awaiting.arrived(id)) {
            self.open_handoff_sheet(id, host, window, cx);
        }
    }

    fn open_handoff_sheet(&mut self, id: &str, host: Option<String>, window: &mut Window, cx: &mut Context<Self>) {
        let Some(s) = self.agents.get(id) else { return };
        let agent_name = self.agent_name(&s.provider);
        let repo = self.repos.get(&s.cwd);
        let projects = self.projects(cx);
        let (added, removed) = repo.map(|r| r.totals).unwrap_or_default();
        let timeline = self.agents.timelines.get(id).map(Vec::as_slice).unwrap_or_default();
        let source = Source {
            agent: s.id.clone(),
            cwd: s.cwd.clone(),
            title: s.title.clone(),
            provider: s.provider.clone(),
            why_not: handoff::why_not(&s.provider, &agent_name, s.provider_session_id.as_deref()),
            agent_name,
            session: s.provider_session_id.clone(),
            model: s.model.clone().unwrap_or_default(),
            effort: s.effort.clone().unwrap_or_default(),
            working: s.status == "working",
            repo: basename(self.agent_project(s, &s.cwd, &projects).map_or(&s.cwd, |p| p)),
            project: machine_of(self.agent_project(s, &s.cwd, &projects).map_or(&s.cwd, |p| p)).1.to_string(),
            branch: repo.map(|r| r.branch.clone()).unwrap_or_default(),
            files: repo.map_or(0, |r| r.files.len()),
            added,
            removed,
            commits: repo.map_or(0, |r| r.unpushed.unwrap_or(r.ahead)),
            messages: timeline.iter().filter(|i| i.kind == "user" || i.kind == "assistant").count(),
        };
        let known = handoff::summary::Known {
            title: &source.title,
            branch: &source.branch,
            files: source.files,
            asked: Some(s.recap.asked.as_str()).filter(|a| !a.is_empty()),
            replied: Some(s.recap.said.as_str()),
        };
        let draft = handoff::summary::draft(&known);
        self.handoff.update(cx, |h, cx| {
            h.summary.update(cx, |t, cx| t.set_value(draft, window, cx));
            h.open = Some(Handoff::new(source, host));
        });
        self.open(Overlay::Handoff, window, cx);
        self.check_hosts(cx);
    }

    /// Checks every machine the session can move to for what the handoff needs.
    pub(crate) fn check_hosts(&mut self, cx: &mut Context<Self>) {
        let projects = self.projects(cx);
        let Some(source) = self.handoff.read(cx).open.as_ref().map(|h| h.source.clone()) else { return };
        let online = self.destinations(source.machine());
        let checking = self.handoff.update(cx, |h, _| {
            let h = h.open.as_mut()?;
            h.keep_host(&online);
            h.probes.clear();
            h.generation = next_generation();
            Some(h.generation)
        });
        let Some(generation) = checking else { return };
        let source_name = self.machine_label(source.machine());
        for id in online {
            let name = self.machine_label(&id);
            let source_name = source_name.clone();
            let on_machine: Vec<String> = projects.iter().map(|p| machine_of(p)).filter(|(m, _)| *m == id).map(|(_, p)| p.to_string()).collect();
            let s = source.clone();
            let host = id.clone();
            let executor = cx.background_executor().clone();
            let task = cx.background_executor().spawn(async move {
                // A host's link turns online before its pocketd is asked for status and registered.
                let mut client = match host.as_str() {
                    THIS_MAC => Some(Arc::new(hosts::remote::Client::to(THIS_MAC, daemon::Endpoint::own()))),
                    _ => hosts::remote::connected(&host),
                };
                for _ in 0..CONNECT_TRIES {
                    if client.is_some() {
                        break;
                    }
                    executor.timer(POLL).await;
                    client = hosts::remote::connected(&host);
                }
                let status = client.and_then(|c| c.status().ok());
                let (from, path) = machine_of(&s.cwd);
                // This machine's steps run here, not through its pocketd. A host that didn't answer is found offline below.
                let mut outdated = vec![];
                if host != THIS_MAC && status.as_ref().is_some_and(|i| !up_to_date(&i.caps)) {
                    outdated.push(Problem::Outdated { id: host.clone(), name });
                }
                if let Some(c) = host_of(from).and_then(hosts::remote::connected)
                    && c.caps().is_ok_and(|caps| !up_to_date(&caps))
                {
                    outdated.push(Problem::Outdated { id: from.to_string(), name: source_name });
                }
                if !outdated.is_empty() {
                    return (Probe { project: None, problems: outdated }, vec![]);
                }
                let caps = status.map(|i| i.caps).unwrap_or_default();
                let Some(destination) = machine(&host) else { return (Probe { project: None, problems: vec![Problem::Offline] }, vec![]) };
                let source = machine(from);
                let origin = source.as_ref().and_then(|m| handoff::pack::origin(&**m, path));
                let w = Wanted { origin: origin.as_deref(), repo: &s.repo, branch: &s.branch, agent: Some(&s.provider) };
                // A source out of reach can't say what its branch holds; Pack finds it offline rather than the probe calling
                // the branch taken.
                let holds = |oid: &str| source.as_ref().is_none_or(|m| handoff::pack::holds(&**m, path, oid));
                (handoff::checks::probe(&*destination, &on_machine, &w, &holds), caps)
            });
            cx.spawn(async move |this, cx| {
                let (probe, caps) = task.await;
                this.update(cx, |d, cx| {
                    d.handoff.update(cx, |h, cx| {
                        if let Some(h) = h.open.as_mut().filter(|h| h.generation == generation) {
                            h.caps.insert(id.clone(), caps);
                            h.probes.insert(id, probe);
                            cx.notify();
                        }
                    });
                })
                .ok();
            })
            .detach();
        }
        cx.notify();
    }

    pub(crate) fn start_handoff(&mut self, cx: &mut Context<Self>) {
        let boat = self.handoff.read(cx).open.as_ref().and_then(|h| h.host.as_deref()).is_some_and(|h| self.is_boat(h));
        let started = self.handoff.update(cx, |h, _| {
            let h = h.open.as_mut()?;
            let prepare = h.probe().filter(|_| boat).map(handoff::prepare::plan).unwrap_or_default();
            let in_worktree = if boat { &handoff::prepare::IN_WORKTREE[..] } else { &[] };
            h.run = Some(Run::new(&prepare, in_worktree, h.source.working, h.source.conversation()));
            h.stage = Stage::Moving;
            Some(())
        });
        if started.is_some() {
            self.next_step(cx);
        }
    }

    /// Runs the step the handoff is at, or finishes it.
    fn next_step(&mut self, cx: &mut Context<Self>) {
        let now = self.handoff.update(cx, |s, _| {
            let h = s.open.as_mut()?;
            let host = h.host.clone()?;
            h.run.as_ref()?;
            h.generation = next_generation();
            let run = h.run.as_ref()?;
            let step = run.step();
            let needs_pack = matches!(step, Some(Step::Send | Step::Worktree));
            let now = Now {
                step,
                generation: h.generation,
                source: h.source.clone(),
                caps: h.caps.get(&host).cloned().unwrap_or_default(),
                pack: run.pack.as_ref().filter(|_| needs_pack).cloned(),
                bundle: run.bundle.clone(),
                placed: run.placed.clone(),
                started: run.started.clone(),
                carried: run.carried.clone(),
                project: run.project.clone().or_else(|| h.probe().and_then(|p| p.project.clone())),
                missing: h.probe().and_then(|p| {
                    p.problems.iter().find_map(|q| match q {
                        Problem::NoProject { into, origin, .. } => Some((into.clone(), origin.clone())),
                        _ => None,
                    })
                }),
                host,
            };
            if step.is_none() {
                h.stage = Stage::Done;
            }
            Some(now)
        });
        let Some(Now { step, generation, source, caps, pack, bundle, placed, started, carried, project, missing, host }) = now else { return };
        let Some(step) = step else {
            if self.settle_in_place(&source, &host, placed.as_ref(), started.as_deref(), cx) {
                return cx.notify();
            }
            if self.overlay.is_none() {
                self.overlay = Some(Overlay::Handoff);
            }
            return cx.notify();
        };
        let id = format!("{}-{}", basename(&source.cwd), crate::util::now_ms());
        let Some(client) = machine(&host) else {
            let name = self.machine_label(&host);
            return self.step_failed(generation, format!("{name} went offline"), cx);
        };
        let (from, path) = machine_of(&source.cwd);
        let (origin, path) = (machine(from), path.to_string());
        if origin.is_none() && matches!(step, Step::CloneProject | Step::CopyFiles | Step::Stop | Step::Pack | Step::Conversation) {
            let name = self.machine_label(from);
            return self.step_failed(generation, format!("{name} went offline"), cx);
        }
        match step {
            Step::CloneProject => {
                let (Some(origin), Some((into, from_origin))) = (origin, missing) else { return };
                self.in_background(
                    generation,
                    move || {
                        let p = handoff::prepare::Project { origin: from_origin.as_deref(), into: &into, branch: &source.branch };
                        handoff::prepare::clone_project(&*origin, &path, &*client, &p, &id).map(Landed::Cloned)
                    },
                    cx,
                );
            }
            Step::CopyFiles => {
                let (Some(origin), Some(placed)) = (origin, placed) else { return };
                let root = source.project.clone();
                self.in_background(
                    generation,
                    move || {
                        let copied = handoff::prepare::copy_files(&*origin, &root, &*client, &placed.path)?;
                        Ok(if copied.copied.is_empty() { Landed::Nothing } else { Landed::Prepared })
                    },
                    cx,
                );
            }
            Step::Setup => {
                let Some(placed) = placed else { return };
                self.in_background(
                    generation,
                    move || handoff::prepare::setup(&*client, &placed.project, &placed.path).map(|ran| if ran { Landed::Prepared } else { Landed::Nothing }),
                    cx,
                );
            }
            Step::SignIn => {
                let provider = source.provider.clone();
                self.in_background(
                    generation,
                    move || Ok(if handoff::checks::signed_in_login(&*client, &provider) { Landed::Nothing } else { Landed::LoginNeeded }),
                    cx,
                );
            }
            Step::Stop => {
                self.outbox.interrupt(&source.agent);
                let agent = source.agent.clone();
                self.wait_for(
                    generation,
                    STOP,
                    "The turn didn’t stop",
                    move |d| d.agents.get(&agent).is_none_or(|s| s.status != "working").then_some(Landed::Stopped),
                    cx,
                );
            }
            Step::Pack => {
                let Some(origin) = origin else { return };
                self.in_background(generation, move || handoff::pack::pack(&*origin, &path, &id).map(Landed::Packed), cx);
            }
            Step::Send => {
                let Some(pack) = pack else { return };
                self.in_background(generation, move || handoff::place::send(&*client, &pack, &id).map(Landed::Sent), cx);
            }
            Step::Worktree => {
                let (Some(pack), Some(bundle), Some(project)) = (pack, bundle, project) else { return };
                let name = basename(&source.cwd);
                let given = self.tree_of(&source.cwd, cx).and_then(|t| self.agents.given_name(&t).map(String::from));
                // On this Mac it goes with the user's other worktrees; a host keeps its own in its shared home.
                let root = (host == THIS_MAC).then(|| self.store.worktrees_dir(&project, &crate::modals::form::shared()));
                let task = cx.background_executor().spawn({
                    let client = client.clone();
                    async move { handoff::place::worktree(&*client, &project, root.as_deref(), &name, &bundle, &pack) }
                });
                cx.spawn(async move |this, cx| {
                    let placed = task.await;
                    this.update(cx, |d, cx| match placed {
                        Ok(p) if d.handoff.read(cx).open.as_ref().is_some_and(|h| h.generation == generation) => {
                            if let Some(given) = &given {
                                let tree = key_on(&host, &p.path);
                                d.outbox.rename(&tree, given);
                                d.agents.set_name(&tree, given);
                            }
                            d.step_landed(generation, Landed::Placed(p), cx)
                        }
                        // Cancelled while the worktree was being made: take it back.
                        Ok(p) => cx.background_executor().spawn(async move { handoff::place::undo(&*client, &p) }).detach(),
                        Err(e) => d.step_failed(generation, e, cx),
                    })
                    .ok();
                })
                .detach();
            }
            Step::Conversation => {
                let (Some(placed), Some(session), Some(origin)) = (placed, source.session.clone(), origin) else { return };
                let missing = format!("{} has no copy of the conversation", self.machine_label(from));
                let (tx, mut rx) = mpsc::unbounded();
                cx.spawn(async move |this, cx| {
                    while let Some(sent) = rx.next().await {
                        if this.update(cx, |d, cx| d.conversation_sent(generation, sent, cx)).is_err() {
                            break;
                        }
                    }
                })
                .detach();
                self.in_background(
                    generation,
                    move || {
                        let t = handoff::transcript::find(&*origin, &source.provider, &session)
                            .or_else(|| handoff::transcript::latest(&*origin, &source.provider, &path))
                            .ok_or(missing)?;
                        let from = handoff::transcript::paths(&*origin, &path);
                        let from: Vec<&str> = from.iter().map(String::as_str).collect();
                        let mut sent = |done, of| _ = tx.unbounded_send((done, of));
                        handoff::transcript::carry(&*origin, &*client, &t, &from, &placed.path, &mut sent).map(|_| Landed::Carried(t.id.clone()))
                    },
                    cx,
                );
            }
            Step::Start => {
                let Some(placed) = placed else { return };
                let cwd = key_on(&host, &placed.path);
                // A retry takes up the agent a slow first try started rather than starting a second.
                if let Some(found) = self.agents.list.iter().find(|s| s.cwd == cwd).map(|s| s.id.clone()) {
                    return self.step_landed(generation, Landed::Started(found), cx);
                }
                let prompt = if source.conversation() { String::new() } else { self.handoff.read(cx).summary.read(cx).value().trim().to_string() };
                let pick = LaunchPick {
                    provider: source.provider.clone(),
                    model: source.model.clone(),
                    effort: source.effort.clone(),
                    account: crate::accounts::BUILT_IN.into(),
                    ..LaunchPick::default()
                };
                let mut spec = pick.spec(&key_on(&host, &placed.project), json!({"worktree": cwd}), &prompt);
                self.store.agents.launch(&mut spec, &self.agents, &self.efforts_on(&source.provider, &source.model));
                if let Some(session) = carried.or(source.session.clone()).filter(|_| source.conversation()) {
                    spec["fork"] = session.into();
                    // A moved conversation carries on rather than plans anew; pocketd refuses a Codex fork that plans first.
                    spec["plan"] = false.into();
                }
                // pocketd starts sessions only in projects it was told of; a clone made by following a fix isn't yet.
                let project = key_on(&host, &placed.project);
                if !self.store.projects.contains(&project) {
                    self.store.projects.push(project);
                    self.store.save();
                    self.publish_registry(cx);
                }
                if self.send_create(spec, cx).is_none() {
                    let name = self.machine_label(&host);
                    return self.step_failed(generation, format!("{name} went offline"), cx);
                }
                let failure = format!("{} didn’t start on {}", source.agent_name, self.machine_label(&host));
                self.wait_for(generation, START, &failure, move |d| d.agents.list.iter().find(|s| s.cwd == cwd).map(|s| Landed::Started(s.id.clone())), cx);
            }
            Step::Check => {
                let Some(started) = started else { return };
                let awaits = source.awaits_history(&caps);
                let failure = format!("The conversation didn’t open on {}", self.machine_label(&host));
                self.outbox.timeline(&started);
                self.wait_for(
                    generation,
                    START,
                    &failure,
                    move |d| {
                        let opened = d.agents.get(&started).is_some_and(|s| s.provider_session_id.is_some());
                        let items = d.agents.timelines.get(&started).map_or(0, Vec::len);
                        shows_conversation(opened, awaits, items).then_some(Landed::Checked)
                    },
                    cx,
                );
            }
        }
        cx.notify();
    }

    /// A move to or from a Boat machine ends as one session: the new one takes the old one's row and is shown, the
    /// old one closes, and the worktree it left is deleted. Whether it ended so.
    fn settle_in_place(&mut self, source: &Source, host: &str, placed: Option<&Placed>, started: Option<&str>, cx: &mut Context<Self>) -> bool {
        let (Some(placed), Some(started)) = (placed, started) else { return false };
        if !in_place(source.machine(), host, |h| self.is_boat(h)) {
            return false;
        }
        let home = if source.machine() == THIS_MAC { &source.project } else { &placed.project };
        let at = self.row_keys(home, cx).iter().position(|k| *k == source.cwd).unwrap_or(usize::MAX);
        self.store.sections.move_session(&source.cwd, &key_on(host, &placed.path), at);
        self.save_soon(cx);
        let term = self.agents.get(&source.agent).map(|a| a.terminal_id.clone());
        let project = key_on(source.machine(), &source.project);
        let tree = left_tree(&source.cwd, &project).map(str::to_string);
        self.handoff.update(cx, |s, _| s.open = None);
        if self.overlay == Some(Overlay::Handoff) {
            self.overlay = None;
        }
        // The old session goes only once the new one shows, so its pane never falls back to the empty one between.
        self.focus_when_ready(
            started.to_string(),
            move |d, cx| {
                if let Some(term) = term {
                    d.close_pane(&term, cx);
                }
                if let Some(tree) = tree {
                    d.delete_worktree(Removal { project, tree, branch: None, delete_branch: false, teardown: true }, cx);
                }
            },
            cx,
        );
        true
    }

    /// Shows session `id` once its terminal is known, which for a session just started on a host can take a moment, then
    /// runs `then`.
    fn focus_when_ready(&mut self, id: String, then: impl FnOnce(&mut Self, &mut Context<Self>) + 'static, cx: &mut Context<Self>) {
        cx.spawn(async move |this, cx| {
            for _ in 0..FOCUS_TRIES {
                let ready = this.update(cx, |d, cx| d.focusable(&id, cx));
                match ready {
                    Ok(true) => break,
                    Ok(false) => cx.background_executor().timer(FOCUS_EVERY).await,
                    Err(_) => return,
                }
            }
            if let Some(window) = cx.update(|cx| cx.windows().first().copied()) {
                _ = window.update(cx, |_, window, cx| this.update(cx, |d, cx| d.focus_agent(&id, window, cx)));
            }
            _ = this.update(cx, then);
        })
        .detach();
    }

    fn focusable(&self, id: &str, cx: &App) -> bool {
        let terms = self.terminals.read(cx);
        self.agents.get(id).and_then(|a| terms.sessions.get(&a.terminal_id)).and_then(|s| self.place_of(&s.info, cx)).is_some()
    }

    fn in_background(&mut self, generation: u64, work: impl FnOnce() -> Result<Landed, String> + Send + 'static, cx: &mut Context<Self>) {
        let task = cx.background_executor().spawn(async move { work() });
        cx.spawn(async move |this, cx| {
            let result = task.await;
            this.update(cx, |d, cx| match result {
                Ok(l) => d.step_landed(generation, l, cx),
                Err(e) => d.step_failed(generation, e, cx),
            })
            .ok();
        })
        .detach();
    }

    /// Lands the step once `found` sees its result in the app, or fails it with `failure` after `limit`.
    fn wait_for(&mut self, generation: u64, limit: Duration, failure: &str, found: impl Fn(&Desktop) -> Option<Landed> + 'static, cx: &mut Context<Self>) {
        let failure = failure.to_string();
        let until = Instant::now() + limit;
        cx.spawn(async move |this, cx| {
            loop {
                let waiting = this.update(cx, |d, cx| {
                    if d.handoff.read(cx).open.as_ref().is_none_or(|h| h.generation != generation) {
                        return false;
                    }
                    match found(d) {
                        Some(l) => d.step_landed(generation, l, cx),
                        None if Instant::now() >= until => d.step_failed(generation, failure.clone(), cx),
                        None => return true,
                    }
                    false
                });
                if !matches!(waiting, Ok(true)) {
                    break;
                }
                cx.background_executor().timer(POLL).await;
            }
        })
        .detach();
    }

    fn conversation_sent(&mut self, generation: u64, sent: (usize, usize), cx: &mut Context<Self>) {
        self.handoff.update(cx, |s, cx| {
            if let Some(run) = s.open.as_mut().filter(|h| h.generation == generation).and_then(|h| h.run.as_mut()) {
                run.sent = Some(sent);
                cx.notify();
            }
        });
    }

    fn step_landed(&mut self, generation: u64, l: Landed, cx: &mut Context<Self>) {
        let moved = self.handoff.update(cx, |s, _| {
            let run = s.open.as_mut().filter(|h| h.generation == generation).and_then(|h| h.run.as_mut())?;
            Some(run.land(l))
        });
        match moved {
            Some(true) => self.next_step(cx),
            // The move waits on the user, so its sheet comes back if it was hidden.
            Some(false) => self.show_handoff(cx),
            None => {}
        }
    }

    fn step_failed(&mut self, generation: u64, message: String, cx: &mut Context<Self>) {
        let failed = self.handoff.update(cx, |s, _| {
            let run = s.open.as_mut().filter(|h| h.generation == generation).and_then(|h| h.run.as_mut())?;
            run.failed = Some(message);
            Some(())
        });
        if failed.is_some() {
            self.show_handoff(cx);
        }
    }

    fn show_handoff(&mut self, cx: &mut Context<Self>) {
        if self.overlay.is_none() {
            self.overlay = Some(Overlay::Handoff);
        }
        cx.notify();
    }

    pub(crate) fn retry_handoff(&mut self, cx: &mut Context<Self>) {
        let retried = self.handoff.update(cx, |s, _| {
            s.open.as_mut().and_then(|h| h.run.as_mut())?.retry();
            Some(())
        });
        if retried.is_some() {
            self.next_step(cx);
        }
    }

    /// The sign-in step's button: has the machine's pocketd run the agent's own login there.
    fn sign_in_on_host(&mut self, cx: &mut Context<Self>) {
        let Some((host, provider)) = self.handoff.read(cx).open.as_ref().and_then(|h| Some((h.host.clone()?, h.source.provider.clone()))) else { return };
        let request = self.outbox.local.host_agent_login(&host, &provider);
        self.handoff.update(cx, |s, cx| {
            if let Some(run) = s.open.as_mut().and_then(|h| h.run.as_mut()).filter(|r| r.step() == Some(Step::SignIn)) {
                run.login = Login::Asked(request);
                cx.notify();
            }
        });
    }

    /// Answers from the machine's login: its authorize URL opens in the browser, and when it ends the sign-in is
    /// checked again before the move goes on.
    pub(crate) fn on_agent_login(&mut self, reply: agents::agent_login::Reply, cx: &mut Context<Self>) {
        use agents::agent_login::Reply;
        let waiting = self.handoff.read(cx).open.as_ref().and_then(|h| {
            let run = h.run.as_ref().filter(|r| r.step() == Some(Step::SignIn) && r.failed.is_none())?;
            let Login::Asked(request) = &run.login else { return None };
            Some((h.generation, request.clone(), h.host.clone()?, h.source.provider.clone()))
        });
        let Some((generation, asked, host, provider)) = waiting else { return };
        match reply {
            Reply::Url { request, url, .. } if request == asked => self.open_link(&url, cx),
            Reply::Done { host: on, ok, message, .. } if on == host => {
                if !ok {
                    let failure = message.unwrap_or_else(|| format!("{} wasn’t signed in", self.agent_name(&provider)));
                    return self.step_failed(generation, failure, cx);
                }
                let Some(client) = machine(&host) else { return self.step_failed(generation, format!("{} went offline", self.machine_label(&host)), cx) };
                let still = format!("{} still isn’t signed in on {}", self.agent_name(&provider), self.machine_label(&host));
                self.in_background(
                    generation,
                    move || if handoff::checks::signed_in_login(&*client, &provider) { Ok(Landed::Prepared) } else { Err(still) },
                    cx,
                );
            }
            Reply::Failed { request, message } if request == asked => self.step_failed(generation, message, cx),
            _ => {}
        }
    }

    /// A Windows host's update closes its terminals, so it asks first, as Settings does. The ask covers the sheet
    /// without closing it, and `reopen_handoff` brings the sheet back however the ask is closed.
    fn update_from_handoff(&mut self, id: &str, cx: &mut Context<Self>) {
        match self.fleet.hosts.list.iter().find(|h| h.id == id && h.windows) {
            Some(_) => self.ask(Confirm::UpdateHost { id: id.into(), name: self.machine_label(id), windows: true }, cx),
            None => self.install_host(id, true, cx),
        }
    }

    /// Shows the sheet again after a confirm that covered it: a closed sheet keeps its handoff only while it moves.
    pub(crate) fn reopen_handoff(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.overlay.is_none() && self.handoff.read(cx).open.as_ref().is_some_and(|h| h.stage != Stage::Moving) {
            self.open(Overlay::Handoff, window, cx);
        }
    }

    pub(crate) fn handoff_host_back(&mut self, host: &str, cx: &mut Context<Self>) {
        let open = self.handoff.read(cx).open.as_ref();
        if open.is_some_and(|h| h.stopped_on(host)) {
            self.retry_handoff(cx);
        } else if open.is_some_and(|h| h.awaits_update(host)) {
            self.check_hosts(cx);
        }
    }

    /// Stops the handoff and takes back the worktree it made on the host, unless the host's agent started in it.
    pub(crate) fn cancel_handoff(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if let Some(h) = self.handoff.update(cx, |s, _| s.open.take()) {
            if let (Some(host), Some(run)) = (&h.host, &h.run)
                && matches!(run.login, Login::Asked(_))
                && run.step() == Some(Step::SignIn)
            {
                self.outbox.local.host_agent_login_cancel(host);
            }
            self.undo_handoff(h, cx);
        }
        self.close_overlay(window, cx);
    }

    fn undo_handoff(&mut self, h: Handoff, cx: &mut Context<Self>) {
        let (Some(host), Some(run)) = (h.host, h.run) else { return };
        // An agent that started too late to be seen may be working in the worktree.
        if run.failed.is_some() && run.step() == Some(Step::Start) {
            return;
        }
        let Some(placed) = run.placed else { return };
        if let Some(agent) = &run.started {
            // A started agent is taken back only when its check failed: it opened without the history.
            if run.failed.is_none() {
                return;
            }
            if let Some(term) = self.agents.get(agent).map(|s| s.terminal_id.clone()) {
                self.close_pane(&term, cx);
            }
        }
        let Some(client) = machine(&host) else { return };
        cx.background_executor().spawn(async move { handoff::place::undo(&*client, &placed) }).detach();
    }

    /// The sheet going away: a handoff underway keeps going, out of sight; any other is over.
    pub(crate) fn handoff_closed(&mut self, cx: &mut Context<Self>) {
        let over = self.handoff.update(cx, |s, _| {
            s.awaiting.cancel();
            let underway = s.open.as_ref().is_some_and(|h| h.stage == Stage::Moving && h.run.as_ref().is_some_and(|r| r.failed.is_none()));
            if underway { None } else { s.open.take() }
        });
        if let Some(h) = over {
            let failed = h.run.as_ref().is_some_and(|r| r.failed.is_some());
            if failed {
                self.undo_handoff(h, cx);
            }
        }
    }

    /// Goes to the session that took over on the host.
    pub(crate) fn open_handed_off(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let started = self.handoff.update(cx, |s, _| s.open.take()).and_then(|h| h.run).and_then(|r| r.started);
        self.close_overlay(window, cx);
        if let Some(id) = started {
            self.focus_agent(&id, window, cx);
        }
    }

    /// What session `agent` shows of a handoff of it.
    pub(crate) fn handoff_mark(&self, agent: &str, cx: &App) -> Option<Mark> {
        mark(self.handoff.read(cx).open.as_ref(), agent)
    }

    /// What session `agent`'s card says of a handoff of it.
    pub(crate) fn handoff_notice(&self, agent: &str, cx: &App) -> Option<ui::Notice> {
        self.handoff_mark(agent, cx).map(|m| m.notice(&self.mark_host(&m)))
    }

    fn mark_host(&self, m: &Mark) -> String {
        m.host().map(|h| self.machine_label(h)).unwrap_or_default()
    }

    /// A shell on host `id` for fixing what the check found, in its checkout of the project, else any project there.
    pub(crate) fn open_host_shell(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
        let found = self.handoff.read(cx).open.as_ref().and_then(|h| h.probes.get(id)).and_then(|p| p.project.clone()).map(|p| key_on(id, &p));
        let Some(project) = found.or_else(|| self.projects(cx).into_iter().find(|p| machine_of(p).0 == id)) else { return };
        self.close_overlay(window, cx);
        self.select_tree(project, None, cx);
        self.new_shell(workspace::Place::Pane(None), cx);
    }
}

#[cfg(test)]
mod tests {
    use super::{
        Awaiting, FORK_HISTORY_CAP, Handoff, Landed, Login, Mark, Primary, Run, Source, Stage, THIS_MAC, Tag, destinations, free_to_close, gone, in_place,
        key_on, left_tree, machine_of, mark, primary, shows_conversation, tag, up_to_date,
    };
    use handoff::Step;
    use handoff::checks::{Probe, Problem};

    #[test]
    fn a_move_deletes_the_worktree_it_left_but_never_the_projects_own_checkout() {
        assert_eq!(left_tree("/src/app-feat", "/src/app"), Some("/src/app-feat"));
        assert_eq!(left_tree("//cloud-1/home/user/app-feat", "//cloud-1/home/user/app"), Some("//cloud-1/home/user/app-feat"));
        assert_eq!(left_tree("/src/app", "/src/app"), None);
    }

    #[test]
    fn a_move_to_or_from_boat_stays_one_session_and_one_between_other_machines_leaves_two() {
        let boat = |h: &str| h == "cloud-1";
        assert!(in_place(THIS_MAC, "cloud-1", boat));
        assert!(in_place("cloud-1", THIS_MAC, boat));
        assert!(!in_place(THIS_MAC, "devbox", boat));
    }

    #[test]
    fn a_handoff_of_a_chat_not_loaded_waits_for_its_page_and_proceeds_when_it_comes() {
        let mut awaiting = Awaiting::default();
        assert!(!awaiting.press("a1", false, None));
        assert!(awaiting.waiting(), "the sheet shows its spinner");
        assert_eq!(awaiting.arrived("a2"), None, "another chat's page is not the one waited for");
        assert!(awaiting.waiting());
        assert_eq!(awaiting.arrived("a1"), Some(None));
        assert!(!awaiting.waiting());
        assert_eq!(awaiting.arrived("a1"), None, "it proceeds once");
    }

    #[test]
    fn a_handoff_of_a_loaded_chat_proceeds_at_once_and_a_closed_sheet_stops_waiting() {
        let mut awaiting = Awaiting::default();
        assert!(awaiting.press("a1", true, None));
        assert!(!awaiting.waiting());
        awaiting.press("a1", false, None);
        awaiting.cancel();
        assert_eq!(awaiting.arrived("a1"), None);
    }

    #[test]
    fn a_move_to_a_picked_host_keeps_that_host_through_the_wait_for_its_page() {
        let mut awaiting = Awaiting::default();
        awaiting.press("a1", false, Some("studio".into()));
        assert_eq!(awaiting.arrived("a1"), Some(Some("studio".into())));
    }

    #[test]
    fn the_sheet_opens_on_the_picked_host_while_it_is_connected_and_on_the_first_one_once_it_is_not() {
        let online = ["mini".to_string(), "studio".to_string()];
        let mut h = Handoff::new(Source::default(), Some("studio".into()));
        h.keep_host(&online);
        assert_eq!(h.host.as_deref(), Some("studio"));
        let mut h = Handoff::new(Source::default(), Some("gone".into()));
        h.keep_host(&online);
        assert_eq!(h.host.as_deref(), Some("mini"));
    }

    fn ready() -> Probe {
        Probe { project: Some("/home/dev/code/app".into()), problems: vec![] }
    }

    #[test]
    fn a_host_reads_ready_only_when_it_has_everything_and_the_conversation_can_move() {
        assert_eq!(tag(None, true, false), Tag::Checking);
        assert_eq!(tag(Some(&ready()), true, false), Tag::Ready);
        assert_eq!(tag(Some(&ready()), false, false), Tag::SummaryOnly);
        let missing = Probe { project: None, problems: vec![Problem::NoProject { repo: "app".into(), origin: None, into: "/home/dev/code/app".into() }] };
        assert_eq!(tag(Some(&missing), true, false), Tag::NotReady);
    }

    #[test]
    fn a_boat_machine_missing_only_what_prepare_fixes_is_ready_but_a_taken_branch_or_an_outdated_pocketd_is_not() {
        let missing = Probe {
            project: None,
            problems: vec![
                Problem::NoProject { repo: "app".into(), origin: None, into: "/home/boat/code/app".into() },
                Problem::NotSignedIn { provider: "claude".into() },
            ],
        };
        assert_eq!(tag(Some(&missing), true, true), Tag::Ready);
        assert_eq!(tag(Some(&missing), true, false), Tag::NotReady, "a host's user fixes these by hand");
        let taken = Probe { project: Some("/p".into()), problems: vec![Problem::BranchTaken { branch: "feat".into() }] };
        assert_eq!(tag(Some(&taken), true, true), Tag::NotReady);
        let outdated = Probe { project: None, problems: vec![Problem::Outdated { id: "cloud-1".into(), name: "cloud-1".into() }] };
        assert_eq!(tag(Some(&outdated), true, true), Tag::NotReady);
    }

    #[test]
    fn a_prepare_step_with_nothing_to_do_leaves_the_card_and_the_clone_notes_what_it_could_not_do() {
        let mut run = Run::new(&[Step::CloneProject, Step::SignIn], &handoff::prepare::IN_WORKTREE, true, false);
        assert!(!run.stopped_turn());
        run.land(Landed::Cloned(handoff::prepare::Cloned { path: "/home/boat/code/app".into(), pushes: false }));
        assert_eq!((run.project.as_deref(), run.cant_push), (Some("/home/boat/code/app"), true));
        assert_eq!(run.step(), Some(Step::SignIn));
        assert!(!run.land(Landed::LoginNeeded), "the run stays and nothing runs again");
        assert_eq!((run.step(), &run.login), (Some(Step::SignIn), &Login::Needed), "the step waits for the user");
        run.failed = Some("Denied".into());
        run.retry();
        assert_eq!(run.login, Login::Checking);
        run.land(Landed::Prepared);
        assert_eq!(run.step(), Some(Step::Stop));
        assert!(!run.stopped_turn());
        run.land(Landed::Stopped);
        assert!(run.stopped_turn());
    }

    #[test]
    fn the_copy_and_setup_come_after_the_worktree_and_leave_the_card_when_there_is_nothing_to_do() {
        let mut run = Run::new(&[], &handoff::prepare::IN_WORKTREE, false, false);
        assert_eq!(run.steps, vec![Step::Pack, Step::Send, Step::Worktree, Step::CopyFiles, Step::Setup, Step::Start]);
        run.at = 3;
        run.land(Landed::Nothing);
        assert_eq!((run.step(), run.at), (Some(Step::Setup), 3));
        run.land(Landed::Nothing);
        assert_eq!(run.step(), Some(Step::Start));
        assert_eq!(run.steps, vec![Step::Pack, Step::Send, Step::Worktree, Step::Start]);
    }

    #[test]
    fn the_clone_and_the_copy_run_on_the_source_too_so_it_going_offline_stops_them() {
        let steps = [Step::CloneProject, Step::SignIn, Step::CopyFiles, Step::Setup];
        let uses: Vec<bool> = steps.iter().map(|s| Run { steps: vec![*s], ..Run::new(&[], &[], false, false) }.uses_source()).collect();
        assert_eq!(uses, vec![true, false, true, false]);
    }

    #[test]
    fn the_button_checks_again_until_the_host_is_ready_then_hands_off_or_asks_for_a_summary() {
        assert_eq!(primary(Tag::Checking, true), Primary::Waiting);
        assert_eq!(primary(Tag::NotReady, true), Primary::CheckAgain);
        assert_eq!(primary(Tag::Ready, false), Primary::HandOff);
        assert_eq!(primary(Tag::SummaryOnly, true), Primary::ReviewSummary);
        assert_eq!(primary(Tag::SummaryOnly, false), Primary::WriteSummary);
    }

    #[test]
    fn each_step_keeps_its_result_for_the_next() {
        let mut run = Run::new(&[], &[], false, true);
        assert_eq!(run.step(), Some(Step::Pack));
        run.at = 1;
        run.land(Landed::Sent("/b".into()));
        assert_eq!((run.step(), run.bundle.as_deref()), (Some(Step::Worktree), Some("/b")));
        run.at = 4;
        run.land(Landed::Started("devbox/a1".into()));
        assert_eq!(run.step(), Some(Step::Check));
        run.land(Landed::Checked);
        assert_eq!(run.started.as_deref(), Some("devbox/a1"));
        assert_eq!(run.step(), None);
    }

    #[test]
    fn a_failed_worktree_retries_from_sending_the_bundle_again() {
        let mut run = Run::new(&[], &[], true, true);
        run.at = 3;
        assert_eq!(run.step(), Some(Step::Worktree));
        run.failed = Some("no space".into());
        assert!(!run.cancellable());
        run.retry();
        assert_eq!((run.step(), run.failed.as_deref()), (Some(Step::Send), None));
        run.sent = Some((4, 9));
        run.retry();
        assert_eq!(run.sent, None, "a retry sends the conversation again from its start");
        run.at = 5;
        run.retry();
        assert_eq!(run.step(), Some(Step::Start));
    }

    #[test]
    fn cancelling_stops_being_offered_once_the_host_agent_starts() {
        let mut run = Run::new(&[], &[], false, false);
        assert!(run.cancellable());
        run.at = 3;
        assert_eq!(run.step(), Some(Step::Start));
        assert!(!run.cancellable());
    }

    #[test]
    fn the_picked_host_stays_while_connected_else_the_first_one_is_picked() {
        let mut h = Handoff::new(Source::default(), None);
        let online = vec!["devbox".to_string(), "mini".to_string()];
        h.keep_host(&online);
        assert_eq!(h.host.as_deref(), Some("devbox"));
        h.host = Some("mini".into());
        h.keep_host(&online);
        assert_eq!(h.host.as_deref(), Some("mini"));
        h.keep_host(&online[..1]);
        assert_eq!(h.host.as_deref(), Some("devbox"));
        h.keep_host(&[]);
        assert_eq!(h.host, None);
    }

    #[test]
    fn a_session_reads_moving_then_stopped_on_a_failure_and_as_before_once_done() {
        let mut h = Handoff::new(Source { agent: "a1".into(), ..Source::default() }, None);
        h.host = Some("devbox".into());
        assert_eq!(mark(Some(&h), "a1"), None, "picking a host moves nothing yet");
        h.stage = Stage::Moving;
        h.run = Some(Run::new(&[], &[], false, true));
        assert_eq!(mark(Some(&h), "a1"), Some(Mark::Moving("devbox".into())));
        assert_eq!(mark(Some(&h), "a2"), None);
        h.run.as_mut().unwrap().failed = Some("offline".into());
        assert_eq!(mark(Some(&h), "a1"), Some(Mark::Stopped));
        assert_eq!(Mark::Stopped.composer(), "Prompts wait until you retry or close the move");
        h.run.as_mut().unwrap().failed = None;
        h.stage = Stage::Done;
        assert_eq!(mark(Some(&h), "a1"), None, "its conversation goes on here once the host has its copy");
    }

    #[test]
    fn a_stopped_run_goes_on_only_when_its_own_host_is_back() {
        let mut h = Handoff::new(Source::default(), None);
        h.host = Some("devbox".into());
        h.run = Some(Run::new(&[], &[], false, true));
        assert!(!h.stopped_on("devbox"), "a run still going needs no retry");
        h.run.as_mut().unwrap().failed = Some("devbox went offline".into());
        assert!(h.stopped_on("devbox"));
        assert!(!h.stopped_on("mac-mini"));
    }

    #[test]
    fn only_a_claude_conversation_with_messages_on_a_host_that_shows_fork_history_is_checked_for_it() {
        let claude = Source { provider: "claude".into(), messages: 3, ..Source::default() };
        let new = [FORK_HISTORY_CAP.to_string()];
        assert!(claude.awaits_history(&new));
        assert!(!claude.awaits_history(&[]), "an older host shows the history only after the first prompt");
        assert!(!Source { provider: "codex".into(), ..claude.clone() }.awaits_history(&new));
        assert!(!Source { messages: 0, ..claude }.awaits_history(&new));
    }

    #[test]
    fn the_host_shows_the_conversation_once_it_opened_and_has_messages_if_they_are_awaited() {
        assert!(!shows_conversation(false, false, 5));
        assert!(shows_conversation(true, false, 0));
        assert!(!shows_conversation(true, true, 0));
        assert!(shows_conversation(true, true, 1));
    }

    #[test]
    fn a_failure_says_the_turn_stopped_only_once_the_run_stopped_it() {
        let mut run = Run::new(&[], &[], true, true);
        assert!(!run.stopped_turn());
        run.land(Landed::Stopped);
        assert!(run.stopped_turn());
        assert!(!Run { at: 2, ..Run::new(&[], &[], false, true) }.stopped_turn());
    }

    #[test]
    fn a_session_moves_to_this_mac_or_any_connected_host_but_never_to_its_own_machine() {
        let online = || vec!["devbox".to_string(), "mini".to_string()];
        assert_eq!(destinations(THIS_MAC, online()), vec!["devbox", "mini"]);
        assert_eq!(destinations("devbox", online()), vec![THIS_MAC, "mini"]);
        assert_eq!(destinations("devbox", vec!["devbox".into()]), vec![THIS_MAC]);
    }

    #[test]
    fn a_key_names_its_machine_and_path_and_back() {
        assert_eq!(machine_of("//devbox/home/dev/app"), ("devbox", "/home/dev/app"));
        assert_eq!(machine_of("/Users/me/app"), (THIS_MAC, "/Users/me/app"));
        assert_eq!(key_on("devbox", "/home/dev/app"), "//devbox/home/dev/app");
        assert_eq!(key_on(THIS_MAC, "/Users/me/app"), "/Users/me/app");
    }

    #[test]
    fn a_session_on_windows_names_its_machine_like_any_other() {
        assert_eq!(machine_of("//winbox/C:/Users/me/app"), ("winbox", "C:/Users/me/app"));
        assert_eq!(machine_of(r"C:\Users\me\app"), (THIS_MAC, r"C:\Users\me\app"));
    }

    #[test]
    fn a_stopped_run_goes_on_when_its_destination_comes_back_and_its_source_too_while_at_a_source_step() {
        let mut h = Handoff::new(Source { cwd: "//devbox/home/dev/app".into(), ..Source::default() }, Some("mini".into()));
        h.run = Some(Run::new(&[], &[], false, true));
        assert!(!h.stopped_on("devbox"), "a run still going waits for nothing");
        h.run.as_mut().unwrap().failed = Some("devbox went offline".into());
        assert!(h.stopped_on("devbox"), "Pack runs on the source");
        assert!(h.stopped_on("mini"));
        assert!(!h.stopped_on("other"));
        h.run.as_mut().unwrap().at = 2;
        assert_eq!(h.run.as_ref().unwrap().step(), Some(Step::Worktree));
        assert!(!h.stopped_on("devbox"), "the worktree is made on the destination");
        assert!(h.stopped_on("mini"));
    }

    #[test]
    fn the_done_sheet_says_this_mac_can_close_or_the_host_left_can_shut_down() {
        assert_eq!(free_to_close(channel::this_machine!(), THIS_MAC), concat!("You can close ", channel::this_machine!(lower), "."));
        assert_eq!(free_to_close("devbox", "devbox"), "devbox can be shut down.");
    }

    #[test]
    fn a_host_without_the_portable_ops_or_append_reads_outdated_and_is_checked_again_once_back() {
        let caps = |c: &[&str]| c.iter().map(|s| s.to_string()).collect::<Vec<_>>();
        assert!(up_to_date(&caps(&["exec.v1", "fs.append.v1", "host.portable.v1"])));
        assert!(!up_to_date(&caps(&["exec.v1", "fs.append.v1"])));
        assert!(!up_to_date(&caps(&["host.portable.v1"])));
        let outdated = Probe { project: None, problems: vec![Problem::Outdated { id: "winbox".into(), name: "PC".into() }] };
        assert_eq!(tag(Some(&outdated), true, false), Tag::NotReady);
        assert_eq!(primary(Tag::NotReady, true), Primary::CheckAgain);
        assert_eq!(outdated.problems[0].title("mini", "Claude Code"), "Zoes on PC needs an update");
        let mut h = Handoff::new(Source::default(), Some("winbox".into()));
        h.probes.insert("winbox".into(), outdated);
        assert!(h.awaits_update("winbox"));
        assert!(!h.awaits_update("devbox"));
        h.stage = Stage::Moving;
        assert!(!h.awaits_update("winbox"), "only the pick sheet checks again");
    }

    #[test]
    fn a_stopped_run_names_whichever_machine_went_offline_the_destination_first() {
        assert_eq!(gone("mini", Some("devbox"), |_| true), None);
        assert_eq!(gone("mini", Some("devbox"), |m| m != "devbox"), Some("devbox"));
        assert_eq!(gone("mini", Some("devbox"), |_| false), Some("mini"));
        assert_eq!(gone("mini", None, |m| m != "devbox"), None, "a step on the destination doesn't wait for the source");
    }
}
