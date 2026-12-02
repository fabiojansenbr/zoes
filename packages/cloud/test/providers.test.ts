import { describe, expect, it } from "vitest";
import { providersFromEnv } from "../src/infra/providers/providers.ts";
import { pkceChallenge } from "../src/shared/secrets.ts";
import type { IdTokenOptions } from "./stub-idp.ts";
import { applePrivateKeyPem } from "./stub-idp.ts";
import { type World, world } from "./harness.ts";

type P = "google" | "apple";

const CHALLENGE = "a".repeat(43);

async function start(w: World, p: string, query = `kind=desktop&name=Mac&challenge=${CHALLENGE}`) {
	const res = await w.call("GET", `/auth/${p}?${query}`);
	const to = new URL(res.headers.get("Location") ?? "https://none.test/");
	return { res, to, state: to.searchParams.get("state")!, nonce: to.searchParams.get("nonce")! };
}

function callback(w: World, p: P, fields: { code: string; state: string; user?: string }, cookie?: string) {
	if (p === "apple") return w.call("POST", "/auth/apple/callback", { form: fields as Record<string, string>, cookie });
	return w.call("GET", `/auth/google/callback?${new URLSearchParams(fields as Record<string, string>)}`, { cookie });
}

async function appSignIn(w: World, p: P, sub: string, o?: IdTokenOptions & { user?: string }) {
	const s = await start(w, p);
	const code = await w.idp[p].grant(sub, s.nonce, o);
	return { ...s, res: await callback(w, p, { code, state: s.state, user: o?.user }) };
}

const rows = async (w: World, sql: string) => (await w.pg.query<Record<string, unknown>>(sql)).rows;

