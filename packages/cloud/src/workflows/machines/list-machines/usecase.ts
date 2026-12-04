import { asc, eq } from "drizzle-orm";
import { devices, machines } from "../../../cores/entities/schema.ts";
import { RELAY_SLOTS } from "../../shared/concerns/relay-slots.concern.ts";
import type { Deps } from "../../../shared/deps.ts";
import type { ListMachinesUseCaseTypes } from "./types.ts";

type Input = ListMachinesUseCaseTypes.Input;
type Output = ListMachinesUseCaseTypes.Output;

export class ListMachinesUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ claims }: Input): Promise<Output> {
		const rows = await this.d.db
			.select({ machine: machines, lastSeenAt: devices.lastSeenAt })
			.from(machines)
			.innerJoin(devices, eq(devices.id, machines.deviceId))
			.where(eq(machines.userId, claims.sub))
			.orderBy(asc(machines.name), asc(machines.hostId));
		const list = rows.map(({ machine: m, lastSeenAt }) => ({
			host_id: m.hostId,
			device_id: m.deviceId,
			name: m.name,
			public_key: m.publicKey,
			addresses: m.addresses,
			updated_at: m.updatedAt,
			os: m.os,
			last_seen_at: lastSeenAt,
			route: m.route,
		}));
		return { machines: list, relay: { used: rows.filter(({ machine }) => machine.route === "relay").length, limit: RELAY_SLOTS.length } };
	}
}
