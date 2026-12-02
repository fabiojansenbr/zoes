import { and, eq, gt, isNull } from "drizzle-orm";
import { deviceCodes } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { normalizeUserCode } from "../../shared/concerns/user-code.concern.ts";
import type { ApproveDeviceUseCaseTypes } from "./types.ts";

type Input = ApproveDeviceUseCaseTypes.Input;
type Output = ApproveDeviceUseCaseTypes.Output;

export class ApproveDeviceUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ userId, code }: Input): Promise<Output> {
		const userCode = normalizeUserCode(code);
		if (!userCode) return null;
		const [row] = await this.d.db
			.update(deviceCodes)
			.set({ userId })
			.where(and(eq(deviceCodes.userCode, userCode), isNull(deviceCodes.userId), gt(deviceCodes.expiresAt, this.d.now())))
			.returning({ name: deviceCodes.name });
		return row ?? null;
	}
}
