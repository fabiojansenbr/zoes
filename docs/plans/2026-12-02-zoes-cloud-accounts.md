# Zoes Cloud accounts and devices

Step 3 of `2026-11-25-zoes-cloud.md`. The spike (`2026-11-25-zoes-cloud-spike.md`) settled the relay's cost, so this step can start. It ships as five PRs, each usable on its own. Decision numbers refer to the cloud plan.

## PRs

1. **`api` Worker.** Postgres schema, GitHub sign-in for apps and for `pocketd login`, refresh and access tokens, the public keys, the list of devices and machines, and signing a device out. No client uses it yet.
2. **pocketd login and reports.** `pocketd login` with a code, the machine's key in `pocketd.db` beside the `hostId`, and its addresses sent to the `api` when they change. pocketd also answers ops for the desktop: the account's status, starting and ending a sign-in, and the account's machines.
3. **Desktop sign-in.** Settings signs this Mac in through its own pocketd and shows the code to confirm, then the account's machines. The Mac is one device: pocketd holds the refresh token in `pocketd.db`, and the desktop never sees it. That follows the rule that pocketd owns shared state, and it needs no `zoes://` handler on the desktop.
4. **Direct connections.** pocketd's TLS port checks access tokens against the public keys. The desktop dials a machine's addresses and accepts only its key (decisions 14 and 15).
5. **iOS sign-in, Google and Apple.** The phone signs in as a phone, and the `api` adds Google and Apple.

## PR 1: the `api` Worker

The code lives in `packages/cloud`, a TypeScript Worker named `zoes-api`, built on Hono with zod validating every request. It reaches Postgres through Hyperdrive with `pg` and Drizzle (decision 24). Tests run the same migrations on PGlite, so they need no server.

### Data

| Table | Holds |
|---|---|
| `users` | `id`, `plan` (`free` or `relay`, decision 23), `created_at` |
| `identities` | `(provider, subject)` → `user_id`, plus the login and email the provider gave. `subject` is the provider's stable id (GitHub's numeric user id), never a login or an email, which can change hands. |
| `devices` | `id`, `user_id`, `kind` (`desktop` or `phone`), `name`, `refresh_hash`, `created_at`, `last_seen_at`, `revoked_at` |
| `machines` | `(user_id, host_id)` → `device_id` (the pocketd that reports it), `name`, `public_key`, `addresses`, `updated_at` |
| `sign_ins` | One-time codes for the app flow: `code_hash`, `challenge`, `kind`, `name`, `user_id`, `expires_at` |
| `device_codes` | Codes for `pocketd login`: `device_hash`, `user_code`, `kind`, `name`, `user_id` once approved, `expires_at` |

Every secret the `api` hands out (refresh tokens, sign-in codes, device codes) is 32 random bytes. The table keeps only its SHA-256.

### Sign-in

- **App.** The app opens `GET /auth/github?kind=…&name=…&challenge=…`. The `api` sends the browser to GitHub with a signed `state` that carries the kind, the name, the challenge and an expiry. On the way back it finds or creates the user, stores a one-time code bound to the PKCE `challenge`, and redirects to `zoes://auth?code=…`. The redirect is fixed. A request can't name another one. The app posts the code and its verifier to `POST /auth/exchange` and gets a refresh token and its device id.
- **`pocketd login`.** pocketd posts `POST /device/code` and prints the link and the short `user_code`, or `verification_uri_complete`, which carries the code through the GitHub sign-in. The user opens `/device` on any device, signs in with GitHub, and sees the code's device name and kind. Only a form POST from that page approves it. A link alone never does. pocketd polls `POST /device/token` and gets its refresh token once.
- A code works once and for 10 minutes. The exchange deletes it in the same statement that reads it, so two exchanges of one code can't both win.
- A device name can't hold control or bidi characters, so the approval page shows the name pocketd sent.
- A wrong PKCE verifier leaves the code usable, so a guess can't burn the real app's sign-in.
- `kind` is fixed when the device is created (decision 7). The desktop app and pocketd sign in as `desktop`, the iOS app as `phone`.

### Tokens

- `POST /token` takes a refresh token and an audience: `api`, or a `hostId` the account owns. It returns an access token that lives 15 minutes (decision 10).
- An access token is a JWT signed with Ed25519 by `hono/jwt`. Its claims are `sub` (user), `dev` (device), `kind`, `aud`, `iat` and `exp`. `GET /.well-known/jwks.json` publishes the public keys. The private keys come from the `SIGNING_KEYS` secret. The first key signs, and all of them are published, so a key can rotate.
- A revoked device's refresh token stops working at once. Its access tokens expire within 15 minutes, which decision 15 accepts.

### Devices and machines

- `GET /devices` and `DELETE /devices/:id` (decision 9). Any device of the account can sign out any other. Every query on a device or a machine names the caller's `user_id`, so another account's id reads as not found.
- `GET /machines` lists the account's machines with their addresses and keys (decision 13).
- `PUT /machines/:hostId` comes from a machine's own pocketd, a `desktop` device. The first report binds the machine to that device. A later report from any other device gets 403, so only the machine's own pocketd sets its key (decision 13). Repeating a report changes nothing. Signing a device out deletes the machines it reported in the same statement, so the machine's next `pocketd login` binds it again. A phone can't report a machine.

### Deploy

- SQL migrations live in `migrations/`, are numbered, and are applied in order by `scripts/migrate.ts`. That script records each migration it applies, so it is safe to run again.
- `.github/workflows/deploy-cloud.yml` applies the migrations and runs `wrangler deploy` on a push to `main` that touches `packages/cloud` (decision 26). It runs only in this repository, and only once the repository variable `CLOUD_DEPLOY` is `on`. The secrets live in the GitHub Environment `cloud`.
- CI runs the `api`'s typecheck and tests on pull requests that touch it.

### Done when

- An app signs in with GitHub (a stub of GitHub in tests and in the proof) and gets a refresh token, then an access token for `api` and one for a machine it owns.
- `pocketd login`'s code flow gives one refresh token, once.
- A token for a machine the account doesn't own is refused. A second device reporting someone else's machine gets 403.
- Signing a device out stops its refresh token at once.
- The public keys verify every access token the `api` signed.
- A reused code, an expired code, a wrong PKCE verifier, a refresh from a signed-out device, and a `DELETE` of another account's device are each refused, and the other account's device keeps working.
- Access tokens verify with `jose`, a library independent of the code that signs them, because pocketd and iOS will verify them too.
- Tests and the typecheck pass, and a proof runs the Worker under `wrangler dev` against Postgres in Docker, with sequential and concurrent requests.

### Needs the user before it serves anyone

- A Neon project and its connection string, and a Hyperdrive config that points at it with query caching off, since the api's reads decide who is signed in.
- A GitHub OAuth app whose callback is the `api`'s `/auth/github/callback`.
- The secrets `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `SIGNING_KEYS` and `STATE_KEY`, the GitHub Environment `cloud`, and the variable `CLOUD_DEPLOY=on`.
- A route for the `api`, for example `api.zoes.app`.
