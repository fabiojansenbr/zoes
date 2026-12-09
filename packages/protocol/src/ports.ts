import { Schema } from "effect";

export const CAP_PORTS = "ports.v1";

/** A TCP port a process under one of pocketd's terminals listens on. */
export const Port = Schema.Struct({
  pid: Schema.Int,
  pgid: Schema.Int,
  port: Schema.Int,
  address: Schema.String,
  terminalId: Schema.String,
  cwd: Schema.String,
  argv: Schema.Array(Schema.String),
  /** Unix seconds. */
  startedAt: Schema.Int,
});
export type Port = typeof Port.Type;

export const PortsClient = [
  Schema.Struct({ type: Schema.Literal("ports.list"), id: Schema.String }),
  Schema.Struct({ type: Schema.Literal("port.stop"), id: Schema.String, pid: Schema.Int.pipe(Schema.positive()) }),
] as const;

export const PortsServer = [
  Schema.Struct({ type: Schema.Literal("ports.list"), id: Schema.optional(Schema.String), ports: Schema.Array(Port) }),
  Schema.Struct({ type: Schema.Literal("port.stopped"), id: Schema.String, pid: Schema.Int }),
] as const;
