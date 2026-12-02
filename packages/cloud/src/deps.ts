import type { Db } from "./db.ts";
import type { GitHub } from "./github.ts";
import type { SigningKeys } from "./jwt.ts";
import type { Sealer } from "./secrets.ts";

export interface Deps {
	db: Db;
	now: () => Date;
	github: GitHub;
	keys: SigningKeys;
	sealer: Sealer;
}

export class Refusal extends Error {
	constructor(
		readonly status: 400 | 401 | 403 | 404 | 503,
		readonly code: string,
	) {
		super(code);
	}
}

export const CODE_TTL_SECONDS = 10 * 60;

export function seconds(d: Date): number {
	return Math.floor(d.getTime() / 1000);
}

export function later(d: Date, s: number): Date {
	return new Date(d.getTime() + s * 1000);
}
