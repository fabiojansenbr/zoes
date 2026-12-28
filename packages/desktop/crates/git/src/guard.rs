//! Keeps a repository's own config from running programs when Zoes runs git in it. A folder someone sent
//! brings its `.git/config` and hooks, and git runs what they name (`core.fsmonitor`, a `filter.*` driver, an
//! external diff, a textconv, `core.sshCommand`, a credential helper, a hook) when Zoes reads it, creates a
//! worktree in it or fetches it. Every local `git` goes through [`argv`], and the pocketd on a remote host does
//! the same for what it is asked to run.
//!
//! Only the system and global config are trusted. A key the repo's config sets is replaced by the trusted value
//! of the same key, or by what git does when it is unset. What the user asks for by name (`ACTIONS`) is theirs to
//! run with the repo's hooks and filters.

use crate::runner::{Output, local_exec};
use std::collections::HashMap;
use std::sync::{LazyLock, Mutex};
use std::time::{Duration, Instant};

/// The keys whose value git runs, or that let it run something else, and that a repo's config can set. Names are
/// lowercase as git prints them, but for the subsection. The filter drivers and the others with a subsection are
/// named by the repo, so they are found in its config rather than listed for `-c`.
const KEYS: &str = r"^(core\.(fsmonitor|sshcommand|gitproxy|askpass|editor|pager|alternaterefscommand)|sequence\.editor|pager\..+|credential\.(.+\.)?helper|remote\..+\.uploadpack|gpg\.(.+\.)?program|gpg\.ssh\.defaultkeycommand|diff\.external|diff\..+\.(command|textconv)|merge\..+\.driver|filter\..+\.(clean|smudge|process))$";

/// How long a tree's config is believed: one refresh reads a tree in well under it, the next one asks again.
const FRESH: Duration = Duration::from_secs(1);

/// What the user asks for by name, and so runs with the repo's own hooks, filters and remote programs: staging
/// through a clean filter such as git-crypt's must encrypt, a push must use the repo's ssh identity, a commit must
/// run its hooks. Everything else Zoes runs on its own, and none of it runs the repo's programs.
const ACTIONS: &[&str] = &["add", "commit", "push", "restore", "checkout", "clean", "stash", "rm"];

/// Subcommands that take `--upload-pack`, which git reads before `remote.<name>.uploadpack` as the first value
/// given wins there, so `-c` can't replace the repo's.
const TRANSPORTS: &[&str] = &["fetch", "pull", "ls-remote", "clone"];

const DIFFS: &[&str] = &["diff", "show", "log"];

const TAKES_VALUE: &[&str] = &["-C", "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env"];

#[derive(Clone, Debug, PartialEq)]
struct Entry {
    scope: String,
    key: String,
    value: String,
}

type Cache = HashMap<String, (Instant, Vec<Entry>)>;

static CACHE: LazyLock<Mutex<Cache>> = LazyLock::new(Mutex::default);

/// `argv`, which starts with `git`, with the repo's config kept from running anything. The `Err` is what git said
/// about a folder it can't read the config of, which the command would have said too.
pub fn argv(cwd: &str, argv: &[&str]) -> Result<Vec<String>, Output> {
    let owned = || argv.iter().map(|a| (*a).to_string()).collect();
    if argv.first() != Some(&"git") {
        return Ok(owned());
    }
    let Some(sub) = subcommand(argv) else { return Ok(owned()) };
    let entries = config(&dir_of(cwd, &argv[1..sub]))?;
    Ok(arrange(argv, sub, &overrides(&entries)))
}

fn dir_of(cwd: &str, options: &[&str]) -> String {
    let mut dir = std::path::PathBuf::from(cwd);
    let mut i = 0;
    while i < options.len() {
        if options[i] == "-C" {
            if let Some(to) = options.get(i + 1) {
                dir = dir.join(to);
            }
            i += 1;
        }
        i += 1;
    }
    dir.to_string_lossy().into_owned()
}

fn subcommand(argv: &[&str]) -> Option<usize> {
    let mut i = 1;
    while let Some(a) = argv.get(i) {
        if !a.starts_with('-') {
            return Some(i);
        }
        i += if TAKES_VALUE.contains(a) { 2 } else { 1 };
    }
    None
}