describe.each<P>(["google", "apple"])("%s sign-in", (p) => {
	const label = p === "google" ? "Google" : "Apple";

	it("sends the browser to the provider with the api's own callback, a signed state and a nonce", async () => {
		const w = await world({ providers: [p] });
		const { res, to, state, nonce } = await start(w, p);
		expect(res.status).toBe(302);
		expect(to.searchParams.get("client_id")).toBe(w.idp[p].clientId);
		expect(to.searchParams.get("redirect_uri")).toBe(`https://api.test/auth/${p}/callback`);
		expect(to.searchParams.get("response_type")).toBe("code");
		expect(state).toMatch(/\./);
		expect(nonce).toMatch(/^[A-Za-z0-9_-]{43}$/);
	});

	it("returns to zoes://auth with a one-time code and exchanges it for a device", async () => {
		const w = await world({ providers: [p] });
		const verifier = "v".repeat(43);
		const s = await start(w, p, `kind=phone&name=iPhone&challenge=${await pkceChallenge(verifier)}`);
		const back = await callback(w, p, { code: await w.idp[p].grant("sub-1", s.nonce, { claims: { email: "ada@example.com", email_verified: true } }), state: s.state });
		expect(back.status).toBe(p === "apple" ? 303 : 302);
		const location = back.headers.get("Location")!;
		expect(location).toMatch(/^zoes:\/\/auth\?code=[A-Za-z0-9_-]{43}$/);
		const code = new URL(location).searchParams.get("code")!;
		const res = await w.call("POST", "/auth/exchange", { body: { code, code_verifier: verifier } });
		expect(res.status).toBe(200);
		const { device_id } = (await res.json()) as { device_id: string };
		expect(await rows(w, `SELECT kind, name FROM devices WHERE id = '${device_id}'`)).toEqual([{ kind: "phone", name: "iPhone" }]);
		expect(await rows(w, "SELECT provider, subject, email FROM identities")).toEqual([{ provider: p, subject: "sub-1", email: "ada@example.com" }]);
	});

	it("finds the same account by the provider's subject, and gives another subject another account", async () => {
		const w = await world({ providers: [p] });
		await appSignIn(w, p, "sub-1", { claims: { email: "old@example.com", email_verified: true } });
		await appSignIn(w, p, "sub-1", { claims: { email: "new@example.com", email_verified: true } });
		expect(await rows(w, "SELECT email FROM identities")).toEqual([{ email: "new@example.com" }]);
		expect(await rows(w, "SELECT id FROM users")).toHaveLength(1);
		await appSignIn(w, p, "sub-2");
		expect(await rows(w, "SELECT id FROM users")).toHaveLength(2);
	});

	it("reads an email only when the provider says it verified it", async () => {
		const w = await world({ providers: [p] });
		await appSignIn(w, p, "unverified", { claims: { email: "a@example.com", email_verified: p === "apple" ? "false" : false } });
		await appSignIn(w, p, "verified", { claims: { email: "b@example.com", email_verified: p === "apple" ? "true" : true } });
		await appSignIn(w, p, "silent", { claims: { email: "c@example.com" } });
		expect(await rows(w, "SELECT subject, email FROM identities ORDER BY subject")).toEqual([
			{ subject: "silent", email: null },
			{ subject: "unverified", email: null },
			{ subject: "verified", email: "b@example.com" },
		]);
	});

	it.each<[string, IdTokenOptions]>([
		["an issuer that isn't the provider's", { claims: { iss: "https://evil.test" } }],
		["no issuer", { claims: { iss: undefined } }],
		["another client's audience", { claims: { aud: "someone-elses-client" } }],
		["an audience list without this client", { claims: { aud: ["x", "y"] } }],
		["an expired token", { claims: { exp: 1_780_000_000 } }],
		["no expiry", { claims: { exp: undefined } }],
		["a signature from another key", { forged: true }],
		["a key id the provider doesn't publish", { kid: "unknown-kid" }],
		["HS256 signed with a secret", { alg: "HS256" }],
		["no subject", { claims: { sub: undefined } }],
		["another sign-in's nonce", { claims: { nonce: "n".repeat(43) } }],
		["no nonce", { claims: { nonce: undefined } }],
	])("refuses %s", async (_, o) => {
		const w = await world({ providers: [p] });
		const { res } = await appSignIn(w, p, "sub-1", o);
		expect(res.status).toBe(400);
		expect(await res.json()).toEqual({ error: `${p}_refused` });
		expect(await rows(w, "SELECT 1 FROM users")).toHaveLength(0);
		expect(await rows(w, "SELECT 1 FROM sign_ins")).toHaveLength(0);
	});

	it("refuses a token the api's clock has moved past", async () => {
		const w = await world({ providers: [p] });
		const s = await start(w, p);
		const code = await w.idp[p].grant("sub-1", s.nonce);
		w.advance(3601);
		expect((await callback(w, p, { code, state: s.state })).status).toBe(400);
	});

	it("refuses a state made for another provider, in both directions", async () => {
		const w = await world({ providers: [p] });
		w.github.add("ada", 1);
		const github = await start(w, "github");
		const mine = await start(w, p);
		const code = await w.idp[p].grant("sub-1", mine.nonce);
		const wrong = await callback(w, p, { code, state: github.state });
		expect(wrong.status).toBe(400);
		expect(await wrong.json()).toEqual({ error: "invalid_state" });
		const back = await w.call("GET", `/auth/github/callback?${new URLSearchParams({ code: "ada", state: mine.state })}`);
		expect(back.status).toBe(400);
		expect(await back.json()).toEqual({ error: "invalid_state" });
		expect(await rows(w, "SELECT 1 FROM users")).toHaveLength(0);
	});

	it("refuses a code used a second time, which the provider also refuses", async () => {
		const w = await world({ providers: [p] });
		const s = await start(w, p);
		const code = await w.idp[p].grant("sub-1", s.nonce);
		expect((await callback(w, p, { code, state: s.state })).status).toBeLessThan(400);
		const again = await callback(w, p, { code, state: s.state });
		expect(again.status).toBe(400);
		expect(await again.json()).toEqual({ error: `${p}_refused` });
		expect(await rows(w, "SELECT 1 FROM sign_ins")).toHaveLength(1);
	});

	it("refuses a state past its expiry and one whose contents changed", async () => {
		const w = await world({ providers: [p] });
		const s = await start(w, p);
		const code = await w.idp[p].grant("sub-1", s.nonce);
		const [body, mac] = s.state.split(".");
		const payload = JSON.parse(Buffer.from(body!, "base64url").toString());
		const tampered = `${Buffer.from(JSON.stringify({ ...payload, kind: "phone" })).toString("base64url")}.${mac}`;
		expect((await callback(w, p, { code, state: tampered })).status).toBe(400);
		w.advance(10 * 60);
		expect((await callback(w, p, { code, state: s.state })).status).toBe(400);
	});

	it("signs a browser in for /device, then approves the device only through the form", async () => {
		const w = await world({ providers: [p] });
		const device = await w.deviceCode("server");
		const begin = await w.call("GET", `/device?provider=${p}&code=${device.user_code}`);
		expect(begin.status).toBe(302);
		const nonceCookie = /zoes_oauth=([^;]+)/.exec(begin.headers.get("Set-Cookie") ?? "")![1];
		const to = new URL(begin.headers.get("Location")!);
		const code = await w.idp[p].grant("web-sub", to.searchParams.get("nonce")!, { claims: { email: "ada@example.com", email_verified: true } });
		const back = await callback(w, p, { code, state: to.searchParams.get("state")! }, `zoes_oauth=${nonceCookie}`);
		expect(back.headers.get("Location")).toBe(`/device?code=${device.user_code.replace("-", "")}`);
		const set = back.headers.get("Set-Cookie")!;
		expect(set).toMatch(/zoes_session=[^;]+;.*Path=\/device;.*HttpOnly;.*Secure;.*SameSite=Lax/);
		const session = /zoes_session=[^;]+/.exec(set)![0];

		const form = await w.approvalForm(session, device.user_code);
		expect(form.html).toContain(`Signed in with ${label} as <strong>ada@example.com</strong>`);
		expect(form.csrf).toBeTruthy();
		const poll = () => w.call("POST", "/device/token", { body: { device_code: device.device_code } });
		expect(await (await poll()).json()).toEqual({ error: "authorization_pending" });
		expect((await w.call("POST", "/device", { cookie: session, form: { user_code: device.user_code } })).status).toBe(403);
		expect((await w.call("POST", "/device", { cookie: session, form: { user_code: device.user_code, csrf: form.csrf! } })).status).toBe(200);
		expect((await poll()).status).toBe(200);
	});

	it("refuses a web callback whose browser holds no nonce, or another one", async () => {
		const w = await world({ providers: [p] });
		const begin = await w.call("GET", `/device?provider=${p}`);
		const to = new URL(begin.headers.get("Location")!);
		const state = to.searchParams.get("state")!;
		const nonce = to.searchParams.get("nonce")!;
		const none = await callback(w, p, { code: await w.idp[p].grant("web-sub", nonce), state });
		expect(none.status).toBe(400);
		expect(await none.json()).toEqual({ error: "invalid_state" });
		const other = await callback(w, p, { code: await w.idp[p].grant("web-sub", nonce), state }, `zoes_oauth=${"x".repeat(43)}`);
		expect(other.status).toBe(400);
		expect(await rows(w, "SELECT 1 FROM users")).toHaveLength(0);
	});
});

