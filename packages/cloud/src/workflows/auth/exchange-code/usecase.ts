import { and, eq, gt } from "drizzle-orm";
import { devices, signIns } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";
import { pkceChallenge, randomSecret, sha256Hex } from "../../../shared/secrets.ts";
import type { ExchangeCodeUseCaseTypes } from "./types.ts";

type Input = ExchangeCodeUseCaseTypes.Input;
type Output = ExchangeCodeUseCaseTypes.Output;

export class ExchangeCodeUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ code, verifier }: Input): Promise<Output> {
		const refresh = randomSecret();
		const [codeHash, challenge, refreshHash] = await Promise.all([sha256Hex(code), pkceChallenge(verifier), sha256Hex(refresh)]);
		const now = this.d.now();
		const device = await this.d.db.transaction(async (tx) => {
			// Reading and deleting the code in one statement means a second exchange finds nothing, even a concurrent one.
			const [signIn] = await tx
				.delete(signIns)
				.where(and(eq(signIns.codeHash, codeHash), eq(signIns.challenge, challenge), gt(signIns.expiresAt, now)))
				.returning();
			if (!signIn) return null;
			const [row] = await tx
				.insert(devices)
				.values({ userId: signIn.userId, kind: signIn.kind, name: signIn.name, refreshHash, createdAt: now, lastSeenAt: now })
				.returning({ id: devices.id });
			return row!;
		});
		if (!device) throw new Refusal(400, "invalid_grant");
		return { refresh_token: refresh, device_id: device.id };
	}
}
