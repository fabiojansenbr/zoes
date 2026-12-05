use super::panel;
use crate::chat::sub_agent::{self, Mark};
use crate::chat::workflow::SessionMark;
use agents::Summary;
use agents::delegations::Phase;
use chat::{Kind, Local};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

#[derive(Clone, Copy, Default, PartialEq, Eq)]
pub(super) struct Remote {
    confirmed: Option<bool>,
    pending: Option<bool>,
}

impl Remote {
    fn status(self) -> &'static str {
        match (self.pending, self.confirmed) {
            (Some(true), _) => "turning on",
            (Some(false), _) => "turning off",
            (None, Some(true)) => "on",
            (None, Some(false)) => "off",
            (None, None) => "status unknown",
        }
    }

    fn switch_state(self) -> Option<bool> {
        self.confirmed.map(|on| self.pending.unwrap_or(on))
    }

    fn color(self) -> Token {
        match (self.pending, self.confirmed) {
            (Some(_), _) => TEXT_3,
            (_, Some(true)) => TEXT,
            _ => TEXT_4,
        }
    }
}

#[derive(Clone, Copy, PartialEq, Eq)]
pub(super) struct Usage {
    used: u64,
    total: u64,
}

impl Usage {
    fn percent(self) -> u64 {
        ((u128::from(self.used.min(self.total)) * 100 + u128::from(self.total) / 2) / u128::from(self.total)) as u64
    }

    fn high(self) -> bool {
        self.percent() >= 85
    }
}

#[derive(Default)]
pub(super) struct Face {
    provider: String,
    name: String,
    branch: Option<String>,
    model_id: Option<String>,
    model: Option<String>,
    pub context: Option<Usage>,
    pub remote: Option<Remote>,
    pub remote_writable: bool,
}

pub(super) struct FaceInputs<'a> {
    provider: &'a str,
    name: &'a str,
    branch: Option<&'a str>,
    model: Option<&'a str>,
    context: Option<Usage>,
    remote: Option<Remote>,
    remote_writable: bool,
}

impl<'a> FaceInputs<'a> {
    pub(super) fn new(agent: &'a Summary, name: &'a str, branch: Option<&'a str>, remote: Option<Remote>, writable: bool) -> Self {
        Self {
            provider: &agent.provider,
            name,
            branch,
            model: agent.model.as_deref().filter(|m| !m.is_empty()),
            context: agent.context().map(|(used, total)| Usage { used, total }),
            remote,
            remote_writable: remote.is_some() && writable,
        }
    }
}

impl Face {
    pub(super) fn matches(&self, input: &FaceInputs<'_>) -> bool {
        self.provider == input.provider
            && self.name == input.name
            && self.branch.as_deref() == input.branch
            && self.model_id.as_deref() == input.model
            && self.context == input.context
            && self.remote == input.remote
            && self.remote_writable == input.remote_writable
    }
}

impl From<FaceInputs<'_>> for Face {
    fn from(input: FaceInputs<'_>) -> Self {
        Self {
            provider: input.provider.to_string(),
            name: input.name.to_string(),
            branch: input.branch.map(str::to_string),
            model_id: input.model.map(str::to_string),
            model: input.model.map(agents::model_name),
            context: input.context,
            remote: input.remote,
            remote_writable: input.remote_writable,
        }
    }
}

pub(super) fn remote_for(provider: &str, pending: Option<bool>, confirmed: Option<bool>) -> Option<Remote> {
    matches!(chat::for_provider(provider).command("remote-control", ""), Kind::Local(Local::RemoteControl)).then_some(Remote { confirmed, pending })
}

pub(super) fn strip_label(face: &Face, workflow: Option<&SessionMark>, delegated: Option<&(String, Phase, usize)>) -> String {
    let mut parts = vec!["Session".to_string()];
    if let Some(context) = face.context {
        parts.push(format!("context {}% used", context.percent()));
    }
    if let Some(remote) = face.remote {
        parts.push(format!("remote control {}", remote.status()));
    }
    if let Some(workflow) = workflow {
        parts.push(workflow.accessible());
    }
    if let Some((headline, _, n)) = delegated {
        parts.push(format!("delegated: {headline} of {n}"));
    }
    parts.join(", ")
}

pub(super) fn workflow_glyph(id: &str, mark: Mark) -> AnyElement {
    if mark == Mark::Running { panel::glyph(id, Phase::Working) } else { sub_agent::glyph(id, mark) }
}

