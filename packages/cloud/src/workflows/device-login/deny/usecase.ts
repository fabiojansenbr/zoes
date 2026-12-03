import { and, eq, gt, isNull } from "drizzle-orm";
import { deviceCodes } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { failedTry, refuseIfOutOfTries } from "../../shared/concerns/code-tries.concern.ts";
import { normalizeUserCode } from "../../shared/concerns/user-code.concern.ts";
import type { DenyDeviceUseCaseTypes } from "./types.ts";

type Input = DenyDeviceUseCaseTypes.Input;
type Output = DenyDeviceUseCaseTypes.Output;

export class DenyDeviceUseCase {
	constructor(private readonly d: Deps) {}

	/** Deleting the code ends the device's poll. A guess here counts as a wrong try, so a deny can't probe for codes. @throws {Refusal} 429 when out of wrong tries. */
	async execute({ code, ...client }: Input): Promise<Output> {
		await refuseIfOutOfTries(this.d, client);
		const userCode = normalizeUserCode(code);
		if (userCode) {
			const gone = await this.d.db
				.delete(deviceCodes)
				.where(and(eq(deviceCodes.userCode, userCode), isNull(deviceCodes.userId), gt(deviceCodes.expiresAt, this.d.now())))
				.returning({ userCode: deviceCodes.userCode });
			if (gone.length) return { state: "denied" };
		}
		return { state: await failedTry(this.d, client, userCode) };
	}
}
