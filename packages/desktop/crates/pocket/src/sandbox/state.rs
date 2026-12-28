//! What pocketd last said of the account, the machines and the sessions on them, and what is asked of it; plain data.

use super::kind::price;
use agents::Summary;
use agents::sandbox::{AGENT_LOGIN, Account, Action, Kind, Login, Machine, Machines, NO_CAPACITY, Next, Picked, Reply, Sandbox, State as Stage, Work};
use i18n::{t, tf};
use serde_json::Value;
use std::collections::HashMap;

/// The account verb waiting on its answer.
#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum Ask {
    Status,
    Connect,
    Github,
    Forget(Part),
    Size,
}

/// A part of the setup, each with a field to paste into.
#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum Part {
    Key,
    Claude,
    Github,
}

impl Part {
    pub const ALL: [Part; 3] = [Part::Key, Part::Claude, Part::Github];

    pub fn done(self, account: Option<&Account>) -> bool {
        account.is_some_and(|a| match self {
            Part::Key => a.connected,
            Part::Claude => a.claude,
            Part::Github => a.github.is_some(),
        })
    }
}

/// Claude's sign-in under way: the message that began it, and the one that handed over the code being checked.
#[derive(Debug, PartialEq)]
struct Claude {
    asked: String,
    /// The page that gives the code, once there is one.
    link: Option<String>,
    code: Option<String>,
}

/// An agent's sign-in on a machine: the message that began it, and its page once there is one.
#[derive(Debug, PartialEq)]
struct AgentLogin {
    asked: String,
    link: Option<String>,
}

/// How far pushing a session's work before closing it got.
#[derive(Debug, PartialEq)]
enum Push {
    Asked,
    Working,
    /// The message that asked what is still on no remote.
    Checking(String),
}

/// What a session's machine is waited on for.
#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Wait {
    /// The page to sign in on, once there is one.
    Browser(Option<String>),
    Push,
    Close,
}

/// What a reply asks of the app beyond the state.
#[derive(Debug, PartialEq)]
pub(crate) enum Then {
    Nothing,
    /// What was pasted is taken.
    Saved,
    Open(String),
    Fail(String),
    /// These starts waited for this sign-in.
    Retry(Vec<String>),
    /// This session's machine is kept past its time for the work on it.
    Kept(String),
    /// This machine, which no session is on to tell of it, is.
    KeptMachine(String),
    /// This session's work is pushed, so it can go.
    Close(String),
    /// The machine asked for by hand is there.
    Made(Picked),
    NotMade(Unmade),
}

/// Why a machine asked for by hand wasn't made.
#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Unmade {
    /// None of its kind is free now.
    NoneFree,
    Refused(String),
}

/// A start pocketd hasn't taken.
struct Start {
    message: String,
    spec: Value,
    /// The machine it was sent to; None for the one pocketd picks.
    on: Option<Picked>,
}

#[derive(Default)]
pub(crate) struct State {
    /// None until pocketd answers.
    pub account: Option<Account>,
    pub machines: Machines,
    pub form: Option<Part>,
    pub error: Option<String>,
    /// The setup just ended, while its page is on show.
    pub just_ready: bool,
    pub list: Vec<Sandbox>,
    was_ready: bool,
    asked: Option<(String, Ask)>,
    claude: Option<Claude>,
    /// The machine being asked for by hand, with the message that asked.
    making: Option<(String, Machine)>,
    starts: HashMap<String, Start>,
    /// The machines an agent signs in on, by host.
    logins: HashMap<String, AgentLogin>,
    /// The deletes pocketd hasn't done yet, by session, with the message that asked.
    deletes: HashMap<String, String>,
    /// The panes of the sessions asked to close, by session: the agent may be gone before its session is.
    panes: HashMap<String, String>,
    pushes: HashMap<String, Push>,
}

impl State {
    pub fn ask(&mut self, message: String, ask: Ask) {
        self.asked = Some((message, ask));
        self.error = None;
    }

    pub fn busy(&self) -> bool {
        self.asked.as_ref().is_some_and(|(_, a)| *a != Ask::Status)
    }

    pub fn ready(&self) -> bool {
        Part::ALL.iter().all(|p| p.done(self.account.as_ref()))
    }

    pub fn open(&mut self, part: Part) {
        (self.form, self.error, self.just_ready, self.was_ready) = (Some(part), None, false, self.ready());
    }

    /// Shuts the form; true when that leaves a sign-in to call off.
    pub fn shut(&mut self) -> bool {
        (self.form, self.error) = (None, None);
        self.claude.take().is_some()
    }

    pub fn claude_asked(&mut self, message: String) {
        self.claude = Some(Claude { asked: message, link: None, code: None });
        self.error = None;
    }

    pub fn claude_code(&mut self, message: String) {
        if let Some(c) = &mut self.claude {
            c.code = Some(message);
            self.error = None;
        }
    }

    /// Whether Claude's sign-in waits for its code.
    pub fn wants_code(&self) -> bool {
        self.claude.as_ref().is_some_and(|c| c.code.is_none())
    }

    /// Whether Claude's sign-in hasn't said which page to open yet.
    pub fn opening(&self) -> bool {
        self.claude.as_ref().is_some_and(|c| c.link.is_none())
    }

    /// The page Claude's sign-in under way opened.
    pub fn claude_link(&self) -> Option<&str> {
        self.claude.as_ref()?.link.as_deref()
    }

    /// The part being signed out of.
    pub fn forgetting(&self) -> Option<Part> {
        match self.asked {
            Some((_, Ask::Forget(part))) => Some(part),
            _ => None,
        }
    }

    /// Whether what was pasted is being checked.
    pub fn checking(&self) -> bool {
        match self.form {
            Some(Part::Claude) => self.claude.as_ref().is_some_and(|c| c.code.is_some()),
            _ => matches!(self.asked, Some((_, Ask::Connect | Ask::Github))),
        }
    }

