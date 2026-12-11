//! Packing a worktree on the source machine into one git bundle: its branch, plus a commit of everything not committed.

use crate::{Host, run_with};

/// A worktree packed to move.
#[derive(Clone, Debug)]
pub struct Pack {
    pub branch: String,
    /// The branch's commit.
    pub tip: String,
    /// A commit on `tip` holding every uncommitted change, untracked files included; `None` when there were none.
    pub wip: Option<String>,
    /// The ref in `bundle` that holds `wip`, else `tip`.
    pub carry: String,
    pub bundle: Vec<u8>,
}

/// Where a handoff's commit is kept while it moves, on both machines.
pub fn carry_ref(id: &str) -> String {
    format!("refs/anywhere/handoff/{id}")
}

/// Runs git with `args` in `cwd` on `host`, on the index at `index` when one is given.
fn git(host: &dyn Host, cwd: &str, index: Option<&str>, args: &[&str]) -> Result<String, String> {
    let env: Vec<(&str, &str)> = index.map(|i| ("GIT_INDEX_FILE", i)).into_iter().collect();
    let mut argv = vec!["git", "-c", "user.name=Anywhere", "-c", "user.email=handoff@anywhere.local"];
    argv.extend_from_slice(args);
    run_with(host, cwd, &env, &argv)
}

fn current_branch(host: &dyn Host, cwd: &str) -> Result<String, String> {
    // `-q` keeps a detached HEAD silent, so `run` says only that the command failed; any other error is the host's.
    git(host, cwd, None, &["symbolic-ref", "-q", "--short", "HEAD"])
        .map_err(|e| if e.ends_with(" failed") { "This worktree isn’t on a branch".to_string() } else { e })
}

/// The branch `cwd` is on, its commit, and the commit of its uncommitted changes, made through the scratch index at
/// `index` so the worktree and its own index stay as they are.
fn snapshot(host: &dyn Host, cwd: &str, index: &str) -> Result<(String, String, Option<String>), String> {
    let branch = current_branch(host, cwd)?;
    let tip = git(host, cwd, None, &["rev-parse", "HEAD"])?;
    git(host, cwd, Some(index), &["read-tree", "HEAD"])?;
    git(host, cwd, Some(index), &["add", "-A"])?;
    let tree = git(host, cwd, Some(index), &["write-tree"])?;
    if tree == git(host, cwd, None, &["rev-parse", "HEAD^{tree}"])? {
        return Ok((branch, tip, None));
    }
    let wip = git(host, cwd, None, &["commit-tree", &tree, "-p", &tip, "-m", "Zoes handoff: uncommitted changes"])?;
    Ok((branch, tip, Some(wip)))
}

/// Packs the worktree at `cwd` on `host` for handoff `id`. The bundle leaves out what origin already has, but always
/// holds the branch's last commit. Nothing it makes stays on `host`.
pub fn pack(host: &dyn Host, cwd: &str, id: &str) -> Result<Pack, String> {
    let dir = format!("{}/handoff", host.shared().map_err(|e| e.to_string())?);
    host.mkdir(&dir).map_err(|e| e.to_string())?;
    let (index, file) = (format!("{dir}/{id}.index"), format!("{dir}/{id}.pack"));
    clear_quit(host, &dir, &format!("{id}.pack"));
    let packed = bundle(host, cwd, id, &index, &file);
    for scratch in [&index, &file] {
        _ = host.remove(scratch);
    }
    packed
}

/// How old the scratch of a pack must be before another pack clears it.
const QUIT_MS: i64 = 60 * 60 * 1000;

/// Removes the scratch in `dir` that a pack the app was quit in the middle of left; one under way in another channel is
/// younger. Age is by the host's clock: `mine`, this pack's own file, is written first and gives the time there.
fn clear_quit(host: &dyn Host, dir: &str, mine: &str) {
    if host.write(&format!("{dir}/{mine}"), b"").is_err() {
        return;
    }
    let Ok(entries) = host.list(dir) else { return };
    let Some(now) = entries.iter().find(|e| e.name == mine).map(|e| e.mtime) else { return };
    for e in entries.iter().filter(|e| (e.name.ends_with(".index") || e.name.ends_with(".pack")) && e.mtime < now - QUIT_MS) {
        _ = host.remove(&format!("{dir}/{}", e.name));
    }
}