pub(super) fn strip(face: &Face, workflow: Option<&SessionMark>, delegated: Option<(String, Phase, usize)>, open: bool) -> Stateful<Div> {
    div()
        .id("session-strip")
        .role(Role::Button)
        .aria_expanded(open)
        .absolute()
        .top(px(10.))
        .right(px(12.))
        .h(px(28.))
        .pl(px(11.))
        .pr(px(8.))
        .rounded_full()
        .border_1()
        .border_color(transparent_black())
        .bg(if open { FILL_4 } else { SURFACE })
        .hover(|s| s.bg(if open { FILL_4 } else { FILL_3 }))
        .occlude()
        .cursor_pointer()
        .flex()
        .items_center()
        .gap(px(8.))
        .text_size(px(11.5))
        .when(face.context.is_none() && face.remote.is_none() && workflow.is_none() && delegated.is_none(), |d| d.text_color(TEXT_2).child("Session"))
        .children(
            face.context.map(|c| div().font_family(code_font()).text_color(if c.high() { WAITING_TEXT } else { TEXT }).child(format!("{}%", c.percent()))),
        )
        .children(face.remote.map(|r| icon("machine-monitor", 14., r.color())))
        .children(workflow.map(|w| {
            let line = div().flex().items_center().gap(px(5.)).child(workflow_glyph("session-workflow-strip", w.mark));
            line.children(w.progress().map(|p| div().font_family(code_font()).text_color(TEXT_2).child(p)))
        }))
        .children(delegated.map(|(summary, phase, _)| {
            div()
                .flex()
                .items_center()
                .gap(px(5.))
                .text_color(if phase == Phase::Asking { WAITING_TEXT } else { TEXT_2 })
                .child(panel::glyph("session-delegated-strip", phase))
                .child(summary)
        }))
        .child(icon(if open { "chevron-up" } else { "chevron-down" }, 12., TEXT_3))
}

pub(super) fn button(id: &'static str) -> Stateful<Div> {
    div()
        .id(id)
        .role(Role::Button)
        .h(px(24.))
        .flex_none()
        .rounded(px(7.))
        .flex()
        .items_center()
        .text_size(px(12.))
        .text_color(TEXT_3)
        .cursor_pointer()
        .hover(|s| s.bg(FILL_3).text_color(TEXT))
}

pub(super) fn link(id: &'static str) -> Stateful<Div> {
    div()
        .id(id)
        .role(Role::Button)
        .flex_none()
        .w_full()
        .h(px(32.))
        .px(px(8.))
        .rounded(px(8.))
        .flex()
        .items_center()
        .gap(px(6.))
        .text_size(px(12.5))
        .text_color(TEXT_2)
        .cursor_pointer()
        .hover(|s| s.bg(FILL_2))
        .active(|s| s.bg(FILL_3))
}

pub(super) fn section() -> Div {
    div().flex_none().flex().flex_col().border_t(px(0.5)).border_color(SEPARATOR)
}

pub(super) fn header(face: &Face, close: Stateful<Div>) -> Div {
    let branch = face.branch.as_ref().map(|b| {
        div().min_w_0().truncate().px(px(6.)).rounded_full().bg(FILL_3).font_family(code_font()).text_size(px(11.)).text_color(TEXT_2).child(b.clone())
    });
    div()
        .flex()
        .flex_none()
        .items_start()
        .pl(px(14.))
        .pr(px(10.))
        .pt(px(12.))
        .pb(px(10.))
        .gap(px(8.))
        .child(
            div()
                .flex_1()
                .min_w_0()
                .flex()
                .flex_col()
                .gap(px(4.))
                .child(div().text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child("Session"))
                .child(
                    div()
                        .flex()
                        .items_center()
                        .gap(px(6.))
                        .text_size(px(12.))
                        .text_color(TEXT_3)
                        .child(provider_icon(&face.provider, 14., TEXT))
                        .child(div().min_w_0().truncate().child(face.name.clone()))
                        .when(branch.is_some(), |d| d.child(div().text_color(TEXT_4).child("·")))
                        .children(branch),
                ),
        )
        .child(close)
}

fn tokens(n: u64) -> String {
    match n {
        0..1_000 => n.to_string(),
        n if n.is_multiple_of(1_000) => format!("{}k", n / 1_000),
        _ => format!("{:.1}k", n as f64 / 1_000.),
    }
}

