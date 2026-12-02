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
			{ host_id: "host-1", device_id: pocketd.deviceId, name: "studio", public_key: "pk-1", addresses: ["100.64.0.1", "192.168.1.5"], updated_at: expect.any(String) },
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

	it("lets a new device take a machine still bound to a signed-out device", async () => {
		const w = await world();
		w.github.add("ada", 1);
		const old = await w.signIn("ada", "desktop", "studio");
		const fresh = await w.signIn("ada", "desktop", "studio again");
		await w.putMachine(await w.access(old.refresh), "host-1");
		await w.pg.query("UPDATE devices SET revoked_at = $1 WHERE id = $2", [w.clock.t, old.deviceId]);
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
