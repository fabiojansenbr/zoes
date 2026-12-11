//! Carrying a conversation: its transcript file on the source machine, written where the same agent on the
//! destination looks for it, with the source's folder swapped for the destination's.

use crate::{Host, run};

/// A conversation's transcript on the source machine.
#[derive(Clone, Debug, PartialEq)]
pub struct Transcript {
    pub provider: String,
    pub id: String,
    pub file: String,
    /// Codex's path under its `sessions` folder, kept on the destination; Claude's goes under the destination folder's
    /// own name.
    pub rel: String,
}

/// Finds conversation `id` of `provider` on `host`: in the agent's own folder, else in an Anywhere account's.
pub fn find(host: &dyn Host, provider: &str, id: &str) -> Option<Transcript> {
    // The id goes into a glob, where `*`, `?` or `[` would match another conversation's file.
    if !id.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_') {
        return None;
    }
    let home = host.home().ok()?;
    let (own, sub, name) = match provider {
        "claude" => (format!("{home}/.claude/projects"), "projects", format!("{id}.jsonl")),
        _ => (format!("{}/sessions", codex_home(host).ok()?), "sessions", format!("rollout-*-{id}.jsonl")),
    };
    // Accounts made before the shared home moved stay where they were made.
    let mut accounts = vec![format!("{home}/.anywhere/accounts/{provider}")];
    if let Ok(shared) = host.shared() {
        accounts.push(format!("{shared}/accounts/{provider}"));
    }
    let mut roots = vec![own];
    for dir in &accounts {
        // A folder that isn't there has no accounts.
        let entries = host.list(dir).unwrap_or_default();
        roots.extend(entries.into_iter().filter(|e| e.dir).map(|a| format!("{dir}/{}/{sub}", a.name)));
    }
    let file = host.find(&roots, &name).ok()??;
    let rel = roots.iter().find_map(|r| file.strip_prefix(&format!("{r}/")))?.to_string();
    Some(Transcript { provider: provider.into(), id: id.into(), file, rel })
}

/// Claude's newest conversation in `cwd` on `host`: what a session forked there carries on from until its first turn
/// writes its own.
pub fn latest(host: &dyn Host, provider: &str, cwd: &str) -> Option<Transcript> {
    if provider != "claude" {
        return None;
    }
    let home = host.home().ok()?;
    let dir = format!("{home}/.claude/projects/{}", claude_slug(cwd));
    let newest = host.list(&dir).ok()?.into_iter().filter(|e| !e.dir && e.name.ends_with(".jsonl")).max_by_key(|e| e.mtime)?;
    let id = newest.name.strip_suffix(".jsonl")?.to_string();
    find(host, provider, &id)
}

/// Codex's folder on `host`: `CODEX_HOME`, else `.codex` in the home.
fn codex_home(host: &dyn Host) -> Result<String, String> {
    match host.env("CODEX_HOME").map_err(|e| e.to_string())? {
        Some(dir) if !dir.is_empty() => Ok(dir),
        _ => Ok(format!("{}/.codex", host.home().map_err(|e| e.to_string())?)),
    }
}

/// `cwd` on `host` as a transcript may name it: as given, as it resolves, and on Windows with `\` as well as `/`.
pub fn paths(host: &dyn Host, cwd: &str) -> Vec<String> {
    let mut list = vec![cwd.to_string()];
    if let Some(real) = host.realpath(cwd).ok().filter(|p| p != cwd) {
        list.push(real);
    }
    for p in list.clone() {
        let native = native(&p);
        if !list.contains(&native) {
            list.push(native);
        }
    }
    list
}

/// `path` as the agents on its machine write it: `C:\…` on Windows, as given elsewhere.
pub fn native(path: &str) -> String {
    if drive_path(path) { path.replace('/', "\\") } else { path.to_string() }
}

/// Whether `path` is on a Windows drive, `C:/…` or `C:\…`.
pub fn drive_path(path: &str) -> bool {
    path.as_bytes().get(..3).is_some_and(|p| p[0].is_ascii_alphabetic() && p[1] == b':' && matches!(p[2], b'/' | b'\\'))
}

