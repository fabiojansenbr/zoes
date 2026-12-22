//! A page whose `localhost` is a host's: pocketd proxies it through SOCKS or a fixed TCP forward, and
//! its cookies and storage stay apart from this machine's and every other host's.

use url::{Host, Url};

/// Whose loopback a page reaches. The preview port can change when the host reconnects.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Reach {
    pub host: String,
}

/// Whether pages here can reach a host's loopback. WebKit uses a fixed forward for each port.
pub const REACHES_HOSTS: bool = cfg!(any(chromium, wkwebview));

/// Whether a page an agent drives can too: WebKit's forwards aren't fit for one yet.
pub const AGENTS_REACH_HOSTS: bool = cfg!(chromium);

/// Everything goes direct except loopback, which Chromium otherwise never proxies.
#[cfg(chromium)]
pub(crate) const BYPASS: &str = "*,<-loopback>";

/// Nothing listens on port 1, so a host's page fails rather than reaching this machine's loopback.
#[cfg(any(test, chromium))]
const UNREACHABLE: u16 = 1;

/// The SOCKS server a host's pages go through.
#[cfg(any(test, chromium))]
pub(crate) fn proxy_server(socks: Option<u16>) -> String {
    format!("socks5://127.0.0.1:{}", socks.unwrap_or(UNREACHABLE))
}

/// The folder, right inside the browser's profile as Chromium requires, of a host's cookies and storage. A host id is
/// pocketd's, but it names a path here, so anything but a plain name is spelled out.
#[cfg(any(test, chromium))]
pub(crate) fn profile_dir(host: &str) -> String {
    let name: String =
        host.bytes().map(|b| if b.is_ascii_alphanumeric() || b == b'-' || b == b'_' { (b as char).to_string() } else { format!("%{b:02x}") }).collect();
    format!("host-{name}")
}

/// Whether `url` names a server only this machine or its network reaches. Goes by the name: one that resolves to such
/// an address isn't looked up.
pub fn is_local(url: &str) -> bool {
    let Ok(url) = Url::parse(url) else { return false };
    match url.host() {
        Some(Host::Ipv4(ip)) => local_v4(ip),
        Some(Host::Ipv6(ip)) => {
            let first = ip.segments()[0];
            ip.is_loopback() || ip.is_unspecified() || first & 0xfe00 == 0xfc00 || first & 0xffc0 == 0xfe80 || ip.to_ipv4_mapped().is_some_and(local_v4)
        }
        Some(Host::Domain(name)) => {
            let name = name.trim_end_matches('.');
            !name.contains('.') || [".localhost", ".local", ".internal", ".lan", ".home.arpa", ".ts.net"].iter().any(|end| name.ends_with(end))
        }
        None => false,
    }
}

fn local_v4(ip: std::net::Ipv4Addr) -> bool {
    let [a, b, ..] = ip.octets();
    // 100.64/10 is the carrier range Tailscale gives its machines.
    ip.is_loopback() || ip.is_private() || ip.is_link_local() || a == 0 || (a == 100 && (64..128).contains(&b))
}

/// Whether `url` is loopback as the host's proxy takes it. An address that only ends up there, such as `0.0.0.0`, goes
/// direct to this machine, so it isn't one.
pub fn is_loopback(url: &str) -> bool {
    let Ok(url) = Url::parse(url) else { return false };
    match url.host() {
        Some(Host::Ipv4(ip)) => ip.is_loopback(),
        Some(Host::Ipv6(ip)) => ip.is_loopback(),
        Some(Host::Domain(name)) => name == "localhost" || name.ends_with(".localhost"),
        None => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn local_servers_are_told_by_name_and_range() {
        for url in ["http://app.localhost", "http://localhost.", "http://nas.local", "http://100.101.1.2", "http://[fd00::1]", "http://[::ffff:10.0.0.1]"] {
            assert!(is_local(url), "{url}");
        }
        for url in ["https://zoes.dev", "http://100.200.1.1", "http://8.8.8.8", "https://localhost.example.org", "http://[2606:4700::1]", "about:blank"] {
            assert!(!is_local(url), "{url}");
        }
    }

    #[test]
    fn only_what_the_hosts_proxy_takes_is_loopback() {
        for url in ["http://localhost:3000", "http://app.localhost", "http://127.0.0.1:1", "http://127.9.9.9", "http://2130706433/", "http://[::1]:80"] {
            assert!(is_loopback(url) && is_local(url), "{url}");
        }
        for url in ["http://0.0.0.0:3000", "http://[::ffff:127.0.0.1]/", "http://localhost./", "http://192.168.0.1", "http://localhost.evil.com", "nope"] {
            assert!(!is_loopback(url), "{url}");
        }
    }

    #[test]
    fn a_host_without_a_port_goes_nowhere_rather_than_to_this_machine() {
        assert_eq!(proxy_server(Some(40123)), "socks5://127.0.0.1:40123");
        assert_eq!(proxy_server(None), "socks5://127.0.0.1:1");
    }

    #[test]
    fn a_host_id_names_one_folder_inside_the_profile() {
        assert_eq!(profile_dir("bx_k7m2-p9"), "host-bx_k7m2-p9");
        assert_eq!(profile_dir("../a/b"), "host-%2e%2e%2fa%2fb");
        assert_eq!(profile_dir(""), "host-");
    }
}
