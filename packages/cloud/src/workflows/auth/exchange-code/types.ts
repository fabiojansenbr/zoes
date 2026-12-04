export namespace ExchangeCodeUseCaseTypes {
	export type Input = { code: string; verifier: string };
	export type Output = { refresh_token: string; device_id: string };
}
