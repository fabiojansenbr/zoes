# Zoes Cloud accounts and devices

Step 3 of `2026-11-25-zoes-cloud.md`. The spike (`2026-11-25-zoes-cloud-spike.md`) settled the relay's cost, so this step can start. It ships as five PRs, each usable on its own. Decision numbers refer to the cloud plan.

## PRs

1. **`api` Worker.** Postgres schema, GitHub sign-in for apps and for `pocketd login`, refresh and access tokens, the public keys, the list of devices and machines, and signing a device out. No client uses it yet.
2. **pocketd login and reports.** `pocketd login` with a code, the machine's key in `pocketd.db` beside the `hostId`, and its addresses sent to the `api` when they change. pocketd also answers ops for the desktop: the account's status, starting and ending a sign-in, and the account's machines.
3. **Desktop sign-in.** Settings signs this Mac in through its own pocketd and shows the code to confirm, then the account's machines. The Mac is one device: pocketd holds the refresh token in `pocketd.db`, and the desktop never sees it. That follows the rule that pocketd owns shared state, and it needs no `zoes://` handler on the desktop.
4. **Direct connections.** pocketd's TLS port checks access tokens against the public keys. The desktop dials a machine's addresses and accepts only its key (decisions 14 and 15).
5. **iOS sign-in, Google and Apple.** The phone signs in as a phone, and the `api` adds Google and Apple. It ships in two halves: the `api`'s providers first (below), then the iOS app that opens their links.

## PR 1: the `api` Worker

The code lives in `packages/cloud`, a TypeScript Worker named `zoes-api`, built on Hono with zod validating every request. It reaches Postgres through Hyperdrive with `pg` and Drizzle (decision 24). Tests run the same migrations on PGlite, so they need no server.

### Data

| Table | Holds |
|---|---|
| `users` | `id`, `created_at`. Nothing is sold, so there is no plan. |
| `identities` | `(provider, subject)` → `user_id`, plus the login and email the provider gave. `subject` is the provider's stable id (GitHub's numeric user id), never a login or an email, which can change hands. |
| `devices` | `id`, `user_id`, `kind` (`desktop` or `phone`), `name`, `refresh_hash`, `created_at`, `last_seen_at`, `revoked_at`, `revoked_by` (the device that signed it out, `null` when it signed itself out) |
| `machines` | `(user_id, host_id)` → `device_id` (the pocketd that reports it), `name`, `public_key`, `addresses`, `os` (optional), `route` (`network`, `relay` or `null` for not chosen yet), `relay_slot` (1 or 2, `null` unless `route` is `relay`), `updated_at` |
| `sign_ins` | One-time codes for the app flow: `code_hash`, `challenge`, `kind`, `name`, `user_id`, `expires_at` |
| `device_codes` | Codes for `pocketd login`: `device_hash`, `user_code`, `kind`, `name`, `user_id` once approved, `expires_at`, `used_at` once pocketd collected its token. Expired and used rows stay an hour, so a page can say a code expired rather than that it never existed. |
| `code_tries` | Wrong tries on a user code: `(key, window_start)` → `count`. The key is a SHA-256 of the IP, or the account's id. A window is 10 minutes. |

Every secret the `api` hands out (refresh tokens, sign-in codes, device codes) is 32 random bytes. The table keeps only its SHA-256.

### Sign-in

