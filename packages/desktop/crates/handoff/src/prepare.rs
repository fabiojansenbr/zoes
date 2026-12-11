//! Preparing a Boat machine for a handoff: the project cloned on it and the agent signed in, then, in the worktree the
//! session runs in, the files git ignores written and the repo's own setup run. A new Boat machine has none of these,
//! and a host's user does them by hand.

use crate::checks::{Probe, Problem, same_origin};
use crate::{Host, Step, quoted, run_for, run_with};
use std::time::Duration;

/// What a Boat machine does once the worktree is made, whether or not it had the project: the session runs there, and
/// the clone's copy of these doesn't reach it.
pub const IN_WORKTREE: [Step; 2] = [Step::CopyFiles, Step::Setup];

/// The steps that fix what `probe` found on a Boat machine, before anything is sent to it, in the order they run.
pub fn plan(probe: &Probe) -> Vec<Step> {
    let mut steps = Vec::new();
    if probe.problems.iter().any(|p| matches!(p, Problem::NoProject { .. })) {
        steps.push(Step::CloneProject);
    }
    if probe.problems.iter().any(|p| matches!(p, Problem::NotSignedIn { .. })) {
        steps.push(Step::SignIn);
    }
    steps
}

/// `origin` as git clones it with the GitHub login Boat gives each sandbox: GitHub's SSH forms become HTTPS, any other
/// URL stays as it is.
pub fn https_url(origin: &str) -> String {
    let origin = origin.trim();
    match origin.strip_prefix("git@github.com:").or_else(|| origin.strip_prefix("ssh://git@github.com/")) {
        Some(path) => format!("https://github.com/{}.git", path.trim_end_matches('/').trim_end_matches(".git")),
        None => origin.to_string(),
    }
}

/// A clone is slow on a large repo.
const CLONE: Duration = Duration::from_secs(600);
/// A repo's setup installs its dependencies.
const SETUP: Duration = Duration::from_secs(900);

/// The project as it is on the machine.
#[derive(Debug, PartialEq)]
pub struct Cloned {
    pub path: String,
    /// Boat could clone it, so it can push too. Not when the project was seeded from the source's history.
    pub pushes: bool,
}

/// Where the project goes on the machine.
pub struct Project<'a> {
    pub origin: Option<&'a str>,
    /// Its path on the machine.
    pub into: &'a str,
    /// The source's branch, which the worktree made later needs the checkout to leave alone.
    pub branch: &'a str,
}

/// Clones the project on `dest` from its origin over HTTPS. When that is refused, or there is no origin, seeds a new
/// repo there from the source's checkout at `from` on `source`, with the whole history of its branch and `origin` set
/// to the URL.
pub fn clone_project(source: &dyn Host, from: &str, dest: &dyn Host, p: &Project, id: &str) -> Result<Cloned, String> {
    let (parent, _) = p.into.rsplit_once('/').unwrap_or(("", p.into));
    dest.mkdir(parent).map_err(|e| e.to_string())?;
    let url = p.origin.map(https_url);
    if let Some(url) = &url {
        // A clone has no one to ask for a password or to trust a host.
        let env = [("GIT_TERMINAL_PROMPT", "0"), ("GIT_SSH_COMMAND", "ssh -o BatchMode=yes")];
        if run_for(dest, parent, &env, &["git", "clone", "-q", url, p.into], CLONE).is_ok() {
            leave_branch(dest, p)?;
            return Ok(Cloned { path: p.into.into(), pushes: true });
        }
    }
    if !free_to_seed(dest, p.into, url.as_deref()) {
        return Err(format!("{} already holds another project", p.into));
    }
    seed(source, from, dest, p, url.as_deref(), id)?;
    Ok(Cloned { path: p.into.into(), pushes: false })
}

/// A worktree is made on the session's branch later, so the checkout must be elsewhere.
fn leave_branch(dest: &dyn Host, p: &Project) -> Result<(), String> {
    if run_with(dest, p.into, &[], &["git", "symbolic-ref", "-q", "--short", "HEAD"]).is_ok_and(|b| b == p.branch) {
        run_with(dest, p.into, &[], &["git", "checkout", "-q", "--detach"])?;
    }
    Ok(())
}

