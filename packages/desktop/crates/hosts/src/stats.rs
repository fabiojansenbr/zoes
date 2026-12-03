//! A host's resource readings, as its pocketd's `stats` reports them, and the rates the last minute of them gives.

use serde::Deserialize;
use std::collections::{HashMap, VecDeque};
use std::sync::Arc;

pub const CAP: &str = "stats.v1";

/// How many samples a chart shows: one a second for a minute.
pub const WINDOW: usize = 60;

/// One reading: counters that only grow, so two readings give a rate.
#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default, rename_all = "camelCase")]
pub struct Stats {
    /// Unix ms when it was read.
    pub t: i64,
    /// Unix seconds when the machine booted.
    pub boot: i64,
    pub machine: String,
    pub system: String,
    pub cores: u32,
    pub cpu: Cpu,
    pub mem: Mem,
    pub disk: Disk,
    pub net: Net,
    /// Macs only.
    pub gpu: Option<Gpu>,
    /// Laptops only.
    pub battery: Option<Battery>,
    /// Only when asked for.
    pub procs: Option<Vec<Proc>>,
}

#[derive(Deserialize, Default, Clone, Copy, Debug, PartialEq)]
#[serde(default)]
pub struct Cpu {
    pub busy: u64,
    pub total: u64,
    /// Of `busy`; a pocketd before these sends neither.
    pub user: Option<u64>,
    pub system: Option<u64>,
}

#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default)]
pub struct Gpu {
    pub name: String,
    /// Busy now, 0–100.
    pub util: f32,
    /// Bytes of memory it holds.
    pub mem: u64,
}

#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default, rename_all = "camelCase")]
pub struct Battery {
    pub pct: f32,
    /// On a charger, charging or not.
    pub external: bool,
    pub charging: bool,
    /// To empty, or to full while charging; `None` while the OS is still working it out.
    pub minutes: Option<u32>,
    /// What the whole machine draws now.
    pub power_mw: Option<u32>,
    /// Capacity left of what it was built with, 0–100.
    pub health: Option<f32>,
}

#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default, rename_all = "camelCase")]
pub struct Mem {
    pub total: u64,
    /// The OS's own split of memory in use, in its own words.
    pub parts: Vec<Part>,
    pub swap_used: u64,
    pub swap_total: u64,
    pub pressure: Pressure,
}

impl Mem {
    /// What's in use: every part but the cache the OS can take back.
    pub fn used(&self) -> u64 {
        self.parts.iter().filter(|p| !p.cache).map(|p| p.bytes).sum()
    }
}

#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default)]
pub struct Part {
    pub name: String,
    pub bytes: u64,
    /// Reclaimable, so not counted as used.
    pub cache: bool,
}

/// What the OS says about memory pressure; `Unknown` where it doesn't say, as Linux without PSI.
#[derive(Deserialize, Default, Clone, Copy, Debug, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum Pressure {
    Normal,
    Elevated,
    High,
    #[default]
    #[serde(other)]
    Unknown,
}

#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default)]
pub struct Disk {
    /// Bytes since boot.
    pub read: u64,
    pub written: u64,
    pub volumes: Vec<Volume>,
}

#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default)]
pub struct Volume {
    pub name: String,
    pub mount: String,
    pub used: u64,
    pub total: u64,
}

impl Volume {
    pub fn pct(&self) -> f32 {
        pct(self.used, self.total)
    }
}

#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default)]
pub struct Net {
    pub iface: String,
    /// Bytes since boot.
    pub rx: u64,
    pub tx: u64,
    pub tailnet: String,
}

#[derive(Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default, rename_all = "camelCase")]
pub struct Proc {
    pub pid: u32,
    pub ppid: u32,
    pub user: String,
    pub name: String,
    pub cmd: String,
    /// User and system CPU time since it started.
    pub cpu_ms: u64,
    pub rss: u64,
    /// Unix ms it started, which tells a reused pid from the process that had it.
    pub start: i64,
    /// Another user's, whose CPU and memory this pocketd may not read.
    pub restricted: bool,
    /// Energy used since it started; 0 where the OS doesn't say.
    pub energy_nj: u64,
    /// Memory less what it shares with others; 0 where the OS doesn't say.
    pub footprint: u64,
    /// The `.app` bundle it runs from; empty outside one.
    pub app: String,
}