    pub fn get(&self, request: &str) -> Option<&Sandbox> {
        self.list.iter().find(|s| s.request == request)
    }

    pub fn make(&mut self, message: String, machine: Machine) {
        self.making = Some((message, machine));
    }

    pub fn is_making(&self) -> bool {
        self.making.is_some()
    }

    /// What `spec` starts on `on`, else the next machine, as shown until pocketd answers.
    pub fn starting(&self, request: String, spec: &Value, on: Option<&Picked>) -> Sandbox {
        let text = |v: &Value| v.as_str().filter(|s| !s.is_empty()).map(str::to_string);
        let size = self.account.as_ref().and_then(Account::size).copied().unwrap_or_default();
        let next = &self.machines.next.name;
        let name = on.map_or(next, |p| &p.name).clone();
        let on = on.map_or_else(|| self.machines.named(next), |p| self.machines.get(&p.id)).cloned().unwrap_or_else(|| Machine {
            vcpus: size.vcpus,
            mem_mib: size.mem_mib,
            hourly: size.hourly,
            ..Machine::default()
        });
        Sandbox {
            request,
            project: text(&spec["project"]).unwrap_or_default(),
            provider: text(&spec["provider"]).unwrap_or_default(),
            prompt: text(&spec["prompt"]),
            branch: text(&spec["checkout"]["new"]["branch"]),
            host: on.host,
            machine: Some(name).filter(|n| !n.is_empty()),
            vcpus: on.vcpus,
            mem_mib: on.mem_mib,
            hourly: on.hourly,
            ..Sandbox::default()
        }
    }

    /// The session `agent` is, not one it only works beside.
    pub fn of_agent(&self, agent: &str) -> Option<&Sandbox> {
        self.list.iter().find(|s| s.agent.as_deref() == Some(agent))
    }

    /// The session on `host` working in its folder `path`.
    pub fn working_in(&self, host: &str, path: &str) -> Option<&Sandbox> {
        self.list.iter().find(|s| s.host.as_deref() == Some(host) && s.worktree.as_deref() == Some(path))
    }

    /// The project and worktree of each session in `before` that has been closed since, but for a worktree its machine
    /// keeps because another session, or one of `agents`, works there.
    pub fn closed_since(&self, before: &[Sandbox], agents: &[Summary]) -> Vec<(String, String)> {
        let closed: Vec<&Sandbox> = before.iter().filter(|s| self.get(&s.request).is_none()).collect();
        let stays = |s: &Sandbox, tree: &str| {
            let joined = self.beside(s).any(|o| o.worktree == s.worktree);
            let worked_in = agents.iter().any(|a| std::path::Path::new(&a.cwd).starts_with(tree) && !closed.iter().any(|c| c.agent.as_deref() == Some(&*a.id)));
            joined || worked_in && self.beside(s).next().is_some()
        };
        let placed = closed.iter().filter_map(|s| Some((s, hosts::place(s.host.as_deref()?, s.worktree.as_deref()?))));
        placed.filter(|(s, tree)| !stays(s, tree)).map(|(s, tree)| (s.project.clone(), tree)).collect()
    }

    /// The panes of the sessions asked to close that now are.
    pub fn closed_panes(&mut self) -> Vec<String> {
        let list = &self.list;
        self.panes.extract_if(|request, _| !list.iter().any(|s| s.request == *request)).map(|(_, pane)| pane).collect()
    }

    /// The project on this machine that `path` on `host` is a copy of.
    pub fn copied_from(&self, host: &str, path: &str) -> Option<&str> {
        let s = self.list.iter().find(|s| s.host.as_deref() == Some(host) && s.folder.as_deref() == Some(path))?;
        Some(&s.project)
    }

    /// The other sessions on the machine of `s`.
    pub fn beside<'a>(&'a self, s: &'a Sandbox) -> impl Iterator<Item = &'a Sandbox> {
        self.list.iter().filter(|o| s.host.is_some() && o.host == s.host && o.request != s.request)
    }

    /// Shows `sandbox` as starting before pocketd says so; `message` asked for it with `spec`, on `on`.
    pub fn started(&mut self, sandbox: Sandbox, message: String, spec: Value, on: Option<Picked>) {
        self.starts.insert(sandbox.request.clone(), Start { message, spec, on });
        self.put(sandbox);
    }

    /// The spec and machine to ask with again, for a start pocketd refused and so has no record of.
    pub fn refused(&self, request: &str) -> Option<(&Value, Option<&Picked>)> {
        self.starts.get(request).map(|s| (&s.spec, s.on.as_ref()))
    }

    /// Drops a start pocketd refused; true when it was one.
    pub fn drop_refused(&mut self, request: &str) -> bool {
        let refused = self.starts.remove(request).is_some();
        if refused {
            self.list.retain(|s| s.request != request);
        }
        refused
    }

    /// Forgets what was seen on `request` that isn't pushed, for a look now under way to say.
    pub fn looking(&mut self, request: &str) {
        if let Some(s) = self.list.iter_mut().find(|s| s.request == request) {
            s.work = None;
        }
    }

    /// Lets go of what a pocketd that restarted may never answer, and is the starts to ask for again.
    pub fn reconnected(&mut self) -> Vec<String> {
        (self.claude, self.asked, self.making) = (None, None, None);
        self.logins.clear();
        self.deletes.clear();
        self.pushes.clear();
        self.list.iter().filter(|s| s.state == Stage::Starting && self.starts.contains_key(&s.request)).map(|s| s.request.clone()).collect()
    }

    pub fn deleting(&mut self, request: String, message: String, pane: Option<String>) {
        self.pushes.remove(&request);
        self.panes.extend(pane.map(|p| (request.clone(), p)));
        self.deletes.insert(request, message);
    }

    pub fn signing_in(&mut self, host: String, message: String) {
        self.logins.insert(host, AgentLogin { asked: message, link: None });
    }