pub(super) fn context(face: &Face, usage: Usage) -> Div {
    let percent = usage.percent();
    let high = usage.high();
    let model = face.model.as_ref().map(|model| {
        div().min_w_0().flex().items_center().gap(px(5.)).child(provider_icon(&face.provider, 13., TEXT)).child(div().truncate().child(model.clone()))
    });
    section()
        .px(px(14.))
        .py(px(12.))
        .gap(px(8.))
        .text_size(px(12.))
        .child(
            div()
                .flex()
                .justify_between()
                .text_color(TEXT_2)
                .child(div().font_weight(FontWeight::MEDIUM).child("Context"))
                .child(div().font_family(code_font()).child(format!("{} / {}", tokens(usage.used), tokens(usage.total)))),
        )
        .child(
            div()
                .id("session-context-meter")
                .role(Role::Meter)
                .aria_label("Context used")
                .aria_min_numeric_value(0.)
                .aria_max_numeric_value(100.)
                .aria_numeric_value(percent as f64)
                .h(px(4.))
                .rounded_full()
                .overflow_hidden()
                .bg(FILL_3)
                .child(div().h_full().w(relative(usage.used.min(usage.total) as f32 / usage.total as f32)).bg(if high { WAITING } else { TEXT_2 })),
        )
        .child(
            div()
                .flex()
                .justify_between()
                .gap(px(8.))
                .text_color(TEXT_3)
                .child(div().flex_none().child(format!("{percent}% used · {} left", tokens(usage.total.saturating_sub(usage.used)))))
                .children(model),
        )
        .when(high, |d| {
            d.child(
                div()
                    .flex()
                    .items_center()
                    .gap(px(6.))
                    .text_color(WAITING_TEXT)
                    .child(panel::glyph("session-context-warning", Phase::Asking))
                    .child("Context nearly full"),
            )
        })
}

pub(super) fn remote_row(remote: Remote, writable: bool, toggle: impl Fn(bool, &mut Window, &mut App) + Clone + 'static) -> Div {
    let pending = remote.pending.is_some();
    let control = match remote.switch_state() {
        Some(on) => div()
            .id("session-remote-toggle")
            .role(Role::Switch)
            .aria_label("Remote control")
            .aria_toggled(if on { Toggled::True } else { Toggled::False })
            .w(px(30.))
            .h(px(17.))
            .p(px(2.))
            .rounded_full()
            .flex()
            .justify_between()
            .bg(if on { TEXT } else { FILL_4 })
            .opacity(if pending { 0.5 } else { 1. })
            .when(on, |d| d.child(div().flex_1()))
            .child(div().size(px(13.)).rounded_full().bg(if on { POPOVER } else { TEXT_3 }))
            .when(!on, |d| d.child(div().flex_1()))
            .when(!pending && writable, |d| d.cursor_pointer().on_click(move |_, window, cx| toggle(!on, window, cx))),
        None if writable => {
            let action = |id, title, label, on| {
                let toggle = toggle.clone();
                button(id)
                    .px(px(6.))
                    .aria_label(label)
                    .child(title)
                    .when(pending, |d| d.opacity(0.5).cursor_default())
                    .when(!pending, |d| d.on_click(move |_, window, cx| toggle(on, window, cx)))
            };
            div().id("session-remote-actions").flex().gap(px(4.)).child(action("session-remote-off", "Off", "Turn off Remote Control", false)).child(action(
                "session-remote-on",
                "Turn on",
                "Turn on Remote Control",
                true,
            ))
        }
        None => div().id("session-remote-status").text_color(TEXT_3).child("Status unknown"),
    };
    section()
        .h(px(40.))
        .px(px(14.))
        .flex_row()
        .items_center()
        .gap(px(8.))
        .text_size(px(12.))
        .text_color(TEXT_2)
        .child("Remote control")
        .child(div().flex_1())
        .children(remote.pending.map(|on| div().text_color(TEXT_3).child(if on { "Turning on…" } else { "Turning off…" })))
        .child(control)
}

#[cfg(test)]
mod tests {
    use super::{Face, FaceInputs, Remote, Usage, remote_for, strip_label, tokens};
    use crate::delegated::DelegatedState;
    use agents::delegations::Phase;
    use agents::{Agents, Event, Summary};

    #[test]
    fn remote_control_uses_a_switch_after_confirmation_for_supported_providers() {
        assert_eq!(remote_for("claude", None, Some(false)).unwrap().switch_state(), Some(false));
        assert_eq!(remote_for("claude", Some(false), Some(true)).unwrap().switch_state(), Some(false));
        assert_eq!(remote_for("claude", Some(true), None).unwrap().switch_state(), None);
        assert!(remote_for("codex", None, Some(true)).is_none());
    }