- **App.** The app opens `GET /auth/github?kind=…&name=…&challenge=…`. The `api` sends the browser to GitHub with a signed `state` that carries the kind, the name, the challenge and an expiry. On the way back it finds or creates the user, stores a one-time code bound to the PKCE `challenge`, and redirects to `zoes://auth?code=…`. The redirect is fixed. A request can't name another one. The app posts the code and its verifier to `POST /auth/exchange` and gets a refresh token and its device id.
- **`pocketd login`.** pocketd posts `POST /device/code` and prints the link and the short `user_code`, or `verification_uri_complete`, which carries the code through the GitHub sign-in. The user opens `/device` on any device, signs in with GitHub, and sees the code's device name and kind. Only a form POST from that page approves it. A link alone never does. The page also has "This isn't my device" (`POST /device/deny`, which deletes the pending code) and "Switch account" (`POST /device/switch`, which clears the web session and goes back to the same code). Both need the session's csrf token. pocketd polls `POST /device/token` and gets its refresh token once.
- A code works once and for 10 minutes. The exchange deletes it in the same statement that reads it, so two exchanges of one code can't both win.
- A user code is 6 letters, shown `WDJ-MJH`, with 20 letters to choose from. A code that exists but expired or was already used reads as expired (410); one that was never issued, or isn't 6 letters, reads as wrong (404).
- Wrong tries are counted on `GET /device?code=` and on `POST /device`, and on a deny, in two windows of 10 minutes: 10 per IP (`CF-Connecting-IP`, and requests without it share one bucket) and 10 per signed-in account. The 11th gets 429 `too_many_tries` and a page. A right code never counts, and the limit is per client, so one client can't use up what guards another user's pending code. `/device` needs a sign-in, so the account limit stands in for a limit per code.
- A device name can't hold control or bidi characters, so the approval page shows the name pocketd sent.
- A wrong PKCE verifier leaves the code usable, so a guess can't burn the real app's sign-in.
- `kind` is fixed when the device is created (decision 7). The desktop app and pocketd sign in as `desktop`, the iOS app as `phone`.

### Tokens

- `POST /token` takes a refresh token and an audience: `api`, or a `hostId` the account owns. It returns an access token that lives 15 minutes (decision 10).
- An access token is a JWT signed with Ed25519 by `hono/jwt`. Its claims are `sub` (user), `dev` (device), `kind`, `aud`, `iat` and `exp`. `GET /.well-known/jwks.json` publishes the public keys. The private keys come from the `SIGNING_KEYS` secret. The first key signs, and all of them are published, so a key can rotate.
- A revoked device's refresh token stops working at once. Its `POST /token` answers `401 {error:"signed_out", by, at}`: `by` is the name of the device that signed it out (`null` when it signed itself out) and `at` is when. A token nobody issued gets `invalid_grant`. Its access tokens expire within 15 minutes, which decision 15 accepts.

### Devices and machines

- `GET /devices` and `DELETE /devices/:id` (decision 9). Any device of the account can sign out any other. Every query on a device or a machine names the caller's `user_id`, so another account's id reads as not found.
- `GET /machines` lists the account's machines with their addresses and keys (decision 13).
- `PUT /machines/:hostId` comes from a machine's own pocketd, a `desktop` device. The first report binds the machine to that device. A later report from any other device gets 403, so only the machine's own pocketd sets its key (decision 13). Repeating a report changes nothing. Signing a device out deletes the machines it reported in the same statement, so the machine's next `pocketd login` binds it again. A phone can't report a machine. A report may carry an `os` of at most 64 printable characters. `GET /machines` lists it, with the `last_seen_at` of the device that reports the machine.
- **Relay slots.** An account has two relay slots, and a machine holds one while its `route` is `relay`. Every machine starts at `route: null`, which clients show as "Choose how to reach it". `PUT /machines/:hostId/route {route, from?}` comes from any device of the account, phones too:
  - `network` frees the machine's slot.
  - `relay` takes a free slot, or keeps the one the machine holds.
  - `relay` with `from` moves `from`'s slot to the machine in one transaction, and `from` becomes `null`.
  - With no free slot, or when `from` holds none, the answer is `409 {error:"relay_full", relay:[host_id…]}` with the holders in slot order. Another account's `from` holds nothing, so it is the same refusal. A machine the account doesn't have is 404.
  - Success answers with the `GET /machines` body, which gains `route` per machine and `relay: {used, limit: 2}`.
  - A unique index on `(user_id, relay_slot)` and a check that `route` is `relay` exactly when a slot is set let the database decide a race. The request that loses reads the slots again and retries, so six machines asking at once for two slots give two winners.
  - A machine's own report never changes its route. Signing out a device deletes its machines, and deleting the account cascades, so both free their slots.
  - The relay itself, the Durable Objects transport that carries end-to-end encrypted traffic, is not built. A machine on `relay` is still dialled directly.
