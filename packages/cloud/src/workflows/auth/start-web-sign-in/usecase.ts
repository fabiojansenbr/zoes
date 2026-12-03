import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";
import { randomSecret } from "../../../shared/secrets.ts";
import { CODE_TTL_SECONDS, seconds } from "../../../shared/time.ts";
import { enabledProviders, identityProvider } from "../../shared/concerns/identity-provider.concern.ts";
import { callbackUrl, type SignInState } from "../../shared/concerns/sign-in-state.concern.ts";
import { normalizeUserCode } from "../../shared/concerns/user-code.concern.ts";
import type { StartWebSignInUseCaseTypes } from "./types.ts";

type Input = StartWebSignInUseCaseTypes.Input;
type Output = StartWebSignInUseCaseTypes.Output;

export class StartWebSignInUseCase {
	constructor(private readonly d: Deps) {}

	/** The nonce, kept in a cookie, ties the callback to the browser that started it. */
	async execute({ provider: chosen, origin, code, selectAccount }: Input): Promise<Output> {
		const enabled = enabledProviders(this.d);
		const provider = chosen ?? (enabled.length === 1 ? enabled[0] : undefined);
		if (!provider && enabled.length === 0) throw new Refusal(404, "not_found");
		if (!provider) return { choose: enabled };
		const { provider: idp } = identityProvider(this.d, provider);
		const nonce = randomSecret();
		const state = await this.d.sealer.seal("state", { provider, flow: "web", nonce, code: normalizeUserCode(code), exp: seconds(this.d.now()) + CODE_TTL_SECONDS } satisfies SignInState);
		return { provider, url: idp.authorizeUrl({ redirectUri: callbackUrl(origin, provider), state, nonce, selectAccount }), nonce };
	}
}
