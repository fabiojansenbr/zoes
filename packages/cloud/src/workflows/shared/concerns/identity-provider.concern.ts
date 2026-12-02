import { type IdentityProvider, PROVIDER_NAMES, type ProviderName } from "../../../externals/identity-provider/identity-provider.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";

export function enabledProviders(d: Deps): ProviderName[] {
	return PROVIDER_NAMES.filter((name) => d.providers[name]);
}

/** @throws Refusal 404 when the provider has no secrets. */
export function identityProvider(d: Deps, name: ProviderName): IdentityProvider {
	const provider = d.providers[name];
	if (!provider) throw new Refusal(404, "not_found");
	return provider;
}
