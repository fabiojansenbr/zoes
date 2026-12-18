import { Schema } from "effect";

/** This machine shows its iOS Simulators and Android emulators, and those of its hosts, on a page pocketd serves. */
export const CAP_SIM = "sim.v1";

/** The client can show a device beside the chat of the agent using it, so it is told which one with `sim.show`. */
export const CAP_SIM_SHOW = "sim.show.v1";

export const SimClient = [Schema.Struct({ type: Schema.Literal("sim.open"), id: Schema.String })] as const;

export const SimServer = [
  /** The page that shows and drives the devices; its URL carries the token the page's requests need. */
  Schema.Struct({ type: Schema.Literal("sim.opened"), id: Schema.String, url: Schema.String }),
  /**
   * An agent opened a device. `hostId` is "" for one of the machine that sends this, else the id that machine knows its
   * host by. The page shows it at the hash `#host=<hostId>&device=<udid>`.
   */
  Schema.Struct({ type: Schema.Literal("sim.show"), agentId: Schema.String, hostId: Schema.String, udid: Schema.String }),
] as const;
