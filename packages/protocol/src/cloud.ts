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

export const CloudMachine = Schema.Struct({
  hostId: Schema.String,
  name: Schema.String,
  publicKey: Schema.String,
  addresses: Schema.Array(Schema.String),
  updatedAt: Schema.Number,
});
export type CloudMachine = typeof CloudMachine.Type;

export const CloudClient = [
  Schema.Struct({ type: Schema.Literal("cloud.status", "cloud.cancel", "cloud.logout", "cloud.machines"), id: Schema.String }),
  Schema.Struct({ type: Schema.Literal("cloud.login"), id: Schema.String, api: Schema.optional(Schema.String) }),
] as const;

export const CloudServer = [
  /** Without an id, pushed whenever it changes. It never holds a token. */
  Schema.Struct({
    type: Schema.Literal("cloud.status"),
    id: Schema.optional(Schema.String),
    signedIn: Schema.Boolean,
    apiUrl: Schema.String,
    deviceId: Schema.String,
    pending: Schema.optional(CloudPending),
    error: Schema.optional(Schema.String),
  }),
  Schema.Struct({ type: Schema.Literal("cloud.login"), id: Schema.String, ...CloudPending.fields }),
  Schema.Struct({ type: Schema.Literal("cloud.machines"), id: Schema.String, machines: Schema.Array(CloudMachine) }),
] as const;
