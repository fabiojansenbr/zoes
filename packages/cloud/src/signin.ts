import { and, eq, gt } from "drizzle-orm";
import type { Db } from "./db.ts";
import { CODE_TTL_SECONDS, type Deps, later, Refusal, seconds } from "./deps.ts";
import type { GitHubUser } from "./github.ts";
import type { Kind } from "./jwt.ts";
import { devices, identities, signIns, users } from "./schema.ts";
import { pkceChallenge, randomSecret, sha256Hex } from "./secrets.ts";

const APP_REDIRECT = "zoes://auth";
export const SESSION_TTL_SECONDS = 30 * 60;

type State = { flow: "app"; kind: Kind; name: string; challenge: string; exp: number } | { flow: "web"; nonce: string; code: string | null; exp: number };

export interface Session {
	uid: string;
	login: string;
	exp: number;
}

function callbackUrl(origin: string): string {
	return `${origin}/auth/github/callback`;
}

export async function appSignInUrl(d: Deps, origin: string, a: { kind: Kind; name: string; challenge: string }): Promise<string> {
	const state = await d.sealer.seal("state", { flow: "app", ...a, exp: seconds(d.now()) + CODE_TTL_SECONDS } satisfies State);
	return d.github.authorizeUrl(callbackUrl(origin), state);
}

/** The nonce, kept in a cookie, ties the callback to the browser that started it. */
export async function webSignIn(d: Deps, origin: string, code: string | null): Promise<{ url: string; nonce: string }> {
	const nonce = randomSecret();
	const state = await d.sealer.seal("state", { flow: "web", nonce, code, exp: seconds(d.now()) + CODE_TTL_SECONDS } satisfies State);
	return { url: d.github.authorizeUrl(callbackUrl(origin), state), nonce };
}

type Landing = { flow: "app"; location: string } | { flow: "web"; session: string; code: string | null };

export async function githubCallback(d: Deps, origin: string, a: { code: string; state: string; nonce: string | undefined }): Promise<Landing> {
	const state = await d.sealer.open<State>("state", a.state, d.now());
	if (!state) throw new Refusal(400, "invalid_state");
	if (state.flow === "web" && a.nonce !== state.nonce) throw new Refusal(400, "invalid_state");
	const token = await d.github.exchange(a.code, callbackUrl(origin));
	if (!token) throw new Refusal(400, "github_refused");
	const user = await d.github.user(token);
	const now = d.now();
	const userId = await findOrCreateUser(d.db, user, now);
	if (state.flow === "web") {
		return { flow: "web", code: state.code, session: await d.sealer.seal("session", { uid: userId, login: user.login, exp: seconds(now) + SESSION_TTL_SECONDS } satisfies Session) };
	}
	const oneTime = randomSecret();
	await d.db.insert(signIns).values({
		codeHash: await sha256Hex(oneTime),
		challenge: state.challenge,
		kind: state.kind,
		name: state.name,
		userId,
		expiresAt: later(now, CODE_TTL_SECONDS),
	});
	return { flow: "app", location: `${APP_REDIRECT}?code=${oneTime}` };
}

/** Keyed on GitHub's numeric id, which never changes hands, unlike a login or an email. */
async function findOrCreateUser(db: Db, user: GitHubUser, now: Date): Promise<string> {
	return db.transaction(async (tx) => {
		const fresh = crypto.randomUUID();
		await tx.insert(users).values({ id: fresh, createdAt: now });
		const [identity] = await tx
			.insert(identities)
			.values({ provider: "github", subject: String(user.id), userId: fresh, login: user.login, email: user.email })
			.onConflictDoUpdate({ target: [identities.provider, identities.subject], set: { login: user.login, email: user.email } })
			.returning({ userId: identities.userId });
		if (identity!.userId !== fresh) await tx.delete(users).where(eq(users.id, fresh));
		return identity!.userId;
	});
}

export async function exchangeCode(d: Deps, code: string, verifier: string): Promise<{ refresh_token: string; device_id: string }> {
	const refresh = randomSecret();
	const [codeHash, challenge, refreshHash] = await Promise.all([sha256Hex(code), pkceChallenge(verifier), sha256Hex(refresh)]);
	const now = d.now();
	const device = await d.db.transaction(async (tx) => {
		// Reading and deleting the code in one statement means a second exchange finds nothing, even a concurrent one.
		const [signIn] = await tx
			.delete(signIns)
			.where(and(eq(signIns.codeHash, codeHash), eq(signIns.challenge, challenge), gt(signIns.expiresAt, now)))
			.returning();
		if (!signIn) return null;
		const [row] = await tx
			.insert(devices)
			.values({ userId: signIn.userId, kind: signIn.kind, name: signIn.name, refreshHash, createdAt: now, lastSeenAt: now })
			.returning({ id: devices.id });
		return row!;
	});
	if (!device) throw new Refusal(400, "invalid_grant");
	return { refresh_token: refresh, device_id: device.id };
}
