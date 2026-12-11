//! Handing a session off from one machine to another: what the destination must have first, packing the worktree on
//! the source, placing it on the destination, carrying the conversation, and the summary a session starts from when
//! its conversation can't move.

pub mod checks;
pub mod pack;
pub mod place;
pub mod prepare;
pub mod summary;
pub mod transcript;

use hosts::remote::{Client, Entry, PORTABLE};
use std::io;
use std::path::Path;
use std::sync::OnceLock;
use std::time::{Duration, UNIX_EPOCH};

pub use git::Output;

/// What a handoff does on a machine, the source or the destination: run commands and read and write files there.
/// Every path is that machine's.
pub trait Host: Send + Sync {
    /// Runs `argv` in `cwd` with `env` set on top of the machine's own.
    fn exec(&self, cwd: &str, argv: &[&str], env: &[(&str, &str)], timeout: Duration) -> io::Result<Output>;
    /// The whole file at `path`.
    fn read(&self, path: &str) -> io::Result<Vec<u8>>;
    fn write(&self, path: &str, data: &[u8]) -> io::Result<()>;
    /// Adds what zstd `frame` decodes to at the end of the file at `path`.
    fn append_frame(&self, path: &str, frame: &[u8]) -> io::Result<()>;
    fn mkdir(&self, path: &str) -> io::Result<()>;
    /// The size of the file at `path`, `None` when nothing is there.
    fn size(&self, path: &str) -> io::Result<Option<u64>>;
    fn remove(&self, path: &str) -> io::Result<()>;
    /// The folder's entries; one that is a link says what it leads to.
    fn list(&self, dir: &str) -> io::Result<Vec<Entry>>;
    /// `path` with its links resolved, in `/` form.
    fn realpath(&self, path: &str) -> io::Result<String>;
    /// The first file under `roots` whose name matches the glob `name`, following links; its path starts with its
    /// root as given. A root that isn't there is skipped.
    fn find(&self, roots: &[String], name: &str) -> io::Result<Option<String>>;
    /// Variable `name` as the machine's commands see it.
    fn env(&self, name: &str) -> io::Result<Option<String>>;
    fn home(&self) -> io::Result<String>;
    /// The home every channel on the host shares, which holds its worktrees.
    fn shared(&self) -> io::Result<String>;
}

/// The host's pocketd sets `env` and reads at an offset only with `PORTABLE`; an older one ignores both, which would run
/// git on the worktree's own index and repeat a file's start.
fn portable(c: &Client) -> io::Result<()> {
    if c.caps()?.iter().any(|cap| cap == PORTABLE) { Ok(()) } else { Err(io::Error::other(format!("Zoes on {} needs an update", c.id()))) }
}

impl Host for Client {
    fn exec(&self, cwd: &str, argv: &[&str], env: &[(&str, &str)], timeout: Duration) -> io::Result<Output> {
        if !env.is_empty() {
            portable(self)?;
        }
        self.exec_env(cwd, argv, env, None, timeout)
    }

    // fs.read answers with at most `MAX_READ` bytes, so a bigger file comes over in parts.
    fn read(&self, path: &str) -> io::Result<Vec<u8>> {
        read_in_parts(
            &|offset| {
                if offset > 0 {
                    portable(self)?;
                }
                self.read_at(path, offset, git::MAX_READ)
            },
            path,
        )
    }

    fn write(&self, path: &str, data: &[u8]) -> io::Result<()> {
        Client::write(self, path, data, false)
    }

    fn append_frame(&self, path: &str, frame: &[u8]) -> io::Result<()> {
        hosts::remote::Client::append_frame(self, path, frame)
    }

    fn mkdir(&self, path: &str) -> io::Result<()> {
        hosts::remote::Client::mkdir(self, path, true)
    }

    fn size(&self, path: &str) -> io::Result<Option<u64>> {
        Ok(git::Exec::stat(self, path)?.map(|s| s.size))
    }

    fn remove(&self, path: &str) -> io::Result<()> {
        hosts::remote::Client::remove(self, path, false)
    }

    fn list(&self, dir: &str) -> io::Result<Vec<Entry>> {
        Client::list(self, dir)
    }

    fn realpath(&self, path: &str) -> io::Result<String> {
        Client::realpath(self, path)
    }

    fn find(&self, roots: &[String], name: &str) -> io::Result<Option<String>> {
        Client::find(self, &roots.iter().map(String::as_str).collect::<Vec<_>>(), name)
    }

