import type { ProviderName } from "../../../externals/identity-provider/identity-provider.ts";

export namespace HandleSignInCallbackUseCaseTypes {
	export type Input = { provider: ProviderName; origin: string; code: string | undefined; error: string | undefined; state: string; nonce: string | undefined; profile: string | undefined };
	export type Output = { flow: "app"; location: string } | { flow: "web"; session: string; code: string | null }
		| { flow: "failed"; provider: ProviderName; code: string | null; reason: string };
}
