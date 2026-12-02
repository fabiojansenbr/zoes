//! The account's machines as hosts: the ones this Mac dials on their TLS port, and how each link is doing.

use crate::desktop::Desktop;
use agents::Outbox;
use agents::cloud::Machine;
use agents::direct::{Reach, Via};
use futures::StreamExt;
use gpui_kit::*;
use std::collections::HashMap;

/// What the desktop knows of the account's machines, as plain data.
#[derive(Default)]
pub(crate) struct Plan {
    /// This Mac's hostId, once its pocketd's `status` said it.
    this_mac: Option<String>,
    /// Each SSH host's id with the hostId its pocketd's `status` said.
    ssh: Vec<(String, String)>,
    machines: Vec<Machine>,
    reach: HashMap<String, Reach>,
}

/// One of the account's machines as the host lists show it.
#[derive(Clone, Debug, PartialEq)]
pub(crate) struct CloudRow {
    pub host_id: String,
    pub name: String,
    pub via: Via,
    /// How its direct link is doing; none before the link says.
    pub reach: Option<Reach>,
}

impl Plan {
    pub(crate) fn this_mac(&mut self, host_id: String) {
        if !host_id.is_empty() {
            self.this_mac = Some(host_id);
        }
    }

    pub(crate) fn ssh_host(&mut self, ssh_id: &str, host_id: String) {
        self.forget_ssh(ssh_id);
        if !host_id.is_empty() {
            self.ssh.push((ssh_id.into(), host_id));
        }
    }

    pub(crate) fn forget_ssh(&mut self, ssh_id: &str) {
        self.ssh.retain(|(id, _)| id != ssh_id);
    }

    pub(crate) fn machines(&mut self, list: Vec<Machine>) {
        self.machines = list;
    }

    pub(crate) fn reach(&mut self, host_id: &str, reach: Reach) {
        self.reach.insert(host_id.into(), reach);
    }

    /// Every machine with how it is reached; none until this Mac's own hostId is known, as any could be this Mac.
    pub(crate) fn rows(&self) -> Vec<CloudRow> {
        let Some(this_mac) = &self.this_mac else { return Vec::new() };
        self.machines
            .iter()
            .map(|m| {
                let via = agents::direct::via(m, this_mac, &self.ssh);
                let reach = (via == Via::Direct).then(|| self.reach.get(&m.host_id).cloned()).flatten();
                CloudRow { host_id: m.host_id.clone(), name: m.name.clone(), via, reach }
            })
            .collect()
    }

    fn dialed(&self) -> Vec<&Machine> {
        let rows = self.rows();
        self.machines.iter().filter(|m| rows.iter().any(|r| r.host_id == m.host_id && r.via == Via::Direct)).collect()
    }

    /// The links to drop and the machines to link, given the machine each open link was opened for: a machine whose
    /// key or addresses changed is linked afresh.
    fn changes(&self, open: &HashMap<String, Machine>) -> (Vec<String>, Vec<Machine>) {
        let wanted = self.dialed();
        let same = |a: &Machine, b: &Machine| a.public_key == b.public_key && a.addresses == b.addresses;
        let drop = open.iter().filter(|(id, m)| !wanted.iter().any(|w| &w.host_id == *id && same(w, m))).map(|(id, _)| id.clone()).collect();
        let link = wanted.into_iter().filter(|w| !open.get(&w.host_id).is_some_and(|m| same(w, m))).cloned().collect();
        (drop, link)
    }
}

/// The second line of a machine's row.
pub(crate) fn reach_line(row: &CloudRow, ssh_name: impl Fn(&str) -> String) -> String {
    match (&row.via, &row.reach) {
        (Via::ThisMac, _) => "This Mac".into(),
        (Via::Ssh(id), _) => format!("Reached over SSH as {}", ssh_name(id)),
        (Via::Direct, None | Some(Reach::Connecting)) => "Connecting\u{2026}".into(),
        (Via::Direct, Some(Reach::Connected { address })) => format!("Connected \u{b7} {address}"),
        (Via::Direct, Some(Reach::Unreachable(why))) => format!("Unreachable \u{b7} {why}. Trying again\u{2026}"),
    }
}