    fn env(&self, name: &str) -> io::Result<Option<String>> {
        Ok(Client::env(self, &[name])?.remove(name))
    }

    fn home(&self) -> io::Result<String> {
        hosts::remote::Client::home(self)
    }

    fn shared(&self) -> io::Result<String> {
        self.shared_dir()
    }
}

/// The file at `path`, read in parts by `read_at`, which gives what follows an offset and the file's whole size.
fn read_in_parts(read_at: &dyn Fn(u64) -> io::Result<(Vec<u8>, u64)>, path: &str) -> io::Result<Vec<u8>> {
    let (mut data, size) = read_at(0)?;
    while (data.len() as u64) < size {
        let (part, _) = read_at(data.len() as u64)?;
        // Nothing more before `size` is a file that shrank.
        if part.is_empty() {
            return Err(io::Error::other(format!("{path} stopped at {} of {size} bytes", data.len())));
        }
        data.extend_from_slice(&part);
    }
    Ok(data)
}

/// The `PATH` the user's login shell sets. An app opened from the Finder has only launchd's, which leaves out where
/// `claude` and `codex` are installed.
fn login_path() -> Option<&'static str> {
    static PATH: OnceLock<Option<String>> = OnceLock::new();
    // A profile that hangs leaves the app's own PATH, rather than every step on this Mac waiting on it.
    let printed = || daemon::run_login_until(&["printenv", "PATH"], "/", "", |line| line.starts_with('/'), Duration::from_secs(10));
    PATH.get_or_init(|| printed().ok().and_then(|out| out.lines().map(str::trim).rfind(|l| !l.is_empty()).map(String::from))).as_deref()
}

/// This machine as a `Host`, with `home` as `HOME` for what it runs.
pub struct Local {
    pub home: String,
    /// Anywhere's shared home here, which holds its worktrees and accounts.
    pub shared: String,
    /// An environment variable's value here; a test gives its own.
    pub var: fn(&str) -> Option<String>,
}

impl Host for Local {
    fn exec(&self, cwd: &str, argv: &[&str], env: &[(&str, &str)], _: Duration) -> io::Result<Output> {
        // As pocketd's exec does.
        if !Path::new(cwd).is_absolute() {
            return Err(io::Error::other("paths must be absolute"));
        }
        let argv = match git::guarded(cwd, argv) {
            Ok(guarded) => guarded,
            Err(refused) => return Ok(refused),
        };
        let (program, args) = argv.split_first().ok_or_else(|| io::Error::new(io::ErrorKind::InvalidInput, "no command"))?;
        #[cfg(windows)]
        let program = &daemon::found(program, std::env::var("PATH").ok().as_deref());
        let mut cmd = daemon::command(program);
        if cfg!(target_os = "macos")
            && let Some(path) = login_path()
        {
            cmd.env("PATH", path);
        }
        let out = cmd.args(args).env("HOME", &self.home).envs(env.iter().copied()).current_dir(cwd).output()?;
        Ok(Output { code: out.status.code().unwrap_or(-1), stdout: out.stdout, stderr: out.stderr })
    }

    fn read(&self, path: &str) -> io::Result<Vec<u8>> {
        std::fs::read(path)
    }

    fn write(&self, path: &str, data: &[u8]) -> io::Result<()> {
        std::fs::write(path, data)
    }

    fn append_frame(&self, path: &str, frame: &[u8]) -> io::Result<()> {
        use std::io::Write;
        std::fs::OpenOptions::new().append(true).open(path)?.write_all(&zstd::decode_all(frame)?)
    }

    fn mkdir(&self, path: &str) -> io::Result<()> {
        std::fs::create_dir_all(path)
    }

    fn size(&self, path: &str) -> io::Result<Option<u64>> {
        Ok(std::fs::metadata(path).ok().map(|m| m.len()))
    }

    fn remove(&self, path: &str) -> io::Result<()> {
        std::fs::remove_file(path)
    }

    fn list(&self, dir: &str) -> io::Result<Vec<Entry>> {
        let mut entries = Vec::new();
        for e in std::fs::read_dir(dir)? {
            let e = e?;
            let link = e.file_type()?.is_symlink();
            let Ok(meta) = std::fs::metadata(e.path()) else { continue };
            let mtime = meta.modified().ok().and_then(|t| t.duration_since(UNIX_EPOCH).ok()).map_or(0, |d| d.as_millis() as i64);
            entries.push(Entry { name: e.file_name().to_string_lossy().into(), dir: meta.is_dir(), link, size: meta.len(), mtime, ignored: false });
        }
        Ok(entries)
    }

