import { drizzle } from "drizzle-orm/pglite";
import { describe, expect, it } from "vitest";
import type { Deps } from "../src/shared/deps.ts";
import { giveBackTry, takeTry } from "../src/workflows/shared/concerns/code-tries.concern.ts";
import { type World, world } from "./harness.ts";

describe("pocketd login", () => {
	it("hands out a device code, a 6-letter user code and where to enter it", async () => {
		const w = await world();
		const res = await w.call("POST", "/device/code", { body: { kind: "desktop", name: "server" } });
		expect(res.status).toBe(200);
		const body = (await res.json()) as Record<string, unknown>;
		expect(body).toMatchObject({ verification_uri: "https://api.test/device", interval: 5, expires_in: 600 });
		expect(body.device_code).toMatch(/^[A-Za-z0-9_-]{43}$/);
		expect(body.user_code).toMatch(/^[BCDFGHJKLMNPQRSTVWXZ]{3}-[BCDFGHJKLMNPQRSTVWXZ]{3}$/);
		expect(body.verification_uri_complete).toBe(`https://api.test/device?code=${body.user_code}`);
	});

	it("moves the sign-in page to the web origin, keeping the code", async () => {
		const res = await (await world({ webOrigin: "https://app.test" })).call("GET", "/device?code=WDJ-MJH&provider=github");
		expect(res.status).toBe(302);
		expect(res.headers.get("location")).toBe("https://app.test/device?code=WDJ-MJH&provider=github");
	});

	it("serves the sign-in page on the web origin itself", async () => {
		expect((await (await world({ webOrigin: "https://api.test", providers: ["google"] })).call("GET", "/device")).status).toBe(200);
	});

	it("refuses a device code for a phone", async () => {
		const w = await world();
		expect((await w.call("POST", "/device/code", { body: { kind: "phone", name: "iPhone" } })).status).toBe(400);
	});

	it("gives one refresh token once the code is approved, and only once", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode("build-box");
		const poll = () => w.call("POST", "/device/token", { body: { device_code: dc.device_code } });

		const early = await poll();
		expect(early.status).toBe(400);
		expect(await early.json()).toEqual({ error: "authorization_pending" });

		const cookie = await w.browserSession("ada");
		const form = await w.approvalForm(cookie, dc.user_code);
		expect(form.html).toContain("build-box");
		expect(form.html).toContain("Desktop");
		const approve = await w.call("POST", "/device", { cookie, form: { user_code: dc.user_code, csrf: form.csrf! } });
		expect(approve.status).toBe(200);

		const done = await poll();
		expect(done.status).toBe(200);
		const { refresh_token, device_id } = (await done.json()) as { refresh_token: string; device_id: string };
		const token = await w.access(refresh_token);
		const devices = (await (await w.call("GET", "/devices", { token })).json()) as { devices: { id: string; kind: string; name: string }[] };
		expect(devices.devices).toEqual([expect.objectContaining({ id: device_id, kind: "desktop", name: "build-box", current: true })]);

		const again = await poll();
		expect(again.status).toBe(400);
		expect(await again.json()).toEqual({ error: "invalid_grant" });
		expect((await w.pg.query("SELECT 1 FROM devices")).rows).toHaveLength(1);
	});

	it("answers expired_token once the code's 10 minutes pass", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode();
		const cookie = await w.browserSession("ada");
		const form = await w.approvalForm(cookie, dc.user_code);
		await w.call("POST", "/device", { cookie, form: { user_code: dc.user_code, csrf: form.csrf! } });
		w.advance(10 * 60);
		const res = await w.call("POST", "/device/token", { body: { device_code: dc.device_code } });
		expect(res.status).toBe(400);
		expect(await res.json()).toEqual({ error: "expired_token" });
	});

	it("can't approve a code after its 10 minutes", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode();
		const cookie = await w.browserSession("ada");
		const form = await w.approvalForm(cookie, dc.user_code);
		w.advance(10 * 60);
		const approve = await w.call("POST", "/device", { cookie, form: { user_code: dc.user_code, csrf: form.csrf! } });
		expect(approve.status).toBe(410);
		expect((await w.pg.query("SELECT 1 FROM device_codes WHERE user_id IS NOT NULL")).rows).toHaveLength(0);
	});

	it("sends a browser with no session to GitHub first", async () => {
		const w = await world();
		const res = await w.call("GET", "/device");
		expect(res.status).toBe(302);
		expect(res.headers.get("Location")).toMatch(/^https:\/\/github\.test\/login\/oauth\/authorize\?/);
		expect(res.headers.get("Set-Cookie")).toMatch(/^zoes_oauth=[^;]+;.*HttpOnly; Secure; SameSite=Lax/);
	});

	it("comes back from GitHub to /device with a session", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const cookie = await w.browserSession("ada");
		const res = await w.call("GET", "/device", { cookie });
		expect(res.status).toBe(200);
		expect(await res.text()).toContain("ada");
	});

	it("refuses the GitHub callback in a browser that didn't start the sign-in", async () => {
		const w = await world();
		w.github.add("mallory", 3);
		const start = await w.call("GET", "/device");
		const state = new URL(start.headers.get("Location")!).searchParams.get("state")!;
		const res = await w.call("GET", `/auth/github/callback?code=mallory&state=${encodeURIComponent(state)}`);
		expect(res.status).toBe(400);
		expect(res.headers.get("Set-Cookie")).toBeNull();
	});

	it("never approves on a GET, even with the code and csrf in the link", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode();
		const cookie = await w.browserSession("ada");
		const form = await w.approvalForm(cookie, dc.user_code);
		const q = new URLSearchParams({ code: dc.user_code, user_code: dc.user_code, csrf: form.csrf!, approve: "1" });
		expect((await w.call("GET", `/device?${q}`, { cookie })).status).toBe(200);
		const res = await w.call("POST", "/device/token", { body: { device_code: dc.device_code } });
		expect(await res.json()).toEqual({ error: "authorization_pending" });
	});

	it("refuses an approval without the session's csrf token", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		const dc = await w.deviceCode();
		const ada = await w.browserSession("ada");
		const bob = await w.browserSession("bob");
		const bobsForm = await w.approvalForm(bob, dc.user_code);
		expect((await w.call("POST", "/device", { cookie: ada, form: { user_code: dc.user_code } })).status).toBe(403);
		expect((await w.call("POST", "/device", { cookie: ada, form: { user_code: dc.user_code, csrf: bobsForm.csrf! } })).status).toBe(403);
		expect((await w.call("POST", "/device", { form: { user_code: dc.user_code, csrf: bobsForm.csrf! } })).status).toBe(403);
		const res = await w.call("POST", "/device/token", { body: { device_code: dc.device_code } });
		expect(await res.json()).toEqual({ error: "authorization_pending" });
	});

	it("accepts the user code typed in lower case without the dash", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode("lowercase-box");
		const cookie = await w.browserSession("ada");
		const form = await w.approvalForm(cookie, dc.user_code.replace("-", "").toLowerCase());
		expect(form.html).toContain("lowercase-box");
	});

	it("puts the device in the account that approved it", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		const ada = await w.signIn("ada");
		const bob = await w.signIn("bob");
		const dc = await w.deviceCode();
		const cookie = await w.browserSession("ada");
		const form = await w.approvalForm(cookie, dc.user_code);
		await w.call("POST", "/device", { cookie, form: { user_code: dc.user_code, csrf: form.csrf! } });
		await w.call("POST", "/device/token", { body: { device_code: dc.device_code } });
		const count = async (refresh: string) => ((await (await w.call("GET", "/devices", { token: await w.access(refresh) })).json()) as { devices: unknown[] }).devices.length;
		expect([await count(ada.refresh), await count(bob.refresh)]).toEqual([2, 1]);
	});

	it("escapes the device's name on the page", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode("<script>x</script>");
		const form = await w.approvalForm(await w.browserSession("ada"), dc.user_code);
		expect(form.html).not.toContain("<script>");
	});

	it("comes back to the code's page after signing in through GitHub", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode();
		const start = await w.call("GET", `/device?code=${dc.user_code}`);
		const nonce = /zoes_oauth=([^;]+)/.exec(start.headers.get("Set-Cookie") ?? "")![1];
		const state = new URL(start.headers.get("Location")!).searchParams.get("state")!;
		const back = await w.call("GET", `/auth/github/callback?${new URLSearchParams({ code: "ada", state })}`, { cookie: `zoes_oauth=${nonce}` });
		expect(back.headers.get("Location")).toBe(`/device?code=${dc.user_code.replace("-", "")}`);
	});

	it("refuses a device name with control or bidi characters", async () => {
		const w = await world();
		for (const name of ["Zoes Support \u202Eevil", "a\nb", "x\u200Fy", "a\u2028b", "   "]) {
			expect((await w.call("POST", "/device/code", { body: { kind: "desktop", name } })).status).toBe(400);
			expect((await w.call("GET", `/auth/github?${new URLSearchParams({ kind: "desktop", name, challenge: "a".repeat(43) })}`)).status).toBe(400);
		}
		for (const name of ["Mingo\u2019s MacBook \u2014 \u{1F34E}", "\u{1F468}\u200D\u{1F4BB} Mac"]) {
			expect((await w.call("POST", "/device/code", { body: { kind: "desktop", name } })).status).toBe(200);
		}
	});
});

