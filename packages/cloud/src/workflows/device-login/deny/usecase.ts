import { and, eq, gt, isNull } from "drizzle-orm";
import { deviceCodes } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { giveBackTry, takeTry, whyNotWaiting } from "../../shared/concerns/code-tries.concern.ts";
import { normalizeUserCode } from "../../shared/concerns/user-code.concern.ts";
import type { DenyDeviceUseCaseTypes } from "./types.ts";

type Input = DenyDeviceUseCaseTypes.Input;
type Output = DenyDeviceUseCaseTypes.Output;

export class DenyDeviceUseCase {
	constructor(private readonly d: Deps) {}

	/** Deleting the code ends the device's poll. A guess here costs a try like any other, so a deny can't probe for codes. @throws {Refusal} 429 when out of wrong tries. */
	async execute({ code, ...client }: Input): Promise<Output> {
		const ticket = await takeTry(this.d, client);
		const userCode = normalizeUserCode(code);
		if (userCode) {
			const gone = await this.d.db
				.delete(deviceCodes)
				.where(and(eq(deviceCodes.userCode, userCode), isNull(deviceCodes.userId), gt(deviceCodes.expiresAt, this.d.now())))
				.returning({ userCode: deviceCodes.userCode });
			if (gone.length) {
				await giveBackTry(this.d, ticket);
				return { state: "denied" };
			}
		}
		return { state: await whyNotWaiting(this.d, userCode) };
	}
}
