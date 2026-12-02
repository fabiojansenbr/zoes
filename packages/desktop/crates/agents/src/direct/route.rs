use std::net::SocketAddr;
use std::time::{Duration, Instant};

const FIRST_WAIT: Duration = Duration::from_secs(1);
const LONGEST_WAIT: Duration = Duration::from_secs(30);
const STAYED_UP: Duration = Duration::from_secs(60);

#[derive(Debug, PartialEq, Eq)]
pub(crate) enum Mismatch {
    Refetch,
    Skip,
}

#[derive(Debug, Default)]
pub(crate) struct Route {
    addresses: Vec<String>,
    skipped: Vec<String>,
    refetched: bool,
    looked_up: Option<Instant>,
    failures: u32,
}

fn with_port(address: &str) -> Option<SocketAddr> {
    address.parse().ok()
}

impl Route {
    pub(crate) fn new(addresses: Vec<String>) -> Self {
        Route { addresses, ..Self::default() }
    }

    pub(crate) fn order(&self) -> Vec<SocketAddr> {
        self.addresses.iter().filter(|a| !self.skipped.contains(a)).filter_map(|a| with_port(a)).collect()
    }

    pub(crate) fn mismatch(&mut self, address: SocketAddr) -> Mismatch {
        if !self.refetched {
            self.refetched = true;
            self.looked_up = Some(Instant::now());
            return Mismatch::Refetch;
        }
        if let Some(a) = self.addresses.iter().find(|a| with_port(a) == Some(address)) {
            self.skipped.push(a.clone());
        }
        Mismatch::Skip
    }

    pub(crate) fn refetched(&mut self, addresses: Vec<String>) -> bool {
        let moved = self.addresses != addresses;
        self.addresses = addresses;
        moved
    }

    pub(crate) fn may_look_up(&mut self, now: Instant) -> bool {
        if self.looked_up.is_some_and(|at| now < at + LONGEST_WAIT) {
            return false;
        }
        self.looked_up = Some(now);
        true
    }