impl Proc {
    fn key(&self) -> (u32, i64) {
        (self.pid, self.start)
    }
}

#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Sample {
    /// Unix ms of the later reading.
    pub t: i64,
    /// Of the whole machine.
    pub cpu: f32,
    /// Shares of `cpu`, where the host splits it.
    pub cpu_user: Option<f32>,
    pub cpu_system: Option<f32>,
    /// As of the later reading.
    pub gpu: Option<f32>,
    pub battery: Option<f32>,
    pub mem_used: u64,
    pub mem_pct: f32,
    /// Bytes a second.
    pub disk_read: f64,
    pub disk_write: f64,
    pub net_down: f64,
    pub net_up: f64,
}

impl Sample {
    /// The rates between `before` and `after`; a counter that went back (the host restarted), or network counters from
    /// another interface, read as nothing.
    pub fn between(before: &Stats, after: &Stats) -> Self {
        let secs = (after.t - before.t).max(1) as f64 / 1000.;
        let rate = |a: u64, b: u64| b.saturating_sub(a) as f64 / secs;
        let busy = after.cpu.busy.saturating_sub(before.cpu.busy);
        let total = after.cpu.total.saturating_sub(before.cpu.total);
        let used = after.mem.used();
        let same_iface = before.net.iface == after.net.iface;
        let share = |ticks: u64| if total == 0 { 0. } else { (ticks as f64 / total as f64 * 100.).min(100.) as f32 };
        let split = |of: fn(&Cpu) -> Option<u64>| Some(share(of(&after.cpu)?.saturating_sub(of(&before.cpu)?)));
        Self {
            t: after.t,
            cpu: share(busy),
            cpu_user: split(|c| c.user),
            cpu_system: split(|c| c.system),
            gpu: after.gpu.as_ref().map(|g| g.util),
            battery: after.battery.as_ref().map(|b| b.pct),
            mem_used: used,
            mem_pct: pct(used, after.mem.total),
            disk_read: rate(before.disk.read, after.disk.read),
            disk_write: rate(before.disk.written, after.disk.written),
            net_down: if same_iface { rate(before.net.rx, after.net.rx) } else { 0. },
            net_up: if same_iface { rate(before.net.tx, after.net.tx) } else { 0. },
        }
    }
}

fn pct(part: u64, whole: u64) -> f32 {
    if whole == 0 { 0. } else { (part as f64 / whole as f64 * 100.) as f32 }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord)]
pub enum Level {
    Normal,
    Busy,
    Critical,
}

impl Level {
    pub fn of(pct: f32) -> Self {
        if pct > 95. {
            Self::Critical
        } else if pct > 80. {
            Self::Busy
        } else {
            Self::Normal
        }
    }
}

#[derive(Clone, Debug, Default, PartialEq)]
pub struct ProcRow {
    pub pid: u32,
    pub start: i64,
    /// Its CPU and memory are unknown.
    pub restricted: bool,
    pub ppid: u32,
    pub user: String,
    pub name: String,
    pub cmd: String,
    /// Per core, like htop: a process busy on two cores reads 200.
    pub cpu: f32,
    pub mem: f32,
    pub rss: u64,
    /// Over the time between lists; `None` where the OS doesn't say or there's no list before.
    pub power_mw: Option<f32>,
}

#[derive(Clone, Debug, Default)]
struct Times {
    at: i64,
    /// CPU ms and energy nJ.
    used: HashMap<(u32, i64), (u64, u64)>,
}

/// How many apps a breakdown names before the rest go under Other.
const NAMED: usize = 4;

/// A breakdown's slice: the n-th largest app, or the rest together.
#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Slice {
    Named(usize),
    Other,
}

