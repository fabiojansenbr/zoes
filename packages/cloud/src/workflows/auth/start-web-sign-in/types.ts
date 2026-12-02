import type { ProviderName } from "../../../externals/identity-provider/identity-provider.ts";

export namespace StartWebSignInUseCaseTypes {
	/** `provider` is undefined when the visitor hasn't chosen one. */
	export type Input = { provider: ProviderName | undefined; origin: string; code: string | undefined };
	export type Output = { choose: ProviderName[] } | { provider: ProviderName; url: string; nonce: string };
}
