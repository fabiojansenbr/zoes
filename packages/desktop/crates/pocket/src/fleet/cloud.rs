use crate::desktop::Desktop;
use agents::Outbox;
use agents::cloud::{Account, Machine, Stage};
use agents::direct::{Reach, Via};
use futures::StreamExt;
use gpui_kit::*;
use std::collections::HashMap;

#[derive(Default)]
pub(crate) struct Plan {
    this_mac: Option<String>,
    ssh: Vec<(String, String)>,
    machines: Vec<Machine>,
    signed_in_as: Option<(String, String)>,
    reach: HashMap<String, Reach>,
    linked: HashMap<String, Machine>,
}

#[derive(Clone, Debug, PartialEq)]
pub(crate) struct CloudRow {
    pub host_id: String,
    pub name: String,
    pub via: Via,
    pub reach: Option<Reach>,
}

#[derive(Debug, Default, PartialEq)]
pub(crate) struct Relink {
    pub drop: Vec<String>,
    pub link: Vec<Machine>,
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

    pub(crate) fn account(&mut self, account: &Account) -> bool {
        let (api, device) = match account.stage() {
            Stage::Unknown => return false,
            Stage::SignedOut | Stage::Pending(_) => {
                self.signed_in_as = None;
                self.machines.clear();
                return true;
            }
            Stage::SignedIn { api, device } => (api.to_string(), device.to_string()),
        };
        let switched = self.signed_in_as.as_ref() != Some(&(api.clone(), device.clone()));
        if switched {
            self.signed_in_as = Some((api, device));
            self.machines.clear();
        }
        match account.fleet() {
            Some(Ok(fleet)) => self.machines = fleet.machines.clone(),
            _ => return switched,
        }
        true
    }

    pub(crate) fn reach(&mut self, host_id: &str, reach: Reach) {
        self.reach.insert(host_id.into(), reach);
    }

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

    pub(crate) fn relink(&mut self) -> Relink {
        let direct: Vec<String> = self.rows().into_iter().filter(|r| r.via == Via::Direct).map(|r| r.host_id).collect();
        let wanted: Vec<&Machine> = self.machines.iter().filter(|m| direct.contains(&m.host_id)).collect();
        let same = |a: &Machine, b: &Machine| a.public_key == b.public_key && a.addresses == b.addresses;
        let drop: Vec<String> =
            self.linked.iter().filter(|(id, m)| !wanted.iter().any(|w| &w.host_id == *id && same(w, m))).map(|(id, _)| id.clone()).collect();
        let link: Vec<Machine> = wanted.into_iter().filter(|w| !self.linked.get(&w.host_id).is_some_and(|m| same(w, m))).cloned().collect();
        for id in &drop {
            self.linked.remove(id);
            self.reach.remove(id);
        }
        self.linked.extend(link.iter().map(|m| (m.host_id.clone(), m.clone())));
        Relink { drop, link }
    }
}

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
    links: HashMap<String, (Outbox, Task<()>)>,
    asked_this_mac: bool,
}

impl Desktop {
    pub(crate) fn cloud_machines_changed(&mut self, cx: &mut Context<Self>) {
        if self.fleet.cloud.plan.account(&self.settings.read(cx).cloud) {
            self.learn_this_mac(cx);
            self.relink_cloud(cx);
        }
    }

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

    pub(crate) fn relink_cloud(&mut self, cx: &mut Context<Self>) {
        let Relink { drop, link } = self.fleet.cloud.plan.relink();
        for id in drop {
            self.fleet.cloud.links.remove(&id);
        }
        for machine in link {
            let own = daemon::Endpoint::own();
            let pocketd = agents::direct::LocalPocketd { sock: own.path, owner_token: own.token };
            let host = machine.host_id.clone();
            let (outbox, mut rx) = agents::direct::connect(machine, pocketd, self.host_agents.links());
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
            self.fleet.cloud.links.insert(host, (outbox, task));
        }
        cx.notify();
    }
}

#[cfg(test)]
mod tests {
    use super::super::{Hosts, retarget};
    use super::{CloudRow, Plan, Relink, reach_line};
    use agents::cloud::{Account, Fleet, Machine, Relay, Reply, Status};
    use agents::direct::{Reach, Via};
    use agents::hosts::{Entry, Link, Target};

    fn machine(id: &str, key: &str) -> Machine {
        Machine {
            host_id: id.into(),
            name: id.to_uppercase(),
            public_key: key.into(),
            addresses: vec!["10.0.0.1:4518".into()],
            updated_at: 0,
            os: None,
            last_seen_at: None,
            route: None,
        }
    }

    fn plan(machines: &[Machine]) -> Plan {
        Plan { machines: machines.to_vec(), ..Plan::default() }
    }

    fn link(machines: &[Machine]) -> Relink {
        Relink { drop: vec![], link: machines.to_vec() }
    }

    fn drop(ids: &[&str]) -> Relink {
        Relink { drop: ids.iter().map(|i| i.to_string()).collect(), link: vec![] }
    }

    fn signed_in(listed: &[Machine]) -> Account {
        let mut a = Account::default();
        let status = Status { signed_in: true, api_url: "https://api.zoes.app".into(), device_id: "d".into(), ..Status::default() };
        a.apply(Reply::Status { status, answers: None });
        a.listing("l1".into());
        a.apply(Reply::Machines { id: "l1".into(), list: Ok(Fleet { machines: listed.to_vec(), relay: Relay::default() }) });
        a
    }

