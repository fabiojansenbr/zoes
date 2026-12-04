//! The Bots page's decisions over plain data: which teams show and in what order, what each PM card says, and which Bots
//! count as working.

use crate::desktop::chrome::Screen;
use crate::status::Status;
use agents::teams::{PM, Team};
use agents::{Permission, Summary};

/// What a team's PM card says.
#[derive(Clone, Debug, Default, PartialEq)]
pub(crate) struct Pm {
    /// Its session's agent id; empty while the team's first PM starts.
    pub agent: String,
    /// The last thing it said.
    pub line: String,
    /// What it waits on the user for: its pending ask, else its last line.
    pub ask: String,
    /// When its session last changed, in ms.
    pub since: i64,
    pub status: Option<Status>,
}

impl Pm {
    /// The PM waits on the user: its card takes the Needs-you look.
    pub(crate) fn needs_you(&self) -> bool {
        self.status == Some(Status::NeedsYou)
    }

    /// A card with a session behind it opens that session.
    pub(crate) fn opens(&self) -> bool {
        !self.agent.is_empty()
    }

    /// What it waits on the user for, or a nudge to open its chat when it names nothing.
    pub(crate) fn asking(&self) -> String {
        if self.ask.is_empty() { "Open the chat to answer the PM.".to_string() } else { self.ask.clone() }
    }

    /// The card's inset under its status: the ask while it waits on the user, as Automations' card under Needs you, else
    /// its last line, or a stand-in while it starts or before it says anything.
    pub(crate) fn inset(&self) -> String {
        match (self.opens(), self.needs_you(), self.line.is_empty()) {
            (false, _, _) => "The PM is starting. It'll greet you here once it's ready.".to_string(),
            (true, true, _) => self.asking(),
            (true, false, true) => "Nothing said yet.".to_string(),
            (true, false, false) => self.line.clone(),
        }
    }
}

/// A Bot the PM hired that is still at work.
#[derive(Clone, Debug, PartialEq)]
pub(crate) struct Worker {
    pub agent: String,
    /// Its role's name: `Dev`, `QA`, ...
    pub role: String,
    pub title: String,
    pub provider: String,
    pub status: Status,
}

/// One team's section of the page.
#[derive(Clone, Debug, PartialEq)]
pub(crate) struct Section {
    pub team: String,
    pub pm: Pm,
    pub working: Vec<Worker>,
}

/// The teams in the order the page shows them: by their project's place on the sidebar, then the rest as they were made.
pub(crate) fn order<'a>(teams: &'a [Team], projects: &[String]) -> Vec<&'a Team> {
    let mut shown: Vec<&Team> = teams.iter().collect();
    shown.sort_by_key(|t| (projects.iter().position(|p| *p == t.project).unwrap_or(usize::MAX), t.created_at));
    shown
}

/// The team's PM: the session pocketd names, else the one playing its PM; `pending` holds the asks waiting on the user.
pub(crate) fn pm_of(team: &Team, list: &[Summary], pending: &[Permission]) -> Pm {
    let named = list.iter().find(|a| !team.pm.is_empty() && a.id == team.pm);
    let playing = || list.iter().find(|a| a.bot.as_ref().is_some_and(|b| b.team == team.id && b.role == PM));
    named.or_else(playing).map_or_else(Pm::default, |a| {
        let line = last_line(&a.recap.said);
        let ask = pending.iter().find(|p| p.agent_id == a.id).map_or_else(|| line.clone(), ask_text);
        Pm { agent: a.id.clone(), line, ask, since: a.updated_at, status: Status::of(a) }
    })
}

/// An ask as one line: a question's own words, else what the agent wants to do, as Automations' Needs-you card says it.
fn ask_text(p: &Permission) -> String {
    p.questions().into_iter().map(|q| q.question).find(|q| !q.is_empty()).unwrap_or_else(|| p.ask())
}

/// The projects Create software house offers: one team per project, so a project that has one is left out.
pub(crate) fn pickable(projects: Vec<String>, teams: &[Team]) -> Vec<String> {
    projects.into_iter().filter(|p| !teams.iter().any(|t| t.project == *p)).collect()
}

/// The Bots the team's PM hired that are working or waiting on an answer, the earliest hired first.
pub(crate) fn working(team: &Team, list: &[Summary]) -> Vec<Worker> {
    let pm = pm_of(team, list, &[]).agent;
    let mut hired: Vec<&Summary> = list
        .iter()
        .filter(|a| a.id != pm && a.bot.as_ref().is_some_and(|b| b.team == team.id && b.role != PM))
        .filter(|a| matches!(Status::of(a), Some(Status::Working | Status::NeedsYou)))
        .collect();
    hired.sort_by_key(|a| a.created_at);
    hired
        .into_iter()
        .map(|a| Worker {
            agent: a.id.clone(),
            role: a.bot.as_ref().map(|b| b.name.clone()).unwrap_or_default(),
            title: a.title.clone(),
            provider: a.provider.clone(),
            status: Status::of(a).unwrap_or(Status::Working),
        })
        .collect()
}

