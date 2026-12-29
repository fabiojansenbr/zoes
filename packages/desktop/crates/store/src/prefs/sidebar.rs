use serde::{Deserialize, Serialize};
use std::collections::HashMap;

#[derive(Serialize, Deserialize, Clone, Copy, Debug, PartialEq, Default)]
#[serde(rename_all = "lowercase")]
pub enum SessionSort {
    #[default]
    Manual,
    /// Saved under a new name: files hold `newest` from when it was the default and a project's rows ignored it.
    #[serde(rename = "latest")]
    Newest,
    Status,
    Activity,
    Name,
}

/// What a session row shows under and beside its title.
///
/// `model` and `branch` are saved under new names: files hold `true` for both from when the sidebar showed neither.
#[derive(Serialize, Deserialize, Clone, Copy, Debug, PartialEq)]
#[serde(default)]
pub struct Details {
    #[serde(rename = "show_model")]
    pub model: bool,
    pub time: bool,
    #[serde(rename = "show_branch")]
    pub branch: bool,
    pub diff: bool,
}

impl Default for Details {
    fn default() -> Self {
        Self { model: false, time: true, branch: false, diff: true }
    }
}

#[derive(Serialize, Deserialize, Clone, Copy, Debug, PartialEq, Default)]
#[serde(rename_all = "lowercase")]
pub enum InboxSort {
    /// Needs you, then Failed, then Done; oldest first within each.
    #[default]
    Urgent,
    Newest,
    Oldest,
}

/// Where the sidebar keeps the page buttons.
#[derive(Serialize, Deserialize, Clone, Copy, Debug, PartialEq, Default)]
#[serde(rename_all = "lowercase")]
pub enum Pages {
    /// A rail of their own at the window's left.
    Rail,
    /// A bar under the list.
    #[default]
    Bottom,
}

/// Sidebar and inbox.
#[derive(Serialize, Deserialize, Debug, PartialEq, Clone)]
#[serde(default)]
pub struct Sidebar {
    #[serde(deserialize_with = "crate::lenient")]
    pub pages: Pages,
    /// Compact other projects while keeping their actionable sessions visible.
    pub focus_projects: bool,
    #[serde(deserialize_with = "crate::lenient")]
    pub sort: SessionSort,
    pub details: Details,
    pub jump_hints: bool,
    pub hint_delay_ms: u32,
    #[serde(deserialize_with = "crate::lenient")]
    pub inbox_sort: InboxSort,
    /// The one machine the sidebar lists, by host id with "" for This Mac; `None` lists all of them.
    #[serde(deserialize_with = "crate::lenient")]
    pub machine: Option<String>,
    /// Each host's chosen colour (RGB), by host id.
    #[serde(deserialize_with = "crate::lenient")]
    pub space_colours: HashMap<String, u32>,
    /// Each host's name as the user renamed it, by host id; shown on this Mac only.
    #[serde(deserialize_with = "crate::lenient")]
    pub space_names: HashMap<String, String>,
    /// Each host's chosen icon, by host id.
    #[serde(deserialize_with = "crate::lenient")]
    pub space_icons: HashMap<String, String>,
}

impl Default for Sidebar {
    fn default() -> Self {
        Self {
            pages: Pages::default(),
            focus_projects: false,
            sort: SessionSort::default(),
            details: Details::default(),
            jump_hints: true,
            hint_delay_ms: 280,
            inbox_sort: InboxSort::default(),
            machine: None,
            space_colours: HashMap::new(),
            space_names: HashMap::new(),
            space_icons: HashMap::new(),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn an_unknown_sort_falls_back_alone() {
        let s: Sidebar = serde_json::from_str(r#"{"sort":"random","jump_hints":false,"inbox_filter":"needsYou"}"#).unwrap();
        assert_eq!((s.sort, s.jump_hints), (SessionSort::Manual, false));
    }

    #[test]
    fn the_newest_saved_as_the_old_default_loads_as_manual_and_a_picked_sort_is_kept() {
        let load = |json: &str| serde_json::from_str::<Sidebar>(json).unwrap().sort;
        assert_eq!([r#"{"sort":"newest"}"#, r#"{"sort":"name"}"#].map(load), [SessionSort::Manual, SessionSort::Name]);
        for sort in [SessionSort::Manual, SessionSort::Newest, SessionSort::Status, SessionSort::Activity, SessionSort::Name] {
            assert_eq!(load(&serde_json::to_string(&Sidebar { sort, ..Sidebar::default() }).unwrap()), sort);
        }
    }

    #[test]
    fn an_explicit_rail_is_kept_and_new_sidebars_use_the_bottom_bar() {
        let pages = |json: &str| serde_json::from_str::<Sidebar>(json).unwrap().pages;
        assert_eq!([r#"{"pages":"rail"}"#, r#"{"pages":"top"}"#, "{}"].map(pages), [Pages::Rail, Pages::Bottom, Pages::Bottom]);
    }

    #[test]
    fn a_sidebar_from_before_these_settings_keeps_todays_list() {
        let s: Sidebar = serde_json::from_str("{}").unwrap();
        assert_eq!(s, Sidebar::default());
        assert_eq!((s.sort, s.details, s.hint_delay_ms), (SessionSort::Manual, Details::default(), 280));
    }

    #[test]
    fn details_saved_before_rows_showed_a_model_or_branch_load_with_both_off_and_new_ones_are_kept() {
        let old: Sidebar = serde_json::from_str(r#"{"details":{"model":true,"time":false,"branch":true,"diff":true}}"#).unwrap();
        assert_eq!(old.details, Details { model: false, time: false, branch: false, diff: true });
        let all = Details { model: true, time: true, branch: true, diff: true };
        assert_eq!(serde_json::from_str::<Details>(&serde_json::to_string(&all).unwrap()).unwrap(), all);
    }

    #[test]
    fn the_machine_filter_and_host_colours_are_kept_a_bad_value_falls_back_alone_and_the_old_space_is_ignored() {
        let s: Sidebar = serde_json::from_str(r#"{"machine":"devbox","space":"build","space_colours":{"devbox":4294967}}"#).unwrap();
        assert_eq!((s.machine.as_deref(), s.space_colours.get("devbox")), (Some("devbox"), Some(&4294967)));
        let bad: Sidebar = serde_json::from_str(r#"{"machine":7,"space_colours":{"devbox":"red"},"jump_hints":false}"#).unwrap();
        assert_eq!((bad.machine, bad.space_colours, bad.jump_hints), (None, HashMap::new(), false));
        let old: Sidebar = serde_json::from_str(r#"{"space":"build","space_looks":{"":{"mode":"dark"}}}"#).unwrap();
        assert_eq!(old, Sidebar::default());
    }

    #[test]
    fn a_hosts_name_and_icon_are_kept_and_a_bad_value_falls_back_alone() {
        let s: Sidebar = serde_json::from_str(r#"{"space_names":{"devbox":"GPU box"},"space_icons":{"devbox":"cloud"}}"#).unwrap();
        assert_eq!((s.space_names.get("devbox").map(String::as_str), s.space_icons.get("devbox").map(String::as_str)), (Some("GPU box"), Some("cloud")));
        let bad: Sidebar = serde_json::from_str(r#"{"space_names":["GPU box"],"space_icons":{"devbox":7},"jump_hints":false}"#).unwrap();
        assert_eq!((bad.space_names, bad.space_icons, bad.jump_hints), (HashMap::new(), HashMap::new(), false));
    }
}
