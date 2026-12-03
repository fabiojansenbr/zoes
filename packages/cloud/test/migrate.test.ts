import { drizzle } from "drizzle-orm/pglite";
import { migrate } from "drizzle-orm/pglite/migrator";
import { expect, it } from "vitest";
import { migrationsFolder } from "../scripts/migrate.ts";
import { migratedDatabase } from "./harness.ts";

it("records each migration it applies, so running again does nothing", async () => {
	const pg = await migratedDatabase();
	await migrate(drizzle(pg), { migrationsFolder });
	expect((await pg.query("SELECT hash FROM drizzle.__drizzle_migrations")).rows).toHaveLength(3);
});

it("sells no plan", async () => {
	const pg = await migratedDatabase();
	const cols = (await pg.query<{ column_name: string }>("SELECT column_name FROM information_schema.columns WHERE table_name = 'users'")).rows;
	expect(cols.map((c) => c.column_name).sort()).toEqual(["created_at", "id"]);
});

it("refuses a kind outside the known ones", async () => {
	const pg = await migratedDatabase();
	const [u] = (await pg.query<{ id: string }>("INSERT INTO users (created_at) VALUES (now()) RETURNING id")).rows;
	await expect(pg.query("INSERT INTO devices (user_id, kind, name, refresh_hash, created_at, last_seen_at) VALUES ($1, 'tablet', 'x', 'h', now(), now())", [u!.id])).rejects.toThrow(/check/);
});

it("deletes everything of a user when the user goes", async () => {
	const pg = await migratedDatabase();
	const [u] = (await pg.query<{ id: string }>("INSERT INTO users (created_at) VALUES (now()) RETURNING id")).rows;
	await pg.query("INSERT INTO identities (provider, subject, user_id, login) VALUES ('github', '1', $1, 'ada')", [u!.id]);
	const [d] = (await pg.query<{ id: string }>("INSERT INTO devices (user_id, kind, name, refresh_hash, created_at, last_seen_at) VALUES ($1, 'desktop', 'x', 'h', now(), now()) RETURNING id", [u!.id])).rows;
	await pg.query("INSERT INTO machines (user_id, host_id, device_id, name, public_key, addresses, updated_at) VALUES ($1, 'h1', $2, 'm', 'k', '[]', now())", [u!.id, d!.id]);
	await pg.query("DELETE FROM users");
	for (const t of ["identities", "devices", "machines"]) expect((await pg.query(`SELECT 1 FROM ${t}`)).rows).toHaveLength(0);
});
