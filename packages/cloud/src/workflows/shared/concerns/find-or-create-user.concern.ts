import { eq } from "drizzle-orm";
import { identities, users } from "../../../cores/entities/schema.ts";
import type { GitHubUser } from "../../../externals/github/github.ts";
import type { Db } from "../../../infra/database/db.ts";

/** Keyed on GitHub's numeric id, which never changes hands, unlike a login or an email. */
export async function findOrCreateUser(db: Db, user: GitHubUser, now: Date): Promise<string> {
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
