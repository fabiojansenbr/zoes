import { Schema } from "effect";

/** An agent's browser tab shows in the app the user chats from: the local desktop, or a phone paired to drive agents. */
export const CAP_BROWSER = "browser.v1";

const Args = Schema.Record({ key: Schema.String, value: Schema.Unknown });

export const BrowserClient = [
  /** The one answer to a request, with its id: what the tool returns, or why it couldn't run. */
  Schema.Struct({
    type: Schema.Literal("browser.result"),
    id: Schema.String,
    result: Schema.Struct({ value: Schema.optional(Args), error: Schema.optional(Schema.String) }),
  }),
] as const;

export const BrowserServer = [
  /** A browser tool call for the chat agentId, to answer by deadline (Unix ms). `browser_cancel` with the same id stops it. */
  Schema.Struct({
    type: Schema.Literal("browser.request"),
    id: Schema.String,
    agentId: Schema.String,
    tool: Schema.String,
    args: Args,
    deadline: Schema.Number,
  }),
] as const;
