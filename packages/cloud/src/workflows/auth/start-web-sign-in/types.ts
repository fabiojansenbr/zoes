export namespace StartWebSignInUseCaseTypes {
	export type Input = { origin: string; code: string | undefined };
	export type Output = { url: string; nonce: string };
}
