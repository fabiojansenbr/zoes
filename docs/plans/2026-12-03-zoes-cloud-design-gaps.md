# Zoes Cloud: gaps to the approved dark design

The design is the artifact "Zoes Cloud — sign-in, account and machines" (dark screens only). Each gap goes in the lowest PR that owns its code. Paths are relative to the repo root.

## How the branches stack

The stack is three chains, not one line. Fixes flow down them by merging the parent into the child, never by rebasing.

- **api:** #525 → #534 → the new relay PR.
- **pocketd and desktop:**
  - #530 → #533.
  - #530 → #532 → #535.
  - #530 shares nothing with #525.
- **iOS:** #536 merges #534 and the relay PR for the api, and #535 for the wire mirrors.

## Where the new work goes

- **api.** Code, wrong-try limits, account, sign-out notice and machine details go in #525, which owns that code. The page design goes in #534, which owns the web pages.
- **Relay slots and how each machine is reached** go in a new PR, `feat/cloud-api-relay`, stacked on #534. #534 is about providers and pages, and slots are a separate change to the machine list. A separate PR keeps each review small and lets #534 merge first.
- **pocketd** proxies every new api call for the desktop, since the desktop never holds a refresh token. That work goes in #530.
- **Wire mirrors.** `packages/protocol/src/cloud.ts`, `Wire/Cloud.swift` and the cloud goldens live in #532, so they change there.
- **Relay transport** is not built. Only the Durable Objects spike exists. It ships as a Follow-up.

## The contract

### api

- `GET /machines` returns `{machines:[{host_id, device_id, name, public_key, addresses, updated_at, os, last_seen_at, route}], relay:{used, limit}}`.
  - `route` is `"network"`, `"relay"` or `null` (not chosen yet).
  - `limit` is 2.
  - `last_seen_at` is the reporting device's `last_seen_at`.
- `PUT /machines/:hostId` takes an optional `os`, for example `"macOS 15.1"`.
- `PUT /machines/:hostId/route {route, from?}` comes from any device of the account, phones too.
  - `relay` takes a free slot.
  - `relay` with `from` moves `from`'s slot in one transaction, and `from` becomes `null`.
  - When no slot is free, or `from` no longer holds one, the answer is `409 {error:"relay_full", relay:[host_id…]}`.
  - Success answers with the same body as `GET /machines`.
- `GET /account` returns `{login, provider, created_at}`. `DELETE /account` deletes the user, and the cascade frees its slots.
- When a signed-out device refreshes, `POST /token` answers `401 {error:"signed_out", by, at}`. `by` is the name of the device that signed it out, or `null` when it signed itself out.

### What clients do with it

- **`route: null`** shows "Choose how to reach it" (or "Not reached · choose how to reach it" after the relay moved away), and the machine isn't dialled. Every machine starts at `null`.
- **`route: "relay"`** is still dialled directly until the relay transport exists.
- **"Connected" and the session count** come from the client's own live link to the machine, not from the api.

### pocketd ↔ clients

- **`cloud.status`** gains:
  - `deviceName`;
  - `account {login, provider, since}` once signed in;
  - `signedOut {by, at}` after another device signs this one out.
  When a code expires, pocketd goes back to signed out with no `error`.
- **`cloud.machines`** items gain `os`, `lastSeenAt` and `route`. The reply gains `relay {used, limit}`.
- **New verbs:**
  - `cloud.route {hostId, route, from?}` replies with `cloud.machines`, or with error `relay_full` and the holders.
  - `cloud.deleteAccount`.
  - `cloud.devices`.
  - `cloud.revoke {deviceId}`.

## Gaps