describe("google sign-in", () => {
	it("accepts the issuer written without a scheme, as Google sometimes does", async () => {
		const w = await world({ providers: ["google"] });
		const { res } = await appSignIn(w, "google", "sub-1", { claims: { iss: "accounts.google.com" } });
		expect(res.status).toBe(302);
	});

	it("asks for the openid, email and profile scopes and takes the code back by redirect", async () => {
		const w = await world({ providers: ["google"] });
		const { to } = await start(w, "google");
		expect(to.origin + to.pathname).toBe("https://accounts.google.com/o/oauth2/v2/auth");
		expect(to.searchParams.get("scope")).toBe("openid email profile");
		expect((await w.call("POST", "/auth/google/callback", { form: { code: "c", state: "s" } })).status).toBe(404);
	});

	it("names the account by its verified email", async () => {
		const w = await world({ providers: ["google"] });
		await appSignIn(w, "google", "sub-1", { claims: { email: "ada@example.com", email_verified: true, name: "Ada" } });
		expect(await rows(w, "SELECT login FROM identities")).toEqual([{ login: "ada@example.com" }]);
	});

	it("keeps the nonce cookie SameSite=Lax", async () => {
		const w = await world({ providers: ["google"] });
		const begin = await w.call("GET", "/device?provider=google");
		expect(begin.headers.get("Set-Cookie")).toMatch(/Path=\/auth\/google\/callback;.*HttpOnly;.*Secure;.*SameSite=Lax/);
	});
});

