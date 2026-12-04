import { drizzle } from "drizzle-orm/node-postgres";
import type { PgDatabase, PgQueryResultHKT } from "drizzle-orm/pg-core";
import pg from "pg";

export type Db = PgDatabase<PgQueryResultHKT>;

/** One connection for one request; Hyperdrive pools them. */
export async function connect(connectionString: string): Promise<{ db: Db; close(): Promise<void> }> {
	const client = new pg.Client({ connectionString });
	await client.connect();
	return { db: drizzle(client), close: () => client.end() };
}
