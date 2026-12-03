import { lte } from "drizzle-orm";
import { signIns } from "../../../cores/entities/schema.ts";
import { Refusal } from "../../../shared/errors.ts";
import type { Deps } from "../../../shared/deps.ts";
import { randomSecret, sha256Hex } from "../../../shared/secrets.ts";
import { CODE_TTL_SECONDS, later, seconds } from "../../../shared/time.ts";
import { identityProvider } from "../../shared/concerns/identity-provider.concern.ts";
import { findOrCreateUser } from "../../shared/concerns/find-or-create-user.concern.ts";
import { type Session, SESSION_TTL_SECONDS } from "../../shared/concerns/session.concern.ts";
import { callbackUrl, type SignInState } from "../../shared/concerns/sign-in-state.concern.ts";
import type { HandleSignInCallbackUseCaseTypes } from "./types.ts";

type Input = HandleSignInCallbackUseCaseTypes.Input;
type Output = HandleSignInCallbackUseCaseTypes.Output;

const APP_REDIRECT = "zoes://auth";

/** The provider's own error code goes on the page, so only a plain one does. */
function reasonOf(error: string | undefined, code: string | undefined): string {
	if (error === undefined) return code ? "refused" : "no_code";
	return /^[A-Za-z0-9_.-]{1,64}$/.test(error) ? error : "failed";
}

export class HandleSignInCallbackUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ provider, origin, code, error, state: sealed, nonce, profile }: Input): Promise<Output> {
		const { provider: idp } = identityProvider(this.d, provider);
		const state = await this.d.sealer.open<SignInState>("state", sealed, this.d.now());
		if (!state || state.provider !== provider) throw new Refusal(400, "invalid_state");
		if (state.flow === "web" && nonce !== state.nonce) throw new Refusal(400, "invalid_state");
		const identity = error === undefined && code ? await idp.identify({ code, redirectUri: callbackUrl(origin, provider), nonce: state.nonce, profile }) : null;
		if (!identity) {
			// An app flow has no page to show, so it keeps answering with the refusal.
			if (state.flow === "app") throw new Refusal(400, `${provider}_refused`);
			return { flow: "failed", provider, code: state.code, reason: reasonOf(error, code) };
		}
		const now = this.d.now();
		const { userId, login } = await findOrCreateUser(this.d.db, provider, identity, now);
		if (state.flow === "web") {
			return { flow: "web", code: state.code, session: await this.d.sealer.seal("session", { uid: userId, login, provider, exp: seconds(now) + SESSION_TTL_SECONDS } satisfies Session) };
		}
		return { flow: "app", location: await this.#issueAppCode(state, userId, now) };
	}

	async #issueAppCode(state: Extract<SignInState, { flow: "app" }>, userId: string, now: Date): Promise<string> {
		const oneTime = randomSecret();
		await this.d.db.delete(signIns).where(lte(signIns.expiresAt, now));
		await this.d.db.insert(signIns).values({
			codeHash: await sha256Hex(oneTime),
			challenge: state.challenge,
			kind: state.kind,
			name: state.name,
			userId,
			expiresAt: later(now, CODE_TTL_SECONDS),
		});
		return `${APP_REDIRECT}?code=${oneTime}`;
	}
}