#[derive(Default)]
pub(crate) struct CloudHosts {
    pub plan: Plan,
    /// Each open link by hostId: the machine it was opened for, its outbox and the task taking its news.
    links: HashMap<String, (Machine, Outbox, Task<()>)>,
    asked_this_mac: bool,
}

impl Desktop {
    /// Links the machines the account lists and drops those it no longer does, once the Zoes Cloud page's account
    /// changed; a list being fetched again keeps the links.
    pub(crate) fn cloud_machines_changed(&mut self, cx: &mut Context<Self>) {
        let account = &self.settings.read(cx).cloud;
        match (account.signed_in(), account.machines()) {
            (false, _) => self.fleet.cloud.plan.machines(Vec::new()),
            (true, Some(Ok(list))) => {
                let list = list.to_vec();
                self.fleet.cloud.plan.machines(list);
            }
            (true, _) => return,
        }
        self.learn_this_mac(cx);
        self.relink_cloud(cx);
    }

    /// Asks this Mac's pocketd its hostId once, off the UI thread.
    fn learn_this_mac(&mut self, cx: &mut Context<Self>) {
        if std::mem::replace(&mut self.fleet.cloud.asked_this_mac, true) {
            return;
        }
        cx.spawn(async |this, cx| {
            let info = cx.background_executor().spawn(async { hosts::remote::Client::to("", daemon::Endpoint::own()).status() }).await;
            this.update(cx, |d, cx| match info {
                Ok(info) => {
                    d.fleet.cloud.plan.this_mac(info.host_id);
                    d.relink_cloud(cx);
                }
                Err(_) => d.fleet.cloud.asked_this_mac = false,
            })
            .ok();
        })
        .detach();
    }

    /// Opens and drops links so exactly the machines reached directly have one.
    pub(crate) fn relink_cloud(&mut self, cx: &mut Context<Self>) {
        let open: HashMap<String, Machine> = self.fleet.cloud.links.iter().map(|(id, (m, ..))| (id.clone(), m.clone())).collect();
        let (drop, link) = self.fleet.cloud.plan.changes(&open);
        for id in drop {
            self.fleet.cloud.links.remove(&id);
            self.fleet.cloud.plan.reach.remove(&id);
        }
        for machine in link {
            let own = daemon::Endpoint::own();
            let pocketd = agents::direct::LocalPocketd { sock: own.path, owner_token: own.token };
            let host = machine.host_id.clone();
            let (outbox, mut rx) = agents::direct::connect(machine.clone(), pocketd, self.host_agents.links());
            let task = cx.spawn({
                let host = host.clone();
                async move |this, cx| {
                    while let Some(ev) = rx.next().await {
                        let agents::Event::Reach(reach) = ev else { continue };
                        if this
                            .update(cx, |d, cx| {
                                d.fleet.cloud.plan.reach(&host, reach);
                                cx.notify();
                            })
                            .is_err()
                        {
                            break;
                        }
                    }
                }
            });
            self.fleet.cloud.links.insert(host, (machine, outbox, task));
        }
        cx.notify();
    }
}

#[cfg(test)]
mod tests {
    use super::{CloudRow, Plan, reach_line};
    use agents::cloud::Machine;
    use agents::direct::{Reach, Via};
    use std::collections::HashMap;

    fn machine(id: &str, key: &str) -> Machine {
        Machine { host_id: id.into(), name: id.to_uppercase(), public_key: key.into(), addresses: vec!["10.0.0.1:4518".into()], updated_at: 0 }
    }

    fn plan(machines: &[Machine]) -> Plan {
        let mut p = Plan::default();
        p.machines(machines.to_vec());
        p
    }