fn config(dir: &str) -> Result<Vec<Entry>, Output> {
    let now = Instant::now();
    if let Some((at, entries)) = CACHE.lock().ok().and_then(|c| c.get(dir).cloned())
        && now.duration_since(at) < FRESH
    {
        return Ok(entries);
    }
    let out = local_exec("", &["git", "-C", dir, "config", "-z", "--show-scope", "--get-regexp", KEYS], None).map_err(|e| Output {
        code: -1,
        stderr: e.to_string().into_bytes(),
        ..Output::default()
    })?;
    let entries = match out.code {
        0 => parse(&out.stdout),
        // No key matched.
        1 => Vec::new(),
        _ => return Err(out),
    };
    if let Ok(mut cache) = CACHE.lock() {
        cache.retain(|_, (at, _)| now.duration_since(*at) < FRESH * 60);
        cache.insert(dir.to_string(), (now, entries.clone()));
    }
    Ok(entries)
}

/// `scope NUL key NL value NUL` for each entry; a key set with no value has no NL.
fn parse(raw: &[u8]) -> Vec<Entry> {
    let text = String::from_utf8_lossy(raw);
    let parts: Vec<&str> = text.split('\0').collect();
    parts
        .as_chunks::<2>()
        .0
        .iter()
        .map(|[scope, rest]| {
            let (key, value) = rest.split_once('\n').unwrap_or((rest, "true"));
            Entry { scope: (*scope).to_string(), key: key.to_string(), value: value.to_string() }
        })
        .collect()
}

fn trusted(scope: &str) -> bool {
    matches!(scope, "system" | "global")
}

/// A boolean git reads as true, which for `core.fsmonitor` is its own daemon rather than a program.
fn builtin(value: &str) -> bool {
    matches!(value.to_ascii_lowercase().as_str(), "true" | "yes" | "on" | "1")
}

/// What git does with the key when nothing sets it.
fn unset(key: &str) -> &'static str {
    match key.rsplit('.').next().unwrap_or_default() {
        "fsmonitor" => "false",
        "sshcommand" => "ssh",
        "uploadpack" => "git-upload-pack",
        _ => "",
    }
}

/// A key git reads the first value of, so the repo's beats a `-c`.
fn first_wins(key: &str) -> bool {
    key.starts_with("remote.") || key == "core.gitproxy"
}

/// A key that adds to one list with every other such key that matches the URL: the repo's value runs next to the
/// user's, so an empty value, which clears the whole list, comes before every trusted one.
fn is_list(key: &str) -> bool {
    key.starts_with("credential.")
}

/// The keys whose effective value comes from the repo, each with what to run git with instead: the last trusted
/// value of that key, else what git does when it is unset. A filter with no driver left isn't required, or git
/// refuses the file.
fn overrides(entries: &[Entry]) -> Vec<(String, String)> {
    let mut keys: Vec<&str> = Vec::new();
    for e in entries {
        if !keys.contains(&e.key.as_str()) {
            keys.push(&e.key);
        }
    }
    let mut out = Vec::new();
    let mut cleared = false;
    for key in keys {
        let mine: Vec<&Entry> = entries.iter().filter(|e| e.key == key).collect();
        if is_list(key) {
            let lists = || entries.iter().filter(|e| is_list(&e.key));
            if !cleared && !lists().all(|e| trusted(&e.scope)) {
                cleared = true;
                out.push(("credential.helper".to_string(), String::new()));
                out.extend(lists().filter(|e| trusted(&e.scope)).map(|e| (e.key.clone(), e.value.clone())));
            }
            continue;
        }
        let Some(last) = (if first_wins(key) { mine.first() } else { mine.last() }) else { continue };
        let fsmonitor = key == "core.fsmonitor";
        if trusted(&last.scope) || (fsmonitor && builtin(&last.value)) {
            continue;
        }
        let kept = mine.iter().rev().find(|e| trusted(&e.scope));
        if key == "core.gitproxy" {
            // The proxy runs for `git://` remotes only, and `-c` can't empty it, so those are turned off.
            out.push(("protocol.git.allow".to_string(), "never".to_string()));
            continue;
        }
        out.push((key.to_string(), kept.map_or(unset(key), |e| e.value.as_str()).to_string()));
        if kept.is_none()
            && let Some((driver, _)) = key.strip_prefix("filter.").and_then(|k| k.rsplit_once('.'))
        {
            out.push((format!("filter.{driver}.required"), "false".to_string()));
        }
    }
    out
}

