use crate::{Runner, TIMEOUT, github::Thread};

/// The code a review comment suggests: what its first ```` ```suggestion ```` block holds, each line ended, so one blank line differs from
/// nothing, which deletes the lines.
pub fn suggestion(body: &str) -> Option<String> {
    let mut lines = body.lines().map(|l| l.trim_end_matches('\r'));
    lines.by_ref().find(|l| l.trim() == "```suggestion")?;
    let mut code = Vec::new();
    for line in lines {
        if line.trim() == "```" {
            return Some(code.concat());
        }
        code.push(format!("{line}\n"));
    }
    None
}

/// What Apply suggestion writes for a thread: its newest suggestion, over the lines the thread covers.
#[derive(Debug, PartialEq)]
pub struct Suggested {
    pub path: String,
    pub start: u32,
    pub end: u32,
    pub code: String,
    pub author: String,
}

/// `None` on an outdated thread or one on the old side, whose lines no longer sit where it points.
pub fn suggested(t: &Thread) -> Option<Suggested> {
    if t.outdated || t.left {
        return None;
    }
    let end = t.line?;
    let (author, code) = t.comments.iter().rev().find_map(|c| suggestion(&c.body).map(|s| (c.author.clone(), s)))?;
    Some(Suggested { path: t.path.clone(), start: t.start.unwrap_or(end), end, code, author })
}

/// `text` with its lines `start` to `end`, counted from 1, replaced by `with`; `None` when they aren't all in it.
pub fn apply_lines(text: &str, start: u32, end: u32, with: &str) -> Option<String> {
    let lines: Vec<&str> = text.lines().collect();
    let (start, end) = (usize::try_from(start).ok()?, usize::try_from(end).ok()?);
    if start == 0 || start > end || end > lines.len() {
        return None;
    }
    let nl = if text.contains("\r\n") { "\r\n" } else { "\n" };
    let mut out: Vec<&str> = lines[..start - 1].to_vec();
    out.extend(with.lines());
    out.extend(&lines[end..]);
    let mut joined = out.join(nl);
    if text.ends_with('\n') && !joined.is_empty() {
        joined.push_str(nl);
    }
    Some(joined)
}