/// Apps' memory and power, each the largest by name then Other.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct ByApp {
    pub memory: Vec<(String, f64, Slice)>,
    pub power: Vec<(String, f64, Slice)>,
}

#[derive(Clone, Debug, Default)]
pub struct Series {
    readings: VecDeque<Stats>,
    procs: Option<Times>,
    rows: Arc<[ProcRow]>,
    by_app: Arc<ByApp>,
}

impl Series {
    pub fn push(&mut self, mut stats: Stats) {
        if self.readings.back().is_some_and(|last| last.t >= stats.t) {
            return;
        }
        if let Some(list) = stats.procs.take() {
            let rows = rows(&list, self.procs.as_ref(), stats.t, stats.mem.total);
            self.by_app = by_app(&list, &rows).into();
            self.rows = rows.into();
            self.procs = Some(Times { at: stats.t, used: list.iter().map(|p| (p.key(), (p.cpu_ms, p.energy_nj))).collect() });
        }
        let now = stats.t;
        self.readings.push_back(stats);
        while self.readings.len() > WINDOW + 1 || self.readings.front().is_some_and(|r| now - r.t > (WINDOW as i64 + 2) * 1000) {
            self.readings.pop_front();
        }
    }

    pub fn latest(&self) -> Option<&Stats> {
        self.readings.back()
    }

    /// The rates of the last minute, oldest first.
    pub fn samples(&self) -> Vec<Sample> {
        self.readings.iter().zip(self.readings.iter().skip(1)).map(|(a, b)| Sample::between(a, b)).collect()
    }

    pub fn now(&self) -> Option<Sample> {
        let n = self.readings.len();
        (n >= 2).then(|| Sample::between(&self.readings[n - 2], &self.readings[n - 1]))
    }

    /// The processes as of the last list, with CPU over the list before it.
    pub fn procs(&self) -> &Arc<[ProcRow]> {
        &self.rows
    }

    pub fn by_app(&self) -> &Arc<ByApp> {
        &self.by_app
    }

    /// Drops the process list, so a host that's no longer selected doesn't keep one.
    pub fn forget_procs(&mut self) {
        self.procs = None;
        self.rows = Arc::default();
        self.by_app = Arc::default();
    }
}

fn rows(list: &[Proc], before: Option<&Times>, t: i64, mem_total: u64) -> Vec<ProcRow> {
    list.iter()
        .map(|p| {
            let was = before.and_then(|b| Some((t - b.at, b.used.get(&p.key())?))).filter(|(ms, _)| *ms > 0);
            let cpu = was.map_or(0., |(ms, (cpu, _))| p.cpu_ms.saturating_sub(*cpu) as f32 / ms as f32 * 100.);
            // nJ per ms is µW.
            let power_mw =
                was.filter(|(_, (_, nj))| *nj > 0 && p.energy_nj > 0).map(|(ms, (_, nj))| p.energy_nj.saturating_sub(*nj) as f32 / ms as f32 / 1000.);
            ProcRow {
                pid: p.pid,
                start: p.start,
                restricted: p.restricted,
                ppid: p.ppid,
                user: p.user.clone(),
                name: p.name.clone(),
                cmd: p.cmd.clone(),
                cpu,
                mem: pct(p.rss, mem_total),
                rss: p.rss,
                power_mw,
            }
        })
        .collect()
}

fn by_app(list: &[Proc], rows: &[ProcRow]) -> ByApp {
    let mut memory: HashMap<&str, f64> = HashMap::new();
    let mut power: HashMap<&str, f64> = HashMap::new();
    for (p, r) in list.iter().zip(rows) {
        let name = if p.app.is_empty() { &p.name } else { &p.app };
        *memory.entry(name).or_default() += (if p.footprint > 0 { p.footprint } else { p.rss }) as f64;
        if let Some(mw) = r.power_mw {
            *power.entry(name).or_default() += f64::from(mw);
        }
    }
    let rank = |values: HashMap<&str, f64>| ranked(values.into_iter().map(|(n, v)| (n.to_string(), v)).collect());
    ByApp { memory: rank(memory), power: rank(power) }
}

