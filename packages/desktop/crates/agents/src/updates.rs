use crate::providers;

struct Release {
    id: &'static str,
    npm: &'static str,
    update: &'static str,
}

const RELEASES: [Release; 4] = [
    Release { id: "claude", npm: "@anthropic-ai/claude-code", update: "claude update" },
    Release { id: "codex", npm: "@openai/codex", update: "" },
    Release { id: "opencode", npm: "opencode-ai", update: "opencode upgrade" },
    Release { id: "pi", npm: "@earendil-works/pi-coding-agent", update: "" },
];

fn release(id: &str) -> Option<&'static Release> {
    RELEASES.iter().find(|r| r.id == id)
}

pub type Version = (u64, u64, u64);

pub fn latest_url(id: &str) -> Option<String> {
    release(id).map(|r| format!("https://registry.npmjs.org/{}/latest", r.npm))
}

pub fn latest(record: &str) -> Option<Version> {
    let record: serde_json::Value = serde_json::from_str(record).ok()?;
    version(record.get("version")?.as_str()?)
}

/// The first x.y.z in what a CLI printed for `--version`, as "2.0.14 (Claude Code)" or "codex-cli 0.46.0".
pub fn version(printed: &str) -> Option<Version> {
    printed.split_whitespace().find_map(|word| {
        let core = word.trim_start_matches('v').split(['-', '+']).next()?;
        let mut parts = core.split('.').map(|p| p.parse::<u64>().ok());
        Some((parts.next()??, parts.next()??, parts.next()??))
    })
}

/// `path` is the program with links resolved. None under Homebrew: `brew upgrade` owns it.
pub fn update_command(id: &str, path: &str) -> Option<String> {
    let r = release(id)?;
    if path.contains("/node_modules/") {
        return Some(format!("npm install -g {}@latest", r.npm));
    }
    if path.contains("/Cellar/") || path.contains("/Caskroom/") {
        return None;
    }
    let own = Some(r.update).filter(|c| !c.is_empty());
    own.or_else(|| providers::get(id).map(|b| b.install.command).filter(|c| !c.is_empty())).map(String::from)
}

#[cfg(test)]
mod tests {
    use super::{latest, latest_url, update_command, version};

    #[test]
    fn a_version_is_the_first_dotted_number_a_cli_prints() {
        assert_eq!(version("2.0.14 (Claude Code)"), Some((2, 0, 14)));
        assert_eq!(version("codex-cli 0.46.0"), Some((0, 46, 0)));
        assert_eq!(version("v1.2.3-beta.1"), Some((1, 2, 3)));
        assert_eq!(version("opencode 1.2"), None);
        assert_eq!(version("command not found: pi"), None);
    }

    #[test]
    fn a_newer_release_compares_part_by_part() {
        assert!(version("0.10.0") > version("0.9.9"));
        assert!(version("2.0.14") == version("v2.0.14"));
    }

    #[test]
    fn npm_s_record_gives_the_latest_version() {
        assert_eq!(latest(r#"{"name":"@openai/codex","version":"0.47.1"}"#), Some((0, 47, 1)));
        assert_eq!(latest("Not Found"), None);
        assert_eq!(latest_url("codex").as_deref(), Some("https://registry.npmjs.org/@openai/codex/latest"));
        assert_eq!(latest_url("hermes"), None);
    }

    #[test]
    fn an_update_runs_through_whatever_installed_the_agent() {
        let npm = "/opt/homebrew/lib/node_modules/@anthropic-ai/claude-code/cli.js";
        assert_eq!(update_command("claude", npm).as_deref(), Some("npm install -g @anthropic-ai/claude-code@latest"));
        assert_eq!(update_command("claude", "/Users/a/.local/share/claude/versions/2.0.14").as_deref(), Some("claude update"));
        assert_eq!(update_command("codex", "/opt/homebrew/Caskroom/codex/0.46.0/codex"), None);
        assert_eq!(update_command("codex", "/Users/a/.local/bin/codex").as_deref(), Some("curl -fsSL https://chatgpt.com/codex/install.sh | sh"));
        assert_eq!(update_command("hermes", "/usr/local/bin/hermes"), None);
    }
}
