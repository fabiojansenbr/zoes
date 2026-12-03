import { describe, expect, it } from "vitest";
import { type World, world } from "./harness.ts";

async function machines(w: World, token: string) {
	return ((await (await w.call("GET", "/machines", { token })).json()) as { machines: Record<string, unknown>[] }).machines;
}

describe("devices", () => {
	it("lists the account's devices and marks the caller", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const mac = await w.signIn("ada", "desktop", "Mac");
		const phone = await w.signIn("ada", "phone", "iPhone");
		const res = await w.call("GET", "/devices", { token: await w.access(phone.refresh) });
		const { devices } = (await res.json()) as { devices: { id: string; kind: string; name: string; current: boolean }[] };
		expect(devices.map((d) => [d.id, d.kind, d.name, d.current])).toEqual([
			[mac.deviceId, "desktop", "Mac", false],
			[phone.deviceId, "phone", "iPhone", true],
		]);
	});

	it("signs a device out so its refresh token stops at once", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const mac = await w.signIn("ada");
		const phone = await w.signIn("ada", "phone", "iPhone");
		const res = await w.call("DELETE", `/devices/${phone.deviceId}`, { token: await w.access(mac.refresh) });
		expect(res.status).toBe(204);
		const refresh = await w.call("POST", "/token", { body: { refresh_token: phone.refresh, audience: "api" } });
		expect(refresh.status).toBe(401);
		const { devices } = (await (await w.call("GET", "/devices", { token: await w.access(mac.refresh) })).json()) as { devices: { id: string }[] };
		expect(devices.map((d) => d.id)).toEqual([mac.deviceId]);
	});

	it("refuses a signed-out device's access token on the api at once", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const mac = await w.signIn("ada");
		const phone = await w.signIn("ada", "phone", "iPhone");
		const phoneToken = await w.access(phone.refresh);
		await w.call("DELETE", `/devices/${phone.deviceId}`, { token: await w.access(mac.refresh) });
		expect((await w.call("GET", "/devices", { token: phoneToken })).status).toBe(401);
	});

	it("answers 404 for another account's device and leaves it working", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		const ada = await w.signIn("ada");
		const bob = await w.signIn("bob");
		const res = await w.call("DELETE", `/devices/${bob.deviceId}`, { token: await w.access(ada.refresh) });
		expect(res.status).toBe(404);
		expect((await w.call("POST", "/token", { body: { refresh_token: bob.refresh, audience: "api" } })).status).toBe(200);
	});

	it("answers 404 for an id that isn't a device id", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const ada = await w.signIn("ada");
		expect((await w.call("DELETE", "/devices/not-a-uuid", { token: await w.access(ada.refresh) })).status).toBe(404);
	});
});