/// Whether `into` on `dest` is nothing yet, or the repo an earlier try seeded: one with the origin it would get.
fn free_to_seed(dest: &dyn Host, into: &str, url: Option<&str>) -> bool {
    if dest.size(into).ok().flatten().is_none() || dest.list(into).is_ok_and(|e| e.is_empty()) {
        return true;
    }
    match run_with(dest, into, &[], &["git", "remote", "get-url", "origin"]) {
        Ok(has) => url.is_some_and(|url| same_origin(&has, url)),
        Err(_) => url.is_none() && run_with(dest, into, &[], &["git", "rev-parse", "--git-dir"]).is_ok(),
    }
}

/// Makes `p.into` a repo holding the history of the source's branch. It can run again over what an earlier try left.
fn seed(source: &dyn Host, from: &str, dest: &dyn Host, p: &Project, url: Option<&str>, id: &str) -> Result<(), String> {
    let (branch, bundle) = crate::pack::history(source, from, id)?;
    let dir = format!("{}/handoff", dest.shared().map_err(|e| e.to_string())?);
    dest.mkdir(&dir).map_err(|e| e.to_string())?;
    let file = format!("{dir}/{id}.seed.bundle");
    let seeded = (|| {
        write_in_pieces(dest, &file, &bundle, PIECE)?;
        dest.mkdir(p.into).map_err(|e| e.to_string())?;
        run_with(dest, p.into, &[], &["git", "init", "-q"])?;
        if let Some(url) = url {
            let set = if run_with(dest, p.into, &[], &["git", "remote", "get-url", "origin"]).is_ok() { "set-url" } else { "add" };
            run_with(dest, p.into, &[], &["git", "remote", set, "origin", url])?;
        }
        let head = format!("refs/heads/{branch}");
        run_for(dest, p.into, &[], &["git", "fetch", "-q", &file, &format!("+{head}:{head}")], CLONE)?;
        // The files are there for setup to read; the branch itself is left for the worktree.
        run_with(dest, p.into, &[], &["git", "checkout", "-q", "--detach", &head])?;
        Ok(())
    })();
    _ = dest.remove(&file);
    seeded
}

/// A frame to pocketd is capped, and a bundle doesn't compress, so it goes in pieces this big.
const PIECE: usize = 4 << 20;

/// Writes `data` to `path` on `host` as zstd frames of `piece` bytes, and checks every byte landed.
fn write_in_pieces(host: &dyn Host, path: &str, data: &[u8], piece: usize) -> Result<(), String> {
    host.write(path, &[]).map_err(|e| e.to_string())?;
    for part in data.chunks(piece) {
        crate::transcript::frame(part).and_then(|f| host.append_frame(path, &f)).map_err(|e| e.to_string())?;
    }
    match host.size(path).map_err(|e| e.to_string())? {
        Some(n) if n == data.len() as u64 => Ok(()),
        _ => Err("The project’s history didn’t arrive whole".into()),
    }
}

const COPY_CAP: u64 = 1 << 20;

/// What `copy_files` did: the paths it wrote, and the others with why they were left, as `path: reason`.
#[derive(Debug, Default, PartialEq)]
pub struct Copied {
    pub copied: Vec<String>,
    pub skipped: Vec<String>,
}

/// The paths in `project`'s copy set: its root `.env*` files and those `.worktreeinclude` lists, as pocketd copies them
/// into a new worktree.
fn copy_set(from: &dyn Host, project: &str) -> Vec<String> {
    let mut set: Vec<String> = from.list(project).unwrap_or_default().into_iter().filter(|e| e.name.starts_with(".env")).map(|e| e.name).collect();
    set.sort();
    if let Ok(raw) = from.read(&format!("{project}/.worktreeinclude")) {
        let lines = String::from_utf8_lossy(&raw).lines().map(str::trim).filter(|l| !l.is_empty() && !l.starts_with('#')).map(String::from).collect::<Vec<_>>();
        set.extend(lines);
    }
    let mut out: Vec<String> = Vec::new();
    for rel in set {
        let rel = local(&rel).unwrap_or(rel);
        if !out.contains(&rel) {
            out.push(rel);
        }
    }
    out
}

