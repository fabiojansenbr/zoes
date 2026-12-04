import { eq } from "drizzle-orm";
import { users } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";

/** A browser session outlives its account by up to 30 minutes, so it is checked on every request. */
export async function userExists(d: Deps, userId: string): Promise<boolean> {
	const rows = await d.db.select({ id: users.id }).from(users).where(eq(users.id, userId));
	return rows.length > 0;
}
