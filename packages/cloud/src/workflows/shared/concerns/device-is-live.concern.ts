import { and, eq, isNull } from "drizzle-orm";
import { devices } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import type { Claims } from "../../../shared/jwt.ts";

/** A signed-out device's access token still verifies for up to 15 minutes elsewhere; the api itself refuses it at once. */
export async function deviceIsLive(d: Deps, c: Claims): Promise<boolean> {
	const live = await d.db
		.select({ id: devices.id })
		.from(devices)
		.where(and(eq(devices.id, c.dev), eq(devices.userId, c.sub), isNull(devices.revokedAt)));
	return live.length > 0;
}
