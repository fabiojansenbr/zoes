import type { Deps } from "../../../shared/deps.ts";
import { randomSecret } from "../../../shared/secrets.ts";
import { CODE_TTL_SECONDS, seconds } from "../../../shared/time.ts";
import { identityProvider } from "../../shared/concerns/identity-provider.concern.ts";
import { callbackUrl, type SignInState } from "../../shared/concerns/sign-in-state.concern.ts";
import type { StartAppSignInUseCaseTypes } from "./types.ts";

type Input = StartAppSignInUseCaseTypes.Input;
type Output = StartAppSignInUseCaseTypes.Output;

export class StartAppSignInUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ provider, origin, kind, name, challenge }: Input): Promise<Output> {
		const { provider: idp } = identityProvider(this.d, provider);
		const nonce = randomSecret();
		const state = await this.d.sealer.seal("state", { provider, flow: "app", kind, name, challenge, nonce, exp: seconds(this.d.now()) + CODE_TTL_SECONDS } satisfies SignInState);
		return idp.authorizeUrl({ redirectUri: callbackUrl(origin, provider), state, nonce });
	}
}