    fn realpath(&self, path: &str) -> io::Result<String> {
        let real = std::fs::canonicalize(path)?.to_string_lossy().into_owned();
        if !cfg!(windows) {
            return Ok(real);
        }
        // Windows gives the verbatim `\\?\C:\…`, which git reads as a host name.
        Ok(real.strip_prefix(r"\\?\").unwrap_or(&real).replace('\\', "/"))
    }

    fn find(&self, roots: &[String], name: &str) -> io::Result<Option<String>> {
        let mut seen = Vec::new();
        Ok(roots.iter().find_map(|root| found_under(root, name, &mut seen)))
    }

    fn env(&self, name: &str) -> io::Result<Option<String>> {
        Ok((self.var)(name))
    }

    fn home(&self) -> io::Result<String> {
        Ok(self.home.clone())
    }

    fn shared(&self) -> io::Result<String> {
        Ok(self.shared.clone())
    }
}

/// The first file under `dir` whose name matches `glob`, following links but never into a folder in `seen`, which
/// holds the real paths already searched.
fn found_under(dir: &str, glob: &str, seen: &mut Vec<std::path::PathBuf>) -> Option<String> {
    let real = std::fs::canonicalize(dir).ok()?;
    if seen.contains(&real) {
        return None;
    }
    seen.push(real);
    let mut dirs = Vec::new();
    for e in std::fs::read_dir(dir).ok()?.flatten() {
        let (name, path) = (e.file_name().to_string_lossy().into_owned(), format!("{dir}/{}", e.file_name().to_string_lossy()));
        match std::fs::metadata(&path) {
            Ok(m) if m.is_dir() => dirs.push(path),
            Ok(m) if m.is_file() && matches_glob(glob, &name) => return Some(path),
            _ => {}
        }
    }
    dirs.iter().find_map(|d| found_under(d, glob, seen))
}

/// Whether `name` matches `glob`, in which `*` stands for any run of characters. A transcript's glob has no other
/// wildcard: `transcript::find` lets no `?` or `[` into the id.
fn matches_glob(glob: &str, name: &str) -> bool {
    match glob.split_once('*') {
        None => glob == name,
        Some((head, rest)) => {
            name.strip_prefix(head).is_some_and(|tail| (0..=tail.len()).filter(|&i| tail.is_char_boundary(i)).any(|i| matches_glob(rest, &tail[i..])))
        }
    }
}

/// How long one command on the host may take; a fetch of a large bundle is the slowest.
pub const TIMEOUT: Duration = Duration::from_secs(120);

/// The handoff's steps in the order they run, as the progress sheet lists them.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Step {
    /// Clone the project on a Boat machine, or seed it from the source's history when the clone is refused.
    CloneProject,
    /// Write the files git ignores that the project's copy set names into the worktree.
    CopyFiles,
    /// Run the repo's own setup in the worktree.
    Setup,
    /// Wait for the agent to be signed in on the machine.
    SignIn,
    /// Interrupt the agent's turn.
    Stop,
    Pack,
    Send,
    Worktree,
    Conversation,
    Start,
    /// The host's session is up with its conversation.
    Check,
}

/// `prepare`: what a Boat machine needs first, from `prepare::plan`; `in_worktree`: what it does once the worktree is
/// there, `prepare::IN_WORKTREE` for a Boat machine; `working`: the agent is mid-turn; `conversation`: its conversation
/// moves, else a new session starts from a summary.
pub fn steps(prepare: &[Step], in_worktree: &[Step], working: bool, conversation: bool) -> Vec<Step> {
    let mut list = prepare.to_vec();
    if working {
        list.push(Step::Stop);
    }
    list.extend([Step::Pack, Step::Send, Step::Worktree]);
    list.extend_from_slice(in_worktree);
    if conversation {
        list.push(Step::Conversation);
    }
    list.push(Step::Start);
    if conversation {
        list.push(Step::Check);
    }
    list
}

impl Step {
    pub fn label(self, host: &str, agent: &str, repo: &str) -> String {
        match self {
            Step::CloneProject => format!("Clone {repo} on {host}"),
            Step::CopyFiles => "Copy .env files".into(),
            Step::Setup => "Run setup".into(),
            Step::SignIn => format!("Sign in {agent} on {host}"),
            Step::Stop => "Stop this turn".into(),
            Step::Pack => "Pack the code".into(),
            Step::Send => format!("Send to {host}"),
            Step::Worktree => "Make the worktree".into(),
            Step::Conversation => "Bring the conversation".into(),
            Step::Start => format!("Start {agent}"),
            Step::Check => "Check the history".into(),
        }
    }
}

/// The agents whose conversation moves to another machine: their transcripts are files, and they fork from one.
pub fn carries_conversation(provider: &str) -> bool {
    matches!(provider, "claude" | "codex")
}

/// Why `provider`'s session with `conversation` (its provider session id) can't continue on a host; `None` when it can.
pub fn why_not(provider: &str, agent: &str, conversation: Option<&str>) -> Option<String> {
    if conversation.is_none() {
        return Some("Zoes didn’t start this session, so it can’t read the conversation.".into());
    }
    (!carries_conversation(provider)).then(|| format!("{agent}’s conversation can’t move to another machine yet."))
}

/// `s` as one shell word.
pub fn quoted(s: &str) -> String {
    format!("'{}'", s.replace('\'', r"'\''"))
}

/// Runs `argv` on `host` in `cwd`, or its home when `cwd` is empty; its stdout, trimmed, or what it printed on failure.
pub(crate) fn run(host: &dyn Host, cwd: &str, argv: &[&str]) -> Result<String, String> {
    run_with(host, cwd, &[], argv)
}

/// `run` with `env` set for the command.
pub(crate) fn run_with(host: &dyn Host, cwd: &str, env: &[(&str, &str)], argv: &[&str]) -> Result<String, String> {
    run_for(host, cwd, env, argv, TIMEOUT)
}

/// `run_with`, for a command that may take longer than `TIMEOUT`.
pub(crate) fn run_for(host: &dyn Host, cwd: &str, env: &[(&str, &str)], argv: &[&str], timeout: Duration) -> Result<String, String> {
    let home;
    let cwd = if cwd.is_empty() {
        home = host.home().map_err(|e| e.to_string())?;
        home.as_str()
    } else {
        cwd
    };
    let out = host.exec(cwd, argv, env, timeout).map_err(|e| e.to_string())?;
    if out.success() {
        Ok(String::from_utf8_lossy(&out.stdout).trim().to_string())
    } else {
        let err = String::from_utf8_lossy(&out.stderr).trim().to_string();
        Err(if err.is_empty() { format!("{} failed", argv.join(" ")) } else { err })
    }
}

#[cfg(test)]
pub(crate) mod testing {
    use super::Local;
    use std::path::Path;
    use std::process::Command;