/// `rel` cleaned of `.`, `..` and doubled slashes; `None` when it is absolute or climbs out of its folder.
fn local(rel: &str) -> Option<String> {
    if rel.starts_with('/') {
        return None;
    }
    let mut parts: Vec<&str> = Vec::new();
    for part in rel.split('/') {
        match part {
            "" | "." => {}
            ".." => {
                parts.pop()?;
            }
            _ => parts.push(part),
        }
    }
    (!parts.is_empty()).then(|| parts.join("/"))
}

/// Whether `dir`, links resolved, is `root` or below it.
fn inside(host: &dyn Host, root: &str, dir: &str) -> bool {
    match (host.realpath(root), host.realpath(dir)) {
        (Ok(root), Ok(dir)) => dir == root || dir.starts_with(&format!("{}/", root.trim_end_matches('/'))),
        _ => false,
    }
}

/// The deepest folder of `dir`'s path that exists on `host`.
fn existing(host: &dyn Host, dir: &str) -> String {
    let mut dir = dir;
    while host.size(dir).ok().flatten().is_none() {
        match dir.rsplit_once('/') {
            Some((up, _)) if !up.is_empty() => dir = up,
            _ => break,
        }
    }
    dir.to_string()
}

/// Copies `rel` of `from`'s `project` to `to`'s `tree`. Never overwrites, and leaves symlinks, folders, anything
/// outside either tree, and big files. `Ok(Some(reason))` for one left.
fn copy_one(from: &dyn Host, project: &str, to: &dyn Host, tree: &str, rel: &str) -> Result<Option<String>, String> {
    let Some(rel) = local(rel) else { return Ok(Some("outside the project".into())) };
    let (dir, name) = rel.rsplit_once('/').unwrap_or(("", &rel));
    let join = |root: &str| if dir.is_empty() { root.to_string() } else { format!("{root}/{dir}") };
    let src_dir = join(project);
    let Some(entry) = from.list(&src_dir).ok().and_then(|list| list.into_iter().find(|e| e.name == name)) else { return Ok(Some("missing".into())) };
    if entry.dir || entry.link {
        return Ok(Some("not a regular file".into()));
    }
    if entry.size > COPY_CAP {
        return Ok(Some("too big".into()));
    }
    if !inside(from, project, &src_dir) {
        return Ok(Some("outside the project".into()));
    }
    let (dst_dir, dst) = (join(tree), format!("{tree}/{rel}"));
    if to.size(&dst).map_err(|e| e.to_string())?.is_some() {
        return Ok(Some("exists".into()));
    }
    if !inside(to, tree, &existing(to, &dst_dir)) {
        return Ok(Some("outside the project".into()));
    }
    let Ok(data) = from.read(&format!("{src_dir}/{name}")) else { return Ok(Some("unreadable".into())) };
    if data.len() as u64 > COPY_CAP {
        return Ok(Some("too big".into()));
    }
    to.mkdir(&dst_dir).map_err(|e| e.to_string())?;
    to.write(&dst, &data).map_err(|e| e.to_string())?;
    Ok(None)
}

/// Writes `project`'s copy set, on `from`, into the worktree `tree` on `to`.
pub fn copy_files(from: &dyn Host, project: &str, to: &dyn Host, tree: &str) -> Result<Copied, String> {
    let mut out = Copied::default();
    for rel in copy_set(from, project) {
        match copy_one(from, project, to, tree, &rel)? {
            None => out.copied.push(rel),
            Some(reason) => out.skipped.push(format!("{rel}: {reason}")),
        }
    }
    Ok(out)
}