/// Team `team`'s section of the page.
pub(crate) fn section(team: &Team, list: &[Summary], pending: &[Permission]) -> Section {
    Section { team: team.id.clone(), pm: pm_of(team, list, pending), working: working(team, list) }
}

/// The last non-empty line of what the PM said.
fn last_line(said: &str) -> String {
    said.lines().map(str::trim).rfind(|l| !l.is_empty()).unwrap_or_default().to_string()
}

/// An older pocketd keeps no teams, so the page can't stay up.
pub(crate) fn reachable(screen: Screen, offered: bool) -> Screen {
    if screen == Screen::Bots && !offered { Screen::Sessions } else { screen }
}

/// What a team menu's row does.
#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum Action {
    Reset,
    Delete,
}

/// What the page asks of `Desktop`.
#[derive(Clone, Debug, PartialEq)]
pub(crate) enum BotsEvent {
    CloseMenus,
    ToggleMenu(Menu),
    /// Make a team in the project at this folder; none makes it in a new Scratch folder.
    Create(Option<String>),
    Reset(String),
    AskDelete(String),
    OpenSession(String),
}

impl Action {
    /// The event the row sends for team `team`: a reset goes straight to pocketd, a delete asks first.
    pub(crate) fn event(self, team: &str) -> BotsEvent {
        match self {
            Action::Reset => BotsEvent::Reset(team.to_string()),
            Action::Delete => BotsEvent::AskDelete(team.to_string()),
        }
    }
}

/// The page's popups, one at a time.
#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Menu {
    /// The project picker of Create software house, under the top bar's button.
    Create,
    /// The same picker under the empty page's button.
    CreateHere,
    /// The ⋯ menu of team `id`.
    Team(String),
}

