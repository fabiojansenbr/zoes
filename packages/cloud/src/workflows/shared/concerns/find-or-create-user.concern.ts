import { eq } from "drizzle-orm";
import { identities, users } from "../../../cores/entities/schema.ts";
import type { Identity, ProviderName } from "../../../externals/identity-provider/identity-provider.ts";
import type { Db } from "../../../infra/database/db.ts";

/**
 * Keyed on the provider and its subject. The same person signing in with two providers gets two users:
 * linking by email would hand an account to whoever later holds that address.
 */
export async function findOrCreateUser(db: Db, provider: ProviderName, identity: Identity, now: Date): Promise<{ userId: string; login: string }> {
	return db.transaction(async (tx) => {
		const fresh = crypto.randomUUID();
		await tx.insert(users).values({ id: fresh, createdAt: now });
		const [row] = await tx
			.insert(identities)
			.values({ provider, subject: identity.subject, userId: fresh, login: identity.login ?? identity.email ?? provider, email: identity.email })
			// A provider that gave no name this time (Apple sends it once) keeps the one it gave before.
			.onConflictDoUpdate({ target: [identities.provider, identities.subject], set: { email: identity.email, ...(identity.login ? { login: identity.login } : {}) } })
			.returning({ userId: identities.userId, login: identities.login });
		if (row!.userId !== fresh) await tx.delete(users).where(eq(users.id, fresh));
		return row!;
	});
}
