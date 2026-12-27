//! What a worktree's row and a session's alerts say about the ticket they run, over plain data.

use agents::tickets::Ticket;
use agents::{Agents, Summary};
use std::collections::HashSet;

/// A ticket as a line names it: "#42 Fix flaky login test".
pub(crate) fn ticket_line(t: &Ticket) -> String {
    if t.number > 0 { format!("#{} {}", t.number, t.title) } else { t.title.clone() }
}

/// The ticket that runs in `tree`'s worktree, as its row's hover card names it.
pub(crate) fn tree_ticket_line(agents: &Agents, tree: &str) -> Option<String> {
    agents.board.tickets.iter().find(|t| !t.worktree.is_empty() && t.worktree == tree).map(ticket_line)
}

pub(crate) fn session_ticket<'a>(a: &Summary, agents: &'a Agents) -> Option<&'a Ticket> {
    agents.board.tickets.iter().find(|t| !t.agent_id.is_empty() && t.agent_id == a.id)
}

/// Sessions whose Done never alerts: the Board carries what a ticket finished.
pub(crate) fn quiet_done(agents: &Agents) -> HashSet<String> {
    agents.board.tickets.iter().filter(|t| !t.agent_id.is_empty()).map(|t| t.agent_id.clone()).collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use agents::tickets::{Board, State};
    use std::sync::Arc;

    fn ticket(number: u64) -> Ticket {
        Ticket {
            id: format!("tk{number}"),
            title: "Fix flaky login test".into(),
            prompt: String::new(),
            provider: "claude".into(),
            folder: "/repo".into(),
            base: String::new(),
            state: State::Live,
            order: 0,
            status: Default::default(),
            why: String::new(),
            agent_id: format!("a{number}"),
            terminal_id: String::new(),
            worktree: format!("/wt/{number}"),
            created_at: 0,
            changed_at: 0,
            closed_at: 0,
            closed_why: Default::default(),
            number,
            priority: 0,
            labels: Vec::new(),
            picked: String::new(),
        }
    }

    fn agents(tickets: Vec<Ticket>) -> Agents {
        Agents { board: Arc::new(Board { tickets, ..Default::default() }), ..Default::default() }
    }

    fn session(id: &str) -> Summary {
        Summary { id: id.into(), status: "done".into(), attached: true, ..Default::default() }
    }

    #[test]
    fn a_worktree_rows_tip_names_its_ticket() {
        let a = agents(vec![ticket(42), ticket(7)]);
        assert_eq!(tree_ticket_line(&a, "/wt/42").as_deref(), Some("#42 Fix flaky login test"));
        assert_eq!(tree_ticket_line(&a, "/elsewhere"), None);
    }

    #[test]
    fn a_ticket_session_is_the_tickets() {
        let a = agents(vec![ticket(42)]);
        assert_eq!(session_ticket(&session("a42"), &a).map(ticket_line).as_deref(), Some("#42 Fix flaky login test"));
        assert_eq!(session_ticket(&session("mine"), &a), None);
    }

    #[test]
    fn done_never_alerts_for_a_ticket_session() {
        let quiet = quiet_done(&agents(vec![ticket(42)]));
        assert!(quiet.contains("a42") && !quiet.contains("mine"));
    }
}
