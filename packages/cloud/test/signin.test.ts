import { describe, expect, it } from "vitest";
import { sealer } from "../src/shared/secrets.ts";
import { STATE_KEY, world } from "./harness.ts";

describe("app sign-in", () => {
	it("sends the browser to GitHub with a signed state and the api's own callback", async () => {
		const w = await world();
		const res = await w.call("GET", `/auth/github?kind=desktop&name=Mac&challenge=${"a".repeat(43)}`);
		expect(res.status).toBe(302);
		const to = new URL(res.headers.get("Location")!);
		expect(to.origin + to.pathname).toBe("https://github.test/login/oauth/authorize");
		expect(to.searchParams.get("redirect_uri")).toBe("https://api.test/auth/github/callback");
		expect(to.searchParams.get("state")).toMatch(/\./);
	});

	it("returns to zoes://auth with a one-time code, whatever redirect the request names", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const start = await w.call("GET", `/auth/github?kind=desktop&name=Mac&challenge=${"a".repeat(43)}&redirect_uri=https://evil.test/`);
		const state = new URL(start.headers.get("Location")!).searchParams.get("state")!;
		const back = await w.call("GET", `/auth/github/callback?code=ada&state=${encodeURIComponent(state)}&redirect_uri=https://evil.test/`);
		expect(back.status).toBe(302);
		expect(back.headers.get("Location")).toMatch(/^zoes:\/\/auth\?code=[A-Za-z0-9_-]{43}$/);
	});

	it("returns to zoes-dev://auth when it serves the dev app", async () => {
		const w = await world({ appScheme: "zoes-dev" });
		w.github.add("ada", 1);
		const { location } = await w.appCode("ada");
		expect(location).toMatch(/^zoes-dev:\/\/auth\?code=[A-Za-z0-9_-]{43}$/);
	});

	it("exchanges the code and its verifier for a refresh token and the device id", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { code, verifier } = await w.appCode("ada");
		const res = await w.call("POST", "/auth/exchange", { body: { code, code_verifier: verifier } });
		expect(res.status).toBe(200);
		const body = (await res.json()) as { refresh_token: string; device_id: string };
		expect(body.refresh_token).toMatch(/^[A-Za-z0-9_-]{43}$/);
		const [device] = (await w.pg.query<{ kind: string; name: string; refresh_hash: string }>("SELECT kind, name, refresh_hash FROM devices WHERE id = $1", [body.device_id])).rows;
		expect(device).toMatchObject({ kind: "desktop", name: "Mac" });
		expect(device!.refresh_hash).not.toContain(body.refresh_token);
	});

	it("keeps only the hash of each code it hands out", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { code } = await w.appCode("ada");
		const rows = (await w.pg.query<{ code_hash: string }>("SELECT code_hash FROM sign_ins")).rows;
		expect(rows).toHaveLength(1);
		expect(rows[0]!.code_hash).toMatch(/^[0-9a-f]{64}$/);
		expect(rows[0]!.code_hash).not.toBe(code);
	});

	it("refuses a code used a second time", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { code, verifier } = await w.appCode("ada");
		expect((await w.call("POST", "/auth/exchange", { body: { code, code_verifier: verifier } })).status).toBe(200);
		const again = await w.call("POST", "/auth/exchange", { body: { code, code_verifier: verifier } });
		expect(again.status).toBe(400);
		expect(await again.json()).toEqual({ error: "invalid_grant" });
	});

	it("lets only one of two simultaneous exchanges of a code win", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { code, verifier } = await w.appCode("ada");
		const both = await Promise.all([1, 2].map(() => w.call("POST", "/auth/exchange", { body: { code, code_verifier: verifier } })));
		expect(both.map((r) => r.status).sort()).toEqual([200, 400]);
	});

	it("refuses a code after its 10 minutes", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { code, verifier } = await w.appCode("ada");
		w.advance(10 * 60);
		const res = await w.call("POST", "/auth/exchange", { body: { code, code_verifier: verifier } });
		expect(res.status).toBe(400);
	});

	it("refuses a verifier that doesn't match the challenge", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { code } = await w.appCode("ada");
		const res = await w.call("POST", "/auth/exchange", { body: { code, code_verifier: "b".repeat(43) } });
		expect(res.status).toBe(400);
		expect((await w.pg.query("SELECT 1 FROM devices")).rows).toHaveLength(0);
	});

	it("refuses a state whose contents were changed", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const start = await w.call("GET", `/auth/github?kind=phone&name=iPhone&challenge=${"a".repeat(43)}`);
		const state = new URL(start.headers.get("Location")!).searchParams.get("state")!;
		const [body, mac] = state.split(".");
		const payload = JSON.parse(Buffer.from(body!, "base64url").toString());
		const tampered = `${Buffer.from(JSON.stringify({ ...payload, kind: "desktop" })).toString("base64url")}.${mac}`;
		const res = await w.call("GET", `/auth/github/callback?code=ada&state=${encodeURIComponent(tampered)}`);
		expect(res.status).toBe(400);
		expect(await res.json()).toEqual({ error: "invalid_state" });
	});

	it("refuses a state past its expiry", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const start = await w.call("GET", `/auth/github?kind=desktop&name=Mac&challenge=${"a".repeat(43)}`);
		const state = new URL(start.headers.get("Location")!).searchParams.get("state")!;
		w.advance(10 * 60);
		const res = await w.call("GET", `/auth/github/callback?code=ada&state=${encodeURIComponent(state)}`);
		expect(res.status).toBe(400);
	});

	it("refuses a session cookie passed off as a state", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const seal = await sealer(STATE_KEY);
		const session = await seal.seal("session", { flow: "app", kind: "desktop", name: "Mac", challenge: "a".repeat(43), exp: 2e9 });
		const res = await w.call("GET", `/auth/github/callback?code=ada&state=${encodeURIComponent(session)}`);
		expect(res.status).toBe(400);
	});

	it("finds the same account by GitHub's numeric id after the login changes", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const first = await w.signIn("ada");
		w.github.users.delete("ada");
		w.github.add("lovelace", 1);
		const second = await w.signIn("lovelace");
		const owners = (await w.pg.query<{ user_id: string }>("SELECT DISTINCT user_id FROM devices WHERE id IN ($1, $2)", [first.deviceId, second.deviceId])).rows;
		expect(owners).toHaveLength(1);
		const [identity] = (await w.pg.query<{ subject: string; login: string }>("SELECT subject, login FROM identities")).rows;
		expect(identity).toEqual({ subject: "1", login: "lovelace" });
	});

	it("gives a different GitHub user a different account", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		await w.signIn("ada");
		await w.signIn("bob");
		expect((await w.pg.query("SELECT id FROM users")).rows).toHaveLength(2);
	});

	it("refuses a code GitHub doesn't know", async () => {
		const w = await world();
		const start = await w.call("GET", `/auth/github?kind=desktop&name=Mac&challenge=${"a".repeat(43)}`);
		const state = new URL(start.headers.get("Location")!).searchParams.get("state")!;
		const res = await w.call("GET", `/auth/github/callback?code=nobody&state=${encodeURIComponent(state)}`);
		expect(res.status).toBe(400);
	});

	it("refuses a kind other than desktop or phone", async () => {
		const w = await world();
		const res = await w.call("GET", `/auth/github?kind=server&name=Mac&challenge=${"a".repeat(43)}`);
		expect(res.status).toBe(400);
	});

	it("keeps a code usable after an exchange with the wrong verifier", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const { code, verifier } = await w.appCode("ada");
		expect((await w.call("POST", "/auth/exchange", { body: { code, code_verifier: "b".repeat(43) } })).status).toBe(400);
		expect((await w.call("POST", "/auth/exchange", { body: { code, code_verifier: verifier } })).status).toBe(200);
	});
});

describe("app sign-in codes nobody exchanged", () => {
	it("are forgotten once they expire, when the next one is issued", async () => {
		const w = await world();
		w.github.add("ada", 1);
		await w.appCode("ada");
		w.advance(10 * 60);
		await w.appCode("ada");
		expect((await w.pg.query("SELECT 1 FROM sign_ins")).rows).toHaveLength(1);
	});
});
