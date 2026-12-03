import { and, asc, eq, isNotNull } from "drizzle-orm";
import { machines } from "../../../cores/entities/schema.ts";
import type { Db } from "../../../infra/database/db.ts";

export const RELAY_SLOTS = [1, 2] as const;

/** Host ids on the account's relay slots, in slot order. */
export async function relayHolders(db: Pick<Db, "select">, userId: string): Promise<string[]> {
	const rows = await db
		.select({ hostId: machines.hostId })
		.from(machines)
		.where(and(eq(machines.userId, userId), isNotNull(machines.relaySlot)))
		.orderBy(asc(machines.relaySlot));
	return rows.map((r) => r.hostId);
}
