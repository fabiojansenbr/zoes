import { eq } from "drizzle-orm";
import { identities, users } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";
import type { GetAccountUseCaseTypes } from "./types.ts";

type Input = GetAccountUseCaseTypes.Input;
type Output = GetAccountUseCaseTypes.Output;

export class GetAccountUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ claims }: Input): Promise<Output> {
		const [row] = await this.d.db
			.select({ login: identities.login, provider: identities.provider, createdAt: users.createdAt })
			.from(users)
			.innerJoin(identities, eq(identities.userId, users.id))
			.where(eq(users.id, claims.sub));
		if (!row) throw new Refusal(404, "not_found");
		return { login: row.login, provider: row.provider, created_at: row.createdAt };
	}
}