/// Writes `with` over lines `start` to `end` of `path` in the worktree at `cwd`, and stages only that. Refuses a worktree not at the PR's
/// `head`, where the lines may sit elsewhere, and a file with changes of its own; the caller commits `path` and pushes.
pub fn apply_suggestion(run: &Runner, cwd: &str, head: &str, path: &str, start: u32, end: u32, with: &str) -> Result<(), String> {
    let git = |args: &[&str], stdin: Option<&[u8]>| -> Result<Vec<u8>, String> {
        let argv: Vec<&str> = ["git", "-C", cwd].into_iter().chain(args.iter().copied()).collect();
        let out = run.exec("", &argv, stdin, TIMEOUT).map_err(|e| e.to_string())?;
        if out.success() { Ok(out.stdout) } else { Err(String::from_utf8_lossy(&out.stderr).trim().to_string()) }
    };
    if String::from_utf8_lossy(&git(&["rev-parse", "HEAD"], None)?).trim() != head {
        return Err("The worktree isn't at the PR's head. Pull or push first.".into());
    }
    if !git(&["status", "--porcelain", "--", path], None)?.is_empty() {
        return Err(format!("{path} has changes of its own. Commit or stash them first."));
    }
    let at_head = git(&["show", &format!("HEAD:{path}")], None)?;
    let text = String::from_utf8(at_head).map_err(|_| format!("{path} isn't text."))?;
    let changed = apply_lines(&text, start, end, with).ok_or_else(|| format!("{path} no longer has lines {start}–{end}."))?;
    let blob = git(&["hash-object", "-w", "--stdin"], Some(changed.as_bytes()))?;
    let staged = git(&["ls-files", "-s", "--", path], None)?;
    let mode = String::from_utf8_lossy(&staged).split_whitespace().next().unwrap_or("100644").to_string();
    let info = format!("{mode},{},{path}", String::from_utf8_lossy(&blob).trim());
    git(&["update-index", "--cacheinfo", &info], None)?;
    git(&["checkout", "--", path], None)?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::{Suggested, apply_lines, apply_suggestion, suggested, suggestion};
    use crate::Runner;
    use crate::github::{Comment, Thread};
    use std::process::Command;

    #[test]
    fn a_suggestion_is_what_its_first_block_holds() {
        let body = "Name it for what it waits on.\n```suggestion\n  const redrawn = ready();\n```\n```suggestion\nother\n```";
        assert_eq!(suggestion(body).as_deref(), Some("  const redrawn = ready();\n"));
        assert_eq!(suggestion("```suggestion\n\n```").as_deref(), Some("\n"));
        assert_eq!(suggestion("Drop these.\r\n```suggestion\r\n```\r\n").as_deref(), Some(""));
    }

    #[test]
    fn a_comment_without_a_closed_suggestion_block_suggests_nothing() {
        assert_eq!(suggestion("Use `ready` here."), None);
        assert_eq!(suggestion("```rust\nfn a() {}\n```"), None);
        assert_eq!(suggestion("```suggestion\nnever closed"), None);
        assert_eq!(suggestion(""), None);
    }

    #[test]
    fn applying_replaces_the_lines_and_keeps_the_file_s_line_ends() {
        assert_eq!(apply_lines("a\nb\nc\n", 2, 2, "B").as_deref(), Some("a\nB\nc\n"));
        assert_eq!(apply_lines("a\nb\nc", 1, 2, "x\ny\nz").as_deref(), Some("x\ny\nz\nc"));
        assert_eq!(apply_lines("a\r\nb\r\n", 2, 2, "B").as_deref(), Some("a\r\nB\r\n"));
        assert_eq!(apply_lines("a\nb\nc\n", 2, 3, "").as_deref(), Some("a\n"));
        assert_eq!(apply_lines("a\n", 1, 1, "").as_deref(), Some(""));
        assert_eq!(apply_lines("a\nb\n", 1, 1, "x\n\n").as_deref(), Some("x\n\nb\n"));
        assert_eq!(apply_lines("a\nb\n", 1, 1, "\n").as_deref(), Some("\nb\n"));
    }

    #[test]
    fn applying_refuses_lines_the_file_no_longer_has() {
        assert_eq!(apply_lines("a\nb\n", 3, 3, "x"), None);
        assert_eq!(apply_lines("a\nb\n", 0, 1, "x"), None);
        assert_eq!(apply_lines("a\nb\n", 2, 1, "x"), None);
        assert_eq!(apply_lines("", 1, 1, "x"), None);
    }

    fn thread(bodies: &[(&str, &str)]) -> Thread {
        let comments = bodies.iter().map(|(author, body)| Comment { author: author.to_string(), body: body.to_string(), ..Comment::default() }).collect();
        Thread { id: "t".into(), path: "a.ts".into(), line: Some(3), start: Some(2), comments, ..Thread::default() }
    }

    #[test]
    fn a_thread_suggests_its_newest_block_over_every_line_it_covers() {
        let t = thread(&[("hoang", "```suggestion\nold\n```"), ("linh", "Agreed."), ("linh", "```suggestion\nnew\n```")]);
        assert_eq!(suggested(&t), Some(Suggested { path: "a.ts".into(), start: 2, end: 3, code: "new\n".into(), author: "linh".into() }));
        assert_eq!(suggested(&Thread { start: None, ..t }).map(|s| (s.start, s.end)), Some((3, 3)));
    }

    #[test]
    fn an_outdated_old_side_or_lineless_thread_suggests_nothing() {
        let t = thread(&[("hoang", "```suggestion\nx\n```")]);
        assert_eq!(suggested(&Thread { outdated: true, ..t.clone() }), None);
        assert_eq!(suggested(&Thread { left: true, ..t.clone() }), None);
        assert_eq!(suggested(&Thread { line: None, ..t }), None);
        assert_eq!(suggested(&thread(&[("hoang", "Rename it.")])), None);
    }

    fn repo(name: &str) -> std::path::PathBuf {
        let dir = std::env::temp_dir().join(format!("pocket-suggest-{name}-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        let run = |args: &[&str]| assert!(Command::new("git").arg("-C").arg(&dir).args(args).output().unwrap().status.success(), "{args:?}");
        run(&["init", "-q", "-b", "main"]);
        run(&["config", "core.autocrlf", "false"]);
        run(&["config", "user.email", "t@example.com"]);
        run(&["config", "user.name", "T"]);
        std::fs::write(dir.join("a.ts"), "one\ntwo\nthree\n").unwrap();
        std::fs::write(dir.join("b.ts"), "keep\n").unwrap();
        run(&["add", "."]);
        run(&["commit", "-q", "-m", "init"]);
        dir
    }

    fn head(dir: &std::path::Path) -> String {
        let out = Command::new("git").arg("-C").arg(dir).args(["rev-parse", "HEAD"]).output().unwrap();
        String::from_utf8_lossy(&out.stdout).trim().to_string()
    }

    #[test]
    fn a_worktree_away_from_the_pr_head_is_left_alone() {
        let dir = repo("moved");
        let pr_head = head(&dir);
        std::fs::write(dir.join("a.ts"), "zero\none\ntwo\nthree\n").unwrap();
        assert!(Command::new("git").arg("-C").arg(&dir).args(["commit", "-qam", "local"]).status().unwrap().success());
        let err = apply_suggestion(&Runner::Local, dir.to_str().unwrap(), &pr_head, "a.ts", 2, 2, "TWO").unwrap_err();
        assert!(err.contains("PR's head"), "{err}");
        assert_eq!(std::fs::read_to_string(dir.join("a.ts")).unwrap(), "zero\none\ntwo\nthree\n");
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn a_suggestion_is_written_and_staged_alone() {
        let dir = repo("apply");
        std::fs::write(dir.join("b.ts"), "keep, changed\n").unwrap();
        apply_suggestion(&Runner::Local, dir.to_str().unwrap(), &head(&dir), "a.ts", 2, 2, "TWO").unwrap();
        assert_eq!(std::fs::read_to_string(dir.join("a.ts")).unwrap(), "one\nTWO\nthree\n");
        let staged = Command::new("git").arg("-C").arg(&dir).args(["diff", "--cached", "--name-only"]).output().unwrap();
        assert_eq!(String::from_utf8_lossy(&staged.stdout), "a.ts\n");
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn a_file_with_changes_of_its_own_is_left_alone() {
        let dir = repo("dirty");
        std::fs::write(dir.join("a.ts"), "one\nmine\nthree\n").unwrap();
        let err = apply_suggestion(&Runner::Local, dir.to_str().unwrap(), &head(&dir), "a.ts", 2, 2, "TWO").unwrap_err();
        assert!(err.contains("changes of its own"), "{err}");
        assert_eq!(std::fs::read_to_string(dir.join("a.ts")).unwrap(), "one\nmine\nthree\n");
        assert!(apply_suggestion(&Runner::Local, dir.to_str().unwrap(), &head(&dir), "b.ts", 4, 4, "x").unwrap_err().contains("no longer has"));
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn an_applied_suggestion_commits_and_pushes_only_its_file() {
        let dir = repo("push");
        let remote = dir.with_extension("git");
        let _ = std::fs::remove_dir_all(&remote);
        let git = |args: &[&str]| {
            let out = Command::new("git").arg("-C").arg(&dir).args(args).output().unwrap();
            assert!(out.status.success(), "{args:?}: {}", String::from_utf8_lossy(&out.stderr));
            String::from_utf8_lossy(&out.stdout).into_owned()
        };
        assert!(Command::new("git").args(["init", "-q", "--bare"]).arg(&remote).status().unwrap().success());
        git(&["remote", "add", "origin", remote.to_str().unwrap()]);
        std::fs::write(dir.join("b.ts"), "keep, changed\n").unwrap();
        apply_suggestion(&Runner::Local, dir.to_str().unwrap(), &head(&dir), "a.ts", 2, 3, "TWO").unwrap();
        git(&["commit", "-q", "-m", "Apply suggestion from @hoang", "--", "a.ts"]);
        git(&["push", "-q", "origin", "main"]);
        let pushed = Command::new("git").arg("-C").arg(&remote).args(["show", "--name-only", "--format=%s", "main"]).output().unwrap();
        assert_eq!(String::from_utf8_lossy(&pushed.stdout), "Apply suggestion from @hoang\n\na.ts\n");
        let file = Command::new("git").arg("-C").arg(&remote).args(["show", "main:a.ts"]).output().unwrap();
        assert_eq!(String::from_utf8_lossy(&file.stdout), "one\nTWO\n");
        assert_eq!(git(&["status", "--porcelain"]), " M b.ts\n");
        std::fs::remove_dir_all(&dir).unwrap();
        std::fs::remove_dir_all(&remote).unwrap();
    }
}