    fn opened(machines: &[Machine]) -> HashMap<String, Machine> {
        machines.iter().map(|m| (m.host_id.clone(), m.clone())).collect()
    }

    #[test]
    fn nothing_is_dialed_until_this_macs_own_host_id_is_known() {
        let mut p = plan(&[machine("a", "k"), machine("b", "k")]);
        assert_eq!(p.changes(&HashMap::new()), (vec![], vec![]));
        p.this_mac(String::new());
        assert!(p.rows().is_empty(), "an empty hostId says nothing");
        p.this_mac("a".into());
        assert_eq!(p.changes(&HashMap::new()), (vec![], vec![machine("b", "k")]), "this Mac is never dialed");
    }

    #[test]
    fn a_machine_an_ssh_host_turns_out_to_be_drops_its_direct_link_and_shows_once() {
        let mut p = plan(&[machine("a", "k"), machine("b", "k")]);
        p.this_mac("a".into());
        let open = opened(&[machine("b", "k")]);
        assert_eq!(p.changes(&open), (vec![], vec![]));
        p.ssh_host("devbox", "b".into());
        assert_eq!(p.changes(&open), (vec!["b".to_string()], vec![]));
        assert_eq!(p.rows()[1].via, Via::Ssh("devbox".into()));
        p.ssh_host("devbox", "c".into());
        assert_eq!(p.rows()[1].via, Via::Direct, "an SSH host edited to point at another machine no longer stands for this one");
        p.ssh_host("devbox", "b".into());
        p.forget_ssh("devbox");
        assert_eq!(p.changes(&HashMap::new()), (vec![], vec![machine("b", "k")]), "a removed SSH host leaves the machine to dial");
    }

    #[test]
    fn a_new_key_or_address_links_again_and_a_machine_gone_from_the_list_is_dropped() {
        let mut p = plan(&[machine("a", "k"), machine("b", "k2")]);
        p.this_mac("a".into());
        assert_eq!(p.changes(&opened(&[machine("b", "k")])), (vec!["b".to_string()], vec![machine("b", "k2")]));
        let mut moved = machine("b", "k2");
        moved.addresses = vec!["10.0.0.9:4518".into()];
        moved.updated_at = 5;
        p.machines(vec![machine("a", "k"), moved.clone()]);
        assert_eq!(p.changes(&opened(&[machine("b", "k2")])).1, vec![moved.clone()]);
        let mut reported = moved.clone();
        reported.updated_at = 9;
        p.machines(vec![reported]);
        assert_eq!(p.changes(&opened(&[moved])), (vec![], vec![]), "a fresh report alone keeps the link");
        p.machines(Vec::new());
        assert_eq!(p.changes(&opened(&[machine("b", "k2")])).0, vec!["b".to_string()]);
    }

    #[test]
    fn a_row_says_how_its_machine_is_reached() {
        let row = |via, reach| CloudRow { host_id: "b".into(), name: "B".into(), via, reach };
        let ssh_name = |id: &str| format!("{id}!");
        assert_eq!(reach_line(&row(Via::ThisMac, None), ssh_name), "This Mac");
        assert_eq!(reach_line(&row(Via::Ssh("devbox".into()), None), ssh_name), "Reached over SSH as devbox!");
        assert_eq!(reach_line(&row(Via::Direct, None), ssh_name), "Connecting\u{2026}");
        let up = Some(Reach::Connected { address: "100.64.0.5:4518".into() });
        assert_eq!(reach_line(&row(Via::Direct, up), ssh_name), "Connected \u{b7} 100.64.0.5:4518");
        let down = Some(Reach::Unreachable("Can't reach 10.0.0.1:4518".into()));
        assert_eq!(reach_line(&row(Via::Direct, down), ssh_name), "Unreachable \u{b7} Can't reach 10.0.0.1:4518. Trying again\u{2026}");
    }
}
