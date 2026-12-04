export namespace IssueAccessUseCaseTypes {
	export type Input = { issuer: string; refreshToken: string; audience: string };
	export type Output = { access_token: string; token_type: "Bearer"; expires_in: number };
}
