import { describe, expect, it } from "vitest";
import { world } from "./harness.ts";

describe("pocketd login", () => {
	it("hands out a device code, an 8-letter user code and where to enter it", async () => {
		const w = await world();
		const res = await w.call("POST", "/device/code", { body: { kind: "desktop", name: "server" } });
		expect(res.status).toBe(200);
		const body = (await res.json()) as Record<string, unknown>;
		expect(body).toMatchObject({ verification_uri: "https://api.test/device", interval: 5, expires_in: 600 });
		expect(body.device_code).toMatch(/^[A-Za-z0-9_-]{43}$/);
		expect(body.user_code).toMatch(/^[BCDFGHJKLMNPQRSTVWXZ]{4}-[BCDFGHJKLMNPQRSTVWXZ]{4}$/);
		expect(body.verification_uri_complete).toBe(`https://api.test/device?code=${body.user_code}`);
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
		expect(form.html).toContain("desktop");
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
		expect(approve.status).toBe(404);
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
