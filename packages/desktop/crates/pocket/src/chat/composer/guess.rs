use super::ComposerState;
use crate::desktop::Desktop;
use agents::Item;
use gpui_kit::component::input::RopeExt as _;
use gpui_kit::*;
use std::collections::HashMap;
use theme::*;

/// The message each chat's user would likely send next, asked of pocketd once per finished turn, by agent.
#[derive(Default)]
pub(super) struct Guesses(HashMap<String, Guess>);

struct Guess {
    turn: String,
    state: State,
}

enum State {
    Asked(String),
    Ready(String),
    /// None came, or it was taken: the turn gets no other.
    Spent,
}

impl Guesses {
    pub(super) fn wants(&self, agent: &str, turn: &str) -> bool {
        self.0.get(agent).is_none_or(|g| g.turn != turn)
    }

    pub(super) fn asked(&mut self, agent: &str, turn: &str, request: String) {
        self.0.insert(agent.to_string(), Guess { turn: turn.to_string(), state: State::Asked(request) });
    }

    /// Takes the answer to `request`; false when a newer turn's ask replaced it.
    pub(super) fn answered(&mut self, request: &str, text: Option<String>) -> bool {
        let Some(g) = self.0.values_mut().find(|g| matches!(&g.state, State::Asked(r) if r == request)) else { return false };
        g.state = text.map_or(State::Spent, State::Ready);
        true
    }

    /// Drops the asks a dropped connection will never answer, so their turns ask again.
    pub(super) fn reconnected(&mut self) {
        self.0.retain(|_, g| !matches!(g.state, State::Asked(_)));
    }

    pub(super) fn ready(&self, agent: &str, turn: &str) -> Option<&str> {
        match self.0.get(agent)? {
            Guess { turn: t, state: State::Ready(text) } if t == turn => Some(text),
            _ => None,
        }
    }

    /// Takes `agent`'s waiting guess, which then never shows again.
    pub(super) fn take(&mut self, agent: &str) -> Option<String> {
        let g = self.0.get_mut(agent)?;
        match std::mem::replace(&mut g.state, State::Spent) {
            State::Ready(text) => Some(text),
            other => {
                g.state = other;
                None
            }
        }
    }
}

/// The turn a guess may follow, named by the result that ended it: the last turn, once it and any the agent began itself
/// after the user's last prompt (reports of background work) ended with a reply.
pub(super) fn settled_turn(items: &[Item]) -> Option<&str> {
    let mut top = items.iter().rev().filter(|it| it.parent_tool_use_id.is_none());
    let end = top.next().filter(|it| it.kind == "result" && it.ok)?;
    let mut replied = false;
    for it in top {
        match it.kind.as_str() {
            "assistant" => replied |= !it.text.trim().is_empty(),
            "user" => return (replied && it.origin.is_empty()).then_some(end.id.as_str()),
            _ => {}
        }
    }
    None
}

pub(super) fn ghost(text: &str) -> Div {
    div()
        .px(px(10.))
        .py(px(8.))
        .min_h(px(super::MIN_ROWS as f32 * super::INPUT_LINE_HEIGHT + 16.))
        .line_height(px(super::INPUT_LINE_HEIGHT))
        .text_color(TEXT_4)
        .child(text.to_string())
}

impl Desktop {
    /// Asks pocketd what the focused chat's user would likely send next, once its last turn settled and its composer is
    /// empty and free to show it.
    pub(crate) fn chat_guess(&mut self, cx: &mut Context<Self>) {
        if !self.store.agents.suggest_next {
            return;
        }
        let Some(terminal) = self.focused_chat() else { return };
        let Some(agent) = self.summary(&terminal).cloned() else { return };
        if !self.agents.suggest_offered(hosts::session::untag(&agent.id).0) {
            return;
        }
        // pocketd refuses until its own status settles, which can trail the transcript's result.
        let settled = matches!(agent.status.as_str(), "idle" | "done");
        if !settled || self.chat_mode(&terminal, cx) != super::Mode::Prompt || self.chat_busy(&agent, cx) {
            return;
        }
        let Some(turn) = self.agents.timelines.get(&agent.id).and_then(|items| settled_turn(items)) else { return };
        let composer = self.chats.composer.read(cx);
        if !composer.guesses.wants(&agent.id, turn) || !composer.empty_for(&agent.id, cx) {
            return;
        }
        let turn = turn.to_string();
        let Some(request) = self.outbox.suggest(&agent.id) else { return };
        self.chats.composer.update(cx, |c, _| c.guesses.asked(&agent.id, &turn, request));
    }

