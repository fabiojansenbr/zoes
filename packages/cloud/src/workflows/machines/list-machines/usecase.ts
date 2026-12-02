import { asc, eq } from "drizzle-orm";
import { machines } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import type { ListMachinesUseCaseTypes } from "./types.ts";

type Input = ListMachinesUseCaseTypes.Input;
type Output = ListMachinesUseCaseTypes.Output;

export class ListMachinesUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ claims }: Input): Promise<Output> {
		const rows = await this.d.db.select().from(machines).where(eq(machines.userId, claims.sub)).orderBy(asc(machines.name), asc(machines.hostId));
		return rows.map((m) => ({ host_id: m.hostId, device_id: m.deviceId, name: m.name, public_key: m.publicKey, addresses: m.addresses, updated_at: m.updatedAt }));
	}
}
