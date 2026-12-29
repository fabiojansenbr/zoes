//! Whether a session's machine sleeps or wakes, as its composer's context row says it, and the button that wakes it.

use super::Act;
use crate::desktop::Desktop;
use agents::hosts::Link;
use agents::sandbox::Sandbox;
use gpui_kit::*;
use i18n::{t, tf};
use theme::*;

pub(crate) struct Power {
    name: String,
    asleep: bool,
    waking: bool,
    /// Wakes the machine, while it sleeps and no tray says why.
    wake: Option<Act>,
}

impl Desktop {
    pub(crate) fn sandbox_power(&self, s: &Sandbox, name: String, listed: bool) -> Power {
        let host = s.host.as_deref();
        let link = host.and_then(|h| self.fleet.hosts.links.get(h));
        let asleep = link == Some(&Link::Asleep);
        let quiet = self.sandbox_tray(s, listed).is_none();
        Power { name, asleep, waking: link == Some(&Link::Waking), wake: host.filter(|_| asleep && quiet).map(|h| Act::Wake(h.to_string())) }
    }
}

impl Power {
    pub(crate) fn name(&self) -> &str {
        &self.name
    }

    pub(crate) fn label(&self) -> String {
        match () {
            () if self.waking => tf("Waking {}", &[&self.name]),
            () if self.wake.is_some() => tf("{} is paused", &[&self.name]),
            () => self.name.clone(),
        }
    }

    /// What the empty input says while a message would wake the machine.
    pub(crate) fn placeholder(&self) -> Option<String> {
        self.wake.as_ref().map(|_| tf("Ask a follow-up to wake {}…", &[&self.name]))
    }

    /// Its glyph, `awake` while it runs.
    pub(crate) fn glyph(&self, awake: &'static str) -> AnyElement {
        if self.waking {
            return ui::own_view("sandbox-waking", || spinner("sandbox-waking", 13., TEXT_3).into_any_element()).into_any_element();
        }
        icon(if self.asleep { "moon" } else { awake }, 14., TEXT_3).into_any_element()
    }

    pub(crate) fn button(&self, on: impl Fn(&Act, &mut Window, &mut App) + 'static) -> Option<Stateful<Div>> {
        let wake = self.wake.clone()?;
        let button = ui::button("sandbox-wake", ui::Variant::Secondary, None, t("Wake")).h(px(22.)).px(px(9.)).ml(px(4.)).mr(px(6.)).text_size(px(12.));
        Some(button.on_click(move |_, window, cx| on(&wake, window, cx)))
    }
}

#[cfg(test)]
mod tests {
    use super::{Act, Power};

    #[test]
    fn a_machine_is_said_to_be_paused_only_while_it_can_be_woken_there() {
        let says = |waking: bool, wake| {
            let p = Power { name: "zoes-1".into(), asleep: !waking, waking, wake };
            (p.label(), p.placeholder())
        };
        assert_eq!(says(false, Some(Act::Wake("h".into()))), ("zoes-1 is paused".into(), Some("Ask a follow-up to wake zoes-1…".into())));
        assert_eq!(says(false, None), ("zoes-1".into(), None), "its tray says why it sleeps");
        assert_eq!(says(true, None), ("Waking zoes-1".into(), None));
    }
}