const WRONG_CODE = "That code doesn't match. Check it and try again.";
const EXPIRED_CODE = "It expired or was already used. Codes last 10 minutes. Nothing was signed in.";
const LIMIT = 10;

async function wrongTries(w: World, cookie: string, n: number, ip?: string) {
	let last = 0;
	for (let i = 0; i < n; i++) last = (await w.call("GET", "/device?code=BCDFGH", { cookie, ip })).status;
	return last;
}

describe("user code", () => {
	it("is shown as three letters, a dash and three letters", async () => {
		const w = await world();
		const dc = await w.deviceCode();
		expect(dc.user_code).toMatch(/^[BCDFGHJKLMNPQRSTVWXZ]{3}-[BCDFGHJKLMNPQRSTVWXZ]{3}$/);
	});

	it("reads a code of any other length as wrong, however it is typed", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const cookie = await w.browserSession("ada");
		for (const code of ["ABCD-EFGH", "BCDFG", "bcd fgh j", "123456"]) {
			const res = await w.call("GET", `/device?code=${encodeURIComponent(code)}`, { cookie });
			expect(res.status).toBe(404);
			expect(await res.text()).toContain(WRONG_CODE);
		}
	});
});

describe("a code that is not waiting", () => {
	it("reads an unknown code as wrong on the page and on approve", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const cookie = await w.browserSession("ada");
		const form = await w.approvalForm(cookie, "BCD-FGH");
		expect(form.status).toBe(404);
		expect(form.html).toContain(WRONG_CODE);
		const post = await w.call("POST", "/device", { cookie, form: { user_code: "BCD-FGH", csrf: await csrfOf(w, cookie) } });
		expect(post.status).toBe(404);
		expect(await post.text()).toContain(WRONG_CODE);
	});

	it("reads a code that expired as expired, on the page and on approve", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode();
		const cookie = await w.browserSession("ada");
		const csrf = await csrfOf(w, cookie);
		w.advance(10 * 60);
		const form = await w.approvalForm(cookie, dc.user_code);
		expect(form.status).toBe(410);
		expect(form.html).toContain(EXPIRED_CODE);
		const post = await w.call("POST", "/device", { cookie, form: { user_code: dc.user_code, csrf } });
		expect(post.status).toBe(410);
		expect(await post.text()).toContain(EXPIRED_CODE);
	});

	it("reads a code that was already used as expired, even after pocketd collected its token", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		const dc = await w.deviceCode();
		const ada = await w.browserSession("ada");
		const csrf = await csrfOf(w, ada);
		await w.call("POST", "/device", { cookie: ada, form: { user_code: dc.user_code, csrf } });
		const bob = await w.browserSession("bob");
		expect((await w.approvalForm(bob, dc.user_code)).status).toBe(410);
		await w.call("POST", "/device/token", { body: { device_code: dc.device_code } });
		const form = await w.approvalForm(bob, dc.user_code);
		expect(form.status).toBe(410);
		expect(form.html).toContain(EXPIRED_CODE);
		const post = await w.call("POST", "/device", { cookie: bob, form: { user_code: dc.user_code, csrf: await csrfOf(w, bob) } });
		expect(post.status).toBe(410);
	});

	it("reads a code as wrong again once expired codes are forgotten", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode();
		w.advance(3 * 60 * 60);
		const cookie = await w.browserSession("ada");
		await w.deviceCode();
		expect((await w.approvalForm(cookie, dc.user_code)).status).toBe(404);
	});
});

