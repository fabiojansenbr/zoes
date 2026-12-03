import { and, eq, gt, isNull } from "drizzle-orm";
import { deviceCodes } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { CODE_TTL_SECONDS, later } from "../../../shared/time.ts";
import { giveBackTry, takeTry, whyNotWaiting } from "../../shared/concerns/code-tries.concern.ts";
import { displayUserCode, normalizeUserCode } from "../../shared/concerns/user-code.concern.ts";
import type { FindPendingDeviceUseCaseTypes } from "./types.ts";

type Input = FindPendingDeviceUseCaseTypes.Input;
type Output = FindPendingDeviceUseCaseTypes.Output;

export class FindPendingDeviceUseCase {
	constructor(private readonly d: Deps) {}

	/** @throws {Refusal} 429 when the IP or the account is out of wrong tries. */
	async execute({ code, ...client }: Input): Promise<Output> {
		const ticket = await takeTry(this.d, client);
		const userCode = normalizeUserCode(code);
		if (userCode) {
			const [row] = await this.d.db
				.select({ name: deviceCodes.name, kind: deviceCodes.kind, expiresAt: deviceCodes.expiresAt })
				.from(deviceCodes)
				.where(and(eq(deviceCodes.userCode, userCode), isNull(deviceCodes.userId), gt(deviceCodes.expiresAt, this.d.now())));
			if (row) {
				await giveBackTry(this.d, ticket);
				return { state: "pending", name: row.name, kind: row.kind, userCode, displayCode: displayUserCode(userCode), requestedAt: later(row.expiresAt, -CODE_TTL_SECONDS) };
			}
		}
		return { state: await whyNotWaiting(this.d, userCode) };
	}
}
