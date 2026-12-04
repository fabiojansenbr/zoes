# Zoes Cloud

## Why

A user who wants to reach a second machine sets it up by hand today. The phone pairs with each Mac by QR code and needs Tailscale. The desktop adds each host by SSH. Nothing ties the machines together, so each new device repeats the work on every machine.

Zoes Cloud gives a user one account. Every machine and every app signed in to the account finds the others, and a paying user reaches them from any network.

Paradev solves the same problem, and its design is the starting point. Its cloud holds the account, the list of hosts and a relay, and decides who reaches which host. Each host keeps its own projects and workspaces in a local database (`packages/host-service` in `paradevai/paradev`). Zoes already has that shape: `docs/plans/2026-11-24-pocketd-owns-shared-state.md` makes pocketd the owner of shared state on each machine. Zoes follows Paradev's trust model and runs its relay the way Paradev does, on Cloudflare Durable Objects (`apps/relay` in `paradevai/paradev`).

## Decisions

### What the cloud is

1. The cloud holds the account, the list of the account's devices and machines, and a relay. It decides which device may reach which machine. pocketd stays the owner of projects, settings, Terminals and sessions on its machine. The cloud never stores them.
2. The cloud is optional. Without an account, Zoes works as it does today: pairing by QR code, hosts over SSH, the phone over the tailnet. Those paths stay.
3. Teams, cloud machines, settings that follow the user, and email sign-in are out of scope. Because the cloud decides access, teams later need only a row that ties a user to a machine.

### Accounts

4. A user signs in with GitHub, Google or Apple. There are no passwords. The App Store requires Sign in with Apple beside the other two.
5. The desktop opens the browser to sign in and returns through a `zoes://` link. On a machine with no screen, `pocketd login` prints a link and a short code, and the user opens the link on any device.

### Devices

A **device** is one app or one pocketd signed in to the account.

6. Signing in adds a device. There is no approval and no code.
7. The cloud fixes a device's kind at sign-in: the desktop app and pocketd sign in as a desktop, the iOS app as a phone. The kind can't change afterwards.
8. A device's kind sets what it can do. A desktop is the owner on a machine: it can run `exec` and `fs.*`. A phone has the scopes of a paired phone, under `phone.maxAccess`. pocketd enforces the kind the cloud states, never one the client claims. The kind limits a lost phone. It doesn't stop someone who holds the user's account, who can sign in as a desktop.
9. Any device can sign out another. On the phone, signing out a device needs Face ID or the passcode. The cloud revokes the device's session at once, and the relay closes its open streams.
10. A device holds a refresh token and gets access tokens that live 15 minutes, each for one `hostId`. The `api` signs them and publishes its public keys. A device sends an access token only to the `api`, the relay, or a pocketd whose key it has checked.
11. A user who loses every device signs in again with GitHub, Google or Apple. There is no recovery code and no reset.

### Connections

12. A device speaks the protocol pocketd speaks today, unchanged, over a direct path or through the relay.
13. A machine reports its addresses to the cloud: its tailnet address and its LAN addresses. Its pocketd also reports its public key. pocketd makes the key when it first signs in and keeps it in `pocketd.db` beside the `hostId`, so the two survive or go together. Only the machine's own pocketd may set its key. The cloud gives addresses and keys only to devices of the same account.
14. A device tries the direct addresses first and uses the relay when none answers. It returns to a direct address when one answers again. On every address from the cloud, the tailnet included, the device speaks TLS and accepts only the machine's key. On a mismatch it fetches the list once more, then skips the address. It never falls back to plain text and never asks the user. An SSH host the user added by hand counts as a direct path, and SSH checks that host.
15. pocketd serves cloud devices on a port of its own, TLS only, on its tailnet and LAN addresses. The plain port stays for phones paired by QR code. On the TLS port, pocketd checks the device's access token against the `api`'s public keys, checks that the token names its account and its `hostId`, and takes the device's kind from the token. pocketd closes a connection when its token expires unless the device sends a fresh one, so a signed-out device loses the direct path within 15 minutes.
16. A machine is known by the `hostId` in its own state, so it appears once however it is reached.
17. The relay is one Durable Object for each `hostId`. pocketd keeps one outbound WebSocket to it, so the machine needs no open port. Only the host's own connect creates the object, so the object lives near the host. A host that moves to another continent gets a new object.
18. The relay checks a device's token and its access to the host when a stream opens, then joins the device's stream to the host's. It stamps the device's id and kind on the stream and never passes the token on. pocketd trusts the stamp because it arrives over the host's own authenticated connection.

### Free and paid