async function csrfOf(w: World, cookie: string): Promise<string> {
	return /name="csrf" value="([^"]+)"/.exec(await (await w.call("GET", "/device", { cookie })).text())![1]!;
}

describe("wrong tries", () => {
	it("stops an IP after 10 wrong tries, whoever is signed in", async () => {
		const w = await world();
		for (const [i, login] of ["ada", "bob", "carol"].entries()) w.github.add(login, i + 1);
		const [ada, bob, carol] = [await w.browserSession("ada"), await w.browserSession("bob"), await w.browserSession("carol")];
		expect(await wrongTries(w, ada, 6, "198.51.100.1")).toBe(404);
		expect(await wrongTries(w, bob, 4, "198.51.100.1")).toBe(404);
		const res = await w.call("GET", "/device?code=BCDFGH", { cookie: carol, ip: "198.51.100.1" });
		expect(res.status).toBe(429);
		expect(await res.text()).toContain("Too many wrong tries");
		expect(await wrongTries(w, carol, 1, "198.51.100.2")).toBe(404);
	});

	it("stops an account after 10 wrong tries, from any IP", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		const ada = await w.browserSession("ada");
		for (let i = 0; i < LIMIT; i++) expect(await wrongTries(w, ada, 1, `198.51.100.${i + 1}`)).toBe(404);
		expect(await wrongTries(w, ada, 1, "198.51.100.99")).toBe(429);
		expect(await wrongTries(w, await w.browserSession("bob"), 1, "198.51.100.99")).toBe(404);
	});

	it("counts wrong tries on POST /device in the same budget, and answers 429", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const cookie = await w.browserSession("ada");
		const csrf = await csrfOf(w, cookie);
		const post = (ip: string, user_code = "BCD-FGH") => w.call("POST", "/device", { cookie, ip, form: { user_code, csrf } });
		expect(await wrongTries(w, cookie, 5, "198.51.100.1")).toBe(404);
		for (let i = 0; i < 5; i++) expect((await post("198.51.100.2")).status).toBe(404);
		expect((await post("198.51.100.3")).status).toBe(429);
	});

	it("lets the right code through for another IP and account, and a spammer can't lock the owner out", async () => {
		const w = await world();
		w.github.add("mallory", 9);
		w.github.add("ada", 1);
		const dc = await w.deviceCode("ada-mac");
		const mallory = await w.browserSession("mallory");
		await wrongTries(w, mallory, LIMIT, "198.51.100.1");
		expect(await wrongTries(w, mallory, 1, "198.51.100.1")).toBe(429);
		expect((await w.approvalForm(mallory, dc.user_code, "198.51.100.1")).status).toBe(429);
		const ada = await w.browserSession("ada");
		const form = await w.approvalForm(ada, dc.user_code, "198.51.100.2");
		expect(form.status).toBe(200);
		const approve = await w.call("POST", "/device", { cookie: ada, ip: "198.51.100.2", form: { user_code: dc.user_code, csrf: form.csrf! } });
		expect(approve.status).toBe(200);
		expect((await w.call("POST", "/device/token", { body: { device_code: dc.device_code } })).status).toBe(200);
	});

	it("gives back a try it refuses, so overlapping right codes can't use up the last ones", async () => {
		const w = await world();
		const d = { db: drizzle(w.pg), now: () => w.clock.t } as unknown as Deps;
		const client = { ip: "198.51.100.1", userId: "00000000-0000-0000-0000-000000000001" };
		for (let i = 0; i < LIMIT - 1; i++) await takeTry(d, client);
		const first = await takeTry(d, client);
		await expect(takeTry(d, client)).rejects.toMatchObject({ status: 429 });
		await giveBackTry(d, first);
		await expect(takeTry(d, client)).resolves.toBeDefined();
	});

	it("doesn't count right codes", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode();
		const cookie = await w.browserSession("ada");
		for (let i = 0; i < LIMIT + 5; i++) expect((await w.approvalForm(cookie, dc.user_code, "198.51.100.1")).status).toBe(200);
	});

	it("shares one bucket among requests that carry no CF-Connecting-IP", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		w.github.add("carol", 3);
		await wrongTries(w, await w.browserSession("ada"), 5);
		await wrongTries(w, await w.browserSession("bob"), 5);
		const carol = await w.browserSession("carol");
		expect(await wrongTries(w, carol, 1)).toBe(429);
		expect(await wrongTries(w, carol, 1, "198.51.100.7")).toBe(404);
	});

	it("starts over when the 10 minute window ends", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const cookie = await w.browserSession("ada");
		await wrongTries(w, cookie, LIMIT, "198.51.100.1");
		expect(await wrongTries(w, cookie, 1, "198.51.100.1")).toBe(429);
		w.advance(10 * 60);
		expect(await wrongTries(w, cookie, 1, "198.51.100.1")).toBe(404);
	});

	it("holds the limit when the wrong tries arrive at once", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const cookie = await w.browserSession("ada");
		const statuses = await Promise.all(Array.from({ length: 30 }, () => w.call("GET", "/device?code=BCDFGH", { cookie, ip: "198.51.100.1" }).then((r) => r.status)));
		expect(statuses.filter((s) => s === 404)).toHaveLength(LIMIT);
		expect(statuses.filter((s) => s === 429)).toHaveLength(30 - LIMIT);
	});

	it("keeps no raw IP", async () => {
		const w = await world();
		w.github.add("ada", 1);
		await wrongTries(w, await w.browserSession("ada"), 1, "198.51.100.1");
		const rows = (await w.pg.query<{ key: string }>("SELECT key FROM code_tries")).rows;
		expect(rows.length).toBe(2);
		expect(JSON.stringify(rows)).not.toContain("198.51.100.1");
	});
});