fn bundle(host: &dyn Host, cwd: &str, id: &str, index: &str, file: &str) -> Result<Pack, String> {
    let (branch, tip, wip) = snapshot(host, cwd, index)?;
    let carry = carry_ref(id);
    git(host, cwd, None, &["update-ref", &carry, wip.as_deref().unwrap_or(&tip)])?;
    let head = format!("refs/heads/{branch}");
    // Git drops a ref the exclusions reach from the bundle, so a tip origin already has keeps its own commit and
    // leaves out only its parents. Other remotes may hold commits the host's clone of origin lacks.
    let on_origin = git(host, cwd, None, &["rev-list", "--count", &tip, "--not", "--remotes=origin"]).is_ok_and(|n| n == "0");
    let leave_out = if on_origin { format!("{tip}^@") } else { "--remotes=origin".to_string() };
    let made = git(host, cwd, None, &["bundle", "create", "-q", file, &head, &carry, "--not", &leave_out]);
    _ = git(host, cwd, None, &["update-ref", "-d", &carry]);
    made?;
    let bundle = host.read(file).map_err(|e| e.to_string())?;
    Ok(Pack { branch, tip, wip, carry, bundle })
}

/// The branch `cwd` is on with its whole history in one bundle, for a host that has no origin to fetch the rest from.
/// Nothing it makes stays on `host`.
pub fn history(host: &dyn Host, cwd: &str, id: &str) -> Result<(String, Vec<u8>), String> {
    let branch = current_branch(host, cwd)?;
    let dir = format!("{}/handoff", host.shared().map_err(|e| e.to_string())?);
    host.mkdir(&dir).map_err(|e| e.to_string())?;
    let file = format!("{dir}/{id}.history.pack");
    let made =
        git(host, cwd, None, &["bundle", "create", "-q", &file, &format!("refs/heads/{branch}")]).and_then(|_| host.read(&file).map_err(|e| e.to_string()));
    _ = host.remove(&file);
    Ok((branch, made?))
}

/// Whether `oid` is a commit `cwd`'s HEAD already holds, so moving the branch there to HEAD loses nothing.
pub fn holds(host: &dyn Host, cwd: &str, oid: &str) -> bool {
    git(host, cwd, None, &["merge-base", "--is-ancestor", oid, "HEAD"]).is_ok()
}

/// How many files in `cwd` differ from HEAD, untracked ones included.
pub fn changed_files(host: &dyn Host, cwd: &str) -> usize {
    git(host, cwd, None, &["status", "--porcelain"]).map_or(0, |s| s.lines().filter(|l| !l.is_empty()).count())
}

/// How many commits on `cwd`'s HEAD no remote branch has.
pub fn unpushed(host: &dyn Host, cwd: &str) -> usize {
    git(host, cwd, None, &["rev-list", "--count", "HEAD", "--not", "--remotes"]).ok().and_then(|n| n.parse().ok()).unwrap_or(0)
}

/// `cwd`'s origin, if it has one.
pub fn origin(host: &dyn Host, cwd: &str) -> Option<String> {
    git(host, cwd, None, &["remote", "get-url", "origin"]).ok().filter(|u| !u.is_empty())
}

#[cfg(test)]
mod tests {
    use super::{changed_files, holds, origin, pack, unpushed};
    use crate::testing::{git, mac_of, repos};
    use std::path::Path;

    #[test]
    fn a_clean_worktree_packs_its_branch_without_a_wip_commit() {
        let (_root, mac, _) = repos("clean", "feat");
        let host = mac_of(&mac);
        let p = pack(&host, &mac, "c1").unwrap();
        assert_eq!(p.branch, "feat");
        assert_eq!(p.wip, None);
        assert!(!p.bundle.is_empty());
        assert_eq!(unpushed(&host, &mac), 1);
        assert_eq!(git(Path::new(&mac), &["for-each-ref", "refs/anywhere"]), "", "the carry ref is gone once bundled");
    }

