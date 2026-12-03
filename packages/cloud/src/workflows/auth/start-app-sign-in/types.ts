import type { Kind } from "../../../shared/jwt.ts";

export namespace StartAppSignInUseCaseTypes {
	export type Input = { origin: string; kind: Kind; name: string; challenge: string };
	export type Output = string;
}