describe("apple sign-in", () => {
	it("asks for a form post with the name and email scopes", async () => {
		const w = await world({ providers: ["apple"] });
		const { to } = await start(w, "apple");
		expect(to.origin + to.pathname).toBe("https://appleid.apple.com/auth/authorize");
		expect(to.searchParams.get("response_mode")).toBe("form_post");
		expect(to.searchParams.get("scope")).toBe("name email");
		expect(to.search).toContain("scope=name%20email");
	});

	it("proves itself to the token endpoint with an ES256 client secret from the team, key and services ids", async () => {
		const w = await world({ providers: ["apple"] });
		await appSignIn(w, "apple", "sub-1");
		const [header, claims] = w.idp.apple.lastClientSecret!.split(".").slice(0, 2).map((part) => JSON.parse(Buffer.from(part, "base64url").toString()));
		expect(header).toMatchObject({ alg: "ES256", kid: "KEY1234567" });
		expect(claims).toMatchObject({ iss: "TEAM123456", sub: "app.zoes.web", aud: "https://appleid.apple.com" });
	});

	it("answers a callback only by POST", async () => {
		const w = await world({ providers: ["apple"] });
		const s = await start(w, "apple");
		const code = await w.idp.apple.grant("sub-1", s.nonce);
		const res = await w.call("GET", `/auth/apple/callback?${new URLSearchParams({ code, state: s.state })}`);
		expect(res.status).toBe(404);
	});

	it("takes the name Apple posts on a first sign-in, and keeps it when later sign-ins carry none", async () => {
		const w = await world({ providers: ["apple"] });
		const user = JSON.stringify({ name: { firstName: "Ada", lastName: "Lovelace" }, email: "ada@privaterelay.appleid.com" });
		await appSignIn(w, "apple", "sub-1", { user, claims: { email: "ada@privaterelay.appleid.com", email_verified: "true" } });
		expect(await rows(w, "SELECT login, email FROM identities")).toEqual([{ login: "Ada Lovelace", email: "ada@privaterelay.appleid.com" }]);
		await appSignIn(w, "apple", "sub-1", { claims: { email: "ada@privaterelay.appleid.com", email_verified: "true" } });
		expect(await rows(w, "SELECT login FROM identities")).toEqual([{ login: "Ada Lovelace" }]);
		expect(await rows(w, "SELECT id FROM users")).toHaveLength(1);
	});

	it("falls back to the email, and then to the provider's name, when Apple posts no name", async () => {
		const w = await world({ providers: ["apple"] });
		await appSignIn(w, "apple", "with-email", { claims: { email: "a@privaterelay.appleid.com", email_verified: "true" } });
		await appSignIn(w, "apple", "bare");
		expect(await rows(w, "SELECT subject, login FROM identities ORDER BY subject")).toEqual([
			{ subject: "bare", login: "apple" },
			{ subject: "with-email", login: "a@privaterelay.appleid.com" },
		]);
	});

	it("ignores a user field that isn't a name, and strips control and bidi characters from one that is", async () => {
		const w = await world({ providers: ["apple"] });
		await appSignIn(w, "apple", "junk", { user: "not json" });
		await appSignIn(w, "apple", "bidi", { user: JSON.stringify({ name: { firstName: "Ada‮", lastName: "\u0007Lovelace" } }) });
		expect(await rows(w, "SELECT subject, login FROM identities ORDER BY subject")).toEqual([
			{ subject: "bidi", login: "Ada Lovelace" },
			{ subject: "junk", login: "apple" },
		]);
	});

	it("never trusts the user field's email, only the ID token's", async () => {
		const w = await world({ providers: ["apple"] });
		await appSignIn(w, "apple", "sub-1", { user: JSON.stringify({ name: { firstName: "Mallory" }, email: "victim@example.com" }) });
		expect(await rows(w, "SELECT email FROM identities")).toEqual([{ email: null }]);
	});

	it("sends its nonce cookie SameSite=None, for that callback's path only, so a cross-site POST carries it", async () => {
		const w = await world({ providers: ["apple"] });
		const begin = await w.call("GET", "/device?provider=apple");
		const cookie = begin.headers.get("Set-Cookie")!;
		expect(cookie).toMatch(/^zoes_oauth=[^;]+;/);
		expect(cookie).toMatch(/Path=\/auth\/apple\/callback;/);
		expect(cookie).toMatch(/HttpOnly/);
		expect(cookie).toMatch(/Secure/);
		expect(cookie).toMatch(/SameSite=None/);
	});

	it("keeps the session cookie SameSite=Lax and the approval form behind its CSRF token", async () => {
		const w = await world({ providers: ["apple"] });
		const device = await w.deviceCode("server");
		const begin = await w.call("GET", `/device?provider=apple&code=${device.user_code}`);
		const to = new URL(begin.headers.get("Location")!);
		const nonceCookie = /zoes_oauth=([^;]+)/.exec(begin.headers.get("Set-Cookie")!)![1];
		const code = await w.idp.apple.grant("sub-1", to.searchParams.get("nonce")!);
		const back = await callback(w, "apple", { code, state: to.searchParams.get("state")! }, `zoes_oauth=${nonceCookie}`);
		expect(back.status).toBe(303);
		const set = back.headers.get("Set-Cookie")!;
		expect(set).toMatch(/zoes_session=[^;]+;[^,]*SameSite=Lax/);
		expect(set).not.toMatch(/zoes_session=[^;]+;[^,]*SameSite=None/);
		const session = /zoes_session=[^;]+/.exec(set)![0];
		expect((await w.call("POST", "/device", { cookie: session, form: { user_code: device.user_code, csrf: "forged" } })).status).toBe(403);
		expect((await w.call("POST", "/device", { cookie: session, form: { user_code: device.user_code } })).status).toBe(403);
	});

	it("clears the nonce cookie after the callback", async () => {
		const w = await world({ providers: ["apple"] });
		const begin = await w.call("GET", "/device?provider=apple");
		const to = new URL(begin.headers.get("Location")!);
		const nonceCookie = /zoes_oauth=([^;]+)/.exec(begin.headers.get("Set-Cookie")!)![1];
		const code = await w.idp.apple.grant("sub-1", to.searchParams.get("nonce")!);
		const back = await callback(w, "apple", { code, state: to.searchParams.get("state")! }, `zoes_oauth=${nonceCookie}`);
		expect(back.headers.get("Set-Cookie")).toMatch(/zoes_oauth=;[^,]*Max-Age=0[^,]*Path=\/auth\/apple\/callback/);
	});
});

