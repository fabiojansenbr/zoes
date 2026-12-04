import { eq } from "drizzle-orm";
import { users } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { lockAccount } from "../../shared/concerns/account-lock.concern.ts";
import type { DeleteAccountUseCaseTypes } from "./types.ts";

type Input = DeleteAccountUseCaseTypes.Input;
type Output = DeleteAccountUseCaseTypes.Output;

export class DeleteAccountUseCase {
	constructor(private readonly d: Deps) {}

	/** Identities, devices, machines and codes go with the user by cascade. */
	async execute({ claims }: Input): Promise<Output> {
		await this.d.db.transaction(async (tx) => {
			await lockAccount(tx, claims.sub);
			await tx.delete(users).where(eq(users.id, claims.sub));
		});
	}
}