/// Claude's folder name for a project at `path`: each character that isn't a letter or digit becomes `-`.
pub fn claude_slug(path: &str) -> String {
    path.chars().map(|c| if c.is_ascii_alphanumeric() { c } else { '-' }).collect()
}

/// `text` with `from`, and each path under it, pointing at `to` instead, wherever it appears: as a JSON value or
/// inside one, such as a message naming a file. A longer name that starts the same, like `from2`, stays. A path under
/// `from` takes `to`'s separators too.
pub fn moved(text: &str, from: &str, to: &str) -> String {
    let json = |s: &str| serde_json::to_string(s).unwrap_or_default();
    let separator = |s: &str| if s.contains('\\') { r"\\" } else { "/" };
    let (was, now) = (separator(from), separator(to));
    let (from, to) = (json(from), json(to));
    let (from, to) = (&from[1..from.len() - 1], &to[1..to.len() - 1]);
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    while let Some(at) = rest.find(from) {
        let after = &rest[at + from.len()..];
        let whole = !after.starts_with(|c: char| c.is_alphanumeric() || matches!(c, '-' | '_' | '.'));
        out.push_str(&rest[..at]);
        out.push_str(if whole { to } else { from });
        rest = after;
        if whole && was != now {
            let (under, more) = rest.split_at(path_end(rest));
            out.push_str(&under.replace(was, now));
            rest = more;
        }
    }
    out + rest
}

/// Where a path that runs on in JSON text `s` ends: at a quote, a space, punctuation, or an escape other than `\\`.
/// A message may go on past a path, so a space inside a folder's name ends it too, and past it the separators stay.
fn path_end(s: &str) -> usize {
    let b = s.as_bytes();
    let mut i = 0;
    while i < b.len() {
        match b[i] {
            b'\\' if b.get(i + 1) == Some(&b'\\') => i += 2,
            b'\\' | b'"' | b'\'' | b'`' | b',' | b';' | b'(' | b')' | b'[' | b']' | b'{' | b'}' | b'<' | b'>' | b'|' => break,
            c if c.is_ascii_whitespace() => break,
            _ => i += 1,
        }
    }
    i
}

/// Where `t` goes on the host, for a session in `cwd` there.
fn destination(host: &dyn Host, t: &Transcript, cwd: &str) -> Result<String, String> {
    match t.provider.as_str() {
        "claude" => {
            let status = run(host, "", &["claude", "auth", "status"]).unwrap_or_default();
            let projects = serde_json::from_str::<serde_json::Value>(&status).ok().and_then(|v| v["projectsDirectory"].as_str().map(String::from));
            let projects = match projects {
                Some(p) => p,
                None => format!("{}/.claude/projects", host.home().map_err(|e| e.to_string())?),
            };
            Ok(format!("{projects}/{}/{}.jsonl", claude_slug(cwd), t.id))
        }
        _ => Ok(format!("{}/sessions/{}", codex_home(host)?, t.rel)),
    }
}

/// How much of a transcript one zstd frame holds. A transcript runs to a hundred megabytes, and one write holding it all
/// keeps every other call to the host waiting, with nothing to show how far it got. Its images come twice, in a message
/// and in its tool result, too far apart for zstd's usual window; a window as big as the frame finds them, which makes
/// it about 4× smaller.
pub const FRAME: usize = 16 << 20;

