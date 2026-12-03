import { and, eq, isNotNull } from "drizzle-orm";
import { machines } from "../../../cores/entities/schema.ts";
import type { Deps } from "../../../shared/deps.ts";
import { Refusal } from "../../../shared/errors.ts";
import { lockAccount } from "../../shared/concerns/account-lock.concern.ts";
import { RELAY_SLOTS, relayHolders } from "../../shared/concerns/relay-slots.concern.ts";
import type { SetRouteUseCaseTypes } from "./types.ts";

type Input = SetRouteUseCaseTypes.Input;
type Output = SetRouteUseCaseTypes.Output;

export class SetRouteUseCase {
	constructor(private readonly d: Deps) {}

	/**
	 * The account's lock makes requests for one account run one at a time, so two can't take the same free slot.
	 * The unique index on `(user_id, relay_slot)` stays as the backstop.
	 * @throws {Refusal} 404 for a machine the account doesn't have, 409 `relay_full` when no slot can be had.
	 */
	async execute({ claims, hostId, route, from }: Input): Promise<Output> {
		if (await this.#apply(claims.sub, hostId, route, from)) return;
		throw new Refusal(409, "relay_full", { relay: await relayHolders(this.d.db, claims.sub) });
	}

	/** False when the machine asked for relay and no slot could be had; nothing has changed then. */
	#apply(userId: string, hostId: string, route: Input["route"], from: string | undefined): Promise<boolean> {
		return this.d.db.transaction(async (tx) => {
			await lockAccount(tx, userId);
			const mine = (host: string) => and(eq(machines.userId, userId), eq(machines.hostId, host));
			const [machine] = await tx.select({ slot: machines.relaySlot }).from(machines).where(mine(hostId));
			if (!machine) throw new Refusal(404, "not_found");
			if (route === "network") {
				await tx.update(machines).set({ route: "network", relaySlot: null }).where(mine(hostId));
				return true;
			}
			if (machine.slot !== null) return true;
			const holders = await tx
				.select({ hostId: machines.hostId, slot: machines.relaySlot })
				.from(machines)
				.where(and(eq(machines.userId, userId), isNotNull(machines.relaySlot)));
			const source = from === undefined ? undefined : holders.find((h) => h.hostId === from);
			const slot = from === undefined ? RELAY_SLOTS.find((s) => !holders.some((h) => h.slot === s)) : source?.slot;
			if (slot == null) return false;
			if (source) await tx.update(machines).set({ route: null, relaySlot: null }).where(mine(source.hostId));
			await tx.update(machines).set({ route: "relay", relaySlot: slot }).where(mine(hostId));
			return true;
		});
	}
}
