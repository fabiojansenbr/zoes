import { fileURLToPath } from "node:url";
import { drizzle } from "drizzle-orm/node-postgres";
import { migrate } from "drizzle-orm/node-postgres/migrator";
import pg from "pg";

const MIGRATION_LOCK_ID = 7461001;

export const migrationsFolder = fileURLToPath(new URL("../migrations", import.meta.url));

if (import.meta.main) {
	const url = process.env.DATABASE_URL;
	if (!url) throw new Error("DATABASE_URL is not set");
	const client = new pg.Client({ connectionString: url });
	await client.connect();
	try {
		// Two deploys racing would otherwise both see a migration as pending.
		await client.query("SELECT pg_advisory_lock($1)", [MIGRATION_LOCK_ID]);
		await migrate(drizzle(client), { migrationsFolder });
		const { rows } = await client.query<{ n: string }>("SELECT count(*) AS n FROM drizzle.__drizzle_migrations");
		console.log(`migrations applied: ${rows[0]!.n}`);
	} finally {
		await client.end();
	}
}