describe("machines", () => {
	it("binds a machine to the pocketd that first reports it and lists it with its addresses and key", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const pocketd = await w.signIn("ada");
		const token = await w.access(pocketd.refresh);
		expect((await w.putMachine(token, "host-1")).status).toBe(204);
		expect(await machines(w, token)).toEqual([
			{ host_id: "host-1", device_id: pocketd.deviceId, name: "studio", public_key: "pk-1", addresses: ["100.64.0.1", "192.168.1.5"], updated_at: expect.any(String), os: null, last_seen_at: expect.any(String), route: null },
		]);
	});

	it("changes nothing when a report repeats", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const token = await w.access((await w.signIn("ada")).refresh);
		await w.putMachine(token, "host-1");
		const before = await machines(w, token);
		w.advance(60);
		expect((await w.putMachine(token, "host-1")).status).toBe(204);
		expect(await machines(w, token)).toEqual(before);
	});

	it("takes new addresses from the machine's own pocketd", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const token = await w.access((await w.signIn("ada")).refresh);
		await w.putMachine(token, "host-1");
		await w.putMachine(token, "host-1", { name: "studio", public_key: "pk-1", addresses: ["10.0.0.9"] });
		expect((await machines(w, token))[0]!.addresses).toEqual(["10.0.0.9"]);
	});

	it("refuses a report from a phone", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const phone = await w.signIn("ada", "phone", "iPhone");
		const res = await w.putMachine(await w.access(phone.refresh), "host-1");
		expect(res.status).toBe(403);
		expect((await w.pg.query("SELECT 1 FROM machines")).rows).toHaveLength(0);
	});

	it("refuses a second device reporting a machine another device bound", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const first = await w.signIn("ada", "desktop", "studio");
		const second = await w.signIn("ada", "desktop", "laptop");
		await w.putMachine(await w.access(first.refresh), "host-1");
		const res = await w.putMachine(await w.access(second.refresh), "host-1", { name: "studio", public_key: "pk-evil", addresses: ["6.6.6.6"] });
		expect(res.status).toBe(403);
		const [m] = await machines(w, await w.access(first.refresh));
		expect(m).toMatchObject({ device_id: first.deviceId, public_key: "pk-1" });
	});

	it("lets a new device bind the machine once the old one is signed out, and drops the old binding", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const old = await w.signIn("ada", "desktop", "studio");
		const fresh = await w.signIn("ada", "desktop", "studio again");
		await w.putMachine(await w.access(old.refresh), "host-1");
		const freshToken = await w.access(fresh.refresh);
		expect((await w.call("DELETE", `/devices/${old.deviceId}`, { token: freshToken })).status).toBe(204);
		expect(await machines(w, freshToken)).toEqual([]);
		expect((await w.call("POST", "/token", { body: { refresh_token: fresh.refresh, audience: "host-1" } })).status).toBe(403);
		expect((await w.putMachine(freshToken, "host-1", { name: "studio", public_key: "pk-2", addresses: [] })).status).toBe(204);
		expect((await machines(w, freshToken))[0]).toMatchObject({ device_id: fresh.deviceId, public_key: "pk-2" });
	});

	it("refuses a report from a signed-out device whose access token hasn't expired", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const old = await w.signIn("ada", "desktop", "studio");
		const fresh = await w.signIn("ada", "desktop", "studio again");
		const oldToken = await w.access(old.refresh);
		await w.putMachine(oldToken, "host-1");
		await w.call("DELETE", `/devices/${old.deviceId}`, { token: await w.access(fresh.refresh) });
		expect((await w.putMachine(oldToken, "host-1")).status).toBe(401);
		expect((await w.putMachine(await w.access(fresh.refresh), "host-1")).status).toBe(204);
	});

	it("keeps one account's machine out of another's list", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		const ada = await w.access((await w.signIn("ada")).refresh);
		const bob = await w.access((await w.signIn("bob")).refresh);
		await w.putMachine(ada, "host-1");
		expect(await machines(w, bob)).toEqual([]);
	});

	it("refuses a host id of api, so a machine's token can never pass as the api's", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const token = await w.access((await w.signIn("ada")).refresh);
		expect((await w.putMachine(token, "api")).status).toBe(400);
	});

	it("refuses a report without a key or with addresses that aren't strings", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const token = await w.access((await w.signIn("ada")).refresh);
		expect((await w.putMachine(token, "host-1", { name: "studio", addresses: [] })).status).toBe(400);
		expect((await w.putMachine(token, "host-1", { name: "studio", public_key: "pk", addresses: [1] })).status).toBe(400);
	});
});

describe("machine details", () => {
	it("keeps the os a report sends and lists it with the reporting device's last seen time", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const pocketd = await w.signIn("ada");
		await w.putMachine(await w.access(pocketd.refresh), "host-1", { name: "studio", public_key: "pk-1", addresses: [], os: "macOS 15.1" });
		w.advance(3600);
		const token = await w.access(pocketd.refresh);
		const [m] = await machines(w, token);
		expect(m).toMatchObject({ os: "macOS 15.1", last_seen_at: "2026-12-02T09:00:00.000Z" });
		await w.putMachine(token, "host-1", { name: "studio", public_key: "pk-1", addresses: [] });
		expect((await machines(w, token))[0]!.os).toBeNull();
	});

	it("refuses an os that is empty, longer than 64 characters or has control characters", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const token = await w.access((await w.signIn("ada")).refresh);
		for (const os of ["", "x".repeat(65), "mac\nOS", "mac‮OS", 7]) {
			expect((await w.putMachine(token, "host-1", { name: "studio", public_key: "pk-1", addresses: [], os })).status).toBe(400);
		}
		expect((await w.putMachine(token, "host-1", { name: "studio", public_key: "pk-1", addresses: [], os: "x".repeat(64) })).status).toBe(204);
	});

	it("reports an unchanged machine as unchanged when only the os repeats", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const token = await w.access((await w.signIn("ada")).refresh);
		const body = { name: "studio", public_key: "pk-1", addresses: [], os: "Ubuntu 24.04" };
		await w.putMachine(token, "host-1", body);
		const before = await machines(w, token);
		w.advance(60);
		await w.putMachine(token, "host-1", body);
		expect((await machines(w, token))[0]!.updated_at).toBe(before[0]!.updated_at);
		await w.putMachine(token, "host-1", { ...body, os: "Ubuntu 26.04" });
		expect((await machines(w, token))[0]!.updated_at).not.toBe(before[0]!.updated_at);
	});
});