    pub fn wait(&self, s: &Sandbox) -> Option<Wait> {
        let login = s.host.as_ref().and_then(|h| self.logins.get(h)).filter(|_| s.state == Stage::Failed && needs_login(s));
        match () {
            _ if self.deletes.contains_key(&s.request) => Some(Wait::Close),
            _ if self.pushes.contains_key(&s.request) => Some(Wait::Push),
            _ => login.map(|l| Wait::Browser(l.link.clone())),
        }
    }

    pub fn push_asked(&mut self, request: String) {
        self.pushes.insert(request, Push::Asked);
    }

    pub fn stay_open(&mut self, request: &str) {
        self.pushes.remove(request);
    }

    /// The sessions whose agent was asked to push and hasn't ended that turn.
    pub fn pushing(&self) -> Vec<String> {
        self.pushes.iter().filter(|(_, p)| !matches!(p, Push::Checking(_))).map(|(r, _)| r.clone()).collect()
    }

    /// Takes whether the agent pushing `request` is at work; true once that turn is over.
    pub fn push_turn(&mut self, request: &str, working: bool) -> bool {
        match self.pushes.get_mut(request) {
            Some(p @ Push::Asked) if working => {
                *p = Push::Working;
                false
            }
            Some(Push::Working) => !working,
            _ => false,
        }
    }

    pub fn push_checked(&mut self, request: String, message: String) {
        self.pushes.insert(request, Push::Checking(message));
    }

    fn put(&mut self, sandbox: Sandbox) {
        match self.list.iter_mut().find(|s| s.request == sandbox.request) {
            Some(s) => *s = sandbox,
            None => self.list.push(sandbox),
        }
    }

    /// Whether `next` says a session known before was just kept past its time.
    fn just_kept(&self, next: &Sandbox) -> bool {
        next.kept && self.get(&next.request).is_some_and(|s| !s.kept)
    }

    /// The machine `next` says was just kept past its time, with no session on it to say so.
    fn machine_just_kept(&self, next: &Machines) -> Option<String> {
        let alone = |m: &Machine| m.host.is_none() || !self.list.iter().any(|s| s.host == m.host);
        next.machines.iter().find(|m| m.kept && alone(m) && self.machines.get(&m.id).is_some_and(|was| !was.kept)).map(|m| m.id.clone())
    }

    fn answered(&mut self, message: &str) -> Option<Ask> {
        self.asked.take_if(|(m, _)| m == message).map(|(_, ask)| ask)
    }

    /// The part whose form `message` was sent from, now that it is answered.
    fn saved(&mut self, message: &str) -> Option<Part> {
        match self.answered(message) {
            Some(Ask::Connect) => Some(Part::Key),
            Some(Ask::Github) => Some(Part::Github),
            _ => self.claude.take_if(|c| c.asked == message).map(|_| Part::Claude),
        }
    }

    /// Takes `message` as the account verb that failed, or as part of Claude's sign-in; a refused code leaves that open.
    fn refuse(&mut self, message: &str) -> bool {
        match &mut self.claude {
            Some(c) if c.code.as_deref() == Some(message) => c.code = None,
            Some(c) if c.asked == message => self.claude = None,
            _ => return self.answered(message).is_some(),
        }
        true
    }

    pub fn apply(&mut self, reply: Reply) -> Then {
        match reply {
            Reply::Account { request, account } => {
                self.account = Some(account);
                let saved = self.saved(&request);
                if saved.is_none() || saved != self.form {
                    return Then::Nothing;
                }
                (self.form, self.error, self.just_ready) = (None, None, !self.was_ready && self.ready());
                Then::Saved
            }
            Reply::ClaudePage { request, url } => match self.claude.as_mut().filter(|c| c.asked == request) {
                Some(c) => {
                    c.link = Some(url.clone());
                    Then::Open(url)
                }
                None => Then::Nothing,
            },
            Reply::Machines(machines) => {
                let kept = self.machine_just_kept(&machines);
                self.machines = machines;
                kept.map_or(Then::Nothing, Then::KeptMachine)
            }
            Reply::Made { request, machine: made } => {
                let Some((_, machine)) = self.making.take_if(|(asked, _)| *asked == request) else { return Then::Nothing };
                // Its own list may come after this answer.
                if self.machines.get(&made.id).is_none() {
                    self.machines.machines.push(Machine { id: made.id.clone(), name: made.name.clone(), ..machine });
                }
                Then::Made(made)
            }
            Reply::List(mut list) => {
                let kept = list.iter().find(|s| self.just_kept(s)).map(|s| s.request.clone());
                self.starts.retain(|request, _| !list.iter().any(|s| s.request == *request));
                list.extend(self.list.drain(..).filter(|s| self.starts.contains_key(&s.request)));
                self.list = list;
                self.deletes.retain(|request, _| self.list.iter().any(|s| s.request == *request));
                self.pushes.retain(|request, _| self.list.iter().any(|s| s.request == *request));
                kept.map_or(Then::Nothing, Then::Kept)
            }
            Reply::Update { request: answers, sandbox } => {
                self.starts.remove(&sandbox.request);
                let kept = self.just_kept(&sandbox).then(|| sandbox.request.clone());
                let (request, work) = (sandbox.request.clone(), sandbox.work);
                self.put(*sandbox);
                if self.pushes.get(&request) == Some(&Push::Checking(answers)) {
                    self.pushes.remove(&request);
                    return match work.map(work_line) {
                        Some(None) => Then::Close(request),
                        Some(Some(left)) => Then::Fail(tf("{} still not on GitHub, so the session stays open", &[&left])),
                        None => Then::Fail(t("Zoes couldn\u{2019}t check what is on GitHub, so the session stays open").into()),
                    };
                }
                kept.map_or(Then::Nothing, Then::Kept)
            }
            Reply::AgentLogin { host, url } => match self.logins.get_mut(&host) {
                Some(l) => {
                    l.link = Some(url.clone());
                    Then::Open(url)
                }
                None => Then::Nothing,
            },
            Reply::AgentLoginDone { host, ok, message } => match self.logins.remove(&host) {
                Some(_) if ok => {
                    let waited = self.list.iter().filter(|s| s.state == Stage::Failed && needs_login(s) && s.host.as_deref() == Some(&host));
                    Then::Retry(waited.map(|s| s.request.clone()).collect())
                }
                Some(_) => message.map_or(Then::Nothing, Then::Fail),
                None => Then::Nothing,
            },
            Reply::Done(_) => Then::Nothing,
            Reply::Failed { request: failed, message, code } => {
                if self.making.take_if(|(asked, _)| *asked == failed).is_some() {
                    return Then::NotMade(if code.as_deref() == Some(NO_CAPACITY) { Unmade::NoneFree } else { Unmade::Refused(message) });
                }
                if self.refuse(&failed) {
                    self.error = Some(message);
                    return Then::Nothing;
                }
                self.deletes.retain(|_, asked| *asked != failed);
                self.logins.retain(|_, l| l.asked != failed);
                self.pushes.retain(|_, p| !matches!(p, Push::Checking(asked) if *asked == failed));
                let start = self.starts.iter().find(|(_, s)| s.message == failed).map(|(request, _)| request.clone());
                match start.and_then(|request| self.list.iter_mut().find(|s| s.request == request)) {
                    Some(s) => {
                        (s.state, s.reason) = (Stage::Failed, Some(message));
                        Then::Nothing
                    }
                    None => Then::Fail(message),
                }
            }
        }
    }
}