describe("several providers", () => {
	it("gives the same person two accounts when they sign in with two providers, even with one email", async () => {
		const w = await world({ providers: ["google", "apple"] });
		w.github.add("ada", 1, "ada@example.com");
		await w.signIn("ada");
		await appSignIn(w, "google", "g-1", { claims: { email: "ada@example.com", email_verified: true } });
		await appSignIn(w, "apple", "a-1", { claims: { email: "ada@example.com", email_verified: "true" } });
		expect(await rows(w, "SELECT provider FROM identities ORDER BY provider")).toEqual([{ provider: "apple" }, { provider: "github" }, { provider: "google" }]);
		expect(await rows(w, "SELECT id FROM users")).toHaveLength(3);
	});

	it("keeps one subject apart across providers", async () => {
		const w = await world({ providers: ["google", "apple"] });
		await appSignIn(w, "google", "same-sub");
		await appSignIn(w, "apple", "same-sub");
		expect(await rows(w, "SELECT id FROM users")).toHaveLength(2);
	});

	it("offers the enabled providers on /device and carries the code through the choice", async () => {
		const w = await world({ providers: ["google", "apple"] });
		const res = await w.call("GET", "/device?code=BCDF-GHJK");
		expect(res.status).toBe(200);
		expect(res.headers.get("Set-Cookie")).toBeNull();
		const html = await res.text();
		for (const p of ["github", "google", "apple"]) expect(html).toContain(`href="/device?provider=${p}&code=BCDF-GHJK"`);
	});

	it("answers 404 on /device when no provider is on", async () => {
		const w = await world({ github: false });
		const res = await w.call("GET", "/device");
		expect(res.status).toBe(404);
		expect(await res.json()).toEqual({ error: "not_found" });
	});

	it("goes straight to GitHub on /device when GitHub is the only provider", async () => {
		const w = await world();
		const res = await w.call("GET", "/device");
		expect(res.status).toBe(302);
		expect(new URL(res.headers.get("Location")!).origin).toBe("https://github.test");
	});
});