/// Writes `t`, read on `source`, on `host` for a session in `to` there, moved from `from` on the source, and checks
/// every byte landed. It goes as zstd frames, with `sent(done, total)` after each.
pub fn carry(source: &dyn Host, host: &dyn Host, t: &Transcript, from: &[&str], to: &str, sent: &mut dyn FnMut(usize, usize)) -> Result<String, String> {
    let mut text = String::from_utf8(source.read(&t.file).map_err(|e| e.to_string())?).map_err(|e| e.to_string())?;
    let written = native(to);
    for f in from {
        text = moved(&text, f, &written);
    }
    let path = destination(host, t, to)?;
    let parent = path.rsplit_once('/').map_or("", |(dir, _)| dir);
    host.mkdir(parent).map_err(|e| e.to_string())?;
    host.write(&path, &[]).map_err(|e| e.to_string())?;
    let mut done = 0;
    for piece in text.as_bytes().chunks(FRAME) {
        frame(piece).and_then(|f| host.append_frame(&path, &f)).map_err(|e| e.to_string())?;
        done += piece.len();
        sent(done, text.len());
    }
    match host.size(&path).map_err(|e| e.to_string())? {
        Some(n) if n == text.len() as u64 => Ok(path),
        _ => Err("The conversation didn’t arrive whole".into()),
    }
}

pub(crate) fn frame(piece: &[u8]) -> std::io::Result<Vec<u8>> {
    let mut zstd = zstd::bulk::Compressor::new(1)?;
    zstd.set_parameter(zstd::zstd_safe::CParameter::WindowLog(FRAME.ilog2()))?;
    zstd.set_parameter(zstd::zstd_safe::CParameter::EnableLongDistanceMatching(true))?;
    zstd.compress(piece)
}

#[cfg(test)]
mod tests {
    use super::{FRAME, carry, claude_slug, codex_home, find, moved, native, paths};
    use crate::testing::{folder, scratch};

    #[test]
    fn claude_names_a_project_folder_by_its_path_with_dashes() {
        assert_eq!(claude_slug("/Users/me/.anywhere/worktrees/app/feat-x"), "-Users-me--anywhere-worktrees-app-feat-x");
        assert_eq!(claude_slug(r"C:\Users\me\app"), "C--Users-me-app");
        assert_eq!(claude_slug("C:/Users/me/app"), "C--Users-me-app");
    }

    #[test]
    fn a_moved_transcript_points_at_the_host_folder_and_paths_under_it_even_in_messages_but_not_lookalikes() {
        let line = r#"{"cwd":"/Users/me/app","file":"/Users/me/app/src/a.rs","other":"/Users/me/app2","dot":"/Users/me/app.old","said":"Fixed in /Users/me/app/src/a.rs."}"#;
        assert_eq!(
            moved(line, "/Users/me/app", "/home/dev/w"),
            r#"{"cwd":"/home/dev/w","file":"/home/dev/w/src/a.rs","other":"/Users/me/app2","dot":"/Users/me/app.old","said":"Fixed in /home/dev/w/src/a.rs."}"#
        );
    }

    #[test]
    fn a_transcript_moves_from_a_unix_folder_to_a_windows_one_and_back() {
        let mac = r#"{"cwd":"/Users/me/app","other":"/Users/me/app2"}"#;
        let windows = r#"{"cwd":"C:\\Users\\me\\w","other":"/Users/me/app2"}"#;
        assert_eq!(moved(mac, "/Users/me/app", &native("C:/Users/me/w")), windows);
        let mut back = windows.to_string();
        for from in ["C:/Users/me/w", &native("C:/Users/me/w")] {
            back = moved(&back, from, "/Users/me/app");
        }
        assert_eq!(back, mac);
    }

    #[test]
    fn codex_home_is_the_hosts_codex_home_variable_or_its_dot_codex() {
        let mut host = folder("/h");
        assert_eq!(codex_home(&host).unwrap(), "/h/.codex");
        host.var = |name| (name == "CODEX_HOME").then(|| "/elsewhere/codex".into());
        assert_eq!(codex_home(&host).unwrap(), "/elsewhere/codex");
    }

