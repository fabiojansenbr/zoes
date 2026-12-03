import { and, eq, isNull } from "drizzle-orm";
import { devices, machines } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";
import { lockAccount } from "../../shared/concerns/account-lock.concern.ts";
import type { RevokeDeviceUseCaseTypes } from "./types.ts";

type Input = RevokeDeviceUseCaseTypes.Input;
type Output = RevokeDeviceUseCaseTypes.Output;

export class RevokeDeviceUseCase {
	constructor(private readonly d: Deps) {}

	/** Signing a device out also drops the machines it reported, so each one's next `pocketd login` can bind it again. */
	async execute({ claims, deviceId }: Input): Promise<Output> {
		const revoked = await this.d.db.transaction(async (tx) => {
			await lockAccount(tx, claims.sub);
			const [row] = await tx
				.update(devices)
				.set({ revokedAt: this.d.now(), revokedBy: claims.dev === deviceId ? null : claims.dev })
				.where(and(eq(devices.id, deviceId), eq(devices.userId, claims.sub), isNull(devices.revokedAt)))
				.returning({ id: devices.id });
			if (!row) return false;
			await tx.delete(machines).where(and(eq(machines.userId, claims.sub), eq(machines.deviceId, deviceId)));
			return true;
		});
		if (!revoked) throw new Refusal(404, "not_found");
	}
}