describe("This isn't my device", () => {
	it("deletes the pending code, so pocketd's poll stops", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode();
		const cookie = await w.browserSession("ada");
		const form = await w.approvalForm(cookie, dc.user_code);
		const res = await w.call("POST", "/device/deny", { cookie, form: { user_code: dc.user_code, csrf: form.csrf! } });
		expect(res.status).toBe(200);
		expect(await res.text()).toMatch(/Nothing was <span>signed in/);
		expect((await w.pg.query("SELECT 1 FROM device_codes")).rows).toHaveLength(0);
		const poll = await w.call("POST", "/device/token", { body: { device_code: dc.device_code } });
		expect(await poll.json()).toEqual({ error: "invalid_grant" });
	});

	it("needs the session's csrf token", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		const dc = await w.deviceCode();
		const ada = await w.browserSession("ada");
		const bobsForm = await w.approvalForm(await w.browserSession("bob"), dc.user_code);
		expect((await w.call("POST", "/device/deny", { cookie: ada, form: { user_code: dc.user_code } })).status).toBe(403);
		expect((await w.call("POST", "/device/deny", { cookie: ada, form: { user_code: dc.user_code, csrf: bobsForm.csrf! } })).status).toBe(403);
		expect((await w.call("POST", "/device/deny", { form: { user_code: dc.user_code, csrf: bobsForm.csrf! } })).status).toBe(403);
		expect((await w.pg.query("SELECT 1 FROM device_codes")).rows).toHaveLength(1);
	});

	it("leaves a code that was already approved alone, and counts a deny of a wrong code as a wrong try", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("mallory", 2);
		const dc = await w.deviceCode();
		const ada = await w.browserSession("ada");
		const csrf = await csrfOf(w, ada);
		await w.call("POST", "/device", { cookie: ada, form: { user_code: dc.user_code, csrf } });
		const mallory = await w.browserSession("mallory");
		const mcsrf = await csrfOf(w, mallory);
		expect((await w.call("POST", "/device/deny", { cookie: mallory, form: { user_code: dc.user_code, csrf: mcsrf } })).status).toBe(410);
		expect((await w.pg.query("SELECT 1 FROM device_codes")).rows).toHaveLength(1);
		for (let i = 0; i < LIMIT; i++) await w.call("POST", "/device/deny", { cookie: mallory, form: { user_code: "BCD-FGH", csrf: mcsrf } });
		expect((await w.call("POST", "/device/deny", { cookie: mallory, form: { user_code: "BCD-FGH", csrf: mcsrf } })).status).toBe(429);
	});
});