pub(crate) fn needs_login(s: &Sandbox) -> bool {
    s.code.as_deref() == Some(AGENT_LOGIN)
}

/// Why Instabox can't take the session the page is about to start.
#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Blocker {
    /// pocketd hasn't said how the account stands yet.
    Checking,
    Connect,
    SignIn(Vec<Login>),
    /// It has no login of this agent's to use.
    Agent,
    Project,
    Attachments,
    /// The machine picked, or the only one a free account may have, has no room.
    Full,
    /// The machine picked is no more; by name.
    Gone(String),
    Unreachable(String),
}

/// Why the session can't go to `on`, or with none picked to the next machine.
pub(crate) fn no_room(machines: &Machines, on: Option<&Picked>) -> Option<Blocker> {
    let Some(on) = on else { return (machines.next.action == Action::Full).then_some(Blocker::Full) };
    match machines.get(&on.id) {
        None => Some(Blocker::Gone(on.name.clone())),
        Some(m) if m.failed => Some(Blocker::Unreachable(on.name.clone())),
        Some(m) => m.full().then_some(Blocker::Full),
    }
}

pub(crate) fn blocker(account: Option<&Account>, no_room: Option<Blocker>, provider: &str, project_here: bool, attachments: bool) -> Option<Blocker> {
    let Some(a) = account else { return Some(Blocker::Checking) };
    let missing: Vec<Login> = [(Login::Claude, a.claude || provider != "claude"), (Login::Github, a.github.is_some())]
        .into_iter()
        .filter_map(|(login, signed_in)| (!signed_in).then_some(login))
        .collect();
    match () {
        _ if !a.connected => Some(Blocker::Connect),
        _ if !["claude", "codex"].contains(&provider) => Some(Blocker::Agent),
        _ if !missing.is_empty() => Some(Blocker::SignIn(missing)),
        _ if no_room.is_some() => no_room,
        _ if !project_here => Some(Blocker::Project),
        _ => attachments.then_some(Blocker::Attachments),
    }
}

pub(crate) fn login_name(login: Login) -> &'static str {
    match login {
        Login::Claude => "Claude Code",
        Login::Github => "GitHub",
    }
}

/// What starting a session does to the machine it goes to: "Joins zoes-1".
pub(crate) fn next_does(next: &Next) -> String {
    let does = match next.action {
        Action::Join => "Joins {}",
        Action::Wake => "Wakes {}",
        Action::Make => "Creates {}",
        Action::Full => "{} is full",
    };
    tf(does, &[&next.name])
}

pub(crate) fn agents_working(m: &Machine) -> String {
    if m.working == 0 { t("no agents working").into() } else { tf("{} of {} agents working", &[&m.working.to_string(), &m.seats.to_string()]) }
}

/// What the user hears of `m`, idle for 12 hours with no session on it and not deleted. A Mac can't pause, so it still costs.
pub(crate) fn kept_line(m: &Machine) -> String {
    match m.work.and_then(work_line) {
        None => t("Zoes couldn\u{2019}t check it for unpushed work, so it stays").into(),
        Some(work) if m.kind() == Kind::Mac => tf("{} not pushed, so it stays on at {}", &[&work, &price(m.hourly)]),
        Some(work) => tf("{} not pushed after 12 hours idle", &[&work]),
    }
}

/// "2 commits and 1 changed file"; none when nothing would be lost.
pub(crate) fn work_line(work: Work) -> Option<String> {
    let count = |n: u32, one: &str, many: &str| (n > 0).then(|| format!("{n} {}", if n == 1 { one } else { many }));
    let parts: Vec<String> = [count(work.commits, "commit", "commits"), count(work.files, "changed file", "changed files")].into_iter().flatten().collect();
    (!parts.is_empty()).then(|| parts.join(" and "))
}

#[cfg(test)]
mod tests {
    use super::{Ask, Blocker, Part, Stage, State, Then, Unmade, Wait, agents_working, blocker, kept_line, next_does, no_room, work_line};
    use agents::Summary;
    use agents::sandbox::{AGENT_LOGIN, Account, Action, Github, Login, Machine, Machines, NO_CAPACITY, Next, Picked, Reply, Sandbox, Size, Work};
    use serde_json::json;

    fn connected() -> Account {
        Account { connected: true, claude: true, github: Some(Github::default()), ..Account::default() }
    }

    fn answer(request: &str, account: Account) -> Reply {
        Reply::Account { request: request.into(), account }
    }

    fn failed(request: &str, message: &str) -> Reply {
        Reply::Failed { request: request.into(), message: message.into(), code: None }
    }