    /// A machine that is a folder on this Mac: commands run here, with `home` as their home.
    pub fn folder(home: &str) -> Local {
        Local { home: home.into(), shared: format!("{home}/.zoes"), var: |_| None }
    }

    /// The Mac that `repos` made the clone `mac` on, as a machine.
    pub fn mac_of(mac: &str) -> Local {
        folder(Path::new(mac).parent().unwrap().to_str().unwrap())
    }

    pub fn scratch(name: &str) -> std::path::PathBuf {
        let dir = std::env::temp_dir().join(format!("handoff-{name}-{}", std::process::id()));
        _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        // As `realpath` names it, so the paths a step gives back compare equal.
        super::Host::realpath(&folder(""), dir.to_str().unwrap()).unwrap().into()
    }

    pub fn git(dir: &Path, args: &[&str]) -> String {
        let out = Command::new("git")
            .args(["-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main"])
            .args(args)
            .current_dir(dir)
            .output()
            .unwrap();
        assert!(out.status.success(), "git {args:?}: {}", String::from_utf8_lossy(&out.stderr));
        String::from_utf8_lossy(&out.stdout).trim().to_string()
    }

    /// An origin with one commit, a Mac clone of it on `branch` with a commit not pushed, and a host clone at `host_home/code/app`.
    pub fn repos(name: &str, branch: &str) -> (std::path::PathBuf, String, String) {
        let root = scratch(name);
        let origin = root.join("origin.git");
        std::fs::create_dir_all(&origin).unwrap();
        git(&origin, &["init", "-q", "--bare"]);
        let mac = root.join("mac/app");
        std::fs::create_dir_all(&mac).unwrap();
        git(&mac, &["init", "-q"]);
        std::fs::write(mac.join("a.txt"), "one\n").unwrap();
        git(&mac, &["add", "."]);
        git(&mac, &["commit", "-qm", "first"]);
        git(&mac, &["remote", "add", "origin", origin.to_str().unwrap()]);
        git(&mac, &["push", "-q", "origin", "main"]);
        git(&mac, &["checkout", "-qb", branch]);
        std::fs::write(mac.join("a.txt"), "two\n").unwrap();
        git(&mac, &["commit", "-qam", "second"]);
        let host_home = root.join("host");
        std::fs::create_dir_all(host_home.join("code")).unwrap();
        git(&host_home.join("code"), &["clone", "-q", origin.to_str().unwrap(), "app"]);
        (root.clone(), mac.to_str().unwrap().into(), host_home.to_str().unwrap().into())
    }
}

#[cfg(test)]
mod tests {
    use super::{Host, Step, matches_glob, read_in_parts, steps, why_not};
    use crate::testing::{folder, scratch};
    use std::time::Duration;

