import type { ProviderName } from "../../../externals/identity-provider/identity-provider.ts";

export namespace StartWebSignInUseCaseTypes {
	export type Input = { provider: ProviderName | undefined; origin: string; code: string | undefined; selectAccount: boolean };
	export type Output = { choose: ProviderName[] } | { provider: ProviderName; url: string; nonce: string };
}
