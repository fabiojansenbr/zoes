import type { Claims } from "../../../shared/jwt.ts";

export namespace GetAccountUseCaseTypes {
	export type Input = { claims: Claims };
	export type Output = { login: string; provider: string; created_at: Date };
}
