import type { Deps } from "../../../shared/deps.ts";
import { CODE_TTL_SECONDS, seconds } from "../../../shared/time.ts";
import { callbackUrl, type SignInState } from "../../shared/concerns/sign-in-state.concern.ts";
import type { StartAppSignInUseCaseTypes } from "./types.ts";

type Input = StartAppSignInUseCaseTypes.Input;
type Output = StartAppSignInUseCaseTypes.Output;

export class StartAppSignInUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ origin, kind, name, challenge }: Input): Promise<Output> {
		const state = await this.d.sealer.seal("state", { flow: "app", kind, name, challenge, exp: seconds(this.d.now()) + CODE_TTL_SECONDS } satisfies SignInState);
		return this.d.github.authorizeUrl(callbackUrl(origin), state);
	}
}