- `GET /account` returns `{login, provider, created_at}` and `DELETE /account` deletes the user with everything it owns. Both need an `api` token.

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

## PR 4: direct connections

pocketd serves cloud devices on a TLS port of its own, and the desktop dials a machine's addresses and accepts only its key (decisions 14 and 15). It ships in two halves: pocketd's port first, then the desktop's dialer.

### pocketd

- **Its account.** The `cloud` row gains `user_id`. pocketd reads it from the `sub` of the access token the `api` gives it, so it needs no new endpoint. A machine that signed in before this PR learns it at its next report.
- **The port.** A second listener, TLS 1.3 only, on the same tailnet and LAN addresses the reporter sends, on a port of its own that pocketd reports beside the addresses. The certificate is self-signed from the machine key in `pocketd.db`, so its public key is the one the `api` lists. The plain port stays for phones paired by QR code.
- **The token.** A device opens the WebSocket with `Authorization: Bearer <access token>`. pocketd checks it:
  - EdDSA only, signed by a `kid` from the `api`'s JWKS. The JWKS is cached and refetched when a `kid` is unknown, at most once a minute.
  - `iss` is the stored api URL, `aud` is this machine's `hostId`, and `sub` is this machine's account. Another account can bind the same `hostId` on the `api`, so `aud` alone isn't enough.
  - `exp` is in the future.
- **The kind.** A `desktop` token gets the owner's verbs. A `phone` token gets a paired phone's scopes under `phone.maxAccess`. pocketd takes the kind from the token, never from the client.
- **Expiry.** pocketd closes the connection when the token expires, unless the device sends a fresh one first with `cloud.token {token}`, which passes the same checks.
- **Signed out.** While pocketd isn't signed in, or before it knows its account, the TLS port refuses every connection.

### Desktop

- The local pocketd mints access tokens for the desktop: the op `cloud.token {hostId}` returns a 15-minute token for a machine of the account. The desktop still never sees a refresh token.
- The desktop lists the account's machines with `cloud.machines` and dials each one's addresses on its TLS port. It accepts only a certificate whose public key matches the machine's. On a mismatch it fetches the list once more, then skips that address. It never falls back to plain text.
- A machine reached this way is one host, known by its `hostId`, however it was reached (decision 16).

### Done when

- A desktop token for this machine and account connects and gets the owner's verbs. A phone token gets only a phone's scopes.
- These tokens are refused: a token for another `hostId`, a token for the same `hostId` from another account, an expired token, an `alg` other than EdDSA, an unknown `kid`, a token from another `iss`, and any token while pocketd is signed out.
- A connection closes at its token's expiry and stays open after a `cloud.token` with a fresh one.
- The desktop refuses a TLS certificate whose key isn't the machine's, and never dials the plain port for a cloud machine.
- End to end against the `api` under `wrangler dev`: two scratch pocketds sign in to one account, and one's desktop ops reach the other over TLS.

## PR 5, `api` half: Google and Apple

The Worker signs in with GitHub today. This half adds Google and Apple, for the app flow and for `/device`. The iOS app, which opens the links, is the other half and comes later.

### Data

No new table. `identities` is already keyed by `(provider, subject)`, and `provider` is now `github`, `google` or `apple`. `subject` is the provider's stable id: GitHub's numeric id, or the `sub` of a Google or Apple ID token.

- The same person signing in with two providers gets two users. Linking by email would hand an account to whoever holds that address later, and Apple's relay addresses and a reassigned Google Workspace address both change hands. A user who wants one account signs in with one provider (decision 11).
- `email` is stored only when the provider says it verified it (`email_verified`). It is never a key.
- `login`, the name the `/device` page shows, is GitHub's login, Google's email (or its name), or Apple's name. Apple sends the name once, in the `user` field of the first sign-in, so a later sign-in without one keeps the name already stored. The field comes through the browser, so it only names the account, and its email is ignored.

### Sign-in

