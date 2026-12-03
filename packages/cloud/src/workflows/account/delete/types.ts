import type { Claims } from "../../../shared/jwt.ts";

export namespace DeleteAccountUseCaseTypes {
	export type Input = { claims: Claims };
	export type Output = void;
}
