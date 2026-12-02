import type { ProviderName } from "../../../externals/identity-provider/identity-provider.ts";

export namespace HandleSignInCallbackUseCaseTypes {
	/** `profile` is the extra field Apple posts with the code. */
	export type Input = { provider: ProviderName; origin: string; code: string; state: string; nonce: string | undefined; profile: string | undefined };
	export type Output = { flow: "app"; location: string } | { flow: "web"; session: string; code: string | null };
}