    fn sandbox(request: &str) -> Sandbox {
        Sandbox { request: request.into(), ..Sandbox::default() }
    }

    /// A start that stopped for its agent's sign-in on `h`.
    fn waiting(request: &str) -> Sandbox {
        Sandbox { host: Some("h".into()), state: Stage::Failed, code: Some(AGENT_LOGIN.into()), ..sandbox(request) }
    }

    fn picked(id: &str) -> Picked {
        Picked { id: id.into(), name: format!("{id}-name") }
    }

    fn update(sandbox: Sandbox) -> Reply {
        Reply::Update { request: String::new(), sandbox: Box::new(sandbox) }
    }

    #[test]
    fn a_key_is_saved_by_the_account_it_was_sent_for() {
        let mut s = State::default();
        s.open(Part::Key);
        s.ask("sandbox-1".into(), Ask::Connect);
        assert_eq!(s.apply(answer("", Account::default())), Then::Nothing);
        assert!(s.checking());
        assert_eq!(s.apply(answer("sandbox-1", Account { connected: true, ..Account::default() })), Then::Saved);
        assert_eq!((s.busy(), s.form, s.just_ready), (false, None, false), "two sign-ins are still to come");
    }

    #[test]
    fn the_last_part_makes_it_ready_even_when_every_window_hears_first() {
        let mut s = State::default();
        s.apply(answer("", Account { github: None, ..connected() }));
        s.open(Part::Github);
        s.ask("sandbox-1".into(), Ask::Github);
        s.apply(answer("", connected()));
        assert_eq!((s.apply(answer("sandbox-1", connected())), s.just_ready), (Then::Saved, true));
        s.open(Part::Key);
        s.ask("sandbox-2".into(), Ask::Connect);
        s.apply(answer("sandbox-2", connected()));
        assert!(!s.just_ready, "a key replaced later finishes nothing");
    }

    #[test]
    fn a_refused_key_says_why_and_keeps_its_form() {
        let mut s = State::default();
        s.open(Part::Key);
        s.ask("sandbox-1".into(), Ask::Connect);
        assert_eq!(s.apply(failed("sandbox-1", "Instabox refused the key")), Then::Nothing);
        assert_eq!((s.checking(), s.form, s.error.as_deref()), (false, Some(Part::Key), Some("Instabox refused the key")));
        s.ask("sandbox-2".into(), Ask::Connect);
        assert_eq!(s.error, None);
    }

    #[test]
    fn a_part_is_being_signed_out_of_until_that_is_answered() {
        let mut s = State::default();
        s.ask("sandbox-1".into(), Ask::Forget(Part::Github));
        assert_eq!(s.forgetting(), Some(Part::Github));
        s.apply(answer("sandbox-1", connected()));
        assert_eq!(s.forgetting(), None);
    }

    #[test]
    fn claudes_code_can_be_pasted_again_until_the_sign_in_itself_is_over() {
        let mut s = State::default();
        s.open(Part::Claude);
        s.claude_asked("sandbox-1".into());
        let page = || Reply::ClaudePage { request: "sandbox-1".into(), url: "https://claude.ai/oauth".into() };
        assert_eq!((s.opening(), s.claude_link()), (true, None));
        assert_eq!(s.apply(page()), Then::Open("https://claude.ai/oauth".into()));
        assert_eq!((s.opening(), s.claude_link()), (false, Some("https://claude.ai/oauth")));
        s.claude_code("sandbox-2".into());
        assert!(s.checking());
        s.apply(failed("sandbox-2", "Paste the whole code"));
        assert_eq!((s.wants_code(), s.error.as_deref()), (true, Some("Paste the whole code")));
        s.claude_code("sandbox-3".into());
        s.apply(failed("sandbox-1", "Claude didn\u{2019}t accept this code"));
        assert_eq!((s.wants_code(), s.checking(), s.form), (false, false, Some(Part::Claude)));
        assert_eq!((s.opening(), s.claude_link()), (false, None), "its page takes no more codes");
        s.claude_asked("sandbox-4".into());
        s.claude_code("sandbox-5".into());
        s.apply(Reply::Done("sandbox-5".into()));
        assert!(s.checking(), "the code is handed over, not accepted");
        assert_eq!(s.apply(answer("sandbox-4", connected())), Then::Saved);
    }

    #[test]
    fn a_sign_in_called_off_opens_nothing() {
        let mut s = State::default();
        s.open(Part::Claude);
        s.claude_asked("sandbox-1".into());
        assert!(s.shut());
        assert_eq!(s.apply(Reply::ClaudePage { request: "sandbox-1".into(), url: "https://claude.ai".into() }), Then::Nothing);
        assert!(!s.shut());
    }

    #[test]
    fn a_start_pocketd_refuses_stays_on_show_with_its_spec_to_try_again() {
        let mut s = State::default();
        s.started(sandbox("r1"), "sandbox-1".into(), json!({"project": "/p"}), Some(picked("m3")));
        s.apply(failed("sandbox-1", "Instabox is down"));
        let shown = s.get("r1").unwrap();
        assert_eq!((shown.state, shown.reason.as_deref()), (Stage::Failed, Some("Instabox is down")));
        assert_eq!(s.refused("r1"), Some((&json!({"project": "/p"}), Some(&picked("m3")))));
        s.apply(Reply::List(Vec::new()));
        assert!(s.get("r1").is_some(), "pocketd never had it, so its list says nothing of it");
    }

    #[test]
    fn a_machine_made_is_there_to_pick_before_pocketd_lists_it() {
        let mut s = State::default();
        s.make("sandbox-1".into(), Machine { starting: true, seats: 4, ..Machine::default() });
        assert!(s.is_making());
        assert_eq!(s.apply(Reply::Made { request: "sandbox-1".into(), machine: picked("m2") }), Then::Made(picked("m2")));
        assert!(!s.is_making());
        assert_eq!(s.machines.get("m2").map(|m| (m.starting, m.seats)), Some((true, 4)));
    }

