import { and, asc, eq, isNull } from "drizzle-orm";
import { devices } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import type { ListDevicesUseCaseTypes } from "./types.ts";

type Input = ListDevicesUseCaseTypes.Input;
type Output = ListDevicesUseCaseTypes.Output;

export class ListDevicesUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ claims }: Input): Promise<Output> {
		const rows = await this.d.db
			.select()
			.from(devices)
			.where(and(eq(devices.userId, claims.sub), isNull(devices.revokedAt)))
			.orderBy(asc(devices.createdAt));
		return rows.map((r) => ({ id: r.id, kind: r.kind, name: r.name, created_at: r.createdAt, last_seen_at: r.lastSeenAt, current: r.id === claims.dev }));
	}
}
