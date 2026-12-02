import type { ProviderName } from "../../../externals/identity-provider/identity-provider.ts";
import type { Kind } from "../../../shared/jwt.ts";

export namespace StartAppSignInUseCaseTypes {
	export type Input = { provider: ProviderName; origin: string; kind: Kind; name: string; challenge: string };
	export type Output = string;
}
