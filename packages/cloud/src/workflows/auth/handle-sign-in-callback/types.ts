import type { ProviderName } from "../../../externals/identity-provider/identity-provider.ts";

export namespace HandleSignInCallbackUseCaseTypes {
	export type Input = { provider: ProviderName; origin: string; code: string; state: string; nonce: string | undefined; profile: string | undefined };
	export type Output = { flow: "app"; location: string } | { flow: "web"; session: string; code: string | null };
}