describe("account", () => {
	it("reads the login, provider and creation time", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const token = await w.access((await w.signIn("ada")).refresh);
		const res = await w.call("GET", "/account", { token });
		expect(res.status).toBe(200);
		expect(await res.json()).toEqual({ login: "ada", provider: "github", created_at: "2026-12-02T08:00:00.000Z" });
	});

	it("needs an api access token", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const pocketd = await w.signIn("ada");
		const api = await w.access(pocketd.refresh);
		await w.putMachine(api, "host-1");
		const hostToken = await w.access(pocketd.refresh, "host-1");
		for (const token of [undefined, hostToken, "junk"]) {
			expect((await w.call("GET", "/account", { token })).status).toBe(401);
			expect((await w.call("DELETE", "/account", { token })).status).toBe(401);
		}
		expect((await w.pg.query("SELECT 1 FROM users")).rows).toHaveLength(1);
	});

	it("deletes the user with its devices, machines and identities, and only that user", async () => {
		const w = await world();
		w.github.add("ada", 1);
		w.github.add("bob", 2);
		const ada = await w.signIn("ada");
		const phone = await w.signIn("ada", "phone", "iPhone");
		const bob = await w.signIn("bob");
		const token = await w.access(ada.refresh);
		await w.putMachine(token, "host-1");
		await w.putMachine(await w.access(bob.refresh), "host-2");
		expect((await w.call("DELETE", "/account", { token: await w.access(phone.refresh) })).status).toBe(204);
		for (const t of ["users", "identities", "devices", "machines"]) expect((await w.pg.query(`SELECT 1 FROM ${t}`)).rows).toHaveLength(1);
		expect((await w.call("POST", "/token", { body: { refresh_token: ada.refresh, audience: "api" } })).status).toBe(401);
		expect((await w.call("GET", "/account", { token })).status).toBe(401);
		expect((await w.call("GET", "/account", { token: await w.access(bob.refresh) })).status).toBe(200);
	});
});

describe("a signed-out device", () => {
	const refresh = (w: World, refresh_token: string) => w.call("POST", "/token", { body: { refresh_token, audience: "api" } });

	it("is told which device signed it out, and when", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const mac = await w.signIn("ada", "desktop", "Ada's Mac");
		const studio = await w.signIn("ada", "desktop", "studio");
		w.advance(90);
		await w.call("DELETE", `/devices/${studio.deviceId}`, { token: await w.access(mac.refresh) });
		const res = await refresh(w, studio.refresh);
		expect(res.status).toBe(401);
		expect(await res.json()).toEqual({ error: "signed_out", by: "Ada's Mac", at: "2026-12-02T08:01:30.000Z" });
	});

	it("is told by null when it signed itself out", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const mac = await w.signIn("ada");
		await w.call("DELETE", `/devices/${mac.deviceId}`, { token: await w.access(mac.refresh) });
		expect(await (await refresh(w, mac.refresh)).json()).toEqual({ error: "signed_out", by: null, at: "2026-12-02T08:00:00.000Z" });
	});

	it("still gets invalid_grant for a token nobody issued", async () => {
		const w = await world();
		const res = await refresh(w, "nobody");
		expect(res.status).toBe(401);
		expect(await res.json()).toEqual({ error: "invalid_grant" });
	});
});