19. A signed-in user who doesn't pay gets the account, the devices and direct connections. The user's data doesn't pass through the cloud.
20. A paying user also gets the relay. The price is one flat amount per account each month, with no limit on machines or devices.
21. The relay is paid from the first release. There is no free beta for it.
22. The user pays on the web through Polar, which sells as the merchant of record and pays out to Vietnam. The desktop and the website have an upgrade button. The iOS app has none and reads the account's plan.
23. The account has a `plan` column. The relay reads it when a stream opens. The relay records the bytes each account sends and doesn't limit them in the first release.

### Infrastructure

24. The cloud is TypeScript on Cloudflare Workers: an `api` Worker, and a `relay` Worker with Durable Objects. The two deploy apart, because a deploy of the relay drops every open WebSocket. The database is Postgres on Neon, reached through Hyperdrive with `pg`, as Cloudflare and Neon both recommend.
25. The code lives in this repository beside `packages/web`, which already deploys to Workers with wrangler.
26. GitHub Actions deploys on a push to `main` with `wrangler deploy`, as Paradev's `deploy-production.yml` does. A path filter for each Worker keeps a change to the `api` from redeploying the relay. The Cloudflare token and the Neon connection string live in a GitHub Environment, and the deploy job runs only in this repository, never in a fork. The repository holds no secret. Schema changes are SQL migrations in the repository, and the deploy job applies them to Neon before `wrangler deploy`.
27. The account is on Workers Paid, 5 USD each month. Neon starts on its Free plan, whose compute sleeps after 5 minutes idle. Step 3 measures how many hours token refreshes keep it awake, and whether the account needs a paid plan.
28. pocketd and the apps send pings and reconnect with backoff.

## What the user trusts

The cloud decides who reaches a machine, and the relay sees what passes through it once TLS ends at Cloudflare. Whoever controls the Cloudflare account, the Neon project (it holds the devices and the machines' keys), the `api`'s signing key or the GitHub deploy secrets can reach `exec` and `fs.*` on every machine signed in to the cloud. So can whoever takes over a user's GitHub, Google or Apple account. Paradev accepts the same. A user who won't accept it stays off the cloud (decision 2).

Whoever copies a machine's `pocketd.db` can pose as that machine. pocketd's TLS port answers anyone on every network the machine joins, until the `hello` times out.

## What the relay costs

Measured on 2026-11-25 with `nettop`, on the `ssh -L` link between one desktop and one host with 3 projects, while nobody used the host:

| Measure | Host to desktop | Desktop to host |
|---|---|---|
| 36 minutes from connect | 37.4 MB | 10.4 MB |
| 30 seconds | 498 KB | 137 KB |
| 30 seconds | 484 KB | 146 KB |

The link carries about 21 KB each second, or 76 MB each hour.

Cloudflare charges nothing for egress. It bills a Durable Object for the time it is awake, at 128 MB each, and counts every 20 incoming WebSocket messages as one request. Outgoing messages and WebSocket protocol pings are free. From the Durable Objects pricing page, read on 2026-11-30:

| Item | Included each month | Then |
|---|---|---|
| Duration | 400,000 GB-s | 12.50 USD per million GB-s |
| Requests | 1 million | 0.15 USD per million |

An object sleeps only when no message arrives for a short while, and the docs don't say how short. If the idle link keeps a host's object awake all day, the object costs at most 0.125 GB × 2,592,000 s, or 324,000 GB-s, about 4.05 USD each month for each host. Railway would have charged 2.72 USD for the same link. The included 400,000 GB-s covers the first such host. A host with no device on the relay costs almost nothing if it answers pings through `setWebSocketAutoResponse`, which bills no duration. Step 2 measures what an object really costs.

Cutting the idle traffic (`docs/plans/2026-11-25-host-link-traffic.md`) is what makes the relay cheap. Not yet measured: messages each second on the link, the phone's traffic, and how many hours a day a paying user spends on the relay.

## Steps

Each step ships on its own.

1. **SQLite for pocketd.** `docs/plans/2026-11-25-pocketd-sqlite.md`.
2. **Spike.** Build the relay as one Durable Object for each host, run a desktop's link through it for a day, and measure the time it is awake, its messages and its cost. `docs/plans/2026-11-25-zoes-cloud-spike.md`.
3. **Accounts and devices.** The `api` Worker, Neon and Hyperdrive, sign-in on the desktop, pocketd and iOS, tokens, the list of machines, signing a device out, and direct connections.
4. **Relay and payment.** The `relay` Worker, the choice between a direct address and the relay, Polar, and the `plan` column.

Steps 3 and 4 each get a plan once step 2 has its numbers.

## Before step 4

- Cut the link's idle traffic.
- Open a Polar account and finish the payout setup for Vietnam. Polar needs a bank account in Vietnam that receives VND.
- Set the price above the measured cost of one account on the relay plus Polar's fee.