/// The menu still open once the teams are `teams`: a gone team's menu shuts.
pub(crate) fn keep_menu(menu: Option<Menu>, teams: &[Section]) -> Option<Menu> {
    match menu {
        Some(Menu::Team(id)) if !teams.iter().any(|s| s.team == id) => None,
        menu => menu,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use agents::Bot;

    fn team(id: &str, project: &str, pm: &str, created_at: i64) -> Team {
        Team { id: id.into(), project: project.into(), pm: pm.into(), created_at, ..Default::default() }
    }

    fn bot(id: &str, team: &str, role: &str, name: &str, status: &str, created_at: i64) -> Summary {
        let bot = Some(Bot { role: role.into(), name: name.into(), team: team.into() });
        Summary { id: id.into(), status: status.into(), attached: true, created_at, bot, ..Default::default() }
    }

    fn ids(teams: Vec<&Team>) -> Vec<&str> {
        teams.into_iter().map(|t| t.id.as_str()).collect()
    }

    #[test]
    fn teams_follow_the_sidebars_project_order_and_the_rest_come_after_as_they_were_made() {
        let teams = [team("team-c", "/scratch/c", "", 1), team("team-b", "/w/b", "", 3), team("team-a", "/w/a", "", 2), team("team-d", "/scratch/d", "", 0)];
        assert_eq!(ids(order(&teams, &["/w/a".into(), "/w/b".into()])), ["team-a", "team-b", "team-d", "team-c"]);
        assert_eq!(ids(order(&teams, &[])), ["team-d", "team-c", "team-a", "team-b"]);
    }

    #[test]
    fn only_the_teams_hired_bots_still_at_work_count_as_working() {
        let list = [
            bot("pm1", "team-a", "pm", "PM", "working", 1),
            bot("dev1", "team-a", "dev", "Dev", "working", 3),
            bot("qa1", "team-a", "qa", "QA", "needsYou", 2),
            bot("done1", "team-a", "designer", "Designer", "done", 4),
            bot("other", "team-b", "dev", "Dev", "working", 5),
            Summary { id: "plain".into(), status: "working".into(), attached: true, ..Default::default() },
        ];
        let workers = working(&team("team-a", "/w/a", "pm1", 0), &list);
        assert_eq!(workers.iter().map(|w| (w.agent.as_str(), w.role.as_str())).collect::<Vec<_>>(), [("qa1", "QA"), ("dev1", "Dev")]);
        assert_eq!(workers[0].status, Status::NeedsYou);
    }

    #[test]
    fn the_pm_card_needs_the_user_only_while_the_pm_waits_on_them_and_says_its_last_line() {
        let mut pm = bot("pm1", "team-a", "pm", "PM", "needsYou", 1);
        pm.recap.said = "I wrote the spec.\nCan you approve it?\n".into();
        let card = pm_of(&team("team-a", "/w/a", "pm1", 0), std::slice::from_ref(&pm), &[]);
        assert!(card.needs_you() && card.opens());
        assert_eq!(card.line, "Can you approve it?");
        pm.status = "working".into();
        assert!(!pm_of(&team("team-a", "/w/a", "pm1", 0), std::slice::from_ref(&pm), &[]).needs_you());
    }

    #[test]
    fn a_team_whose_pm_is_still_starting_has_a_card_that_opens_nothing() {
        let card = pm_of(&team("team-a", "/w/a", "", 0), &[], &[]);
        assert!(!card.opens() && !card.needs_you());
        let playing = bot("pm2", "team-a", "pm", "PM", "idle", 1);
        assert_eq!(pm_of(&team("team-a", "/w/a", "", 0), &[playing], &[]).agent, "pm2");
    }

    #[test]
    fn a_waiting_pm_states_its_pending_ask_and_falls_back_to_its_last_line() {
        let mut pm = bot("pm1", "team-a", "pm", "PM", "needsYou", 1);
        pm.recap.said = "Spec drafted.".into();
        let t = team("team-a", "/w/a", "pm1", 0);
        let shell = Permission {
            agent_id: "pm1".into(),
            tool_name: "Bash".into(),
            detail: agents::Detail { kind: "shell".into(), command: "pnpm test".into(), ..Default::default() },
            ..Default::default()
        };
        assert_eq!(pm_of(&t, std::slice::from_ref(&pm), std::slice::from_ref(&shell)).ask, "Wants to run pnpm test");
        let input = serde_json::json!({"questions": [{"question": "Email only, or Google too?", "header": "Sign-in", "options": []}]});
        let question = Permission {
            agent_id: "pm1".into(),
            tool_name: "AskUserQuestion".into(),
            detail: agents::Detail { kind: "other".into(), name: "AskUserQuestion".into(), input, ..Default::default() },
            ..Default::default()
        };
        assert_eq!(pm_of(&t, std::slice::from_ref(&pm), &[question]).ask, "Email only, or Google too?");
        let elsewhere = Permission { agent_id: "other".into(), ..shell };
        assert_eq!(pm_of(&t, std::slice::from_ref(&pm), &[elsewhere]).ask, "Spec drafted.");
    }

    #[test]
    fn a_waiting_pms_card_shows_its_ask_under_needs_you_and_its_last_line_otherwise() {
        let t = team("team-a", "/w/a", "pm1", 0);
        let pm = bot("pm1", "team-a", "pm", "PM", "needsYou", 1);
        let shell = Permission {
            agent_id: "pm1".into(),
            tool_name: "Bash".into(),
            detail: agents::Detail { kind: "shell".into(), command: "pnpm test".into(), ..Default::default() },
            ..Default::default()
        };
        assert_eq!(pm_of(&t, std::slice::from_ref(&pm), std::slice::from_ref(&shell)).inset(), "Wants to run pnpm test");
        assert_eq!(pm_of(&t, std::slice::from_ref(&pm), &[]).inset(), "Open the chat to answer the PM.");
        let mut idle = bot("pm1", "team-a", "pm", "PM", "idle", 1);
        assert_eq!(pm_of(&t, std::slice::from_ref(&idle), &[]).inset(), "Nothing said yet.");
        idle.recap.said = "Spec drafted.".into();
        assert_eq!(pm_of(&t, std::slice::from_ref(&idle), &[]).inset(), "Spec drafted.");
        assert_eq!(pm_of(&team("team-a", "/w/a", "", 0), &[], &[]).inset(), "The PM is starting. It'll greet you here once it's ready.");
    }

    #[test]
    fn create_software_house_leaves_out_projects_that_already_have_a_team() {
        let teams = [team("team-a", "/w/a", "", 0)];
        assert_eq!(pickable(vec!["/w/a".into(), "/w/b".into()], &teams), ["/w/b"]);
        assert_eq!(pickable(vec!["/w/a".into()], &[]), ["/w/a"]);
    }

    #[test]
    fn a_reset_goes_straight_to_pocketd_and_a_delete_asks_first() {
        assert_eq!(Action::Reset.event("team-a"), BotsEvent::Reset("team-a".into()));
        assert_eq!(Action::Delete.event("team-a"), BotsEvent::AskDelete("team-a".into()));
    }

    #[test]
    fn a_deleted_teams_menu_shuts_and_the_create_picker_stays() {
        let section = Section { team: "team-a".into(), pm: Pm::default(), working: vec![] };
        assert_eq!(keep_menu(Some(Menu::Team("team-b".into())), std::slice::from_ref(&section)), None);
        assert_eq!(keep_menu(Some(Menu::Team("team-a".into())), std::slice::from_ref(&section)), Some(Menu::Team("team-a".into())));
        assert_eq!(keep_menu(Some(Menu::Create), &[]), Some(Menu::Create));
        assert_eq!(keep_menu(Some(Menu::CreateHere), &[]), Some(Menu::CreateHere));
    }

    #[test]
    fn the_page_leaves_once_pocketd_stops_keeping_teams() {
        assert_eq!(reachable(Screen::Bots, false), Screen::Sessions);
        assert_eq!(reachable(Screen::Bots, true), Screen::Bots);
        assert_eq!(reachable(Screen::Board, false), Screen::Board);
    }
}
