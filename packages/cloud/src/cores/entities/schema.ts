import { sql } from "drizzle-orm";
import { type AnyPgColumn, check, index, integer, jsonb, pgTable, primaryKey, smallint, text, timestamp, uniqueIndex, uuid } from "drizzle-orm/pg-core";

const at = (name: string) => timestamp(name, { withTimezone: true, mode: "date" });

export const users = pgTable("users", {
	id: uuid("id").primaryKey().defaultRandom(),
	createdAt: at("created_at").notNull(),
});

export const identities = pgTable(
	"identities",
	{
		provider: text("provider").notNull(),
		subject: text("subject").notNull(),
		userId: uuid("user_id")
			.notNull()
			.references(() => users.id, { onDelete: "cascade" }),
		login: text("login").notNull(),
		email: text("email"),
	},
	(t) => [primaryKey({ columns: [t.provider, t.subject] }), index("identities_user_id").on(t.userId)],
);

export const devices = pgTable(
	"devices",
	{
		id: uuid("id").primaryKey().defaultRandom(),
		userId: uuid("user_id")
			.notNull()
			.references(() => users.id, { onDelete: "cascade" }),
		kind: text("kind", { enum: ["desktop", "phone"] }).notNull(),
		name: text("name").notNull(),
		refreshHash: text("refresh_hash").notNull().unique(),
		createdAt: at("created_at").notNull(),
		lastSeenAt: at("last_seen_at").notNull(),
		revokedAt: at("revoked_at"),
		revokedBy: uuid("revoked_by").references((): AnyPgColumn => devices.id, { onDelete: "set null" }),
	},
	(t) => [check("devices_kind", sql`${t.kind} IN ('desktop', 'phone')`), index("devices_user_id").on(t.userId)],
);

export const machines = pgTable(
	"machines",
	{
		userId: uuid("user_id")
			.notNull()
			.references(() => users.id, { onDelete: "cascade" }),
		hostId: text("host_id").notNull(),
		deviceId: uuid("device_id")
			.notNull()
			.references(() => devices.id, { onDelete: "cascade" }),
		name: text("name").notNull(),
		publicKey: text("public_key").notNull(),
		addresses: jsonb("addresses").$type<string[]>().notNull(),
		os: text("os"),
		route: text("route", { enum: ["network", "relay"] }),
		relaySlot: smallint("relay_slot"),
		updatedAt: at("updated_at").notNull(),
	},
	(t) => [
		primaryKey({ columns: [t.userId, t.hostId] }),
		index("machines_device_id").on(t.deviceId),
		uniqueIndex("machines_user_relay_slot").on(t.userId, t.relaySlot),
		check("machines_route", sql`${t.route} IN ('network', 'relay')`),
		check("machines_relay_slot", sql`${t.relaySlot} IN (1, 2)`),
		check("machines_relay_slot_matches_route", sql`(${t.route} IS NOT DISTINCT FROM 'relay') = (${t.relaySlot} IS NOT NULL)`),
	],
);

export const signIns = pgTable(
	"sign_ins",
	{
		codeHash: text("code_hash").primaryKey(),
		challenge: text("challenge").notNull(),
		kind: text("kind", { enum: ["desktop", "phone"] }).notNull(),
		name: text("name").notNull(),
		userId: uuid("user_id")
			.notNull()
			.references(() => users.id, { onDelete: "cascade" }),
		expiresAt: at("expires_at").notNull(),
	},
	(t) => [check("sign_ins_kind", sql`${t.kind} IN ('desktop', 'phone')`)],
);

export const deviceCodes = pgTable(
	"device_codes",
	{
		deviceHash: text("device_hash").primaryKey(),
		userCode: text("user_code").notNull().unique(),
		kind: text("kind", { enum: ["desktop", "phone"] }).notNull(),
		name: text("name").notNull(),
		userId: uuid("user_id").references(() => users.id, { onDelete: "cascade" }),
		expiresAt: at("expires_at").notNull(),
		usedAt: at("used_at"),
	},
	(t) => [check("device_codes_kind", sql`${t.kind} IN ('desktop', 'phone')`)],
);

export const codeTries = pgTable(
	"code_tries",
	{
		key: text("key").notNull(),
		windowStart: at("window_start").notNull(),
		count: integer("count").notNull(),
	},
	(t) => [primaryKey({ columns: [t.key, t.windowStart] }), index("code_tries_window_start").on(t.windowStart)],
);