/// The commands the setup in `clone` runs as one script, as pocketd's `RepoSetup` finds them: the `setup` lines of
/// `.zoes/config.json`, else its `setup.sh`; the same in `.anywhere` when `.zoes` holds none of its files.
fn setup_script(host: &dyn Host, clone: &str) -> Option<String> {
    const FILES: [&str; 3] = ["config.json", "setup.sh", "teardown.sh"];
    let dir = [".zoes", ".anywhere"]
        .into_iter()
        .map(|d| format!("{clone}/{d}"))
        .find(|d| FILES.iter().any(|f| host.size(&format!("{d}/{f}")).ok().flatten().is_some()))?;
    let lines = host
        .read(&format!("{dir}/config.json"))
        .ok()
        .and_then(|raw| serde_json::from_slice::<serde_json::Value>(&raw).ok())
        .and_then(|c| c["setup"].as_array().map(|a| a.iter().filter_map(|l| l.as_str().map(String::from)).collect::<Vec<_>>()))
        .filter(|l| !l.is_empty());
    match lines {
        Some(lines) => Some(lines.join("\n")),
        None => host.size(&format!("{dir}/setup.sh")).ok().flatten().map(|_| format!("bash {}", quoted(&format!("{dir}/setup.sh")))),
    }
}

/// Runs the repo's own setup in the worktree `tree` of `project`, as pocketd does: the worktree's own, else the
/// project's, a script git ignores being only there. `false` when it has none.
pub fn setup(host: &dyn Host, project: &str, tree: &str) -> Result<bool, String> {
    let Some(script) = setup_script(host, tree).or_else(|| setup_script(host, project)) else { return Ok(false) };
    let name = tree.rsplit('/').next().unwrap_or(tree);
    let env = [
        ("ANYWHERE_ROOT_PATH", project),
        ("ZOES_ROOT_PATH", project),
        ("ANYWHERE_WORKSPACE_PATH", tree),
        ("ZOES_WORKSPACE_PATH", tree),
        ("ANYWHERE_WORKSPACE_NAME", name),
        ("ZOES_WORKSPACE_NAME", name),
    ];
    let out = host.exec(tree, &["bash", "-lc", &script], &env, SETUP).map_err(|e| e.to_string())?;
    if out.success() {
        return Ok(true);
    }
    let mut shown = String::from_utf8_lossy(&out.stdout).into_owned();
    shown.push_str(&String::from_utf8_lossy(&out.stderr));
    Err(format!("Setup failed: {}", tail(&shown)))
}

/// The last lines of `output`, as many as fit a card.
fn tail(output: &str) -> String {
    const LINES: usize = 8;
    const CHARS: usize = 600;
    let lines: Vec<&str> = output.lines().map(str::trim_end).filter(|l| !l.is_empty()).collect();
    let tail = lines[lines.len().saturating_sub(LINES)..].join("\n");
    let start = tail.char_indices().rev().nth(CHARS).map_or(0, |(i, _)| i);
    tail[start..].to_string()
}

#[cfg(test)]
mod tests {
    use super::{Project, clone_project, copy_files, https_url, local, plan, setup, tail, write_in_pieces};
    use crate::Step;
    use crate::checks::{Probe, Problem, Wanted, probe};
    use crate::pack::{holds, pack};
    use crate::place;
    use crate::testing::{folder, git, mac_of, repos, scratch};
    use std::path::Path;

    #[test]
    fn github_ssh_origins_become_https_and_others_stay() {
        assert_eq!(https_url("git@github.com:me/app.git"), "https://github.com/me/app.git");
        assert_eq!(https_url("git@github.com:me/app"), "https://github.com/me/app.git");
        assert_eq!(https_url("ssh://git@github.com/me/app"), "https://github.com/me/app.git");
        assert_eq!(https_url("ssh://git@github.com/me/app.git/"), "https://github.com/me/app.git");
        assert_eq!(https_url("https://github.com/me/app"), "https://github.com/me/app");
        assert_eq!(https_url("/srv/origin.git"), "/srv/origin.git");
    }

    fn missing(origin: &str) -> Probe {
        Probe { project: None, problems: vec![Problem::NoProject { repo: "app".into(), origin: Some(origin.into()), into: "/home/boat/code/app".into() }] }
    }

