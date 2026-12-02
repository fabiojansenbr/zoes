import { and, eq, gt, isNull } from "drizzle-orm";
import { deviceCodes } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { displayUserCode, normalizeUserCode } from "../../shared/concerns/user-code.concern.ts";
import type { FindPendingDeviceUseCaseTypes } from "./types.ts";

type Input = FindPendingDeviceUseCaseTypes.Input;
type Output = FindPendingDeviceUseCaseTypes.Output;

export class FindPendingDeviceUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ code }: Input): Promise<Output> {
		const userCode = normalizeUserCode(code);
		if (!userCode) return null;
		const [row] = await this.d.db
			.select({ name: deviceCodes.name, kind: deviceCodes.kind })
			.from(deviceCodes)
			.where(and(eq(deviceCodes.userCode, userCode), isNull(deviceCodes.userId), gt(deviceCodes.expiresAt, this.d.now())));
		return row ? { ...row, userCode, displayCode: displayUserCode(userCode) } : null;
	}
}
