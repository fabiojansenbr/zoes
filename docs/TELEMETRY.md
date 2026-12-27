# Telemetry

Zoes sends two kinds of report, crash reports and usage statistics. A question shown once after the welcome screen opens with both on, and Done saves what its switches show. Nothing is sent before that, and closing it with Esc or a click outside leaves both off. Settings → Privacy changes either one later. The choice is kept per Mac in `desktop.json` under `privacy`.

Zoes never sends what you type, your code, file paths, or anything from your terminals. No email, name, account or IP-based location goes with a report.

## What each report holds

### Crash reports

Sent to Sentry. The desktop writes a panic to `logs/crash-pending.jsonl` and sends it on the next launch. A release pocketd on macOS, started by launchd, sends what it wrote to `logs/launchd.log`, tagged with the version that crashed. It does so only after the desktop states the user's choice in that run, which the desktop does each time it connects, and only for crashes that came after the desktop said yes. Each statement is marked in `logs/launchd.log`, so a pocketd the desktop never reaches sends nothing. A crash that happened while crash reports were off is never sent, even if they are turned on later.

| Field | Value |
|---|---|
| `kind` | `panic` (desktop or pocketd), or `fatal error` (pocketd: the Go runtime stopped it) |
| `where` | file name and line: for the desktop, where the panic was raised, e.g. `diff.rs:120`; for a pocketd panic, the first frame outside the Go runtime. For a Go `fatal error`, the runtime's message instead, e.g. `concurrent map writes` |
| `frames` | up to 40 frames of the crashing thread or goroutine, each `{function, file, line}`, with `file` cut to its name. Rust's standard library frames are left out; Go runtime frames stay. Release desktop builds are stripped, so their frames may carry no names and `where` is what's left |
| `app` | the Zoes version |
| `os` | e.g. `macOS 26.1` |
| `install` | desktop only: a random id made on this Mac (`privacy.install`), so repeat crashes can be told apart. It isn't linked to anyone |
| `from` | `desktop` or `pocketd` |

A panic's message is never sent, since it can hold anything.

Only this Mac's pocketd sends crashes, and only once the desktop has told it the user's choice (`config-set telemetry.crashes`, saved in pocketd's settings). A host's pocketd is never told, so it never sends one.

### Usage statistics

Sent to PostHog's EU servers by the desktop, as anonymous events: no person profile (`$process_person_profile: false`) and no location from the address (`$geoip_disable: true`).

| Event | When | Properties |
|---|---|---|
| `app_opened` | the desktop starts | none |
| `session_started` | the desktop asks pocketd to start a session: a new chat or terminal, a handoff, or a switch to another agent | `agent`: a provider id this build knows, or `other`; `sessions_open`: how many sessions are open, counting this one |

Every event also carries `app` (Zoes version) and `os`, and the install id as its `distinct_id`. No other event exists: the list is the `telemetry::Event` enum.

## What was sent

Every report is appended to `logs/telemetry.jsonl` in the Zoes home, by the desktop and pocketd alike, whether it went out or not:

```json
{"at": 1764400000, "kind": "usage", "from": "desktop", "outcome": "sent", "payload": {"event": "app_opened", "distinct_id": "…", "properties": {"app": "0.1.71", "os": "macOS 26.1", "$process_person_profile": false, "$geoip_disable": true}}}
```

`outcome` is `sent`, `failed`, or `no_key` when the build has no key for the service. Settings → Privacy lists the 20 newest.

## Keys

Keys are fixed at build time: `ZOES_SENTRY_DSN` and `ZOES_POSTHOG_KEY` in the environment of `scripts/release-mac.sh` or `scripts/release-desktop.sh`. The release workflows read them from the repository's Actions variables of the same names. Cargo reads both for the desktop, and the scripts pass the DSN to pocketd with `-X pocketd/internal/crashreport.dsn`. A build without them sends nothing and records `no_key`.