describe("a provider without secrets", () => {
	it.each([
		["GET", "/auth/google?kind=desktop&name=Mac&challenge=" + CHALLENGE],
		["GET", "/auth/google"],
		["GET", "/auth/google/callback?code=c&state=s"],
		["GET", "/auth/google/callback"],
		["GET", "/auth/apple?kind=desktop&name=Mac&challenge=" + CHALLENGE],
		["POST", "/auth/apple/callback"],
		["GET", "/device?provider=apple"],
		["GET", "/device?provider=google"],
		["GET", "/auth/facebook?kind=desktop&name=Mac&challenge=" + CHALLENGE],
		["GET", "/auth/constructor"],
		["GET", "/auth/exchange"],
	])("answers 404 to %s %s", async (method, path) => {
		const w = await world();
		const res = await w.call(method, path);
		expect(res.status).toBe(404);
		expect(await res.json()).toEqual({ error: "not_found" });
	});

	it("leaves GitHub's callback to GET and Google's disabled while Apple works", async () => {
		const w = await world({ providers: ["apple"] });
		expect((await w.call("GET", `/auth/google?kind=desktop&name=Mac&challenge=${CHALLENGE}`)).status).toBe(404);
		expect((await w.call("GET", `/auth/apple?kind=desktop&name=Mac&challenge=${CHALLENGE}`)).status).toBe(302);
		expect((await w.call("POST", "/auth/github/callback", { form: { code: "c", state: "s" } })).status).toBe(404);
	});

	it("is what the Worker builds from an environment that lacks its secrets", async () => {
		const now = () => new Date();
		const apple = { APPLE_CLIENT_ID: "id", APPLE_TEAM_ID: "team", APPLE_KEY_ID: "key", APPLE_PRIVATE_KEY: await applePrivateKeyPem() };
		expect(providersFromEnv({}, now)).toEqual({ github: undefined, google: undefined, apple: undefined });
		expect(providersFromEnv({ GITHUB_CLIENT_ID: "id", GITHUB_CLIENT_SECRET: "secret" }, now)).toMatchObject({ google: undefined, apple: undefined });
		expect(providersFromEnv({ GITHUB_CLIENT_ID: "id", GITHUB_CLIENT_SECRET: "secret" }, now).github).toBeDefined();
		expect(providersFromEnv({ GOOGLE_CLIENT_ID: "id" }, now).google).toBeUndefined();
		expect(providersFromEnv({ GOOGLE_CLIENT_ID: "id", GOOGLE_CLIENT_SECRET: "secret" }, now).google).toBeDefined();
		expect(providersFromEnv(apple, now).apple).toBeDefined();
		for (const missing of Object.keys(apple) as (keyof typeof apple)[]) {
			expect(providersFromEnv({ ...apple, [missing]: "" }, now).apple).toBeUndefined();
		}
	});
});
