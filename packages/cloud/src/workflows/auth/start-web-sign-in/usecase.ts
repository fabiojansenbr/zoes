import type { Deps } from "../../../shared/deps.ts";
import { randomSecret } from "../../../shared/secrets.ts";
import { CODE_TTL_SECONDS, seconds } from "../../../shared/time.ts";
import { callbackUrl, type SignInState } from "../../shared/concerns/sign-in-state.concern.ts";
import { normalizeUserCode } from "../../shared/concerns/user-code.concern.ts";
import type { StartWebSignInUseCaseTypes } from "./types.ts";

type Input = StartWebSignInUseCaseTypes.Input;
type Output = StartWebSignInUseCaseTypes.Output;

export class StartWebSignInUseCase {
	constructor(private readonly d: Deps) {}

	/** The nonce, kept in a cookie, ties the callback to the browser that started it. */
	async execute({ origin, code, selectAccount }: Input): Promise<Output> {
		const nonce = randomSecret();
		const state = await this.d.sealer.seal("state", { flow: "web", nonce, code: normalizeUserCode(code), exp: seconds(this.d.now()) + CODE_TTL_SECONDS } satisfies SignInState);
		return { url: this.d.github.authorizeUrl(callbackUrl(origin), state, selectAccount), nonce };
	}
}
