import { Schema } from "effect";
import { Access } from "./launch.js";

/** The Software house: team.create, team.reset, team.delete (owner conns only) and team.list. */
export const CAP_BOTS = "bots.v1";

export const TeamId = Schema.String.pipe(Schema.pattern(/^team-[a-z0-9-]{1,32}$/));

/** A session's Software house role, the name a client shows for it, and the Team it works for. */
export const Bot = Schema.Struct({ role: Schema.String, name: Schema.String, team: Schema.optional(Schema.String) });
export type Bot = typeof Bot.Type;

/** A Software house working for one project. `pm` and `terminalId` are its PM's current session, absent while the first one starts. */
export const Team = Schema.Struct({
  id: TeamId,
  project: Schema.String,
  kind: Schema.Literal("software-house"),
  pm: Schema.optional(Schema.String),
  terminalId: Schema.optional(Schema.String),
  createdAt: Schema.Number,
});
export type Team = typeof Team.Type;

/**
 * A create without a project makes a Scratch for the Team. `access` is its PM's, auto when absent. A project has one
 * Team: a create on a project that has one is refused with `error{code:"team_exists"}`.
 */
export const TeamClient = [
  Schema.Struct({
    type: Schema.Literal("team.create"),
    id: Schema.String,
    teamId: TeamId,
    project: Schema.optional(Schema.String),
    access: Schema.optional(Access),
  }),
  Schema.Struct({ type: Schema.Literal("team.reset"), id: Schema.String, teamId: TeamId, access: Schema.optional(Access) }),
  Schema.Struct({ type: Schema.Literal("team.delete"), id: Schema.String, teamId: TeamId }),
] as const;

export const TeamServer = [Schema.Struct({ type: Schema.Literal("team.list"), teams: Schema.Array(Team) })] as const;