    #[test]
    fn a_machine_that_has_the_project_and_the_login_needs_no_preparing() {
        assert_eq!(plan(&Probe { project: Some("/home/boat/code/app".into()), problems: vec![] }), vec![]);
        let unsigned = Probe { project: Some("/p".into()), problems: vec![Problem::NotSignedIn { provider: "claude".into() }] };
        assert_eq!(plan(&unsigned), vec![Step::SignIn]);
        assert_eq!(plan(&missing("git@github.com:me/app.git")), vec![Step::CloneProject]);
    }

    #[test]
    fn a_clone_made_over_https_is_the_project_the_ssh_origin_names() {
        let (_root, mac, home) = repos("sameproject", "feat");
        let host = folder(&home);
        let clone = Path::new(&home).join("code/app");
        git(&clone, &["remote", "set-url", "origin", "https://github.com/me/app.git"]);
        let w = Wanted { origin: Some("git@github.com:me/app.git"), repo: "app", branch: "feat", agent: None };
        let p = probe(&host, &[], &w, &|o| holds(&mac_of(&mac), &mac, o));
        assert!(p.ready(), "{p:?}");
        assert_eq!(plan(&p), vec![], "a second move skips Prepare");
    }

    fn fresh_machine(root: &Path) -> (String, String) {
        let home = root.join("boat");
        std::fs::create_dir_all(&home).unwrap();
        let home = home.to_str().unwrap().to_string();
        let into = format!("{home}/code/app");
        (home, into)
    }

    #[test]
    #[cfg(unix)]
    fn a_new_machine_gets_the_files_git_ignores_in_the_worktree_the_session_runs_in() {
        let (root, mac, _) = repos("clone", "feat");
        let origin = root.join("origin.git");
        let dir = Path::new(&mac);
        std::fs::write(dir.join(".gitignore"), ".env*\nconfig/\nbig.bin\nlink\n").unwrap();
        std::fs::write(dir.join(".env"), "KEY=1\n").unwrap();
        std::fs::write(dir.join(".env.local"), "KEY=2\n").unwrap();
        std::fs::write(dir.join(".worktreeinclude"), "# secrets\nconfig/dev.json\n../outside\nbig.bin\nlink\n").unwrap();
        std::fs::create_dir_all(dir.join("config")).unwrap();
        std::fs::write(dir.join("config/dev.json"), "{}").unwrap();
        std::fs::write(dir.join("big.bin"), vec![0u8; 1_100_000]).unwrap();
        std::os::unix::fs::symlink(dir.join(".env"), dir.join("link")).unwrap();
        let (home, into) = fresh_machine(&root);
        let (source, boat) = (mac_of(&mac), folder(&home));
        let project = Project { origin: Some(origin.to_str().unwrap()), into: &into, branch: "feat" };
        let cloned = clone_project(&source, &mac, &boat, &project, "c1").unwrap();
        assert_eq!((cloned.path.as_str(), cloned.pushes), (into.as_str(), true));
        assert_eq!(git(Path::new(&into), &["rev-parse", "--abbrev-ref", "HEAD"]), "main");
        let p = pack(&source, &mac, "c1").unwrap();
        let bundle = place::send(&boat, &p, "c1").unwrap();
        let tree = place::worktree(&boat, &into, None, "feat", &bundle, &p).unwrap().path;
        assert!(!Path::new(&tree).join(".env").exists(), "git leaves them behind");
        let copied = copy_files(&source, &mac, &boat, &tree).unwrap();
        assert_eq!(copied.copied, vec![".env", ".env.local", "config/dev.json"]);
        assert_eq!(copied.skipped, vec!["../outside: outside the project", "big.bin: too big", "link: not a regular file"]);
        assert_eq!(std::fs::read_to_string(Path::new(&tree).join("config/dev.json")).unwrap(), "{}");
        assert!(!Path::new(&into).join(".env").exists(), "the clone isn't where the session runs");
        std::fs::write(Path::new(&tree).join(".env"), "KEEP=1\n").unwrap();
        let again = copy_files(&source, &mac, &boat, &tree).unwrap();
        assert!(again.copied.is_empty() && again.skipped.contains(&".env: exists".to_string()), "{again:?}");
        assert_eq!(std::fs::read_to_string(Path::new(&tree).join(".env")).unwrap(), "KEEP=1\n", "nothing is overwritten");
    }

