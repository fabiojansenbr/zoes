import { and, eq, gt, isNull } from "drizzle-orm";
import { deviceCodes } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { failedTry, refuseIfOutOfTries } from "../../shared/concerns/code-tries.concern.ts";
import { normalizeUserCode } from "../../shared/concerns/user-code.concern.ts";
import type { ApproveDeviceUseCaseTypes } from "./types.ts";

type Input = ApproveDeviceUseCaseTypes.Input;
type Output = ApproveDeviceUseCaseTypes.Output;

export class ApproveDeviceUseCase {
	constructor(private readonly d: Deps) {}

	/** @throws {Refusal} 429 when the IP or the account is out of wrong tries. */
	async execute({ code, ...client }: Input): Promise<Output> {
		await refuseIfOutOfTries(this.d, client);
		const userCode = normalizeUserCode(code);
		if (userCode) {
			const [row] = await this.d.db
				.update(deviceCodes)
				.set({ userId: client.userId })
				.where(and(eq(deviceCodes.userCode, userCode), isNull(deviceCodes.userId), gt(deviceCodes.expiresAt, this.d.now())))
				.returning({ name: deviceCodes.name });
			if (row) return { state: "approved", name: row.name };
		}
		return { state: await failedTry(this.d, client, userCode) };
	}
}