- **One flow, three providers.** A provider is an `authorizeUrl` and an `identify(code)` that returns the subject or null. The app flow is `GET /auth/<provider>?kind&name&challenge`, the provider, `/auth/<provider>/callback`, then `zoes://auth?code=…`. The routes for GitHub are unchanged. The sealed `state` names its provider, and a state made for one provider is refused at another's callback.
- **Google.** Authorization code flow with OpenID Connect, scopes `openid email profile`. The ID token must be RS256, signed by a key in Google's key set (fetched at each callback), with `iss` `https://accounts.google.com` or `accounts.google.com`, `aud` this client, an `exp` in the future, and this sign-in's `nonce`.
- **Apple.** Sign in with Apple on the web with `response_mode=form_post`: Apple sends the browser back with a POST of `code`, `state` and, the first time, `user`. The `client_secret` is an ES256 JWT that lives 5 minutes, made for each exchange from the team id, key id, Services ID and the `.p8` key. The ID token must be RS256 from Apple's key set, with `iss` `https://appleid.apple.com`, `aud` the Services ID, an `exp` in the future, and the `nonce`. The answer to the POST is a 303, so the browser follows it with a GET.
- **The nonce cookie.** `/device` ties a callback to the browser that started it with a random nonce in a cookie, equal to the one in the signed state. Apple's callback is a cross-site POST, which a browser sends only with `SameSite=None` cookies, so Apple's nonce cookie is `SameSite=None; Secure; HttpOnly`, scoped to Apple's callback path. It holds nothing but the random nonce, and a forged cross-site POST can't sign a browser in without that nonce. The cookies of GitHub and Google, and the session cookie, stay `Lax`. Approving a device still needs the form's CSRF token, which is bound to the session.
- **The pages.** `/device` and the sign-in failure page are dark pages from the approved design (`docs/plans/2026-12-03-zoes-cloud-design-gaps.md`, gap 10): the provider pick, "Is this your device?", "Enter the code shown on the machine" with its wrong and expired variants, "No device is waiting for this code", "Nothing was signed in", and the done page. The code is six boxes (3, a dash, 3) when a script runs: typing advances, Backspace goes back, and pasting `WDJMJH` or `WDJ-MJH` fills all six. Without a script the page shows one input that submits `code`. The CSP is `default-src 'none'` with a nonce per response for the one style and script block, plus `form-action 'self'` and `frame-ancestors 'none'`. A callback with `error`, or one the provider refuses, on a web flow shows "Nothing was signed in" with a way back to the same code; an app flow keeps its refusal. Before sign-in the pick page names the waiting device only if the IP still has wrong tries left, since a code's device name is otherwise a way to test codes. "Switch account" asks Google and GitHub to offer a choice of account (`prompt=select_account`); Apple has no such prompt.
- **`/device` and providers.** With one provider enabled, `/device` goes straight to it, as it does today. With more, it lists them, and `?provider=` picks one while keeping `code`.
- **Off without secrets.** A provider missing any of its secrets is off, and its routes answer 404, so the Worker still deploys with GitHub alone. That now holds for GitHub too.
- `GOOGLE_BASE` and `APPLE_BASE` point the Worker at a stub for tests and the proof. They are never set in production.

### Done when

- An app signs in with Google, and one with Apple (stubs in tests and in the proof), and each gets a refresh token and an access token that `jose` verifies. The same subject is the same account, another subject another account, and the same email under two providers two accounts.
- `/device` signs a browser in with each and approves a device through the form only. For Apple the nonce cookie reaches the cross-site POST, and a POST without it is refused.
- These ID tokens are refused: a wrong `iss`, a wrong `aud`, an expired one, a bad signature, an unknown `kid`, a wrong or missing `nonce`, an `HS256` one. So are a state from another provider, a state past its expiry or changed, and a replayed code.
- Apple's first-sign-in `user` field names the account, and later sign-ins keep the name.
- A Worker without a provider's secrets answers 404 on all of its routes.
- GitHub's tests pass unchanged, and the proof runs the GitHub, Google and Apple sign-ins under `wrangler dev` against Postgres in Docker.

### Needs the user before it serves anyone