/// The largest by name, ties by name, then Other; nothing when there's nothing to share out.
fn ranked(mut values: Vec<(String, f64)>) -> Vec<(String, f64, Slice)> {
    values.sort_by(|a, b| b.1.total_cmp(&a.1).then_with(|| a.0.cmp(&b.0)));
    let rest: f64 = values.iter().skip(NAMED).map(|v| v.1).sum();
    values.truncate(NAMED);
    if values.iter().map(|v| v.1).sum::<f64>() + rest <= 0. {
        return Vec::new();
    }
    let other = (rest > 0.).then(|| ("Other".to_string(), rest, Slice::Other));
    values.into_iter().enumerate().map(|(i, (name, v))| (name, v, Slice::Named(i))).chain(other).collect()
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Column {
    Pid,
    Process,
    User,
    Cpu,
    Mem,
    Rss,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Sort {
    pub column: Column,
    pub descending: bool,
}

impl Default for Sort {
    fn default() -> Self {
        Self { column: Column::Cpu, descending: true }
    }
}

impl Sort {
    /// A press on `column`: the same column flips, a new one starts the way it reads best.
    pub fn press(self, column: Column) -> Self {
        if column == self.column {
            Self { descending: !self.descending, ..self }
        } else {
            Self { column, descending: matches!(column, Column::Cpu | Column::Mem | Column::Rss) }
        }
    }

    fn cmp(self, a: &ProcRow, b: &ProcRow) -> std::cmp::Ordering {
        let by = match self.column {
            Column::Pid => a.pid.cmp(&b.pid),
            Column::Process => a.name.to_lowercase().cmp(&b.name.to_lowercase()),
            Column::User => a.user.cmp(&b.user),
            Column::Cpu => a.cpu.total_cmp(&b.cpu),
            Column::Mem => a.mem.total_cmp(&b.mem),
            Column::Rss => a.rss.cmp(&b.rss),
        };
        let by = if self.descending { by.reverse() } else { by };
        by.then(a.pid.cmp(&b.pid))
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Line {
    /// Into the rows it was made from.
    pub row: usize,
    /// How deep in the tree; 0 in a flat list.
    pub depth: u16,
    /// Shown only because a process under it matches the filter.
    pub dim: bool,
}

/// Whether `row` matches `query`: digits match the start of a pid, anything else the name, command or user.
pub fn matches(row: &ProcRow, query: &str) -> bool {
    let q = query.trim().to_lowercase();
    if !q.is_empty() && q.bytes().all(|b| b.is_ascii_digit()) {
        return row.pid.to_string().starts_with(&q);
    }
    q.is_empty() || row.name.to_lowercase().contains(&q) || row.cmd.to_lowercase().contains(&q) || row.user.to_lowercase().contains(&q)
}

/// `lines` in the order `held` showed them, so rows don't move under the pointer: gone ones drop out, new ones go last.
pub fn hold(rows: &[ProcRow], lines: Vec<Line>, held: &[(u32, i64)]) -> Vec<Line> {
    let at: HashMap<(u32, i64), usize> = held.iter().enumerate().map(|(i, k)| (*k, i)).collect();
    let mut lines = lines;
    lines.sort_by_key(|l| at.get(&(rows[l.row].pid, rows[l.row].start)).copied().unwrap_or(usize::MAX));
    lines
}

/// The rows to show, in order: matching rows sorted, or with `tree`, every match under its parents, siblings sorted.
pub fn lines(rows: &[ProcRow], sort: Sort, query: &str, tree: bool) -> Vec<Line> {
    if !tree {
        let mut shown: Vec<usize> = (0..rows.len()).filter(|&i| matches(&rows[i], query)).collect();
        shown.sort_by(|&a, &b| sort.cmp(&rows[a], &rows[b]));
        return shown.into_iter().map(|row| Line { row, depth: 0, dim: false }).collect();
    }
    let by_pid: HashMap<u32, usize> = rows.iter().enumerate().map(|(i, r)| (r.pid, i)).collect();
    let parent = |i: usize| by_pid.get(&rows[i].ppid).copied().filter(|&p| p != i);
    let hit: Vec<bool> = rows.iter().map(|r| matches(r, query)).collect();
    let mut keep = hit.clone();
    for i in hit.iter().enumerate().filter(|(_, h)| **h).map(|(i, _)| i) {
        let mut at = parent(i);
        let mut steps = 0;
        while let Some(p) = at {
            if keep[p] || steps > rows.len() {
                break;
            }
            keep[p] = true;
            at = parent(p);
            steps += 1;
        }
    }
    let mut children: HashMap<Option<usize>, Vec<usize>> = HashMap::new();
    for i in (0..rows.len()).filter(|&i| keep[i]) {
        children.entry(parent(i)).or_default().push(i);
    }
    for list in children.values_mut() {
        list.sort_by(|&a, &b| sort.cmp(&rows[a], &rows[b]));
    }
    let mut out = Vec::new();
    let mut stack: Vec<(usize, u16)> = children.get(&None).into_iter().flatten().rev().map(|&i| (i, 0)).collect();
    let mut seen = vec![false; rows.len()];
    while let Some((i, depth)) = stack.pop() {
        if std::mem::replace(&mut seen[i], true) {
            continue;
        }
        out.push(Line { row: i, depth, dim: !hit[i] });
        stack.extend(children.get(&Some(i)).into_iter().flatten().rev().map(|&c| (c, depth + 1)));
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn reading(t: i64, busy: u64, total: u64, rx: u64) -> Stats {
        Stats {
            t,
            cpu: Cpu { busy, total, ..Cpu::default() },
            mem: Mem {
                total: 100,
                parts: vec![Part { name: "App".into(), bytes: 60, cache: false }, Part { name: "Cached".into(), bytes: 30, cache: true }],
                ..Mem::default()
            },
            net: Net { rx, ..Net::default() },
            ..Stats::default()
        }
    }

    fn proc(pid: u32, ppid: u32, name: &str, cpu_ms: u64) -> Proc {
        Proc { pid, ppid, name: name.into(), cmd: format!("/bin/{name}"), user: "dev".into(), cpu_ms, rss: 10, start: 0, ..Proc::default() }
    }

    fn row(pid: u32, ppid: u32, name: &str, cpu: f32) -> ProcRow {
        ProcRow { pid, ppid, name: name.into(), user: "dev".into(), cpu, ..ProcRow::default() }
    }

    #[test]
    fn two_readings_give_cpu_share_and_rates_per_second() {
        let s = Sample::between(&reading(0, 100, 1000, 0), &reading(2000, 350, 2000, 4000));
        assert_eq!(s.cpu, 25.);
        assert_eq!(s.net_down, 2000.);
        assert_eq!(s.mem_used, 60);
        assert_eq!(s.mem_pct, 60.);
    }

    #[test]
    fn a_counter_that_went_back_reads_as_nothing_not_a_huge_rate() {
        let s = Sample::between(&reading(0, 900, 9000, 1 << 40), &reading(1000, 10, 100, 5));
        assert_eq!(s.net_down, 0.);
        assert_eq!(s.cpu, 0.);
    }

    #[test]
    fn a_switch_to_another_interface_reads_as_no_traffic_not_the_difference_between_two_devices() {
        let wifi = Stats { net: Net { iface: "en0".into(), rx: 1_000_000, ..Net::default() }, ..reading(0, 0, 0, 0) };
        let ethernet = Stats { net: Net { iface: "en7".into(), rx: 100_000_000_000, ..Net::default() }, ..reading(1000, 0, 0, 0) };
        assert_eq!(Sample::between(&wifi, &ethernet).net_down, 0.);
    }

    #[test]
    fn readings_at_the_same_instant_give_no_cpu_rather_than_dividing_by_zero() {
        assert_eq!(Sample::between(&reading(5, 1, 1, 0), &reading(5, 1, 1, 0)).cpu, 0.);
    }

    #[test]
    fn the_series_keeps_a_minute_and_drops_stale_or_repeated_readings() {
        let mut s = Series::default();
        for t in 0..100 {
            s.push(reading(t * 1000, t as u64, t as u64 * 10, 0));
        }
        s.push(reading(50_000, 0, 0, 0));
        assert_eq!(s.samples().len(), WINDOW);
        assert_eq!(s.latest().unwrap().t, 99_000);
    }

    #[test]
    fn readings_older_than_the_minute_drop_out_after_a_gap_in_asking() {
        let mut s = Series::default();
        for t in 0..61 {
            s.push(reading(t * 1000, 0, 0, 0));
        }
        s.push(reading(3_600_000, 0, 0, 0));
        assert_eq!(s.samples().len(), 0);
        assert_eq!(s.latest().unwrap().t, 3_600_000);
    }

    #[test]
    fn process_cpu_is_per_core_over_the_time_between_lists() {
        let mut s = Series::default();
        s.push(Stats { procs: Some(vec![proc(1, 0, "init", 1000), proc(2, 1, "cargo", 0)]), ..reading(0, 0, 0, 0) });
        assert!(s.procs().iter().all(|r| r.cpu == 0.));
        s.push(Stats { procs: Some(vec![proc(1, 0, "init", 1000), proc(2, 1, "cargo", 2000), proc(3, 1, "new", 500)]), ..reading(1000, 0, 0, 0) });
        let cpu: Vec<(u32, f32)> = s.procs().iter().map(|r| (r.pid, r.cpu)).collect();
        assert_eq!(cpu, vec![(1, 0.), (2, 200.), (3, 0.)]);
        assert_eq!(s.latest().unwrap().procs, None);
    }

    #[test]
    fn a_reused_pid_starts_its_cpu_afresh_instead_of_inheriting_the_old_processs_time() {
        let mut s = Series::default();
        s.push(Stats { procs: Some(vec![proc(7, 1, "old", 0)]), ..reading(0, 0, 0, 0) });
        s.push(Stats { procs: Some(vec![Proc { start: 900, ..proc(7, 1, "new", 800) }]), ..reading(1000, 0, 0, 0) });
        assert_eq!(s.procs()[0].cpu, 0.);
    }

    #[test]
    fn a_reading_without_procs_keeps_the_last_list() {
        let mut s = Series::default();
        s.push(Stats { procs: Some(vec![proc(1, 0, "init", 0)]), ..reading(0, 0, 0, 0) });
        s.push(reading(1000, 0, 0, 0));
        assert_eq!(s.procs().len(), 1);
        s.forget_procs();
        assert!(s.procs().is_empty());
    }

    #[test]
    fn amber_starts_past_80_and_red_past_95() {
        assert_eq!(Level::of(80.), Level::Normal);
        assert_eq!(Level::of(80.1), Level::Busy);
        assert_eq!(Level::of(95.), Level::Busy);
        assert_eq!(Level::of(95.1), Level::Critical);
    }

    #[test]
    fn pressing_a_column_again_flips_it_and_a_new_one_starts_its_natural_way() {
        let s = Sort::default();
        assert_eq!(s.press(Column::Cpu), Sort { column: Column::Cpu, descending: false });
        assert_eq!(s.press(Column::Process), Sort { column: Column::Process, descending: false });
        assert_eq!(s.press(Column::Rss), Sort { column: Column::Rss, descending: true });
    }

    #[test]
    fn the_flat_list_sorts_matches_and_breaks_ties_by_pid() {
        let rows = vec![row(3, 1, "cargo", 5.), row(1, 0, "init", 5.), row(2, 1, "rustc", 90.)];
        let order: Vec<u32> = lines(&rows, Sort::default(), "", false).iter().map(|l| rows[l.row].pid).collect();
        assert_eq!(order, vec![2, 1, 3]);
        let found: Vec<u32> = lines(&rows, Sort::default(), "RUST", false).iter().map(|l| rows[l.row].pid).collect();
        assert_eq!(found, vec![2]);
    }

    #[test]
    fn the_filter_finds_a_pid_by_its_first_digits_and_a_user_by_name() {
        let r = row(42, 1, "node", 0.);
        assert!(matches(&r, "42"));
        assert!(matches(&r, "4"));
        assert!(!matches(&r, "2"));
        assert!(matches(&r, "dev"));
        assert!(matches(&r, "  "));
        let named = ProcRow { name: "x1".into(), ..row(9, 1, "", 0.) };
        assert!(!matches(&named, "1"));
    }

    #[test]
    fn the_tree_nests_children_and_keeps_a_matchs_parents_dimmed() {
        let rows = vec![row(1, 0, "init", 0.), row(2, 1, "claude", 1.), row(3, 2, "rustc", 50.), row(4, 1, "sshd", 2.)];
        let all: Vec<(u32, u16)> = lines(&rows, Sort::default(), "", true).iter().map(|l| (rows[l.row].pid, l.depth)).collect();
        assert_eq!(all, vec![(1, 0), (4, 1), (2, 1), (3, 2)]);
        let found: Vec<(u32, bool)> = lines(&rows, Sort::default(), "rustc", true).iter().map(|l| (rows[l.row].pid, l.dim)).collect();
        assert_eq!(found, vec![(1, true), (2, true), (3, false)]);
    }

    #[test]
    fn held_rows_keep_their_places_while_new_ones_go_last_and_gone_ones_drop() {
        let rows = vec![row(1, 0, "a", 90.), row(2, 0, "b", 50.), row(3, 0, "c", 10.)];
        let fresh = lines(&rows, Sort::default(), "", false);
        let order: Vec<u32> = hold(&rows, fresh, &[(3, 0), (9, 0), (1, 0)]).iter().map(|l| rows[l.row].pid).collect();
        assert_eq!(order, vec![3, 1, 2]);
    }

    #[test]
    fn a_parent_loop_in_the_tree_ends_instead_of_spinning() {
        let rows = vec![row(1, 2, "a", 0.), row(2, 1, "b", 0.), row(3, 3, "self", 0.)];
        let shown = lines(&rows, Sort::default(), "", true);
        assert_eq!(shown.len(), 1);
        assert_eq!(rows[shown[0].row].pid, 3);
        assert_eq!(lines(&rows, Sort::default(), "a", false).len(), 1);
    }

    #[test]
    fn a_reply_from_pocketd_parses_and_counts_cache_as_free() {
        let json = r#"{"t":5,"cores":8,"cpu":{"busy":1,"total":2},"mem":{"total":100,"parts":[{"name":"App","bytes":40},{"name":"Cached","bytes":50,"cache":true}],"pressure":"elevated"},"procs":[{"pid":1,"cpuMs":3}],"later":true}"#;
        let s: Stats = serde_json::from_str(json).unwrap();
        assert_eq!(s.mem.used(), 40);
        assert_eq!(s.mem.pressure, Pressure::Elevated);
        assert_eq!(s.procs.unwrap()[0].cpu_ms, 3);
        for unknown in [r#"{"mem":{"pressure":"critical"}}"#, r#"{"mem":{"pressure":""}}"#, r#"{"mem":{}}"#] {
            assert_eq!(serde_json::from_str::<Stats>(unknown).unwrap().mem.pressure, Pressure::Unknown);
        }
    }

    #[test]
    fn cpu_splits_into_user_and_system_only_where_the_host_reports_both() {
        let split = |t, busy, total, user, system| Stats { cpu: Cpu { busy, total, user: Some(user), system: Some(system) }, ..reading(t, 0, 0, 0) };
        let s = Sample::between(&split(0, 0, 0, 0, 0), &split(1000, 50, 100, 30, 20));
        assert_eq!((s.cpu, s.cpu_user, s.cpu_system), (50., Some(30.), Some(20.)));
        let old = Sample::between(&reading(0, 0, 0, 0), &reading(1000, 50, 100, 0));
        assert_eq!((old.cpu_user, old.cpu_system), (None, None));
    }

    #[test]
    fn a_reply_with_gpu_battery_and_energy_parses_and_one_without_leaves_them_out() {
        let json = r#"{"cpu":{"busy":1,"total":2,"user":1,"system":0},"gpu":{"name":"Apple M1","util":8,"mem":4},"battery":{"pct":61,"charging":true,"powerMw":19500,"health":89},"procs":[{"pid":1,"energyNj":7}]}"#;
        let s: Stats = serde_json::from_str(json).unwrap();
        assert_eq!(s.gpu.as_ref().map(|g| (g.name.as_str(), g.util)), Some(("Apple M1", 8.)));
        let b = s.battery.unwrap();
        assert_eq!((b.pct, b.charging, b.external, b.minutes, b.power_mw, b.health), (61., true, false, None, Some(19500), Some(89.)));
        assert_eq!(s.procs.unwrap()[0].energy_nj, 7);
        let bare: Stats = serde_json::from_str(r#"{"cpu":{"busy":1,"total":2}}"#).unwrap();
        assert_eq!((bare.gpu, bare.battery, bare.cpu.user), (None, None, None));
    }

    #[test]
    fn apps_sum_their_processes_memory_and_power_from_energy_between_lists() {
        let mut s = Series::default();
        let p = |pid, app: &str, rss, footprint, energy_nj| Proc { pid, app: app.into(), name: "zsh".into(), rss, footprint, energy_nj, ..Proc::default() };
        let list = |e: u64| vec![p(1, "Chrome", 100, 80, e), p(2, "Chrome", 50, 0, 2 * e), p(3, "", 300, 0, 0)];
        s.push(Stats { procs: Some(list(1_000_000)), ..reading(1000, 0, 0, 0) });
        assert_eq!(s.by_app().memory, [("zsh".into(), 300., Slice::Named(0)), ("Chrome".into(), 130., Slice::Named(1))]);
        assert!(s.by_app().power.is_empty());
        s.push(Stats { procs: Some(list(2_000_000)), ..reading(2000, 0, 0, 0) });
        // 1 mJ and 2 mJ more over a second: 3 mW.
        assert_eq!(s.by_app().power, [("Chrome".into(), 3., Slice::Named(0))]);
        s.forget_procs();
        assert_eq!(*s.by_app().as_ref(), ByApp::default());
    }

    #[test]
    fn power_waits_for_an_energy_reading_before_it_counts_one() {
        let mut s = Series::default();
        let at = |t, energy_nj| Stats { procs: Some(vec![Proc { pid: 1, energy_nj, ..Proc::default() }]), ..reading(t, 0, 0, 0) };
        s.push(at(1000, 0));
        s.push(at(2000, 9_000_000_000));
        assert_eq!(s.procs()[0].power_mw, None);
        s.push(at(3000, 9_001_000_000));
        assert_eq!(s.procs()[0].power_mw, Some(1.));
    }

    #[test]
    fn a_breakdown_names_the_four_largest_then_sums_the_rest_as_other() {
        let v = |n: &str, x: f64| (n.to_string(), x);
        let rows = ranked(vec![v("a", 1.), v("b", 5.), v("c", 4.), v("d", 3.), v("e", 2.), v("f", 0.5)]);
        let shown: Vec<(&str, f64, Slice)> = rows.iter().map(|r| (r.0.as_str(), r.1, r.2)).collect();
        assert_eq!(
            shown,
            [("b", 5., Slice::Named(0)), ("c", 4., Slice::Named(1)), ("d", 3., Slice::Named(2)), ("e", 2., Slice::Named(3)), ("Other", 1.5, Slice::Other)]
        );
        assert_eq!(ranked(vec![v("a", 1.)]).last().map(|r| r.2), Some(Slice::Named(0)));
        assert!(ranked(vec![v("a", 0.)]).is_empty());
        assert!(ranked(Vec::new()).is_empty());
    }
}
