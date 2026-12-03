import { and, eq, gt, isNotNull, isNull } from "drizzle-orm";
import { deviceCodes, devices } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";
import { randomSecret, sha256Hex } from "../../../shared/secrets.ts";
import type { PollDeviceLoginUseCaseTypes } from "./types.ts";

type Input = PollDeviceLoginUseCaseTypes.Input;
type Output = PollDeviceLoginUseCaseTypes.Output;

export class PollDeviceLoginUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ deviceCode }: Input): Promise<Output> {
		const refresh = randomSecret();
		const [deviceHash, refreshHash] = await Promise.all([sha256Hex(deviceCode), sha256Hex(refresh)]);
		const now = this.d.now();
		const device = await this.d.db.transaction(async (tx) => {
			const [approved] = await tx
				.update(deviceCodes)
				.set({ usedAt: now })
				.where(and(eq(deviceCodes.deviceHash, deviceHash), isNotNull(deviceCodes.userId), isNull(deviceCodes.usedAt), gt(deviceCodes.expiresAt, now)))
				.returning();
			if (!approved) return null;
			const [row] = await tx
				.insert(devices)
				.values({ userId: approved.userId!, kind: approved.kind, name: approved.name, refreshHash, createdAt: now, lastSeenAt: now })
				.returning({ id: devices.id });
			return row!;
		});
		if (device) return { refresh_token: refresh, device_id: device.id };
		throw await this.#whyPending(deviceHash, now);
	}

	async #whyPending(deviceHash: string, now: Date): Promise<Refusal> {
		const [pending] = await this.d.db.select({ expiresAt: deviceCodes.expiresAt, usedAt: deviceCodes.usedAt }).from(deviceCodes).where(eq(deviceCodes.deviceHash, deviceHash));
		if (!pending || pending.usedAt) return new Refusal(400, "invalid_grant");
		return new Refusal(400, pending.expiresAt > now ? "authorization_pending" : "expired_token");
	}
}