    #[test]
    fn packing_leaves_nothing_behind_and_clears_an_old_quit_pack_but_not_one_under_way() {
        let (_root, mac, _) = repos("tidy", "feat");
        let host = mac_of(&mac);
        std::fs::write(Path::new(&mac).join("new.txt"), "new\n").unwrap();
        let dir = format!("{}/handoff", host.shared);
        std::fs::create_dir_all(&dir).unwrap();
        std::fs::write(format!("{dir}/quit.pack"), "left by a pack the app was quit in").unwrap();
        let quit = std::fs::File::options().write(true).open(format!("{dir}/quit.pack")).unwrap();
        quit.set_modified(std::time::SystemTime::now() - std::time::Duration::from_secs(2 * 60 * 60)).unwrap();
        std::fs::write(format!("{dir}/other-channel.pack"), "a pack under way in another channel").unwrap();
        pack(&host, &mac, "t1").unwrap();
        let left: Vec<_> = std::fs::read_dir(&dir).unwrap().flatten().map(|e| e.file_name().into_string().unwrap()).collect();
        assert_eq!(left, vec!["other-channel.pack"]);
    }

    #[test]
    fn uncommitted_and_untracked_changes_ride_in_a_commit_and_the_worktree_is_untouched() {
        let (_root, mac, _) = repos("dirty", "feat");
        let host = mac_of(&mac);
        let dir = Path::new(&mac);
        std::fs::write(dir.join("a.txt"), "three\n").unwrap();
        std::fs::write(dir.join("new.txt"), "new\n").unwrap();
        git(dir, &["add", "a.txt"]);
        let before = git(dir, &["status", "--porcelain"]);
        let p = pack(&host, &mac, "d1").unwrap();
        let wip = p.wip.clone().unwrap();
        assert_eq!(git(dir, &["show", &format!("{wip}:new.txt")]), "new");
        assert_eq!(git(dir, &["show", &format!("{wip}:a.txt")]), "three");
        assert_eq!(git(dir, &["status", "--porcelain"]), before, "the index and files stay as they were");
        assert_eq!(changed_files(&host, &mac), 2);
    }

    #[test]
    fn a_branch_already_on_origin_still_packs_its_last_commit() {
        let (_root, mac, _) = repos("pushed", "feat");
        git(Path::new(&mac), &["push", "-q", "origin", "feat"]);
        assert!(!pack(&mac_of(&mac), &mac, "p1").unwrap().bundle.is_empty());
    }

    #[test]
    fn a_pushed_branch_with_uncommitted_changes_still_carries_its_branch() {
        let (root, mac, _) = repos("pushed-dirty", "feat");
        let dir = Path::new(&mac);
        git(dir, &["push", "-q", "origin", "feat"]);
        std::fs::write(dir.join("a.txt"), "three\n").unwrap();
        let file = root.join("pd1.bundle");
        std::fs::write(&file, pack(&mac_of(&mac), &mac, "pd1").unwrap().bundle).unwrap();
        let heads = git(dir, &["bundle", "list-heads", file.to_str().unwrap()]);
        assert!(heads.contains("refs/heads/feat"), "{heads}");
    }

    #[test]
    fn a_detached_worktree_does_not_pack() {
        let (_root, mac, _) = repos("detached", "feat");
        git(Path::new(&mac), &["checkout", "-q", "--detach"]);
        assert!(pack(&mac_of(&mac), &mac, "x1").unwrap_err().contains("isn’t on a branch"));
    }

    #[test]
    fn head_holds_its_own_history_but_not_a_stranger() {
        let (_root, mac, _) = repos("holds", "feat");
        let host = mac_of(&mac);
        let first = git(Path::new(&mac), &["rev-parse", "main"]);
        assert!(holds(&host, &mac, &first));
        assert!(!holds(&host, &mac, "0123456789012345678901234567890123456789"));
    }

    #[test]
    fn the_origin_is_read_on_the_source() {
        let (root, mac, _) = repos("origin", "feat");
        assert_eq!(origin(&mac_of(&mac), &mac).as_deref(), root.join("origin.git").to_str());
    }
}
