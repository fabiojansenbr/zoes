import { drizzle } from "drizzle-orm/pglite";
import { describe, expect, it } from "vitest";
import type { Deps } from "../src/shared/deps.ts";
import { DeleteAccountUseCase } from "../src/workflows/account/delete/usecase.ts";
import { RevokeDeviceUseCase } from "../src/workflows/devices/revoke-device/usecase.ts";
import { SetRouteUseCase } from "../src/workflows/machines/set-route/usecase.ts";
import { type World, world } from "./harness.ts";

type Body = { machines: { host_id: string; route: "network" | "relay" | null }[]; relay: { used: number; limit: number } };

/** One account whose desktop reports machines `a`, `b` and `c`, and which also has a phone. */
async function account(w: World, login = "ada", hosts = ["a", "b", "c"]) {
	w.github.add(login, login === "ada" ? 1 : 2);
	const desktop = await w.signIn(login, "desktop", `${login}-desktop`);
	const phone = await w.signIn(login, "phone", `${login}-phone`);
	const desktopToken = await w.access(desktop.refresh);
	for (const h of hosts) expect((await w.putMachine(desktopToken, h, { name: `m-${h}`, public_key: `pk-${h}`, addresses: [] })).status).toBe(204);
	return { desktop, desktopToken, phone, phoneToken: await w.access(phone.refresh) };
}

const route = (w: World, token: string, host: string, body: unknown) => w.call("PUT", `/machines/${host}/route`, { token, body });
const list = async (w: World, token: string) => (await (await w.call("GET", "/machines", { token })).json()) as Body;
const routes = (b: Body) => Object.fromEntries(b.machines.map((m) => [m.host_id, m.route]));

