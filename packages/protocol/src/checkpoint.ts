import { Schema } from "effect";

/** The server capability for turn checkpoints and rewinds. */
export const CAP_CHECKPOINTS = "checkpoint.v1";

const Seq = Schema.Int.pipe(Schema.positive());

/**
 * One chat turn's checkpoints: the work tree when its prompt (the user item at itemSeq) went out, and when the
 * turn ended. end is "" while the turn runs, or when its end couldn't be captured ("partial").
 */
export const Turn = Schema.Struct({
  itemSeq: Seq,
  top: Schema.String,
  start: Schema.String,
  end: Schema.String,
  files: Schema.Int,
  added: Schema.Int,
  removed: Schema.Int,
  status: Schema.Literal("captured", "partial"),
  at: Schema.Number,
});
export type Turn = typeof Turn.Type;

export const CheckpointClient = [
  Schema.Struct({ type: Schema.Literal("checkpoint.list"), id: Schema.String, agentId: Schema.NonEmptyString }),
  Schema.Struct({ type: Schema.Literal("checkpoint.preview"), id: Schema.String, agentId: Schema.NonEmptyString, itemSeq: Seq }),
  Schema.Struct({
    type: Schema.Literal("checkpoint.rewind"),
    id: Schema.String,
    agentId: Schema.NonEmptyString,
    itemSeq: Seq,
    /** Put back the files the session's turns changed from this prompt on, too; without it only the chat goes back. */
    files: Schema.optional(Schema.Boolean),
  }),
] as const;

export const CheckpointServer = [
  Schema.Struct({ type: Schema.Literal("checkpoint.list"), id: Schema.String, agentId: Schema.String, turns: Schema.Array(Turn) }),
  Schema.Struct({ type: Schema.Literal("checkpoint.update"), agentId: Schema.String, turn: Turn }),
  /** What a rewind to before the prompt at itemSeq would do. */
  Schema.Struct({
    type: Schema.Literal("checkpoint.preview"),
    id: Schema.String,
    agentId: Schema.String,
    itemSeq: Seq,
    /** Every file the rewind would put back. */
    paths: Schema.Array(Schema.String),
    /** Of paths, those changed since the session last wrote them: by hand, or by something else. */
    edited: Schema.Array(Schema.String),
    /** Of paths, those another session's turns in the same checkout also changed since. */
    others: Schema.Array(Schema.String),
    /** Files too large to keep, which the rewind can't put back. */
    skipped: Schema.Array(Schema.String),
    /** Commits made on top of the branch since the prompt; their files go back too, the commits stay. */
    commits: Schema.Int,
    /** Whether the files can go back; reason says why not. */
    files: Schema.Boolean,
    reason: Schema.optional(Schema.String),
  }),
  Schema.Struct({
    type: Schema.Literal("checkpoint.rewind"),
    id: Schema.String,
    agentId: Schema.String,
    /** The text of the prompt taken back, for the composer. */
    prompt: Schema.String,
    restored: Schema.Array(Schema.String),
    removed: Schema.Array(Schema.String),
  }),
] as const;
