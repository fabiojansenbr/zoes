import { sql } from "drizzle-orm";
import type { Db } from "../../../infra/database/db.ts";

type Tx = Pick<Db, "execute">;

/**
 * Workflows that change several of an account's machines queue here first, so they never wait on each other's row
 * locks in opposite orders. Released when the transaction ends.
 */
export async function lockAccount(tx: Tx, userId: string): Promise<void> {
	await tx.execute(sql`SELECT pg_advisory_xact_lock(hashtextextended(${userId}, 0))`);
}
