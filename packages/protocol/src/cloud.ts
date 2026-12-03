import { Schema } from "effect";

/** The cloud account verbs and the `cloud.status` push, for this Mac's own desktop only. */
export const CAP_CLOUD = "cloud.v1";

/** A sign-in waiting for its code to be approved. `expiresAt` is Unix ms. */
export const CloudPending = Schema.Struct({
  userCode: Schema.String,
  verificationUri: Schema.String,
  verificationUriComplete: Schema.optional(Schema.String),
  expiresAt: Schema.Number,
});
export type CloudPending = typeof CloudPending.Type;

/** Who is signed in. `since` is Unix ms. */
export const CloudAccount = Schema.Struct({ login: Schema.String, provider: Schema.String, since: Schema.Number });
export type CloudAccount = typeof CloudAccount.Type;

/** Another device signed this one out: `by` is its name, null when the device signed itself out. `at` is Unix ms. */
export const CloudSignedOut = Schema.Struct({ by: Schema.NullOr(Schema.String), at: Schema.Number });
export type CloudSignedOut = typeof CloudSignedOut.Type;

export const CloudRoute = Schema.Literal("network", "relay");
export type CloudRoute = typeof CloudRoute.Type;

/** `updatedAt` and `lastSeenAt` are Unix ms; `route` is null until one is chosen. */
export const CloudMachine = Schema.Struct({
  hostId: Schema.String,
  name: Schema.String,
  publicKey: Schema.String,
  addresses: Schema.Array(Schema.String),
  updatedAt: Schema.Number,
  os: Schema.optional(Schema.String),
  lastSeenAt: Schema.optional(Schema.Number),
  route: Schema.NullOr(CloudRoute),
});
export type CloudMachine = typeof CloudMachine.Type;

export const CloudRelay = Schema.Struct({ used: Schema.Number, limit: Schema.Number });
export type CloudRelay = typeof CloudRelay.Type;

/** A device signed in to the account. `lastSeenAt` is Unix ms. */
export const CloudDevice = Schema.Struct({
  id: Schema.String,
  kind: Schema.String,
  name: Schema.String,
  lastSeenAt: Schema.Number,
  current: Schema.Boolean,
});
export type CloudDevice = typeof CloudDevice.Type;

export const CloudClient = [
  Schema.Struct({
    type: Schema.Literal("cloud.status", "cloud.cancel", "cloud.logout", "cloud.machines", "cloud.deleteAccount", "cloud.devices"),
    id: Schema.String,
  }),
  Schema.Struct({ type: Schema.Literal("cloud.login"), id: Schema.String, api: Schema.optional(Schema.String) }),
  /** Replies with `cloud.machines`; `refused: "relay_full"` when no relay slot was free. */
  Schema.Struct({ type: Schema.Literal("cloud.route"), id: Schema.String, hostId: Schema.String, route: CloudRoute, from: Schema.optional(Schema.String) }),
  /** Replies with `cloud.devices`. */
  Schema.Struct({ type: Schema.Literal("cloud.revoke"), id: Schema.String, deviceId: Schema.String }),
] as const;

export const CloudServer = [
  /** Without an id, pushed whenever it changes. It never holds a token. An expired code is no error: it is just signed out. */
  Schema.Struct({
    type: Schema.Literal("cloud.status"),
    id: Schema.optional(Schema.String),
    signedIn: Schema.Boolean,
    apiUrl: Schema.String,
    deviceId: Schema.String,
    deviceName: Schema.String,
    pending: Schema.optional(CloudPending),
    error: Schema.optional(Schema.String),
    account: Schema.optional(CloudAccount),
    signedOut: Schema.optional(CloudSignedOut),
  }),
  Schema.Struct({ type: Schema.Literal("cloud.login"), id: Schema.String, ...CloudPending.fields }),
  Schema.Struct({
    type: Schema.Literal("cloud.machines"),
    id: Schema.String,
    machines: Schema.Array(CloudMachine),
    relay: CloudRelay,
    refused: Schema.optional(Schema.Literal("relay_full")),
  }),
  Schema.Struct({ type: Schema.Literal("cloud.devices"), id: Schema.String, devices: Schema.Array(CloudDevice) }),
] as const;