    #[test]
    fn nothing_is_dialed_until_this_macs_own_host_id_is_known() {
        let mut p = plan(&[machine("a", "k"), machine("b", "k")]);
        assert_eq!(p.relink(), Relink::default());
        p.this_mac(String::new());
        assert!(p.rows().is_empty(), "an empty hostId says nothing");
        p.this_mac("a".into());
        assert_eq!(p.relink(), link(&[machine("b", "k")]), "this Mac is never dialed");
        assert_eq!(p.relink(), Relink::default(), "a machine linked stays linked");
    }

    #[test]
    fn a_machine_an_ssh_host_turns_out_to_be_drops_its_direct_link_and_shows_once() {
        let mut p = plan(&[machine("a", "k"), machine("b", "k")]);
        p.this_mac("a".into());
        p.relink();
        p.ssh_host("devbox", "b".into());
        assert_eq!(p.relink(), drop(&["b"]));
        assert_eq!(p.rows()[1].via, Via::Ssh("devbox".into()));
        p.ssh_host("devbox", "c".into());
        assert_eq!(p.rows()[1].via, Via::Direct, "an SSH host edited to point at another machine no longer stands for this one");
        p.ssh_host("devbox", "b".into());
        p.forget_ssh("devbox");
        assert_eq!(p.relink(), link(&[machine("b", "k")]), "a removed SSH host leaves the machine to dial");
    }

    #[test]
    fn an_ssh_host_pointed_at_another_machine_stops_standing_for_the_old_one_before_the_new_one_answers() {
        let mut p = plan(&[machine("a", "k"), machine("b", "k")]);
        p.this_mac("a".into());
        p.ssh_host("devbox", "b".into());
        p.relink();
        let devbox = |target: &str| Entry {
            id: "devbox".into(),
            name: "devbox".into(),
            target: Target::alias(target),
            windows: false,
            socket: String::new(),
            link: Link::Connecting,
        };
        let mut hosts = Hosts::default();
        hosts.replace(vec![devbox("b.local")]);
        assert!(retarget(&hosts, &mut p, &[devbox("b.local")]).is_empty());
        assert_eq!(p.rows()[1].via, Via::Ssh("devbox".into()), "the same target still stands for it");
        assert_eq!(retarget(&hosts, &mut p, &[devbox("c.local")]), ["devbox"]);
        assert_eq!(p.rows()[1].via, Via::Direct);
        assert_eq!(p.relink(), link(&[machine("b", "k")]));
    }

    #[test]
    fn a_new_key_or_address_links_again_and_a_machine_gone_from_the_list_is_dropped() {
        let mut p = plan(&[machine("a", "k"), machine("b", "k")]);
        p.this_mac("a".into());
        p.relink();
        p.reach("b", Reach::Connecting);
        p.machines = vec![machine("a", "k"), machine("b", "k2")];
        assert_eq!(p.relink(), Relink { drop: vec!["b".into()], link: vec![machine("b", "k2")] });
        assert!(p.reach.is_empty(), "a dropped link's state goes with it");
        let mut moved = machine("b", "k2");
        moved.addresses = vec!["10.0.0.9:4518".into()];
        p.machines = vec![moved.clone()];
        assert_eq!(p.relink().link, vec![moved.clone()]);
        moved.updated_at = 9;
        p.machines = vec![moved];
        assert_eq!(p.relink(), Relink::default(), "a fresh report alone keeps the link");
        p.machines.clear();
        assert_eq!(p.relink(), drop(&["b"]));
    }

    #[test]
    fn signing_out_drops_the_machines_and_a_list_fetched_again_or_failing_keeps_them() {
        let mut p = Plan::default();
        let mut a = signed_in(&[machine("b", "k")]);
        assert!(p.account(&a));
        assert_eq!(p.machines.len(), 1);
        a.listing("l2".into());
        a.apply(Reply::Machines { id: "l2".into(), list: Err("api said 503".into()) });
        assert!(!p.account(&a));
        a.reset();
        assert!(!p.account(&a), "this Mac's pocketd came back and hasn't said yet");
        assert_eq!(p.machines.len(), 1);
        a.apply(Reply::Status { status: Status::default(), answers: None });
        assert!(p.account(&a));
        assert!(p.machines.is_empty());
    }

    #[test]
    fn signing_in_as_another_device_or_api_drops_the_old_accounts_machines_even_before_a_new_list() {
        let mut p = Plan::default();
        let mut a = signed_in(&[machine("b", "k")]);
        p.account(&a);
        a.reset();
        a.apply(Reply::Status {
            status: Status { signed_in: true, api_url: "https://api.zoes.app".into(), device_id: "d".into(), ..Status::default() },
            answers: None,
        });
        assert!(!p.account(&a));
        assert_eq!(p.machines.len(), 1, "a reconnect to the same account keeps them");
        a.apply(Reply::Status {
            status: Status { signed_in: true, api_url: "https://api.zoes.app".into(), device_id: "d2".into(), ..Status::default() },
            answers: None,
        });
        assert!(p.account(&a));
        assert!(p.machines.is_empty(), "`pocketd login --force` signed in as another device");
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