    pub(crate) fn wait(&mut self, lasted: Option<Duration>) -> Duration {
        self.refetched = false;
        self.skipped.clear();
        if lasted.is_some_and(|l| l >= STAYED_UP) {
            self.failures = 0;
        }
        let wait = FIRST_WAIT.saturating_mul(1 << self.failures.min(5)).min(LONGEST_WAIT);
        self.failures += 1;
        wait
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn addr(s: &str) -> SocketAddr {
        s.parse().unwrap()
    }

    #[test]
    fn a_round_tries_every_address_in_the_clouds_order_and_never_one_without_a_port() {
        let r = Route::new(vec!["100.64.0.5:4518".into(), "192.168.1.20".into(), "[fd7a::1]:4518".into(), "192.168.1.21:4518".into()]);
        assert_eq!(r.order(), [addr("100.64.0.5:4518"), addr("[fd7a::1]:4518"), addr("192.168.1.21:4518")]);
    }

    #[test]
    fn a_wrong_key_fetches_the_machine_once_then_skips_that_address() {
        let mut r = Route::new(vec!["10.0.0.1:1".into(), "10.0.0.2:1".into()]);
        assert_eq!(r.mismatch(addr("10.0.0.1:1")), Mismatch::Refetch);
        r.refetched(vec!["10.0.0.1:1".into(), "10.0.0.2:1".into()]);
        assert_eq!(r.order().len(), 2, "the round starts over with the list fetched again");
        assert_eq!(r.mismatch(addr("10.0.0.1:1")), Mismatch::Skip);
        assert_eq!(r.order(), [addr("10.0.0.2:1")]);
        assert_eq!(r.mismatch(addr("10.0.0.2:1")), Mismatch::Skip, "one fetch per connection, not per address");
        assert_eq!(r.order(), []);
    }

    #[test]
    fn a_connection_lets_the_next_mismatch_fetch_again() {
        let mut r = Route::new(vec!["10.0.0.1:1".into(), "10.0.0.2:1".into()]);
        r.mismatch(addr("10.0.0.1:1"));
        r.wait(Some(STAYED_UP));
        assert_eq!(r.mismatch(addr("10.0.0.2:1")), Mismatch::Refetch);
    }

    #[test]
    fn an_address_skipped_for_a_wrong_key_is_tried_again_after_a_connection() {
        let mut r = Route::new(vec!["10.0.0.1:1".into(), "10.0.0.2:1".into()]);
        r.mismatch(addr("10.0.0.1:1"));
        r.mismatch(addr("10.0.0.1:1"));
        assert_eq!(r.order(), [addr("10.0.0.2:1")]);
        r.wait(Some(STAYED_UP));
        r.refetched(vec!["10.0.0.1:1".into(), "10.0.0.2:1".into()]);
        assert_eq!(r.order().len(), 2, "a reused address or a key fixed since gets its pin checked again");
    }

    #[test]
    fn a_round_with_every_address_skipped_lets_the_next_one_dial_and_fetch_again() {
        let mut r = Route::new(vec!["10.0.0.1:1".into()]);
        assert_eq!(r.mismatch(addr("10.0.0.1:1")), Mismatch::Refetch);
        assert_eq!(r.mismatch(addr("10.0.0.1:1")), Mismatch::Skip);
        assert_eq!(r.order(), []);
        r.wait(None);
        assert_eq!(r.order(), [addr("10.0.0.1:1")]);
        assert_eq!(r.mismatch(addr("10.0.0.1:1")), Mismatch::Refetch);
    }

    #[test]
    fn an_address_skipped_for_a_wrong_key_is_dialed_and_fetched_again_after_a_round_another_address_failed() {
        let mut r = Route::new(vec!["10.0.0.1:1".into(), "10.0.0.2:1".into()]);
        r.mismatch(addr("10.0.0.1:1"));
        r.mismatch(addr("10.0.0.1:1"));
        assert_eq!(r.order(), [addr("10.0.0.2:1")]);
        r.wait(None);
        assert_eq!(r.order(), [addr("10.0.0.1:1"), addr("10.0.0.2:1")]);
        assert_eq!(r.mismatch(addr("10.0.0.1:1")), Mismatch::Refetch);
    }

    #[test]
    fn the_machine_is_looked_up_at_most_once_per_longest_wait_and_a_wrong_key_counts() {
        let mut r = Route::new(vec!["10.0.0.1:1".into()]);
        let at = Instant::now();
        assert!(r.may_look_up(at));
        assert!(!r.may_look_up(at + LONGEST_WAIT - Duration::from_millis(1)));
        assert!(r.may_look_up(at + LONGEST_WAIT));
        let mut r = Route::new(vec!["10.0.0.1:1".into()]);
        assert_eq!(r.mismatch(addr("10.0.0.1:1")), Mismatch::Refetch);
        assert!(!r.may_look_up(Instant::now()));
    }

    #[test]
    fn a_fetched_list_says_whether_the_machine_moved() {
        let mut r = Route::new(vec!["10.0.0.1:1".into()]);
        assert!(!r.refetched(vec!["10.0.0.1:1".into()]));
        assert!(r.refetched(vec!["10.0.0.9:1".into()]));
        assert_eq!(r.order(), [addr("10.0.0.9:1")]);
    }

    #[test]
    fn waits_double_to_half_a_minute_and_start_over_after_a_connection_that_stayed_up() {
        let mut r = Route::default();
        let waits: Vec<u64> = (0..7).map(|_| r.wait(None).as_secs()).collect();
        assert_eq!(waits, [1, 2, 4, 8, 16, 30, 30]);
        assert_eq!(r.wait(Some(Duration::from_secs(5))).as_secs(), 30, "a drop right after connecting keeps backing off");
        assert_eq!(r.wait(Some(STAYED_UP)).as_secs(), 1);
        assert_eq!(r.wait(None).as_secs(), 2);
    }
}
