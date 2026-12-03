import { zValidator } from "@hono/zod-validator";
import { z } from "zod";

export const kind = z.enum(["desktop", "phone"]);

const printable = /^[^\p{Cc}\u061C\u200E\u200F\u2028\u2029\u202A-\u202E\u2066-\u2069]+$/u;

export const name = z.string().trim().min(1).max(100).regex(printable);

export const hostOs = z.string().trim().min(1).max(64).regex(printable);

export const secret = z.string().min(1).max(64);

export const valid = <T extends z.ZodType>(target: "json" | "query" | "form", schema: T) =>
	zValidator(target, schema, (result, c) => {
		if (!result.success) return c.json({ error: "invalid_request" }, 400);
	});