    #[test]
    fn a_clone_on_the_session_branch_leaves_it_for_the_worktree() {
        let (root, mac, _) = repos("onbranch", "feat");
        let (home, into) = fresh_machine(&root);
        let origin = root.join("origin.git");
        let project = Project { origin: Some(origin.to_str().unwrap()), into: &into, branch: "main" };
        clone_project(&mac_of(&mac), &mac, &folder(&home), &project, "c2").unwrap();
        assert_eq!(git(Path::new(&into), &["rev-parse", "--abbrev-ref", "HEAD"]), "HEAD", "detached");
    }

    #[test]
    fn a_refused_clone_is_seeded_with_the_branchs_whole_history_and_still_takes_the_move() {
        let (root, mac, _) = repos("seed", "feat");
        let (home, into) = fresh_machine(&root);
        let gone = root.join("gone.git");
        let (source, boat) = (mac_of(&mac), folder(&home));
        let project = Project { origin: Some(gone.to_str().unwrap()), into: &into, branch: "feat" };
        let cloned = clone_project(&source, &mac, &boat, &project, "s1").unwrap();
        assert!(!cloned.pushes);
        let repo = Path::new(&into);
        assert_eq!(git(repo, &["rev-list", "--count", "refs/heads/feat"]), "2", "the commit origin has comes along");
        assert_eq!(git(repo, &["remote", "get-url", "origin"]), gone.to_str().unwrap());
        assert_eq!(git(repo, &["rev-parse", "--abbrev-ref", "HEAD"]), "HEAD");
        assert!(repo.join("a.txt").exists(), "the files are there for setup");
        let handoff = Path::new(&boat.shared).join("handoff");
        assert_eq!(std::fs::read_dir(&handoff).map_or(0, |d| d.count()), 0, "no bundle is left behind");

        let again = clone_project(&source, &mac, &boat, &project, "s2").unwrap();
        assert_eq!(again, cloned, "a retry over what the first left works");

        std::fs::write(Path::new(&mac).join("a.txt"), "three\n").unwrap();
        let p = pack(&source, &mac, "s3").unwrap();
        let bundle = place::send(&boat, &p, "s3").unwrap();
        let placed = place::worktree(&boat, &into, None, "feat", &bundle, &p).unwrap();
        assert_eq!(git(Path::new(&placed.path), &["symbolic-ref", "--short", "HEAD"]), "feat");
        assert_eq!(std::fs::read_to_string(Path::new(&placed.path).join("a.txt")).unwrap(), "three\n");
    }

    #[test]
    fn a_folder_holding_another_project_is_not_seeded_over_and_stays_as_it_was() {
        let (root, mac, _) = repos("other", "feat");
        let (home, into) = fresh_machine(&root);
        std::fs::create_dir_all(&into).unwrap();
        git(Path::new(&into), &["init", "-q"]);
        git(Path::new(&into), &["remote", "add", "origin", "/elsewhere/fork.git"]);
        let gone = root.join("gone.git");
        let project = Project { origin: Some(gone.to_str().unwrap()), into: &into, branch: "feat" };
        let err = clone_project(&mac_of(&mac), &mac, &folder(&home), &project, "o1").unwrap_err();
        assert!(err.contains("already holds another project"), "{err}");
        assert_eq!(git(Path::new(&into), &["remote", "get-url", "origin"]), "/elsewhere/fork.git");
        assert_eq!(git(Path::new(&into), &["branch", "--list"]), "", "no branch was fetched into it");
    }

    #[test]
    fn a_bundle_goes_over_in_pieces_and_arrives_whole() {
        let dir = scratch("pieces");
        let path = dir.join("b.bundle");
        let host = folder(dir.to_str().unwrap());
        let data: Vec<u8> = (0..1000u32).map(|i| (i * 7) as u8).collect();
        write_in_pieces(&host, path.to_str().unwrap(), &data, 300).unwrap();
        assert_eq!(std::fs::read(&path).unwrap(), data);
    }