| # | Gap | PR | Files |
|---|---|---|---|
| 1 | `users.plan` (`free`/`relay`) sells a plan. Drop it. | #525 | `packages/cloud/src/cores/entities/schema.ts`, `migrations/0000_init.sql` + snapshot, `test/migrate.test.ts`, this plan's Data table |
| 2 | The user code is 8 letters (`ABCD-EFGH`). Make it 6, shown `WDJ-MJH`. | #525 | `workflows/shared/concerns/user-code.concern.ts`, `test/device.test.ts` |
| 3 | Expired and wrong codes look the same. Tell them apart: a recently expired or used code reads as expired. | #525 | `workflows/device-login/find-pending`, `approve`, `routers/device-login/router.ts` |
| 4 | No limit on wrong tries. Count wrong tries on `GET /device?code=` and on `POST /device`, in a window per IP (`CF-Connecting-IP`) and a window per signed-in account. A shared budget per pending code would let one client expire everyone's codes. `/device` needs a sign-in, so the account limit stands in for the code limit. | #525 | new `code_tries` table, `workflows/device-login/*`, `test/device.test.ts` |
| 5 | No "This isn't my device". Add a deny that deletes the pending code. | #525 | `routers/device-login/router.ts`, new `workflows/device-login/deny` |
| 6 | No "Switch account" on `/device`. Add sign-out of the web session. | #525 | `routers/device-login/router.ts`, `routers/shared/session.ts` |
| 7 | No account read and no account delete. | #525 | new `routers/account`, `workflows/account/{get,delete}` |
| 8 | Nobody knows who signed a device out. Store `revoked_by`, and answer `signed_out {by, at}`. | #525 | `schema.ts`, `workflows/devices/revoke-device`, `workflows/tokens/issue-access` |
| 9 | Machines lack OS and last seen. | #525 | `schema.ts`, `routers/machines/router.ts`, `workflows/machines/*` |
| 10 | The web pages are unstyled HTML. Build the dark pages: <ul><li>"Sign in to Zoes" provider pick</li><li>"Is this your device?" with 6 boxes</li><li>"Enter the code shown on the machine" with 6 boxes, 3-dash-3, paste fills all six</li><li>expired and wrong-code errors</li><li>"No device is waiting for this code"</li><li>"Nothing was signed in" on a provider error</li><li>done page</li></ul> The CSP allows only hashed or nonced inline style and script. | #534 | `routers/device-login/pages.ts`, `router.ts`, `routers/auth/router.ts`, tests |
| 11 | No route per machine and no relay slots. Add `route` and `relay_slot` (1 or 2, unique per user), plus set and move with `409 relay_full`. | new, on #534 | `schema.ts`, new migration, `workflows/machines/set-route`, `routers/machines/router.ts`, `shared/errors.ts` (409), tests |
| 12 | pocketd accepts only `ABCD-EFGH` codes. | #530 | `internal/cloud/api.go`, tests |
| 13 | An expired code leaves an `error` in the status. Go back to signed out quietly. `pocketd login` still prints that the code expired and exits non-zero. | #530 | `internal/cloud/login.go`, `cmd/pocketd/cloud.go`, tests |
| 14 | The status has no device name, no account and no signed-out notice. | #530 | `internal/proto/cloud.go`, `internal/cloud/{login,api,store}.go`, `internal/wsserver/cloud.go` |
| 15 | No `route`, `os`, `lastSeenAt` or relay usage on machines. No `cloud.route`, `cloud.deleteAccount`, `cloud.devices` or `cloud.revoke`. The report sends no OS. | #530 | `internal/proto/cloud.go`, `internal/cloud/{api,report}.go`, `internal/wsserver/cloud.go`, `cmd/pocketd/cloud.go` |
| 16 | The wire mirrors and goldens lack the new fields and verbs. | #532 | `packages/protocol/src/cloud.ts`, `packages/ios/.../Wire/Cloud.swift`, `internal/proto/testdata/golden/*/cloud_*.json` |
| 17 | The Zoes Cloud page doesn't match A–D. <ul><li>Signed out: 3 explainer rows, "Sign in", footer.</li><li>Waiting: 6 boxes, copy, countdown, device row, "Open browser again".</li><li>Expired: back to signed out with no card.</li><li>Signed in: handle, provider, since, relay row and meter, "Open Machines", counts, Delete account with its confirm.</li><li>The "signed out by another device" dialog.</li></ul> | #532 | `crates/agents/src/cloud.rs`, `crates/pocket/src/settings/cloud.rs`, `settings.rs`, modals, capture and fixture |
| 18 | The settings page is called "Hosts". Rename it to "Machines" with the design's subtitle and rows. | #532 | `crates/pocket/src/settings.rs`, `settings/ssh_hosts.rs`, `catalog.rs`, `search.rs` |
| 19 | Phone & Remote doesn't list phones signed in to the account, and can't sign one out. | #532 | `settings/phone*.rs`, `crates/agents/src/cloud.rs` |
| 20 | First run has no sign-in (F1 "Your machines and phones, on one account", F2 "Finish in your browser", F3 "You're in"). | #532 | onboarding view in `crates/pocket` |
| 21 | Machines page rows: <ul><li>relay header and meter</li><li>"Here" and "SSH" pills</li><li>route dropdown and menu</li><li>"Last seen", the not-reachable advice and "Change how it's reached"</li><li>"Not reached · choose how to reach it"</li><li>the ⋯ menu on every row (Reconnect, Change how it's reached, Sign in this machine, Copy address, Sign out and remove…). A design comment asks for the menu on every row.</li></ul> | #535 | `settings/ssh_hosts.rs` (cloud rows), `fleet/cloud.rs`, `crates/agents/src/direct*.rs` |
| 22 | No dialog for the third machine: "Both relay slots are in use" with "Move relay here" or "Use your network", and the "were just taken" race variant. | #535 | new `settings/relay_full.rs`, `crates/agents` model |
| 23 | No Add machine sheet (Mac or Linux, the `curl … && pocketd login` line, then "joined" and choosing how it's reached). The SSH machine's inline sign-in with code boxes, which goes back quietly on expiry. | #535 | new `settings/add_machine.rs`, `ssh_hosts.rs` |
| 24 | iOS sign-in screen: provider buttons first (Apple, Google, GitHub), "New here?…", "Pair with a QR code instead", new copy. | #536 | `FeaturePairing/WelcomeView.swift`, `CloudSignIn.swift` |
| 25 | iOS Settings: account row, "Machines on your account" with relay meter and per-machine status, footer. The section goes first, and cloud machines aren't listed twice. | #536 | `FeatureSettings/CloudSection.swift`, `SettingsView.swift`, `Stores/CloudAccount.swift` |
| 26 | iOS machine detail: "Reached by" picker, "Sign out of Zoes Cloud". The relay-full sheets (4 and 4a). | #536 | new `FeatureSettings/CloudMachineView.swift`, `RelayFullSheet.swift`, `Client/CloudClient.swift` |
| 27 | iOS says "Macs" where the design says "machines". | #536 | `CloudSignInSheet.swift`, `CloudSection.swift`, `WelcomeView.swift` |

## Not built here

- **Relay transport.** The Durable Objects relay that carries end-to-end encrypted traffic. Machines on `relay` show their choice, and the desktop and phone still dial them directly.
- **Light theme.** Parked in the design.

## Wire details

The api speaks snake_case JSON with ISO timestamps. pocketd's wire is camelCase with milliseconds.

| api | Shape |
|---|---|
| `GET /machines` | `{machines:[{host_id, device_id, name, public_key, addresses, updated_at, os: string\|null, last_seen_at, route: "network"\|"relay"\|null}], relay:{used, limit}}` |
| `PUT /machines/:hostId` | `{name, public_key, addresses, os?}` |
| `PUT /machines/:hostId/route` | `{route: "network"\|"relay", from?: hostId}` → 200 with the `GET /machines` body, `409 {error:"relay_full", relay:[host_id…]}`, or `404 {error:"not_found"}` |
| `GET /account` | `{login, provider, created_at}` |
| `DELETE /account` | 204 |
| `POST /token` for a signed-out device | `401 {error:"signed_out", by: string\|null, at}` |

| pocketd | Shape |
|---|---|
| `cloud.status` | `{type, id?, signedIn, apiUrl, deviceId, deviceName, pending?, error?, account?:{login, provider, since}, signedOut?:{by, at}}` |
| `cloud.machines` | `{type, id?, machines:[{hostId, name, publicKey, addresses, updatedAt, os?, lastSeenAt?, route}], relay:{used, limit}, refused?: "relay_full"}` |
| `cloud.route {hostId, route, from?}` | Replies with `cloud.machines`. On a 409, `refused` is `"relay_full"` and the list is the fresh one. |
| `cloud.deleteAccount` | Replies with `cloud.status`, now signed out. |
| `cloud.devices` | Replies `{type:"cloud.devices", id?, devices:[{id, kind, name, lastSeenAt, current}]}`. |
| `cloud.revoke {deviceId}` | Replies with `cloud.devices`. |

pocketd sends its OS as `macOS 15.1`, `Ubuntu 24.04` or `Windows 11`, and sends `null` when it can't tell.
