export namespace HandleGithubCallbackUseCaseTypes {
	export type Input = { origin: string; code: string; state: string; nonce: string | undefined };
	export type Output = { flow: "app"; location: string } | { flow: "web"; session: string; code: string | null };
}
