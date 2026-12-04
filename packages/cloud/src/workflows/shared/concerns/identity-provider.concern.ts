import { type IdentityProvider, isProviderName, PROVIDER_NAMES, type ProviderName } from "../../../externals/identity-provider/identity-provider.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";

export function enabledProviders(d: Deps): ProviderName[] {
	return PROVIDER_NAMES.filter((name) => d.providers[name]);
}

/** @throws Refusal 404 when the name is unknown or the provider has no secrets. */
export function identityProvider(d: Deps, name: string | undefined): { name: ProviderName; provider: IdentityProvider } {
	const provider = isProviderName(name) ? d.providers[name] : undefined;
	if (!provider || !isProviderName(name)) throw new Refusal(404, "not_found");
	return { name, provider };
}