    #[test]
    fn a_machine_that_was_not_made_says_whether_none_was_free() {
        let refused = |code: Option<&str>| {
            let mut s = State::default();
            s.make("sandbox-1".into(), Machine::default());
            let then = s.apply(Reply::Failed { request: "sandbox-1".into(), message: "No L4".into(), code: code.map(Into::into) });
            (then, s.is_making(), s.error)
        };
        assert_eq!(refused(Some(NO_CAPACITY)), (Then::NotMade(Unmade::NoneFree), false, None));
        assert_eq!(refused(None), (Then::NotMade(Unmade::Refused("No L4".into())), false, None));
    }

    #[test]
    fn a_machine_picked_blocks_a_start_only_when_it_cannot_take_it() {
        let m = |id: &str| Machine { id: id.into(), name: format!("{id}-name"), seats: 2, ..Machine::default() };
        let machines = Machines {
            machines: vec![m("free"), Machine { working: 2, ..m("full") }, Machine { failed: true, ..m("lost") }, Machine { starting: true, ..m("new") }],
            next: Next { action: Action::Full, name: String::new() },
            ..Machines::default()
        };
        assert_eq!(no_room(&machines, None), Some(Blocker::Full));
        let on = |id: &str| no_room(&machines, Some(&picked(id)));
        assert_eq!((on("free"), on("new"), on("full")), (None, None, Some(Blocker::Full)));
        assert_eq!(on("lost"), Some(Blocker::Unreachable("lost-name".into())));
        assert_eq!(on("gone"), Some(Blocker::Gone("gone-name".into())), "even when another has its name");
    }

    #[test]
    fn a_machine_kept_past_its_time_is_told_of_once_and_only_when_no_session_can_say_so() {
        let mut s = State::default();
        let m = |kept| Machine { id: "m1".into(), host: Some("h".into()), kept, work: Some(Work { files: 2, commits: 0 }), ..Machine::default() };
        let list = |kept| Reply::Machines(Machines { machines: vec![m(kept)], ..Machines::default() });
        assert_eq!(s.apply(list(true)), Then::Nothing, "known before this app was open");
        s.apply(list(false));
        assert_eq!((s.apply(list(true)), s.apply(list(true))), (Then::KeptMachine("m1".into()), Then::Nothing));
        s.apply(list(false));
        s.apply(Reply::List(vec![Sandbox { host: Some("h".into()), ..sandbox("r1") }]));
        assert_eq!(s.apply(list(true)), Then::Nothing);
        assert_eq!(kept_line(&m(true)), "2 changed files not pushed after 12 hours idle");
        assert_eq!(kept_line(&Machine { os: Some("macos".into()), hourly: 0.5, ..m(true) }), "2 changed files not pushed, so it stays on at $0.50/h");
        assert!(kept_line(&Machine { work: None, ..m(true) }).starts_with("Zoes couldn\u{2019}t check it"));
    }

    #[test]
    fn a_start_pocketd_took_is_retried_there() {
        let mut s = State::default();
        s.started(sandbox("r1"), "sandbox-1".into(), json!({}), None);
        s.apply(update(Sandbox { host: Some("h".into()), ..sandbox("r1") }));
        assert_eq!((s.refused("r1"), s.list.len()), (None, 1));
        s.apply(Reply::List(Vec::new()));
        assert!(s.list.is_empty());
    }

    #[test]
    fn a_start_pocketd_took_unheard_is_listed_once() {
        let mut s = State::default();
        s.started(sandbox("r1"), "sandbox-1".into(), json!({}), None);
        s.apply(Reply::List(vec![sandbox("r1")]));
        assert_eq!((s.list.len(), s.refused("r1")), (1, None));
    }

    #[test]
    fn a_new_look_at_a_sandbox_forgets_the_last_one() {
        let mut s = State::default();
        s.apply(Reply::List(vec![Sandbox { work: Some(Work { files: 0, commits: 0 }), ..sandbox("r1") }]));
        s.looking("r1");
        assert_eq!(s.get("r1").unwrap().work, None);
    }

    #[test]
    fn a_restarted_pocketd_leaves_no_sign_in_or_delete_waiting() {
        let mut s = State::default();
        s.apply(Reply::List(vec![waiting("r1")]));
        s.signing_in("h".into(), "sandbox-1".into());
        s.deleting("r1".into(), "sandbox-2".into(), None);
        s.reconnected();
        assert_eq!(s.wait(s.get("r1").unwrap()), None);
    }

    #[test]
    fn a_start_pocketd_never_took_is_asked_for_again_once_it_is_back() {
        let mut s = State::default();
        for (r, message) in [("lost", "sandbox-1"), ("refused", "sandbox-2"), ("taken", "sandbox-3")] {
            s.started(sandbox(r), message.into(), json!({}), None);
        }
        s.apply(failed("sandbox-2", "Your machine is full"));
        s.apply(Reply::List(vec![sandbox("taken")]));
        assert_eq!(s.reconnected(), ["lost"]);
    }

    #[test]
    fn a_delete_shows_until_the_sandbox_is_gone_or_the_delete_fails() {
        let mut s = State::default();
        s.apply(Reply::List(vec![sandbox("r1"), sandbox("r2")]));
        s.deleting("r1".into(), "sandbox-1".into(), None);
        s.deleting("r2".into(), "sandbox-2".into(), None);
        assert_eq!(s.apply(failed("sandbox-2", "Instabox is down")), Then::Fail("Instabox is down".into()));
        let wait = |s: &State, r: &str| s.wait(&sandbox(r));
        assert_eq!((wait(&s, "r1"), wait(&s, "r2")), (Some(Wait::Close), None));
        s.apply(Reply::List(vec![sandbox("r2")]));
        assert_eq!(wait(&s, "r1"), None);
    }

