import { Schema } from "effect";

/** The Boat account and machine verbs, for owner conns only. */
export const CAP_BOAT = "boat.v1";

/** An error code: a Boat sign-in that didn't finish, or can't start. */
export const CODE_BOAT_SIGNIN = "boat_signin";
/** An error code: the verb needs something the user didn't allow when signing in with Boat. */
export const CODE_BOAT_SCOPE = "boat_scope";
/** An error code: the vendor login on a host couldn't start. */
export const CODE_AGENT_LOGIN = "agent_login";
/** An error code: the verb needs a Boat account and none is connected. */
export const CODE_NO_BOAT = "boat_not_connected";

/** large and xlarge need a bigger Boat plan. */
export const BoatSize = Schema.Literal("small", "default", "large", "xlarge");

/** The agents whose own login can run on a host. */
export const AgentLoginProvider = Schema.Literal("claude", "codex");

export const BoatClient = [
  Schema.Struct({ type: Schema.Literal("boat.status"), id: Schema.String }),
  /** Answered with `boat.signin` and its address to open in a browser; ends in a `boat.account` push, or an error with this id. */
  Schema.Struct({ type: Schema.Literal("boat.signin"), id: Schema.String }),
  /** Answered with an ack. */
  Schema.Struct({ type: Schema.Literal("boat.signin.cancel"), id: Schema.String }),
  Schema.Struct({ type: Schema.Literal("boat.disconnect"), id: Schema.String }),
  /** Answered with host.update once the machine exists; it installs and connects by itself. */
  Schema.Struct({ type: Schema.Literal("boat.create"), id: Schema.String, name: Schema.NonEmptyString, size: Schema.optional(BoatSize), archiveDir: Schema.optional(Schema.String) }),
  Schema.Struct({ type: Schema.Literal("host.wake"), id: Schema.String, hostId: Schema.NonEmptyString }),
  Schema.Struct({ type: Schema.Literal("host.sleep"), id: Schema.String, hostId: Schema.NonEmptyString }),
  /** Answered with `host.agent_login` and its address; ends in a `host.agent_login.done` push. One per host; a new one replaces the old. */
  Schema.Struct({ type: Schema.Literal("host.agent_login"), id: Schema.String, hostId: Schema.NonEmptyString, provider: AgentLoginProvider }),
  /** Answered with an ack; the login's `host.agent_login.done` says it was cancelled. */
  Schema.Struct({ type: Schema.Literal("host.agent_login.cancel"), id: Schema.String, hostId: Schema.NonEmptyString }),
] as const;

export const BoatServer = [
  /** `plan`, `balance` (dollars) and `account` (its name) are set while connected; `trial` is Boat's free trial. Also pushed, without an id, when a sign-in finishes. */
  Schema.Struct({
    type: Schema.Literal("boat.account"),
    id: Schema.optional(Schema.String),
    connected: Schema.Boolean,
    plan: Schema.optional(Schema.String),
    balance: Schema.optional(Schema.Number),
    account: Schema.optional(Schema.String),
    trial: Schema.optional(Schema.Boolean),
  }),
  /** The address to open in a browser to sign in with Boat; it works for 15 minutes. */
  Schema.Struct({ type: Schema.Literal("boat.signin"), id: Schema.String, url: Schema.String }),
  /** The address that signs the provider in on the host, once opened in a browser on this machine. */
  Schema.Struct({ type: Schema.Literal("host.agent_login"), id: Schema.String, hostId: Schema.String, provider: AgentLoginProvider, url: Schema.String }),
  /** The login on a host ended; `message` says why when it didn't work. */
  Schema.Struct({
    type: Schema.Literal("host.agent_login.done"),
    hostId: Schema.String,
    provider: AgentLoginProvider,
    ok: Schema.Boolean,
    message: Schema.optional(Schema.String),
  }),
] as const;
