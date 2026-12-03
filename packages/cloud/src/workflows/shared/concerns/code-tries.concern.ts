import { and, eq, inArray, lt, sql } from "drizzle-orm";
import { codeTries, deviceCodes } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";
import { sha256Hex } from "../../../shared/secrets.ts";

export const WRONG_TRIES_LIMIT = 10;
const WINDOW_MS = 10 * 60 * 1000;

/** `ip` is `CF-Connecting-IP`. Requests without it share one bucket, so leaving the header out never escapes the limit. */
export interface TryingClient {
	ip: string | null;
	userId: string;
}

const windowStart = (now: Date) => new Date(Math.floor(now.getTime() / WINDOW_MS) * WINDOW_MS);

async function keysOf(c: TryingClient): Promise<string[]> {
	return [`ip:${await sha256Hex(c.ip ?? "")}`, `account:${c.userId}`];
}

export async function refuseIfOutOfTries(d: Deps, c: TryingClient): Promise<void> {
	const rows = await d.db
		.select({ count: codeTries.count })
		.from(codeTries)
		.where(and(inArray(codeTries.key, await keysOf(c)), eq(codeTries.windowStart, windowStart(d.now()))));
	if (rows.some((r) => r.count >= WRONG_TRIES_LIMIT)) throw new Refusal(429, "too_many_tries");
}

/** Counts the try against the client, then says why the code isn't waiting: it expired or was used, or it was never issued. */
export async function failedTry(d: Deps, c: TryingClient, userCode: string | null): Promise<"expired" | "wrong"> {
	const now = d.now();
	const start = windowStart(now);
	await d.db
		.insert(codeTries)
		.values((await keysOf(c)).map((key) => ({ key, windowStart: start, count: 1 })))
		.onConflictDoUpdate({ target: [codeTries.key, codeTries.windowStart], set: { count: sql`${codeTries.count} + 1` } });
	await d.db.delete(codeTries).where(lt(codeTries.windowStart, start));
	if (!userCode) return "wrong";
	const [row] = await d.db.select({ userCode: deviceCodes.userCode }).from(deviceCodes).where(eq(deviceCodes.userCode, userCode));
	return row ? "expired" : "wrong";
}
