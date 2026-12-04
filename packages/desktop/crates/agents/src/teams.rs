//! Software house teams, as pocketd's `team.list` sends them, and the Bots a team is made of.

use serde::Deserialize;
use std::collections::hash_map::RandomState;
use std::hash::{BuildHasher, Hasher};

/// The PM's role id, as a session's `bot.role` holds it.
pub const PM: &str = "pm";

/// A team of Bots working in one folder, its PM the user's only contact.
#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default, rename_all = "camelCase")]
pub struct Team {
    pub id: String,
    /// The folder it works in: a project's, or a Scratch folder when it was made with no project.
    pub project: String,
    pub kind: String,
    /// The PM's agent id; empty while its first PM starts.
    pub pm: String,
    /// The PM's terminal.
    pub terminal_id: String,
    pub created_at: i64,
}

/// A role a team's Bot plays, as pocketd's `bots.Roles` describes it.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Role {
    pub id: &'static str,
    pub name: &'static str,
    pub description: &'static str,
}

/// The Software house's roles, the PM first; mirrors `packages/pocketd/internal/bots/bots.go`.
pub const ROLES: [Role; 6] = [
    Role {
        id: PM,
        name: "PM",
        description: "The client's only contact: clarifies the request, writes the spec, hires the other bots and hands the go-live to the client.",
    },
    Role {
        id: "tech-lead",
        name: "Tech Lead",
        description: "Writes the technical design, splits it into tasks and reviews every Dev's pull request against the spec.",
    },
    Role { id: "dev", name: "Dev", description: "Implements one task in its own worktree, tests it and opens a pull request." },
    Role { id: "designer", name: "Designer", description: "Draws clickable HTML mockups in the project's own style for the client to approve." },
    Role {
        id: "qa",
        name: "QA",
        description: "Runs the app from a pull request's branch and reports pass or fail for each acceptance criterion, with screenshots.",
    },
    Role { id: "devops", name: "DevOps", description: "Sets up CI/CD in GitHub Actions and deploys branches to staging; never sees a secret's value." },
];

/// A fresh id for a team this client asks pocketd to make: `team-` and eight hex digits, as `bots.ValidTeamID` takes.
pub fn new_id() -> String {
    let n = RandomState::new().build_hasher().finish();
    format!("team-{:08x}", n as u32)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::event::{Frame, team_event};
    use crate::{Bot, Event, Summary};
    use serde_json::Value;

    #[test]
    fn a_new_team_id_matches_what_pocketd_takes() {
        let id = new_id();
        let rest = id.strip_prefix("team-").unwrap();
        assert!((1..=32).contains(&rest.len()));
        assert!(rest.chars().all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-'));
    }

    #[test]
    fn the_roles_start_with_the_pm() {
        assert_eq!(ROLES[0].id, PM);
        assert_eq!(ROLES.map(|r| r.name), ["PM", "Tech Lead", "Dev", "Designer", "QA", "DevOps"]);
    }

    #[test]
    fn a_team_list_becomes_the_teams_with_a_scratch_one_lacking_its_pm() {
        let decode = |raw: &str| team_event(&serde_json::from_str::<Frame>(raw).unwrap());
        let Some(Event::Teams(teams)) = decode(golden_text!("server/team_list.json")) else { panic!("no teams") };
        assert_eq!(teams.len(), 2);
        assert_eq!((teams[0].id.as_str(), teams[0].pm.as_str(), teams[0].terminal_id.as_str()), ("team-a1b2c3", "a1", "t1"));
        assert_eq!((teams[1].pm.as_str(), teams[1].created_at), ("", 2));
        assert!(matches!(decode(golden_text!("server/team_list_empty.json")), Some(Event::Teams(teams)) if teams.is_empty()));
        assert!(matches!(decode(r#"{"type":"error","id":"teamreq-4","message":"no such team"}"#), Some(Event::TeamError(_))));
        assert!(decode(r#"{"type":"error","id":"board-4","message":"no"}"#).is_none());
    }

    #[test]
    fn a_session_a_team_runs_carries_its_bot_and_any_other_none() {
        let raw: Value = golden!("server/agent_update_bot.json");
        let pm: Summary = serde_json::from_value(raw["agent"].clone()).unwrap();
        assert_eq!(pm.bot, Some(Bot { role: "pm".into(), name: "PM".into(), team: "team-a1b2c3".into() }));
        let plain: Summary = serde_json::from_str(r#"{"id":"a2"}"#).unwrap();
        assert_eq!(plain.bot, None);
        let teamless: Summary = serde_json::from_str(r#"{"id":"a3","bot":{"role":"dev","name":"Dev"}}"#).unwrap();
        assert_eq!(teamless.bot.map(|b| b.team), Some(String::new()));
    }
}
