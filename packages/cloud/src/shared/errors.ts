export class Refusal extends Error {
	constructor(
		readonly status: 400 | 401 | 403 | 404 | 503,
		readonly code: string,
	) {
		super(code);
	}
}
