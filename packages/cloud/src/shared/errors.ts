export class Refusal extends Error {
	constructor(
		readonly status: 400 | 401 | 403 | 404 | 409 | 429 | 503,
		readonly code: string,
		readonly extra: Record<string, unknown> = {},
	) {
		super(code);
	}
}
