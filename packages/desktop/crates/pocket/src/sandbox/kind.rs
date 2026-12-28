//! What a machine is, as the app names, prices and draws it.

use agents::sandbox::{Account, Kind, Machine};
use i18n::{t, tf};
use theme::*;

pub(crate) fn glyph(kind: Kind) -> &'static str {
    match kind {
        Kind::Linux => "linux",
        Kind::Gpu => "nvidia",
        Kind::Mac => "apple",
        Kind::Windows => "windows",
    }
}

pub(crate) fn tint(kind: Kind) -> Token {
    match kind {
        Kind::Linux => Token::new(0xc98a00ff, 0xffc425ff),
        Kind::Gpu => Token::new(0x5b8f00ff, 0x76b900ff),
        Kind::Mac => TEXT,
        Kind::Windows => Token::fixed(0x0a84d8ff),
    }
}

pub(crate) fn kind_name(kind: Kind) -> &'static str {
    match kind {
        Kind::Linux => "Linux",
        Kind::Gpu => t("Linux with GPU"),
        Kind::Mac => "macOS",
        Kind::Windows => "Windows",
    }
}

/// "L4" of "NVIDIA L4".
pub(crate) fn model_name(model: &str) -> &str {
    model.strip_prefix("NVIDIA ").unwrap_or(model)
}

/// "2 × L4", or "L4" for one.
pub(crate) fn gpus(model: &str, n: u32) -> String {
    let name = model_name(model);
    if n > 1 { format!("{n} \u{d7} {name}") } else { name.into() }
}

pub(crate) fn size_label(vcpus: u32, mem_mib: u32) -> String {
    format!("{vcpus} vCPU, {} GB", mem_mib / 1024)
}

/// What sets `m` apart from a plain Linux machine: "2 × L4", or "macOS".
pub(crate) fn trait_of(m: &Machine, account: Option<&Account>) -> Option<String> {
    match (m.kind(), &m.gpu) {
        (Kind::Linux, _) => None,
        (Kind::Gpu, Some(id)) => {
            let model = account.and_then(|a| a.offers.iter().find(|o| o.gpu.as_ref() == Some(id))?.model.clone());
            Some(gpus(&model.unwrap_or_else(|| id.to_uppercase()), m.gpus))
        }
        (kind, _) => Some(kind_name(kind).into()),
    }
}

/// Dollars, to the tenth of a cent under ten cents.
pub(crate) fn dollars(amount: f64) -> String {
    match amount {
        a if a.fract() == 0. => format!("${a}"),
        a if a < 0.1 => format!("${a:.3}"),
        a => format!("${a:.2}"),
    }
}

pub(crate) fn price(hourly: f64) -> String {
    format!("{}/h", dollars(hourly))
}

pub(crate) fn in_line(place: u32) -> String {
    tf("#{} in line", &[&place.to_string()])
}

/// Why `m` isn't simply up with room, if it isn't.
pub(crate) fn condition(m: &Machine) -> Option<String> {
    match () {
        _ if m.failed => Some(t("Can\u{2019}t reach it").into()),
        _ if m.queue.is_some() => m.queue.map(in_line),
        _ if m.starting => Some(t("Starting").into()),
        _ if m.paused => Some(t("Paused").into()),
        _ => m.full().then(|| t("Full").into()),
    }
}

#[cfg(test)]
mod tests {
    use super::{condition, dollars, trait_of};
    use agents::sandbox::{Account, Machine, Offer};

    #[test]
    fn prices_keep_tenths_of_a_cent_only_while_they_are_small() {
        assert_eq!([0.034, 0.765, 0.5, 12.].map(dollars), ["$0.034", "$0.77", "$0.50", "$12"]);
    }

    #[test]
    fn a_machine_is_told_by_its_gpus_or_its_system_and_plain_linux_by_neither() {
        let l4 = Offer { gpu: Some("l4".into()), model: Some("NVIDIA L4".into()), ..Offer::default() };
        let account = Account { offers: vec![l4], ..Account::default() };
        let gpu = |id: &str, gpus| Machine { gpu: Some(id.into()), gpus, ..Machine::default() };
        assert_eq!(trait_of(&gpu("l4", 2), Some(&account)).as_deref(), Some("2 \u{d7} L4"));
        assert_eq!(trait_of(&gpu("t4", 1), Some(&account)).as_deref(), Some("T4"), "one no longer offered");
        assert_eq!(trait_of(&Machine { os: Some("macos".into()), ..Machine::default() }, None).as_deref(), Some("macOS"));
        assert_eq!(trait_of(&Machine::default(), None), None);
    }

    #[test]
    fn a_machine_in_line_says_its_place_before_that_it_is_starting() {
        let up = Machine { seats: 4, ..Machine::default() };
        assert_eq!(condition(&up), None);
        assert_eq!(condition(&Machine { starting: true, queue: Some(2), ..up.clone() }).as_deref(), Some("#2 in line"));
        assert_eq!(condition(&Machine { starting: true, ..up.clone() }).as_deref(), Some("Starting"));
        assert_eq!(condition(&Machine { working: 4, ..up }).as_deref(), Some("Full"));
    }
}