    #[test]
    fn a_file_read_in_parts_comes_back_whole_and_one_that_shrinks_says_how_far_it_got() {
        let body: Vec<u8> = (0..5 * 7 + 3).map(|i| i as u8).collect();
        let part = |file: &[u8], said: usize, offset: u64| Ok((file.iter().skip(offset as usize).take(7).copied().collect(), said as u64));
        assert_eq!(read_in_parts(&|o| part(&body, body.len(), o), "big").unwrap(), body);
        let err = read_in_parts(&|o| part(&body, body.len() + 10, o), "big").unwrap_err();
        assert!(err.to_string().contains(&format!("big stopped at {} of {}", body.len(), body.len() + 10)), "{err}");
    }

    #[test]
    fn a_glob_star_stands_for_any_run_but_the_rest_must_match() {
        assert!(matches_glob("rollout-*-th1.jsonl", "rollout-2026-11-21T10-00-00-th1.jsonl"));
        assert!(matches_glob("abc.jsonl", "abc.jsonl"));
        assert!(!matches_glob("rollout-*-th1.jsonl", "rollout-x-th12.jsonl"));
        assert!(!matches_glob("abc.jsonl", "xabc.jsonl"));
    }

    #[test]
    #[cfg(unix)]
    fn a_search_here_skips_what_is_not_a_regular_file() {
        let dir = scratch("find-fifo");
        let root = dir.to_str().unwrap();
        assert!(std::process::Command::new("mkfifo").arg(dir.join("t.jsonl")).status().unwrap().success());
        std::fs::create_dir_all(dir.join("b")).unwrap();
        std::fs::write(dir.join("b/t.jsonl"), "{}").unwrap();
        assert_eq!(folder(root).find(&[root.to_string()], "t.jsonl").unwrap(), Some(format!("{root}/b/t.jsonl")));
    }

    #[test]
    fn a_command_here_gets_the_env_it_is_given() {
        let dir = scratch("env");
        let home = dir.to_str().unwrap();
        let (program, script) = if cfg!(windows) { ("cmd", vec!["/C", "echo %PICK%"]) } else { ("sh", vec!["-c", "printf \"$PICK\""]) };
        let argv: Vec<&str> = std::iter::once(program).chain(script).collect();
        let out = folder(home).exec(home, &argv, &[("PICK", "given")], Duration::from_secs(10)).unwrap();
        assert_eq!(String::from_utf8_lossy(&out.stdout).trim(), "given");
    }

    #[test]
    fn a_working_agent_is_stopped_first_and_only_a_moved_conversation_is_checked() {
        assert_eq!(steps(&[], &[], true, true), vec![Step::Stop, Step::Pack, Step::Send, Step::Worktree, Step::Conversation, Step::Start, Step::Check]);
        assert_eq!(steps(&[], &[], false, false), vec![Step::Pack, Step::Send, Step::Worktree, Step::Start]);
    }

    #[test]
    fn a_boat_machines_preparing_comes_before_the_turn_is_stopped() {
        let prepare = [Step::CloneProject, Step::SignIn];
        assert_eq!(
            steps(&prepare, &[Step::CopyFiles, Step::Setup], true, false),
            vec![Step::CloneProject, Step::SignIn, Step::Stop, Step::Pack, Step::Send, Step::Worktree, Step::CopyFiles, Step::Setup, Step::Start]
        );
    }

    #[test]
    fn only_claude_and_codex_with_a_conversation_carry_it() {
        assert_eq!(why_not("claude", "Claude Code", Some("abc")), None);
        assert_eq!(why_not("codex", "Codex", Some("abc")), None);
        assert!(why_not("grok", "Grok", Some("abc")).unwrap().contains("Grok"));
        assert!(why_not("claude", "Claude Code", None).unwrap().contains("didn’t start"));
    }
}
