use crate::desktop::Desktop;
use ::chat::Command;
use agents::checkpoints::Preview;
use gpui_kit::*;

/// A sent prompt's edit, waiting for the chat to go back to before the prompt; it's sent once the chat has.
#[derive(Clone, Debug, PartialEq)]
pub(crate) struct Resend {
    pub(crate) agent: String,
    pub(crate) seq: i64,
    pub(crate) text: String,
}

/// Whether sending an edit asks first: only when going back could put files back, which takes the user's say.
pub(crate) fn asks_first(preview: &Preview) -> bool {
    preview.files && !preview.paths.is_empty()
}

impl Desktop {
    /// Takes `agent`'s chat back to before the prompt at `seq` and sends `text` in its place, once pocketd said what the
    /// rewind would do to the files.
    pub(crate) fn chat_edit_and_send(&mut self, agent: &str, seq: i64, text: String) {
        self.chats.resend = Some(Resend { agent: agent.to_string(), seq, text });
        self.outbox.rewind_preview(agent, seq);
    }

    /// The edit waiting on `agent`'s rewind to the prompt at `seq`.
    pub(crate) fn resend_for(&self, agent: &str, seq: i64) -> Option<&Resend> {
        self.chats.resend.as_ref().filter(|r| r.agent == agent && r.seq == seq)
    }

    /// Takes `agent`'s chat back to before its prompt at `seq`, with the files when `files`; the chat keeps what came
    /// before the prompt meanwhile.
    pub(crate) fn rewind(&mut self, agent: &str, seq: i64, files: bool) {
        self.agents.rewinding(agent, seq);
        self.outbox.rewind(agent, seq, files);
    }

    /// Sends the edit `agent`'s chat went back for; false when none waited.
    pub(crate) fn chat_resend(&mut self, agent: &str, cx: &mut Context<Self>) -> bool {
        let Some(r) = self.chats.resend.take_if(|r| r.agent == agent) else { return false };
        if let Some(v) = self.chats.views.get(agent) {
            v.update(cx, |v, cx| v.edit_sent(cx));
        }
        self.chat_command(agent, Command::Send(r.text), cx);
        true
    }

    /// Opens the edit again when `agent`'s rewind was cancelled or failed, or puts it in the composer when its box is
    /// gone, so it isn't lost.
    pub(crate) fn chat_resend_dropped(&mut self, agent: &str, window: &mut Window, cx: &mut Context<Self>) {
        let Some(r) = self.chats.resend.take_if(|r| r.agent == agent) else { return };
        let reopened = self.chats.views.get(agent).cloned().is_some_and(|v| v.update(cx, |v, cx| v.edit_unsent(cx)));
        if !reopened {
            self.chat_take_back(agent, &r.text, window, cx);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{Preview, asks_first};

    #[test]
    fn an_edit_asks_first_only_when_going_back_could_put_files_back() {
        let preview = |files, paths: &[&str]| Preview { files, paths: paths.iter().map(|p| p.to_string()).collect(), ..Preview::default() };
        assert!(asks_first(&preview(true, &["src/fold.rs"])));
        assert!(!asks_first(&preview(true, &[])), "no turn since changed a file");
        assert!(!asks_first(&preview(false, &["src/fold.rs"])), "the files can't go back, so there's nothing to choose");
    }
}