    #[test]
    fn a_sandbox_is_told_of_once_when_it_becomes_kept() {
        let kept = || Sandbox { kept: true, ..sandbox("r1") };
        let mut s = State::default();
        assert_eq!(s.apply(Reply::List(vec![kept()])), Then::Nothing, "it was kept before this app looked");
        s.apply(update(sandbox("r1")));
        assert_eq!(s.apply(update(kept())), Then::Kept("r1".into()));
        assert_eq!(s.apply(update(kept())), Then::Nothing);
    }

    #[test]
    fn signing_in_on_a_machine_goes_on_with_every_start_that_waited_there() {
        let mut s = State::default();
        let done = |ok| Reply::AgentLoginDone { host: "h".into(), ok, message: Some("It timed out".into()) };
        assert_eq!(s.apply(done(true)), Then::Nothing, "another window's");
        let other = Sandbox { state: Stage::Failed, host: Some("h".into()), ..sandbox("r3") };
        s.apply(Reply::List(vec![waiting("r1"), waiting("r2"), other]));
        s.signing_in("h".into(), "sandbox-1".into());
        assert_eq!((s.wait(s.get("r2").unwrap()), s.wait(s.get("r3").unwrap())), (Some(Wait::Browser(None)), None));
        assert_eq!(s.apply(Reply::AgentLogin { host: "h".into(), url: "https://auth".into() }), Then::Open("https://auth".into()));
        assert_eq!(s.wait(s.get("r2").unwrap()), Some(Wait::Browser(Some("https://auth".into()))));
        assert_eq!(s.apply(done(true)), Then::Retry(vec!["r1".into(), "r2".into()]));
        s.signing_in("h".into(), "sandbox-1".into());
        assert_eq!(s.apply(done(false)), Then::Fail("It timed out".into()));
        s.signing_in("h".into(), "sandbox-2".into());
        assert_eq!(s.apply(failed("sandbox-2", "Codex isn\u{2019}t there")), Then::Fail("Codex isn\u{2019}t there".into()));
        assert_eq!(s.wait(s.get("r1").unwrap()), None, "one that never began is over");
    }

    #[test]
    fn a_folder_on_a_shared_machine_belongs_to_the_session_working_there() {
        let on = |request: &str, project: &str, folder: &str, worktree: &str| Sandbox {
            host: Some("h".into()),
            project: project.into(),
            folder: Some(folder.into()),
            worktree: Some(worktree.into()),
            ..sandbox(request)
        };
        let mut s = State::default();
        s.apply(Reply::List(vec![on("r1", "/p", "/code/p", "/w/1"), on("r2", "/q", "/code/q", "/w/2"), sandbox("r3")]));
        assert_eq!(s.working_in("h", "/w/2").map(|s| s.request.as_str()), Some("r2"));
        assert_eq!((s.working_in("h", "/w/3"), s.working_in("other", "/w/1")), (None, None));
        assert_eq!((s.copied_from("h", "/code/q"), s.copied_from("h", "/w/2")), (Some("/q"), None));
        assert_eq!(s.beside(s.get("r1").unwrap()).count(), 1);
        assert_eq!(s.beside(s.get("r3").unwrap()).count(), 0, "it has no machine yet");
    }

    #[test]
    fn a_start_shows_the_machine_it_joins_or_the_size_of_the_one_it_makes() {
        let spec = json!({"project": "/p", "provider": "claude", "prompt": "", "checkout": {"new": {"name": "x", "branch": "fix"}}});
        let size = |vcpus, chosen| Size { vcpus, mem_mib: 2048 * vcpus, hourly: 0.01, chosen, seats: 2 * vcpus };
        let mut s = State { account: Some(Account { sizes: vec![size(2, false), size(4, true)], ..connected() }), ..State::default() };
        let made = s.starting("r1".into(), &spec, None);
        assert_eq!((made.request.as_str(), made.project.as_str(), made.branch.as_deref(), made.prompt), ("r1", "/p", Some("fix"), None));
        assert_eq!((made.host, made.machine, made.vcpus, made.mem_mib), (None, None, 4, 8192));
        s.machines.next = Next { action: Action::Join, name: "zoes-1".into() };
        s.machines.machines = vec![Machine { name: "zoes-1".into(), host: Some("h".into()), vcpus: 8, ..Machine::default() }];
        let joined = s.starting("r2".into(), &spec, None);
        assert_eq!((joined.host.as_deref(), joined.machine.as_deref(), joined.vcpus), (Some("h"), Some("zoes-1"), 8));
    }

    #[test]
    fn an_agent_beside_a_session_in_its_folder_is_not_that_session() {
        let on = Sandbox { host: Some("h".into()), agent: Some("h/a1".into()), worktree: Some("/w".into()), ..sandbox("r1") };
        let s = State { list: vec![on], ..State::default() };
        assert_eq!(s.of_agent("h/a1").map(|s| s.request.as_str()), Some("r1"));
        assert_eq!((s.of_agent("h/a2"), s.working_in("h", "/w").is_some()), (None, true));
    }

    #[test]
    fn a_closed_session_is_named_by_the_worktree_it_leaves_behind() {
        let at = |request: &str| Sandbox { project: "/p".into(), host: Some("h".into()), worktree: Some(format!("/w/{request}")), ..sandbox(request) };
        let before = [at("r1"), at("r2"), sandbox("never-placed")];
        let mut s = State::default();
        s.apply(Reply::List(vec![at("r2")]));
        assert_eq!(s.closed_since(&before, &[]), [("/p".to_string(), "//h/w/r1".to_string())]);
    }

    #[test]
    fn a_session_that_was_asked_to_close_takes_its_pane_once_it_is_gone() {
        let mut s = State { list: vec![sandbox("r1"), sandbox("r2")], ..State::default() };
        s.deleting("r1".into(), "sandbox-1".into(), Some("h/t1".into()));
        assert!(s.closed_panes().is_empty(), "not closed yet");
        s.apply(Reply::List(vec![sandbox("r2")]));
        assert_eq!(s.closed_panes(), ["h/t1"]);
        assert!(s.closed_panes().is_empty(), "told once");
    }