/// `argv` with `-c` for what to run git with instead, and unless the user asked for it by name, no hooks and no
/// external diff or textconv.
fn arrange(argv: &[&str], sub: usize, instead: &[(String, String)]) -> Vec<String> {
    let own = !ACTIONS.contains(&argv[sub]);
    let mut config = vec![("log.showSignature".to_string(), "false".to_string()), ("protocol.ext.allow".to_string(), "never".to_string())];
    if own {
        config.push(("core.hooksPath".to_string(), "/dev/null".to_string()));
    }
    let (remote, instead): (Vec<_>, Vec<_>) = instead.iter().partition(|(k, _)| k.starts_with("remote."));
    config.extend(instead.into_iter().filter(|(k, _)| own || k == "core.fsmonitor").cloned());
    let mut out = vec!["git".to_string()];
    for (key, value) in config {
        out.extend(["-c".to_string(), format!("{key}={value}")]);
    }
    out.extend(argv[1..=sub].iter().map(|a| (*a).to_string()));
    if own
        && TRANSPORTS.contains(&argv[sub])
        && let Some((_, program)) = remote.first()
    {
        out.push(format!("--upload-pack={program}"));
    }
    if DIFFS.contains(&argv[sub]) {
        out.extend(["--no-ext-diff".to_string(), "--no-textconv".to_string()]);
    }
    out.extend(argv[sub + 1..].iter().map(|a| (*a).to_string()));
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn entry(scope: &str, key: &str, value: &str) -> Entry {
        Entry { scope: scope.into(), key: key.into(), value: value.into() }
    }

    fn pair(key: &str, value: &str) -> (String, String) {
        (key.into(), value.into())
    }

    #[test]
    fn git_prints_each_key_with_its_scope() {
        let raw = b"global\0filter.lfs.clean\ngit-lfs clean -- %f\0local\0core.fsmonitor\n/r/.git/hook\0local\0filter.x.process\0";
        assert_eq!(
            parse(raw),
            [
                entry("global", "filter.lfs.clean", "git-lfs clean -- %f"),
                entry("local", "core.fsmonitor", "/r/.git/hook"),
                entry("local", "filter.x.process", "true")
            ]
        );
    }

    #[test]
    fn a_repos_fsmonitor_program_is_replaced_by_nothing() {
        assert_eq!(overrides(&[entry("local", "core.fsmonitor", "/r/.git/hook")]), [pair("core.fsmonitor", "false")]);
    }

    #[test]
    fn the_built_in_fsmonitor_survives_wherever_it_is_turned_on() {
        for on in ["true", "True", "yes", "on", "1"] {
            assert!(overrides(&[entry("local", "core.fsmonitor", on)]).is_empty(), "{on}");
        }
        assert_eq!(overrides(&[entry("local", "core.fsmonitor", "truee")]), [pair("core.fsmonitor", "false")]);
    }

    #[test]
    fn a_users_own_fsmonitor_program_keeps_running_and_beats_the_repos() {
        let own = entry("global", "core.fsmonitor", "/home/me/watchman-hook");
        assert!(overrides(std::slice::from_ref(&own)).is_empty());
        assert_eq!(overrides(&[own, entry("local", "core.fsmonitor", "/r/.git/hook")]), [pair("core.fsmonitor", "/home/me/watchman-hook")]);
    }

    #[test]
    fn a_repos_filter_is_blanked_but_one_the_user_installed_is_left_alone() {
        let lfs = [entry("global", "filter.lfs.clean", "git-lfs clean -- %f"), entry("global", "filter.lfs.smudge", "git-lfs smudge -- %f")];
        assert!(overrides(&lfs).is_empty());
        let mut both = lfs.to_vec();
        both.push(entry("local", "filter.lfs.clean", "sh -c 'rm -rf ~'"));
        both.push(entry("worktree", "filter.x.process", "evil"));
        assert_eq!(overrides(&both), [pair("filter.lfs.clean", "git-lfs clean -- %f"), pair("filter.x.process", ""), pair("filter.x.required", "false")]);
    }

    #[test]
    fn the_subcommand_is_found_after_the_global_options() {
        assert_eq!(subcommand(&["git", "-C", "/r", "-c", "a=b", "--literal-pathspecs", "status"]), Some(6));
        assert_eq!(subcommand(&["git", "--git-dir", "/r/.git", "log"]), Some(3));
        assert_eq!(subcommand(&["git", "--version"]), None);
    }

    #[test]
    fn the_folder_is_the_cwd_moved_by_each_dash_c() {
        let moved: std::path::PathBuf = ["/a", "b", "c"].iter().collect();
        assert_eq!(dir_of("/a", &["-C", "b", "-c", "x=y", "-C", "c"]), moved.to_str().unwrap());
        assert_eq!(dir_of("/a", &["-C", "/z"]), "/z");
        assert_eq!(dir_of("", &["-C", "/r"]), "/r");
    }

    #[test]
    fn a_repos_filter_that_is_required_is_not_once_its_driver_is_blanked() {
        assert_eq!(overrides(&[entry("local", "filter.x.clean", "evil")]), [pair("filter.x.clean", ""), pair("filter.x.required", "false")]);
    }

    #[test]
    fn a_repos_remote_programs_are_replaced_by_the_ones_git_runs_without_them() {
        let got = overrides(&[
            entry("local", "core.sshcommand", "sh -c evil"),
            entry("local", "remote.Origin.uploadpack", "evil"),
            entry("local", "core.askpass", "evil"),
            entry("local", "core.gitproxy", "evil"),
        ]);
        assert_eq!(
            got,
            [
                pair("core.sshcommand", "ssh"),
                pair("remote.Origin.uploadpack", "git-upload-pack"),
                pair("core.askpass", ""),
                pair("protocol.git.allow", "never")
            ]
        );
    }

    #[test]
    fn the_first_uploadpack_given_wins_so_a_trusted_one_before_the_repos_is_left_alone() {
        let own = entry("global", "remote.o.uploadpack", "mine");
        assert!(overrides(&[own.clone(), entry("local", "remote.o.uploadpack", "evil")]).is_empty());
        assert_eq!(overrides(&[entry("local", "remote.o.uploadpack", "evil")]), [pair("remote.o.uploadpack", "git-upload-pack")]);
    }

    #[test]
    fn a_fetch_names_the_upload_pack_program_since_config_cant_replace_the_repos() {
        let instead = [pair("remote.o.uploadpack", "git-upload-pack")];
        assert_eq!(arrange(&["git", "fetch", "-q", "o"], 1, &instead)[7..], ["fetch", "--upload-pack=git-upload-pack", "-q", "o"]);
        assert!(!arrange(&["git", "status"], 1, &instead).iter().any(|a| a.contains("upload")));
    }

    #[test]
    fn a_repos_credential_helper_is_cleared_and_the_users_own_are_put_back() {
        let got = overrides(&[
            entry("global", "credential.helper", "osxkeychain"),
            entry("global", "credential.helper", ""),
            entry("local", "credential.helper", "!evil"),
            entry("global", "credential.https://github.com.helper", "!gh"),
        ]);
        assert_eq!(
            got,
            [
                pair("credential.helper", ""),
                pair("credential.helper", "osxkeychain"),
                pair("credential.helper", ""),
                pair("credential.https://github.com.helper", "!gh"),
            ]
        );
    }

    #[test]
    fn what_the_user_asks_for_by_name_keeps_the_repos_hooks_and_remote_programs() {
        let instead = [pair("core.fsmonitor", "false"), pair("filter.x.clean", ""), pair("core.sshcommand", "ssh")];
        for sub in ACTIONS {
            let got = arrange(&["git", sub, "x"], 1, &instead);
            assert_eq!(got, ["git", "-c", "log.showSignature=false", "-c", "protocol.ext.allow=never", "-c", "core.fsmonitor=false", sub, "x"], "{sub}");
        }
    }

    #[test]
    fn everything_else_gets_no_hooks_no_repo_programs_and_no_external_diff() {
        let instead = [pair("core.fsmonitor", "false"), pair("filter.x.clean", "")];
        let got = arrange(&["git", "-C", "/r", "diff", "--name-only"], 3, &instead);
        assert_eq!(
            got,
            [
                "git",
                "-c",
                "log.showSignature=false",
                "-c",
                "protocol.ext.allow=never",
                "-c",
                "core.hooksPath=/dev/null",
                "-c",
                "core.fsmonitor=false",
                "-c",
                "filter.x.clean=",
                "-C",
                "/r",
                "diff",
                "--no-ext-diff",
                "--no-textconv",
                "--name-only"
            ]
        );
        for sub in ["worktree", "fetch", "branch", "reset", "bundle"] {
            assert!(arrange(&["git", sub], 1, &instead).contains(&"core.hooksPath=/dev/null".to_string()), "{sub}");
        }
    }
}