    #[test]
    fn a_file_under_the_folder_takes_the_destinations_separators_up_to_where_its_path_ends() {
        let mac = r#"{"file":"/Users/me/app/src/a.rs","said":"see /Users/me/app/src/a.rs, then \"/Users/me/app/b\""}"#;
        let windows = r#"{"file":"C:\\Users\\me\\w\\src\\a.rs","said":"see C:\\Users\\me\\w\\src\\a.rs, then \"C:\\Users\\me\\w\\b\""}"#;
        assert_eq!(moved(mac, "/Users/me/app", &native("C:/Users/me/w")), windows);
        assert_eq!(moved(windows, &native("C:/Users/me/w"), "/Users/me/app"), mac);
        let two = r#"{"said":"/Users/me/app/a.rs and/or /Users/me/app/b.rs"}"#;
        assert_eq!(moved(two, "/Users/me/app", &native("C:/Users/me/w")), r#"{"said":"C:\\Users\\me\\w\\a.rs and/or C:\\Users\\me\\w\\b.rs"}"#);
        let printed = r#"{"cmd":"printf '/Users/me/app\\n'"}"#;
        assert_eq!(moved(printed, "/Users/me/app", "/home/dev/w"), r#"{"cmd":"printf '/home/dev/w\\n'"}"#);
    }

    #[test]
    fn only_a_drive_path_takes_windows_separators() {
        assert_eq!(native("C:/Users/me/w"), r"C:\Users\me\w");
        assert_eq!(native(r"C:\Users\me\w"), r"C:\Users\me\w");
        assert_eq!(native("/home/dev/w"), "/home/dev/w");
        assert_eq!(native("C:"), "C:");
    }

    #[test]
    fn transcripts_are_found_in_the_agents_own_folder_and_in_account_folders_old_and_new() {
        let home = scratch("find");
        let h = home.to_str().unwrap();
        let mac = folder(h);
        let claude = home.join(".anywhere/accounts/claude/acc1/projects/-x");
        std::fs::create_dir_all(&claude).unwrap();
        std::fs::write(claude.join("abc.jsonl"), "{}").unwrap();
        let moved_account = home.join(".zoes/accounts/claude/acc2/projects/-y");
        std::fs::create_dir_all(&moved_account).unwrap();
        std::fs::write(moved_account.join("def.jsonl"), "{}").unwrap();
        let codex = home.join(".codex/sessions/2026/11/21");
        std::fs::create_dir_all(&codex).unwrap();
        std::fs::write(codex.join("rollout-2026-11-21T10-00-00-th1.jsonl"), "{}").unwrap();
        let c = find(&mac, "claude", "abc").unwrap();
        assert_eq!(c.file, format!("{h}/.anywhere/accounts/claude/acc1/projects/-x/abc.jsonl"));
        assert_eq!(c.rel, "-x/abc.jsonl");
        assert_eq!(find(&mac, "claude", "def").unwrap().rel, "-y/def.jsonl");
        let x = find(&mac, "codex", "th1").unwrap();
        assert_eq!(x.rel, "2026/11/21/rollout-2026-11-21T10-00-00-th1.jsonl");
        assert_eq!(find(&mac, "claude", "nope"), None);
        assert_eq!(find(&mac, "claude", "a*"), None, "an id is a name, never a pattern");
    }

    #[test]
    #[cfg(unix)]
    fn a_transcript_behind_a_linked_folder_is_found_but_not_one_outside_an_accounts_projects() {
        let home = scratch("find-links");
        let mac = folder(home.to_str().unwrap());
        let elsewhere = home.join("elsewhere/-x");
        std::fs::create_dir_all(&elsewhere).unwrap();
        std::fs::write(elsewhere.join("abc.jsonl"), "{}").unwrap();
        std::fs::create_dir_all(home.join(".claude")).unwrap();
        std::os::unix::fs::symlink(home.join("elsewhere"), home.join(".claude/projects")).unwrap();
        assert_eq!(find(&mac, "claude", "abc").unwrap().rel, "-x/abc.jsonl");
        let stray = home.join(".anywhere/accounts/claude/acc1/plugins/p/projects/-y");
        std::fs::create_dir_all(&stray).unwrap();
        std::fs::write(stray.join("stray.jsonl"), "{}").unwrap();
        assert_eq!(find(&mac, "claude", "stray"), None);
    }

    #[test]
    #[cfg(unix)]
    fn a_folder_reached_through_a_link_is_named_both_ways() {
        let root = scratch("paths");
        let real = root.join("real");
        std::fs::create_dir_all(&real).unwrap();
        let link = root.join("link");
        std::os::unix::fs::symlink(&real, &link).unwrap();
        let mac = folder(root.to_str().unwrap());
        assert_eq!(paths(&mac, link.to_str().unwrap()), vec![link.to_str().unwrap().to_string(), real.to_str().unwrap().to_string()]);
        assert_eq!(paths(&mac, real.to_str().unwrap()), vec![real.to_str().unwrap().to_string()]);
    }

    #[test]
    fn a_windows_folder_is_named_with_either_separator() {
        let root = scratch("paths-windows");
        let mac = folder(root.to_str().unwrap());
        assert_eq!(paths(&mac, "C:/nowhere/app"), vec!["C:/nowhere/app".to_string(), r"C:\nowhere\app".to_string()]);
    }

    #[test]
    fn a_codex_conversation_lands_under_the_hosts_codex_home_with_its_folder_moved() {
        let home = scratch("carry-mac");
        let dir = home.join(".codex/sessions/2026/11/21");
        std::fs::create_dir_all(&dir).unwrap();
        std::fs::write(dir.join("rollout-x-th1.jsonl"), "{\"cwd\":\"/Users/me/app\"}\n").unwrap();
        let mac = folder(home.to_str().unwrap());
        let t = find(&mac, "codex", "th1").unwrap();
        let host_home = scratch("carry-host");
        let host = folder(host_home.to_str().unwrap());
        let path = carry(&mac, &host, &t, &["/Users/me/app"], "/home/dev/w", &mut |_, _| {}).unwrap();
        assert_eq!(path, format!("{}/.codex/sessions/2026/11/21/rollout-x-th1.jsonl", host_home.to_str().unwrap()));
        assert_eq!(std::fs::read_to_string(path).unwrap(), "{\"cwd\":\"/home/dev/w\"}\n");
    }

    #[test]
    fn a_conversation_moved_to_a_windows_folder_names_it_as_the_agent_there_writes_it() {
        let home = scratch("carry-to-windows");
        let dir = home.join(".codex/sessions/2026/12/01");
        std::fs::create_dir_all(&dir).unwrap();
        std::fs::write(dir.join("rollout-x-th4.jsonl"), "{\"cwd\":\"/Users/me/app\"}\n").unwrap();
        let mac = folder(home.to_str().unwrap());
        let t = find(&mac, "codex", "th4").unwrap();
        let host_home = scratch("carry-windows-host");
        let path = carry(&mac, &folder(host_home.to_str().unwrap()), &t, &["/Users/me/app"], "C:/Users/me/w", &mut |_, _| {}).unwrap();
        assert_eq!(std::fs::read_to_string(path).unwrap(), "{\"cwd\":\"C:\\\\Users\\\\me\\\\w\"}\n");
    }

    #[test]
    fn a_transcript_longer_than_one_frame_lands_whole_and_says_how_far_it_got() {
        let home = scratch("frames-mac");
        let dir = home.join(".codex/sessions/2026/11/22");
        std::fs::create_dir_all(&dir).unwrap();
        let line = format!("{{\"cwd\":\"/Users/me/app\",\"pad\":\"{}\"}}\n", "x".repeat(1000));
        let body = line.repeat(FRAME / line.len() + 100);
        std::fs::write(dir.join("rollout-x-th3.jsonl"), &body).unwrap();
        let mac = folder(home.to_str().unwrap());
        let t = find(&mac, "codex", "th3").unwrap();
        let host_home = scratch("frames-host");
        let host = folder(host_home.to_str().unwrap());
        let mut heard = vec![];
        let path = carry(&mac, &host, &t, &["/Users/me/app"], "/home/dev/w", &mut |done, of| heard.push((done, of))).unwrap();
        let landed = std::fs::read_to_string(path).unwrap();
        assert_eq!(landed, moved(&body, "/Users/me/app", "/home/dev/w"));
        let total = landed.len();
        assert!(total > FRAME);
        assert_eq!(heard, vec![(FRAME, total), (total, total)]);
    }
}
