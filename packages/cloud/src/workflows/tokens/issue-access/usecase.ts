import { and, eq, isNull } from "drizzle-orm";
import { alias } from "drizzle-orm/pg-core";
import { devices, machines } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";
import { ACCESS_TTL_SECONDS, API_AUDIENCE, type Kind, signAccess } from "../../../shared/jwt.ts";
import { sha256Hex } from "../../../shared/secrets.ts";
import { seconds } from "../../../shared/time.ts";
import type { IssueAccessUseCaseTypes } from "./types.ts";

type Input = IssueAccessUseCaseTypes.Input;
type Output = IssueAccessUseCaseTypes.Output;

export class IssueAccessUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ issuer, refreshToken, audience }: Input): Promise<Output> {
		const now = this.d.now();
		const refreshHash = await sha256Hex(refreshToken);
		const [device] = await this.d.db
			.update(devices)
			.set({ lastSeenAt: now })
			.where(and(eq(devices.refreshHash, refreshHash), isNull(devices.revokedAt)))
			.returning({ id: devices.id, userId: devices.userId, kind: devices.kind });
		if (!device) throw await this.#whyRefused(refreshHash);
		if (audience !== API_AUDIENCE) await this.#requireOwnedMachine(device.userId, audience);
		const iat = seconds(now);
		const claims = { iss: issuer, sub: device.userId, dev: device.id, kind: device.kind as Kind, aud: audience, iat, exp: iat + ACCESS_TTL_SECONDS };
		return { access_token: await signAccess(this.d.keys, claims), token_type: "Bearer", expires_in: ACCESS_TTL_SECONDS };
	}

	async #whyRefused(refreshHash: string): Promise<Refusal> {
		const revoker = alias(devices, "revoker");
		const [signedOut] = await this.d.db
			.select({ at: devices.revokedAt, by: revoker.name })
			.from(devices)
			.leftJoin(revoker, eq(revoker.id, devices.revokedBy))
			.where(eq(devices.refreshHash, refreshHash));
		return signedOut?.at ? new Refusal(401, "signed_out", { by: signedOut.by, at: signedOut.at.toISOString() }) : new Refusal(401, "invalid_grant");
	}

	async #requireOwnedMachine(userId: string, hostId: string): Promise<void> {
		const owned = await this.d.db
			.select({ hostId: machines.hostId })
			.from(machines)
			.where(and(eq(machines.userId, userId), eq(machines.hostId, hostId)));
		if (!owned.length) throw new Refusal(403, "unknown_audience");
	}
}
