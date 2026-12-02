export const SESSION_TTL_SECONDS = 30 * 60;

export interface Session {
	uid: string;
	login: string;
	exp: number;
}