    #[test]
    fn a_worktree_someone_still_works_in_outlives_a_session_closed_in_it() {
        let at = |request: &str, tree: &str| Sandbox {
            project: "/p".into(),
            host: Some("h".into()),
            agent: Some(format!("h/{request}")),
            worktree: Some(tree.into()),
            ..sandbox(request)
        };
        let agent = |id: &str, cwd: &str| Summary { id: id.into(), cwd: cwd.into(), ..Summary::default() };
        let before = [at("r1", "/w/fix"), at("r2", "/w/fix"), at("r3", "/w/other")];
        let left = |list: &[Sandbox], agents: &[Summary]| State { list: list.to_vec(), ..State::default() }.closed_since(&before, agents).len();
        assert_eq!(left(&before[1..], &[]), 0, "another session is in it");
        assert_eq!(left(&before[2..], &[agent("h/child", "//h/w/fix/src")]), 0, "an agent is in a folder of it");
        assert_eq!(left(&before[2..], &[agent("h/r1", "//h/w/fix"), agent("h/r2", "//h/w/fix")]), 2, "only the closed ones are listed yet");
        assert_eq!(left(&before[2..], &[agent("h/child", "//h/w/fix-2")]), 2, "the agent is in a worktree named alike");
        assert_eq!(left(&[], &[agent("h/child", "//h/w/fix")]), 3, "the machine went with its last session");
    }

    #[test]
    fn a_late_answer_leaves_the_form_opened_since_alone() {
        let mut s = State::default();
        s.open(Part::Key);
        s.ask("sandbox-1".into(), Ask::Connect);
        s.open(Part::Github);
        assert_eq!(s.apply(answer("sandbox-1", Account { connected: true, ..Account::default() })), Then::Nothing);
        assert_eq!((s.form, Part::Key.done(s.account.as_ref())), (Some(Part::Github), true));
    }

    #[test]
    fn a_session_pushed_first_goes_only_once_a_new_look_finds_nothing_left() {
        let mut s = State::default();
        let looked = |id: &str, work| Reply::Update { request: id.into(), sandbox: Box::new(Sandbox { work, ..sandbox("r1") }) };
        let push = |s: &mut State| {
            s.push_asked("r1".into());
            assert!(!s.push_turn("r1", false), "its turn hasn't begun");
            assert!(!s.push_turn("r1", true));
            assert!(!s.push_turn("r1", true), "it is still at it");
            assert!(s.push_turn("r1", false));
            s.push_checked("r1".into(), "sandbox-1".into());
            assert!(s.pushing().is_empty());
        };
        s.apply(Reply::List(vec![sandbox("r1")]));
        push(&mut s);
        assert_eq!(s.apply(looked("", Some(Work::default()))), Then::Nothing, "not the look it asked for");
        assert_eq!(s.apply(looked("sandbox-1", Some(Work::default()))), Then::Close("r1".into()));
        push(&mut s);
        let left = s.apply(looked("sandbox-1", Some(Work { files: 0, commits: 1 })));
        assert_eq!((left, s.wait(&sandbox("r1"))), (Then::Fail("1 commit still not on GitHub, so the session stays open".into()), None));
        push(&mut s);
        assert!(matches!(s.apply(looked("sandbox-1", None)), Then::Fail(_)), "nobody knows, so nothing goes");
        push(&mut s);
        assert_eq!(s.apply(failed("sandbox-1", "Offline")), Then::Fail("Offline".into()));
        assert_eq!(s.wait(&sandbox("r1")), None);
    }

    #[test]
    fn a_session_needs_the_account_then_its_own_agents_login_and_githubs() {
        let on = |a: &Account, provider: &str| blocker(Some(a), None, provider, true, false);
        assert_eq!(blocker(None, None, "claude", true, false), Some(Blocker::Checking));
        assert_eq!(on(&Account::default(), "claude"), Some(Blocker::Connect));
        let bare = Account { connected: true, ..Account::default() };
        assert_eq!(on(&bare, "claude"), Some(Blocker::SignIn(vec![Login::Claude, Login::Github])));
        assert_eq!(on(&bare, "codex"), Some(Blocker::SignIn(vec![Login::Github])));
        assert_eq!(on(&connected(), "cursor"), Some(Blocker::Agent));
        assert_eq!(on(&connected(), "claude"), None);
    }

    #[test]
    fn a_full_machine_a_project_elsewhere_or_files_attached_keep_a_session_off_instabox() {
        let on = |action, here, files| {
            let next = Next { action, name: "zoes-1".into() };
            blocker(Some(&connected()), no_room(&Machines { next, ..Machines::default() }, None), "claude", here, files)
        };
        assert_eq!(on(Action::Full, true, false), Some(Blocker::Full));
        assert_eq!(on(Action::Join, false, false), Some(Blocker::Project));
        assert_eq!(on(Action::Join, true, true), Some(Blocker::Attachments));
        assert_eq!(on(Action::Wake, true, false), None);
    }

    #[test]
    fn a_start_says_what_it_does_to_which_machine_and_how_busy_that_is() {
        let does = |action| next_does(&Next { action, name: "zoes-2".into() });
        assert_eq!([does(Action::Join), does(Action::Wake)], ["Joins zoes-2", "Wakes zoes-2"]);
        assert_eq!([does(Action::Make), does(Action::Full)], ["Creates zoes-2", "zoes-2 is full"]);
        let m = |working| agents_working(&Machine { working, seats: 8, ..Machine::default() });
        assert_eq!([m(0), m(3)], ["no agents working", "3 of 8 agents working"]);
    }

    #[test]
    fn unpushed_work_is_counted_in_words() {
        let line = |commits, files| work_line(Work { files, commits });
        assert_eq!(line(2, 1).as_deref(), Some("2 commits and 1 changed file"));
        assert_eq!(line(0, 3).as_deref(), Some("3 changed files"));
        assert_eq!(line(0, 0), None);
    }
}
