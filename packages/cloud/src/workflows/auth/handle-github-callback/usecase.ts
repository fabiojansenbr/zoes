import { lte } from "drizzle-orm";
import { signIns } from "../../../cores/entities/schema.ts";
import { Refusal } from "../../../shared/errors.ts";
import type { Deps } from "../../../shared/deps.ts";
import { randomSecret, sha256Hex } from "../../../shared/secrets.ts";
import { CODE_TTL_SECONDS, later, seconds } from "../../../shared/time.ts";
import { findOrCreateUser } from "../../shared/concerns/find-or-create-user.concern.ts";
import { type Session, SESSION_TTL_SECONDS } from "../../shared/concerns/session.concern.ts";
import { callbackUrl, type SignInState } from "../../shared/concerns/sign-in-state.concern.ts";
import type { HandleGithubCallbackUseCaseTypes } from "./types.ts";

type Input = HandleGithubCallbackUseCaseTypes.Input;
type Output = HandleGithubCallbackUseCaseTypes.Output;

const APP_REDIRECT = "zoes://auth";

export class HandleGithubCallbackUseCase {
	constructor(private readonly d: Deps) {}

	async execute({ origin, code, state: sealed, nonce }: Input): Promise<Output> {
		const state = await this.d.sealer.open<SignInState>("state", sealed, this.d.now());
		if (!state) throw new Refusal(400, "invalid_state");
		if (state.flow === "web" && nonce !== state.nonce) throw new Refusal(400, "invalid_state");
		const token = await this.d.github.exchange(code, callbackUrl(origin));
		if (!token) throw new Refusal(400, "github_refused");
		const user = await this.d.github.user(token);
		const now = this.d.now();
		const userId = await findOrCreateUser(this.d.db, user, now);
		if (state.flow === "web") {
			return { flow: "web", code: state.code, session: await this.d.sealer.seal("session", { uid: userId, login: user.login, exp: seconds(now) + SESSION_TTL_SECONDS } satisfies Session) };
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