    #[test]
    fn a_legacy_host_starts_unknown_and_a_reporting_host_uses_its_summary() {
        let hello = |caps: &[&str]| Event::Connected { scopes: vec![], caps: caps.iter().map(|cap| (*cap).into()).collect(), version: String::new() };
        let mut agents = Agents::default();
        agents.apply(hello(&["remote-control-state.v1"]));
        agents.apply_from(Some("old"), hello(&["summary.v2"]));
        agents.apply_from(Some("new"), hello(&["summary.v2", "remote-control-state.v1"]));
        let legacy = Summary { id: "old/a1".into(), provider: "claude".into(), chat_only: true, ..Summary::default() };
        let mut modern = Summary { id: "new/a1".into(), ..legacy.clone() };
        let mut state = DelegatedState::new();
        let switch = |state: &DelegatedState, summary: &Summary| state.remote(&agents, summary).unwrap().switch_state();

        assert_eq!(switch(&state, &legacy), None);
        assert_eq!(switch(&state, &modern), Some(false));
        state.remote_answered(&agents, &legacy.id, None);
        assert_eq!(switch(&state, &legacy), None);
        state.remote_answered(&agents, &legacy.id, Some(false));
        assert_eq!(switch(&state, &legacy), Some(false));
        state.remote_answered(&agents, &legacy.id, Some(true));
        state.remote_answered(&agents, &modern.id, Some(true));
        assert_eq!(switch(&state, &legacy), Some(true));
        assert_eq!(switch(&state, &modern), Some(false));
        modern.remote_url = Some(String::new());
        assert_eq!(switch(&state, &modern), Some(false));
        modern.remote_url = Some("https://claude.ai/code/session_fixture".into());
        state.remote_answered(&agents, &modern.id, Some(false));
        assert_eq!(switch(&state, &modern), Some(true));
        state.remote_answered(&agents, &legacy.id, None);
        assert_eq!(switch(&state, &legacy), Some(true));
        state.reconnected(Some("old"));
        assert_eq!(switch(&state, &legacy), None);
    }

    #[test]
    fn remote_control_is_available_only_for_a_claude_chat_session() {
        let mut agents = Agents::default();
        agents.apply(Event::Connected { scopes: vec![], caps: vec!["remote-control-state.v1".into()], version: String::new() });
        let state = DelegatedState::new();
        let terminal = Summary { id: "a1".into(), provider: "claude".into(), ..Summary::default() };
        assert!(state.remote(&agents, &terminal).is_none());

        let chat = Summary { id: "a2".into(), chat_only: true, ..terminal.clone() };
        assert_eq!(state.remote(&agents, &chat).unwrap().switch_state(), Some(false));
        assert!(state.remote(&Agents::default(), &terminal).is_none());
    }

    #[test]
    fn only_rendered_session_fields_invalidate_a_faces_inputs() {
        let mut summary = Summary { provider: "claude".into(), model: Some("opus".into()), ..Summary::default() };
        let input = FaceInputs::new(&summary, "Claude Code", Some("branch"), remote_for(&summary.provider, None, Some(false)), true);
        let face: Face = input.into();
        summary.title = "New transcript title".into();
        assert!(face.matches(&FaceInputs::new(&summary, "Claude Code", Some("branch"), remote_for(&summary.provider, None, Some(false)), true)));
        summary.context_window = Some(200_000);
        assert!(!face.matches(&FaceInputs::new(&summary, "Claude Code", Some("branch"), remote_for(&summary.provider, None, Some(false)), true)));
    }

    #[test]
    fn the_strip_announces_only_available_session_details_in_design_order() {
        let face = Face {
            context: Some(Usage { used: 184_000, total: 200_000 }),
            remote: Some(Remote { confirmed: Some(true), ..Remote::default() }),
            ..Face::default()
        };
        let delegated = ("1 needs you".into(), Phase::Asking, 3);
        assert_eq!(strip_label(&face, None, Some(&delegated)), "Session, context 92% used, remote control on, delegated: 1 needs you of 3");
        assert_eq!(strip_label(&Face::default(), None, None), "Session");
    }

    #[test]
    fn the_context_warning_starts_at_eighty_five_percent_as_displayed() {
        let usage = |used| Usage { used, total: 200_000 };
        assert_eq!(usage(168_999).percent(), 84);
        assert!(!usage(168_999).high());
        assert!(usage(169_000).high());
        assert_eq!(tokens(184_000), "184k");
    }

    #[test]
    fn a_remote_control_request_has_a_pending_status_before_it_is_confirmed() {
        assert_eq!(Remote::default().status(), "status unknown");
        assert_eq!(Remote { pending: Some(true), ..Remote::default() }.status(), "turning on");
        assert_eq!(Remote { confirmed: Some(true), pending: Some(false) }.status(), "turning off");
        assert_eq!(Remote { confirmed: Some(true), pending: None }.status(), "on");
    }
}
