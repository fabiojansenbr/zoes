export namespace StartWebSignInUseCaseTypes {
	export type Input = { origin: string; code: string | undefined; selectAccount: boolean };
	export type Output = { url: string; nonce: string };
}
