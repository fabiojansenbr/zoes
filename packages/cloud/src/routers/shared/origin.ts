import type { Deps } from "../../shared/deps.ts";

export const origin = (url: string) => new URL(url).origin;

export const issuer = (d: Deps, url: string) => d.apiOrigin ?? origin(url);
