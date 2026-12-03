import { and, eq, isNull, sql } from "drizzle-orm";
import { devices, machines } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";
import { API_AUDIENCE } from "../../../shared/jwt.ts";
import type { ReportMachineUseCaseTypes } from "./types.ts";

type Input = ReportMachineUseCaseTypes.Input;
type Output = ReportMachineUseCaseTypes.Output;

export class ReportMachineUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ claims, hostId, name, publicKey, addresses, os }: Input): Promise<Output> {
		if (hostId === API_AUDIENCE) throw new Refusal(400, "invalid_host_id");
		if (claims.kind !== "desktop") throw new Refusal(403, "desktop_only");
		const bound = await this.d.db.transaction(async (tx) => {
			// Locking the device row makes a concurrent sign-out wait for this report, then delete what it wrote.
			const [live] = await tx
				.select({ id: devices.id })
				.from(devices)
				.where(and(eq(devices.id, claims.dev), eq(devices.userId, claims.sub), isNull(devices.revokedAt)))
				.for("share");
			if (!live) throw new Refusal(401, "invalid_token");
			return tx
				.insert(machines)
				.values({ userId: claims.sub, hostId, deviceId: claims.dev, name, publicKey, addresses, os, updatedAt: this.d.now() })
				.onConflictDoUpdate({
					target: [machines.userId, machines.hostId],
					set: {
						deviceId: claims.dev,
						name,
						publicKey,
						addresses,
						os,
						updatedAt: sql`CASE
							WHEN (machines.device_id, machines.name, machines.public_key, machines.addresses, machines.os)
								IS DISTINCT FROM (excluded.device_id, excluded.name, excluded.public_key, excluded.addresses, excluded.os)
							THEN excluded.updated_at ELSE machines.updated_at END`,
					},
					setWhere: sql`machines.device_id = excluded.device_id`,
				})
				.returning({ hostId: machines.hostId });
		});
		if (!bound.length) throw new Refusal(403, "bound_to_another_device");
	}
}
