/** The URL schemes an app sign-in may return to: the release app's and the dev app's. */
export const APP_SCHEMES = ["zoes", "zoes-dev"] as const;

export type AppScheme = (typeof APP_SCHEMES)[number];

/** @throws when the value is not on the list, so a typo in the environment never becomes a redirect. */
export function appScheme(value: unknown): AppScheme {
	const found = APP_SCHEMES.find((s) => s === value);
	if (!found) throw new Error(`APP_SCHEME must be one of ${APP_SCHEMES.join(", ")}`);
	return found;
}