- **Google Cloud.** A project with the OAuth consent screen set up, and an OAuth client of type Web application whose authorized redirect URI is `https://<api host>/auth/google/callback`.
- **Apple Developer.** An App ID with Sign in with Apple, a Services ID that is the web client (its identifier is `APPLE_CLIENT_ID`) with the api's domain and the return URL `https://<api host>/auth/apple/callback`, and a key with Sign in with Apple, whose `.p8` file Apple lets the user download once. The team id and the key id come from the same account.
- **Secrets**, set on the Worker like GitHub's: `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `APPLE_CLIENT_ID`, `APPLE_TEAM_ID`, `APPLE_KEY_ID` and `APPLE_PRIVATE_KEY` (the whole `.p8`, newlines as they are or as `\n`). Apple turns on only when all four of its secrets are set.
- If Apple asks to verify the api's domain with a file at `/.well-known/apple-developer-domain-association.txt`, the `api` doesn't serve one yet.

## PR 5, iOS half: the phone signs in

The iPhone app signs in to the `api` as a `phone` with GitHub, Google or Apple, lists the account's machines, and dials each one's TLS port the way the desktop does (decisions 4, 7, 8, 14 and 15). Pairing by QR code stays as it is (decision 2).

### Data

- The refresh token and the phone's `device_id` sit in one Keychain item, this device only, never synced. Nothing else of the account is kept: the machines come from `GET /machines` at each launch, and access tokens live in memory.
- A machine is known by its `hostId` (decision 16). `hello.ok` gains an optional `hostId`, so a Mac paired by QR code says which machine it is, and the phone keeps it beside that Mac's credentials. A cloud machine whose `hostId` a paired Mac already has isn't shown twice: the paired one stays.
- Cloud machines never go into the paired Macs' Keychain items.

### Flow

- **Sign in.** Settings, and the welcome screen before any Mac, offer GitHub, Google and Apple. The app makes a PKCE verifier, opens `GET /auth/<provider>?kind=phone&name=<device name>&challenge=<S256>` in `ASWebAuthenticationSession` with the callback scheme `zoes`, takes the code from `zoes://auth?code=…`, and posts it with the verifier to `POST /auth/exchange`.
- **Tokens.** `POST /token` gives an access token for `api` or for a `hostId`. The app reuses one until a minute before its `exp`. A 401 from `/token`, or a 401 `invalid_token` from the `api` after a fresh token, means this phone was signed out: the app deletes the Keychain item and shows Signed out. A 403 for a `hostId` means the machine is gone.
- **Machines.** Each machine becomes a Mac in the app. The phone dials its addresses in the order the `api` lists them, over TLS 1.3 only, and accepts only a leaf certificate whose SPKI equals the machine's `publicKey`. On a mismatch it fetches the list once more, then skips that address. It never speaks plain text to a cloud address. Every dial carries a freshly minted token in `Authorization: Bearer` on the WebSocket upgrade, and a minute before the token's `exp` the phone sends `cloud.token {token}` on the open socket.
- **Sign out.** Settings shows the account with Sign out, which sends `DELETE /devices/<this phone>` and then deletes the Keychain item, whether or not the `api` answered.

### Done when

- `swift test` covers PKCE, the sign-in URL and callback, the refresh schedule, the SPKI pin, the address order and the dedupe by `hostId`.
- End to end against the `api` under `wrangler dev` and a scratch pocketd signed in to the same account: ZoesKit signs in as a phone through the stub provider, lists the machine, mints a token for it, and gets `hello.ok` with a phone's scopes over the pinned TLS port. A wrong pin is refused.
- The app builds for the simulator, and the sign-in and machine list have gallery scenes.

### Needs the user before it serves anyone

- The App ID needs Sign in with Apple only if the app ever uses the native Apple button; the web flow in `ASWebAuthenticationSession` doesn't. The `zoes` URL scheme is already in `Info.plist`.
- The `api` deployed at `https://api.zoes.app`, with the Google and Apple setup from the `api` half.
- App Store review: the app offers Sign in with Apple beside GitHub and Google (decision 4), and its privacy answers gain the account's identifier and the provider's email.
