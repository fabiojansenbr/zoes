export const CODE_TTL_SECONDS = 10 * 60;

export function seconds(d: Date): number {
	return Math.floor(d.getTime() / 1000);
}

export function later(d: Date, s: number): Date {
	return new Date(d.getTime() + s * 1000);
}