describe("how each machine is reached", () => {
	it("starts every machine at null and counts the relay slots in use", async () => {
		const w = await world();
		const { desktopToken } = await account(w);
		const body = await list(w, desktopToken);
		expect(routes(body)).toEqual({ a: null, b: null, c: null });
		expect(body.relay).toEqual({ used: 0, limit: 2 });
	});

	it("sets network without taking a slot, and answers with the machine list", async () => {
		const w = await world();
		const { desktopToken } = await account(w);
		const res = await route(w, desktopToken, "a", { route: "network" });
		expect(res.status).toBe(200);
		const body = (await res.json()) as Body;
		expect(routes(body)).toEqual({ a: "network", b: null, c: null });
		expect(body.relay).toEqual({ used: 0, limit: 2 });
		expect(body).toEqual(await list(w, desktopToken));
	});

	it("gives relay the free slots and refuses a third machine, naming who holds them", async () => {
		const w = await world();
		const { desktopToken } = await account(w);
		expect(((await (await route(w, desktopToken, "a", { route: "relay" })).json()) as Body).relay.used).toBe(1);
		expect(((await (await route(w, desktopToken, "b", { route: "relay" })).json()) as Body).relay.used).toBe(2);
		const third = await route(w, desktopToken, "c", { route: "relay" });
		expect(third.status).toBe(409);
		expect(await third.json()).toEqual({ error: "relay_full", relay: ["a", "b"] });
		expect(routes(await list(w, desktopToken))).toEqual({ a: "relay", b: "relay", c: null });
	});

	it("keeps a machine on its slot when relay is asked for again", async () => {
		const w = await world();
		const { desktopToken } = await account(w);
		await route(w, desktopToken, "a", { route: "relay" });
		await route(w, desktopToken, "b", { route: "relay" });
		const again = await route(w, desktopToken, "a", { route: "relay" });
		expect(again.status).toBe(200);
		expect(((await again.json()) as Body).relay.used).toBe(2);
		expect((await w.pg.query("SELECT relay_slot FROM machines WHERE host_id = 'a'")).rows).toEqual([{ relay_slot: 1 }]);
	});

	it("frees the slot when a machine moves to network", async () => {
		const w = await world();
		const { desktopToken } = await account(w);
		await route(w, desktopToken, "a", { route: "relay" });
		await route(w, desktopToken, "b", { route: "relay" });
		await route(w, desktopToken, "a", { route: "network" });
		expect((await route(w, desktopToken, "c", { route: "relay" })).status).toBe(200);
		expect(routes(await list(w, desktopToken))).toEqual({ a: "network", b: "relay", c: "relay" });
	});

	it("moves a slot from one machine to another in one step", async () => {
		const w = await world();
		const { desktopToken } = await account(w);
		await route(w, desktopToken, "a", { route: "relay" });
		await route(w, desktopToken, "b", { route: "relay" });
		const res = await route(w, desktopToken, "c", { route: "relay", from: "a" });
		expect(res.status).toBe(200);
		const body = (await res.json()) as Body;
		expect(routes(body)).toEqual({ a: null, b: "relay", c: "relay" });
		expect(body.relay.used).toBe(2);
		expect((await w.pg.query("SELECT host_id, relay_slot FROM machines WHERE route = 'relay' ORDER BY host_id")).rows).toEqual([
			{ host_id: "b", relay_slot: 2 },
			{ host_id: "c", relay_slot: 1 },
		]);
	});

	it("changes nothing when the machine to move from holds no slot", async () => {
		const w = await world();
		const { desktopToken } = await account(w);
		await route(w, desktopToken, "a", { route: "relay" });
		await route(w, desktopToken, "b", { route: "relay" });
		await route(w, desktopToken, "c", { route: "network" });
		const before = await list(w, desktopToken);
		const res = await route(w, desktopToken, "c", { route: "relay", from: "c" });
		expect(res.status).toBe(409);
		expect(await res.json()).toEqual({ error: "relay_full", relay: ["a", "b"] });
		const gone = await route(w, desktopToken, "c", { route: "relay", from: "nowhere" });
		expect(gone.status).toBe(409);
		expect(await list(w, desktopToken)).toEqual(before);
	});

	it("lets exactly one of two machines take the last free slot when they ask together", async () => {
		const w = await world();
		const { desktopToken } = await account(w);
		await route(w, desktopToken, "a", { route: "relay" });
		const results = await Promise.all([route(w, desktopToken, "b", { route: "relay" }), route(w, desktopToken, "c", { route: "relay" })]);
		expect(results.map((r) => r.status).sort()).toEqual([200, 409]);
		const loser = results.find((r) => r.status === 409)!;
		expect(((await loser.json()) as { error: string }).error).toBe("relay_full");
		expect((await list(w, desktopToken)).relay.used).toBe(2);
	});

	it("takes the account's lock before it touches a machine, in every workflow that changes several of an account's machines", async () => {
		const w = await world();
		const { desktop } = await account(w);
		const userId = (await w.pg.query<{ id: string }>("SELECT id FROM users")).rows[0]!.id;
		const firstStatement = async (run: (deps: Deps) => Promise<unknown>) => {
			const db = drizzle(w.pg);
			const seen: string[] = [];
			const spy = new Proxy(db, {
				get: (target, key) =>
					key === "transaction"
						? (cb: (tx: object) => Promise<unknown>) =>
								target.transaction((tx) =>
									cb(new Proxy(tx, { get: (t, k) => (k === "execute" ? (q: unknown) => (seen.push(JSON.stringify(q)), t.execute(q as never)) : Reflect.get(t, k)) })),
								)
						: Reflect.get(target, key),
			});
			await run({ db: spy, now: () => w.clock.t } as unknown as Deps);
			return seen[0] ?? "";
		};
		const claims = { sub: userId, dev: desktop.deviceId, kind: "desktop" } as Parameters<SetRouteUseCase["execute"]>[0]["claims"];
		expect(await firstStatement((deps) => new SetRouteUseCase(deps).execute({ claims, hostId: "a", route: "relay", from: undefined }))).toContain("pg_advisory_xact_lock");
		expect(await firstStatement((deps) => new RevokeDeviceUseCase(deps).execute({ claims, deviceId: desktop.deviceId }))).toContain("pg_advisory_xact_lock");
		expect(await firstStatement((deps) => new DeleteAccountUseCase(deps).execute({ claims }))).toContain("pg_advisory_xact_lock");
	});

	it("lets the database refuse two machines on one slot, and a slot that doesn't match the route", async () => {
		const w = await world();
		await account(w);
		const set = (host: string, route: string | null, slot: number | null) => w.pg.query("UPDATE machines SET route = $2, relay_slot = $3 WHERE host_id = $1", [host, route, slot]);
		await set("a", "relay", 1);
		await expect(set("b", "relay", 1)).rejects.toThrow(/unique/);
		await expect(set("b", "relay", null)).rejects.toThrow(/check/);
		await expect(set("b", "network", 2)).rejects.toThrow(/check/);
		await expect(set("b", null, 2)).rejects.toThrow(/check/);
		await expect(set("b", "relay", 3)).rejects.toThrow(/check/);
		await expect(set("b", "tunnel", null)).rejects.toThrow(/check/);
		await set("b", "relay", 2);
	});

	it("gives each account its own two slots", async () => {
		const w = await world();
		const ada = await account(w, "ada", ["a", "b"]);
		const bob = await account(w, "bob", ["x", "y"]);
		for (const h of ["a", "b"]) expect((await route(w, ada.desktopToken, h, { route: "relay" })).status).toBe(200);
		for (const h of ["x", "y"]) expect((await route(w, bob.desktopToken, h, { route: "relay" })).status).toBe(200);
	});

	it("answers 404 for another account's machine and for one that doesn't exist, and leaves both alone", async () => {
		const w = await world();
		const ada = await account(w, "ada", ["a"]);
		const bob = await account(w, "bob", ["x", "y", "z"]);
		for (const h of ["x", "nowhere"]) {
			const res = await route(w, ada.desktopToken, h, { route: "relay" });
			expect(res.status).toBe(404);
			expect(await res.json()).toEqual({ error: "not_found" });
		}
		await route(w, bob.desktopToken, "x", { route: "relay" });
		await route(w, bob.desktopToken, "y", { route: "relay" });
		const steal = await route(w, ada.desktopToken, "a", { route: "relay", from: "x" });
		expect(steal.status).toBe(409);
		expect(await steal.json()).toEqual({ error: "relay_full", relay: [] });
		expect(routes(await list(w, bob.desktopToken))).toEqual({ x: "relay", y: "relay", z: null });
		expect(((await list(w, ada.desktopToken)).machines[0]!).route).toBeNull();
	});

	it("lets a phone set routes too", async () => {
		const w = await world();
		const { phoneToken } = await account(w);
		const res = await route(w, phoneToken, "a", { route: "relay" });
		expect(res.status).toBe(200);
		expect(routes((await res.json()) as Body).a).toBe("relay");
	});

	it("keeps the route when the machine reports again", async () => {
		const w = await world();
		const { desktopToken } = await account(w);
		await route(w, desktopToken, "a", { route: "relay" });
		await route(w, desktopToken, "b", { route: "network" });
		await w.putMachine(desktopToken, "a", { name: "m-a", public_key: "pk-a", addresses: ["10.0.0.1"], os: "macOS 15.1" });
		await w.putMachine(desktopToken, "b", { name: "m-b", public_key: "pk-b", addresses: ["10.0.0.2"] });
		expect(routes(await list(w, desktopToken))).toEqual({ a: "relay", b: "network", c: null });
	});

	it("frees the slots of a machine's device when the device is signed out, and of the account when it is deleted", async () => {
		const w = await world();
		const first = await account(w, "ada", ["a"]);
		const second = await w.signIn("ada", "desktop", "second");
		const secondToken = await w.access(second.refresh);
		await w.putMachine(secondToken, "b", { name: "m-b", public_key: "pk-b", addresses: [] });
		await route(w, first.desktopToken, "a", { route: "relay" });
		await route(w, first.desktopToken, "b", { route: "relay" });
		expect((await list(w, first.desktopToken)).relay.used).toBe(2);
		await w.call("DELETE", `/devices/${second.deviceId}`, { token: first.desktopToken });
		expect((await list(w, first.desktopToken)).relay.used).toBe(1);
		await w.call("DELETE", "/account", { token: first.desktopToken });
		expect((await w.pg.query("SELECT 1 FROM machines")).rows).toHaveLength(0);
	});

	it("refuses a route that isn't network or relay, a body without one, and a call without a token", async () => {
		const w = await world();
		const { desktopToken } = await account(w);
		for (const body of [{ route: "tunnel" }, {}, { route: null }, { route: "relay", from: 7 }]) expect((await route(w, desktopToken, "a", body)).status).toBe(400);
		expect((await route(w, "", "a", { route: "relay" })).status).toBe(401);
		expect(routes(await list(w, desktopToken))).toEqual({ a: null, b: null, c: null });
	});
});
