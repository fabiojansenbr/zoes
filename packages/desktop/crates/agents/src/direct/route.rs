//! Which of a machine's addresses to dial, in what order, and how long to wait between rounds.

use std::net::SocketAddr;
use std::time::Duration;

const FIRST_WAIT: Duration = Duration::from_secs(1);
const LONGEST_WAIT: Duration = Duration::from_secs(30);
/// A connection that lasted this long was a good one: the next drop starts the waits over.
const STAYED_UP: Duration = Duration::from_secs(60);

/// What to do about an address whose certificate held another key.
#[derive(Debug, PartialEq, Eq)]
pub(crate) enum Mismatch {
    /// Fetch the machine again, as its key may have changed, and start the round over.
    Refetch,
    /// The list was already fetched again: never dial this address.
    Skip,
}

#[derive(Debug, Default)]
pub(crate) struct Route {
    addresses: Vec<String>,
    skipped: Vec<String>,
    refetched: bool,
    failures: u32,
}

impl Route {
    pub(crate) fn new(addresses: Vec<String>) -> Self {
        Route { addresses, ..Self::default() }
    }

    /// A round's addresses, from the first the cloud lists. One without a port is never dialed: guessing one could
    /// reach the plain port.
    pub(crate) fn order(&self) -> Vec<SocketAddr> {
        self.addresses.iter().filter(|a| !self.skipped.contains(a)).filter_map(|a| a.parse().ok()).collect()
    }

    pub(crate) fn mismatch(&mut self, address: SocketAddr) -> Mismatch {
        if !self.refetched {
            self.refetched = true;
            return Mismatch::Refetch;
        }
        if let Some(a) = self.addresses.iter().find(|a| a.parse() == Ok(address)) {
            self.skipped.push(a.clone());
        }
        Mismatch::Skip
    }

    /// The machine as fetched again after a mismatch.
    pub(crate) fn refetched(&mut self, addresses: Vec<String>) {
        self.addresses = addresses;
    }

    pub(crate) fn connected(&mut self) {
        self.refetched = false;
    }

    /// How long to wait before the next round, after a connection that lasted `lasted`, or none that came up.
    pub(crate) fn wait(&mut self, lasted: Option<Duration>) -> Duration {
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
        r.connected();
        assert_eq!(r.mismatch(addr("10.0.0.2:1")), Mismatch::Refetch);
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
