import { lt } from "drizzle-orm";
import { deviceCodes } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";
import { randomSecret, sha256Hex } from "../../../shared/secrets.ts";
import { CODE_TTL_SECONDS, later } from "../../../shared/time.ts";
import { displayUserCode, newUserCode } from "../../shared/concerns/user-code.concern.ts";
import type { StartDeviceLoginUseCaseTypes } from "./types.ts";

type Input = StartDeviceLoginUseCaseTypes.Input;
type Output = StartDeviceLoginUseCaseTypes.Output;

const POLL_INTERVAL_SECONDS = 5;
/** Expired and used codes stay this long, so a page can say a code expired rather than that it never existed. */
const KEEP_SPENT_CODES_SECONDS = 60 * 60;

export class StartDeviceLoginUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ origin, name }: Input): Promise<Output> {
		const deviceCode = randomSecret();
		const deviceHash = await sha256Hex(deviceCode);
		await this.d.db.delete(deviceCodes).where(lt(deviceCodes.expiresAt, later(this.d.now(), -KEEP_SPENT_CODES_SECONDS)));
		for (let attempt = 0; attempt < 3; attempt++) {
			const userCode = newUserCode();
			if (await this.#reserve(deviceHash, userCode, name)) {
				return {
					device_code: deviceCode,
					user_code: displayUserCode(userCode),
					verification_uri: `${origin}/device`,
					verification_uri_complete: `${origin}/device?code=${displayUserCode(userCode)}`,
					interval: POLL_INTERVAL_SECONDS,
					expires_in: CODE_TTL_SECONDS,
				};
			}
		}
		throw new Refusal(503, "try_again");
	}

	async #reserve(deviceHash: string, userCode: string, name: string): Promise<boolean> {
		const inserted = await this.d.db
			.insert(deviceCodes)
			.values({ deviceHash, userCode, kind: "desktop", name, expiresAt: later(this.d.now(), CODE_TTL_SECONDS) })
			.onConflictDoNothing({ target: deviceCodes.userCode })
			.returning({ userCode: deviceCodes.userCode });
		return inserted.length > 0;
	}
}
