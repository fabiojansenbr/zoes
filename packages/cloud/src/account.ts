import { and, asc, eq, isNull, sql } from "drizzle-orm";
import { type Deps, Refusal, seconds } from "./deps.ts";
import { ACCESS_TTL_SECONDS, API_AUDIENCE, type Claims, type Kind, signAccess } from "./jwt.ts";
import { devices, machines } from "./schema.ts";
import { sha256Hex } from "./secrets.ts";

export async function issueAccess(d: Deps, issuer: string, refresh: string, audience: string) {
	const now = d.now();
	const [device] = await d.db
		.update(devices)
		.set({ lastSeenAt: now })
		.where(and(eq(devices.refreshHash, await sha256Hex(refresh)), isNull(devices.revokedAt)))
		.returning({ id: devices.id, userId: devices.userId, kind: devices.kind });
	if (!device) throw new Refusal(401, "invalid_grant");
	if (audience !== API_AUDIENCE) {
		const owned = await d.db
			.select({ hostId: machines.hostId })
			.from(machines)
			.where(and(eq(machines.userId, device.userId), eq(machines.hostId, audience)));
		if (!owned.length) throw new Refusal(403, "unknown_audience");
	}
	const iat = seconds(now);
	const claims = { iss: issuer, sub: device.userId, dev: device.id, kind: device.kind as Kind, aud: audience, iat, exp: iat + ACCESS_TTL_SECONDS };
	return { access_token: await signAccess(d.keys, claims), token_type: "Bearer", expires_in: ACCESS_TTL_SECONDS };
}

/** A signed-out device's access token still verifies for up to 15 minutes elsewhere; the api itself refuses it at once. */
export async function deviceIsLive(d: Deps, c: Claims): Promise<boolean> {
	const live = await d.db
		.select({ id: devices.id })
		.from(devices)
		.where(and(eq(devices.id, c.dev), eq(devices.userId, c.sub), isNull(devices.revokedAt)));
	return live.length > 0;
}

export async function listDevices(d: Deps, c: Claims) {
	const rows = await d.db
		.select()
		.from(devices)
		.where(and(eq(devices.userId, c.sub), isNull(devices.revokedAt)))
		.orderBy(asc(devices.createdAt));
	return rows.map((r) => ({ id: r.id, kind: r.kind, name: r.name, created_at: r.createdAt, last_seen_at: r.lastSeenAt, current: r.id === c.dev }));
}

/** Signing a device out also drops the machines it reported, so each one's next `pocketd login` can bind it again. */
export async function revokeDevice(d: Deps, c: Claims, id: string): Promise<void> {
	const revoked = await d.db.transaction(async (tx) => {
		const [row] = await tx
			.update(devices)
			.set({ revokedAt: d.now() })
			.where(and(eq(devices.id, id), eq(devices.userId, c.sub), isNull(devices.revokedAt)))
			.returning({ id: devices.id });
		if (!row) return false;
		await tx.delete(machines).where(and(eq(machines.userId, c.sub), eq(machines.deviceId, id)));
		return true;
	});
	if (!revoked) throw new Refusal(404, "not_found");
}

export async function listMachines(d: Deps, c: Claims) {
	const rows = await d.db.select().from(machines).where(eq(machines.userId, c.sub)).orderBy(asc(machines.name), asc(machines.hostId));
	return rows.map((m) => ({ host_id: m.hostId, device_id: m.deviceId, name: m.name, public_key: m.publicKey, addresses: m.addresses, updated_at: m.updatedAt }));
}

export interface MachineReport {
	name: string;
	public_key: string;
	addresses: string[];
}

export async function reportMachine(d: Deps, c: Claims, hostId: string, r: MachineReport): Promise<void> {
	if (c.kind !== "desktop") throw new Refusal(403, "desktop_only");
	const bound = await d.db.transaction(async (tx) => {
		// Locking the device row makes a concurrent sign-out wait for this report, then delete what it wrote.
		const [live] = await tx
			.select({ id: devices.id })
			.from(devices)
			.where(and(eq(devices.id, c.dev), eq(devices.userId, c.sub), isNull(devices.revokedAt)))
			.for("share");
		if (!live) throw new Refusal(401, "invalid_token");
		return tx
			.insert(machines)
			.values({ userId: c.sub, hostId, deviceId: c.dev, name: r.name, publicKey: r.public_key, addresses: r.addresses, updatedAt: d.now() })
			.onConflictDoUpdate({
				target: [machines.userId, machines.hostId],
				set: {
					deviceId: c.dev,
					name: r.name,
					publicKey: r.public_key,
					addresses: r.addresses,
					updatedAt: sql`CASE
						WHEN (machines.device_id, machines.name, machines.public_key, machines.addresses)
							IS DISTINCT FROM (excluded.device_id, excluded.name, excluded.public_key, excluded.addresses)
						THEN excluded.updated_at ELSE machines.updated_at END`,
				},
				setWhere: sql`machines.device_id = excluded.device_id`,
			})
			.returning({ hostId: machines.hostId });
	});
	if (!bound.length) throw new Refusal(403, "bound_to_another_device");
}