describe("Switch account", () => {
	it("clears the web session and, without a redirect a form-action policy could block, offers the same code again", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const dc = await w.deviceCode();
		const cookie = await w.browserSession("ada");
		const form = await w.approvalForm(cookie, dc.user_code);
		const res = await w.call("POST", "/device/switch", { cookie, form: { user_code: dc.user_code, csrf: form.csrf! } });
		const next = `/device?code=${dc.user_code.replace("-", "")}&switch=1`;
		expect(res.status).toBe(200);
		expect(res.headers.get("Location")).toBeNull();
		expect(res.headers.get("Set-Cookie")).toMatch(/^zoes_session=;.*(Max-Age=0|Expires=)/);
		const html = await res.text();
		expect(html).toContain(`<meta http-equiv="refresh" content="0;url=${next}">`);
		expect(html).toContain(`href="${next}"`);
		expect((await w.pg.query("SELECT 1 FROM device_codes")).rows).toHaveLength(1);
	});

	it("goes back to /device when no code was given, and needs the csrf token", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const cookie = await w.browserSession("ada");
		const res = await w.call("POST", "/device/switch", { cookie, form: { csrf: await csrfOf(w, cookie) } });
		expect(await res.text()).toContain('href="/device?switch=1"');
		expect((await w.call("POST", "/device/switch", { cookie, form: {} })).status).toBe(403);
	});

	it("asks GitHub to let the person pick an account, and only after a switch", async () => {
		const w = await world();
		const plain = new URL((await w.call("GET", "/device")).headers.get("Location")!);
		expect(plain.searchParams.get("prompt")).toBeNull();
		const switched = new URL((await w.call("GET", "/device?switch=1")).headers.get("Location")!);
		expect(switched.searchParams.get("prompt")).toBe("select_account");
	});
});

describe("a browser session of a deleted account", () => {
	it("counts as signed out", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const ada = await w.signIn("ada");
		const dc = await w.deviceCode();
		const cookie = await w.browserSession("ada");
		await w.call("DELETE", "/account", { token: await w.access(ada.refresh) });
		expect((await w.call("GET", `/device?code=${dc.user_code}`, { cookie })).status).toBe(302);
		expect((await w.call("POST", "/device", { cookie, form: { user_code: dc.user_code, csrf: "x" } })).status).toBe(403);
	});
});