    pub(crate) fn chat_guessed(&mut self, request: &str, text: Option<String>, cx: &mut Context<Self>) {
        if self.chats.composer.update(cx, |c, _| c.guesses.answered(request, text)) {
            cx.notify();
        }
    }

    pub(crate) fn chat_reconnected(&mut self, cx: &mut Context<Self>) {
        self.chats.composer.update(cx, |c, _| c.guesses.reconnected());
    }
}

impl ComposerState {
    pub(super) fn empty_for(&self, agent: &str, cx: &App) -> bool {
        let (typed, draft) = self.draft_of(agent, cx);
        typed.trim().is_empty() && !draft.is_some_and(crate::composer::Draft::sends_without_text)
    }

    /// Puts `agent`'s waiting guess in the input as a draft to edit; it never sends.
    pub(super) fn take_guess(&mut self, agent: &str, window: &mut Window, cx: &mut Context<Self>) -> bool {
        let Some(text) = self.guesses.take(agent) else { return false };
        self.input.update(cx, |s, cx| {
            let end = text.len();
            s.set_value(text, window, cx);
            let end = s.text().offset_to_position(end);
            s.set_cursor_position(end, window, cx);
        });
        cx.notify();
        true
    }
}

#[cfg(test)]
mod tests {
    use super::{Guesses, settled_turn};
    use agents::Item;

    fn item(id: &str, kind: &str, text: &str) -> Item {
        Item { id: id.into(), kind: kind.into(), text: text.into(), ok: true, ..Default::default() }
    }

    #[test]
    fn a_guess_follows_only_a_prompted_turn_finished_with_a_reply() {
        let user = |id| item(id, "user", "do it");
        let reply = |id| item(id, "assistant", "Fixed it.");
        let end = |id| item(id, "result", "");
        let sub = Item { parent_tool_use_id: Some("t1".into()), ..item("s", "assistant", "sub") };
        let tool = item("tool", "tool", "");
        assert_eq!(settled_turn(&[user("u1"), reply("a1"), end("r1"), user("u2"), reply("a2"), tool, end("r2"), sub.clone()]), Some("r2"));
        assert_eq!(settled_turn(&[user("u1"), reply("a1")]), None, "still working");
        assert_eq!(settled_turn(&[user("u1"), reply("a1"), Item { ok: false, ..end("r1") }]), None, "failed");
        assert_eq!(settled_turn(&[reply("a0"), end("r0"), item("x", "compact", ""), end("r1")]), None, "no prompt");
        assert_eq!(settled_turn(&[user("u1"), item("a1", "assistant", "  "), end("r1")]), None, "no reply");
        assert_eq!(settled_turn(&[Item { origin: "wake".into(), ..user("u1") }, reply("a1"), end("r1")]), None, "pocketd's wake");
        assert_eq!(settled_turn(&[user("u1"), item("t", "tool", ""), end("r1"), reply("a2"), end("r2")]), Some("r2"), "background report");
        assert_eq!(settled_turn(&[]), None);
    }

    #[test]
    fn each_turn_is_asked_once_and_its_guess_shows_until_taken() {
        let mut g = Guesses::default();
        assert!(g.wants("a", "t1"));
        g.asked("a", "t1", "suggest-1".into());
        assert!(!g.wants("a", "t1"));
        assert_eq!(g.ready("a", "t1"), None);
        assert!(g.answered("suggest-1", Some("Commit it.".into())));
        assert_eq!(g.ready("a", "t1"), Some("Commit it."));
        assert_eq!(g.ready("a", "t2"), None);
        assert_eq!(g.take("a").as_deref(), Some("Commit it."));
        assert_eq!(g.ready("a", "t1"), None);
        assert_eq!(g.take("a"), None);
        assert!(!g.wants("a", "t1"));
        assert!(g.wants("a", "t2"));
    }

    #[test]
    fn an_answer_to_a_replaced_ask_is_dropped_and_none_spends_the_turn() {
        let mut g = Guesses::default();
        g.asked("a", "t1", "suggest-1".into());
        g.asked("a", "t2", "suggest-2".into());
        assert!(!g.answered("suggest-1", Some("stale".into())));
        assert!(g.answered("suggest-2", None));
        assert_eq!(g.ready("a", "t2"), None);
        assert!(!g.wants("a", "t2"));
    }

    #[test]
    fn a_reconnect_asks_again_for_an_unanswered_turn_but_keeps_a_ready_guess() {
        let mut g = Guesses::default();
        g.asked("a", "t1", "suggest-1".into());
        g.asked("b", "t1", "suggest-2".into());
        g.answered("suggest-2", Some("Ship it".into()));
        g.reconnected();
        assert!(g.wants("a", "t1"));
        assert_eq!(g.ready("b", "t1"), Some("Ship it"));
    }
}