    #[test]
    fn a_source_with_no_origin_seeds_a_repo_without_one() {
        let (root, mac, _) = repos("noorigin", "feat");
        let (home, into) = fresh_machine(&root);
        git(Path::new(&mac), &["remote", "remove", "origin"]);
        let project = Project { origin: None, into: &into, branch: "feat" };
        assert!(!clone_project(&mac_of(&mac), &mac, &folder(&home), &project, "n1").unwrap().pushes);
        assert_eq!(git(Path::new(&into), &["remote"]), "");
        assert_eq!(git(Path::new(&into), &["rev-parse", "feat"]), git(Path::new(&mac), &["rev-parse", "feat"]));
    }

    #[test]
    #[cfg(unix)]
    fn the_repos_own_setup_runs_in_the_clone_and_a_failure_says_what_it_printed() {
        let dir = scratch("setup");
        let clone = dir.to_str().unwrap();
        let host = folder(clone);
        assert_eq!(setup(&host, clone, clone), Ok(false), "no setup, nothing to run");
        std::fs::create_dir_all(dir.join(".zoes")).unwrap();
        std::fs::write(dir.join(".zoes/config.json"), r#"{"setup": ["echo one > one.txt", "echo $ZOES_WORKSPACE_NAME > name.txt"]}"#).unwrap();
        assert_eq!(setup(&host, clone, clone), Ok(true));
        assert_eq!(std::fs::read_to_string(dir.join("one.txt")).unwrap(), "one\n");
        assert_eq!(std::fs::read_to_string(dir.join("name.txt")).unwrap().trim(), dir.file_name().unwrap().to_str().unwrap());
        std::fs::write(dir.join(".zoes/config.json"), "{}").unwrap();
        std::fs::write(dir.join(".zoes/setup.sh"), "echo installing\necho 'no network' >&2\nexit 3\n").unwrap();
        let err = setup(&host, clone, clone).unwrap_err();
        assert!(err.starts_with("Setup failed: ") && err.contains("installing") && err.contains("no network"), "{err}");
    }

    #[test]
    #[cfg(unix)]
    fn a_setup_script_git_ignores_runs_from_the_project_in_the_worktree() {
        let dir = scratch("ignored-setup");
        let (project, tree) = (dir.join("app"), dir.join("tree"));
        std::fs::create_dir_all(project.join(".zoes")).unwrap();
        std::fs::create_dir_all(&tree).unwrap();
        std::fs::write(project.join(".zoes/setup.sh"), "pwd > where.txt\n").unwrap();
        let (project, tree) = (project.to_str().unwrap(), tree.to_str().unwrap());
        assert_eq!(setup(&folder(project), project, tree), Ok(true));
        assert_eq!(std::fs::read_to_string(Path::new(tree).join("where.txt")).unwrap().trim(), tree);
    }

    #[test]
    #[cfg(unix)]
    fn a_legacy_config_folder_is_read_only_while_the_new_one_has_none_of_its_files() {
        let dir = scratch("legacy");
        let clone = dir.to_str().unwrap();
        std::fs::create_dir_all(dir.join(".anywhere")).unwrap();
        std::fs::write(dir.join(".anywhere/setup.sh"), "echo old > old.txt\n").unwrap();
        assert_eq!(setup(&folder(clone), clone, clone), Ok(true));
        assert!(dir.join("old.txt").exists());
    }

    #[test]
    fn a_relative_path_is_cleaned_and_one_that_climbs_out_or_is_absolute_is_not_local() {
        assert_eq!(local("./a//b/../c.json").as_deref(), Some("a/c.json"));
        assert_eq!(local("../x"), None);
        assert_eq!(local("a/../../x"), None);
        assert_eq!(local("/etc/passwd"), None);
        assert_eq!(local("."), None);
    }

    #[test]
    fn a_failure_shows_the_last_lines_only() {
        let long: String = (1..=20).map(|i| format!("line {i}\n")).collect();
        assert_eq!(tail(&long).lines().count(), 8);
        assert!(tail(&long).ends_with("line 20"));
        assert!(tail(&"x".repeat(5000)).len() <= 601);
    }
}
