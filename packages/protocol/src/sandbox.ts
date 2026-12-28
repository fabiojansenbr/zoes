import { Schema } from "effect";
import { LaunchSpec } from "./launch.js";

/** Sandboxes, for owner conns only: sessions on cloud machines Zoes makes, which they share. */
export const CAP_SANDBOX = "sandbox.v1";

/** An error code: the verb needs a provider connected first, or its key no longer works. */
export const CODE_NO_SANDBOX_ACCOUNT = "sandbox_not_connected";
/** An error code: a sign-in for sandboxes that didn't finish, or can't start. */
export const CODE_SANDBOX_SIGNIN = "sandbox_signin";
/** An error code: a vendor login on a host that couldn't start, or a sandbox whose start waits for one. */
export const CODE_AGENT_LOGIN = "agent_login";
/** An error code: no machine of the kind asked for is free; ask again with `wait` to stand in line. */
export const CODE_SANDBOX_NO_CAPACITY = "sandbox_no_capacity";

/** The agents whose own login can run on a host. */
export const AgentLoginProvider = Schema.Literal("claude", "codex");
/** What a machine may run besides Linux. */
export const SandboxSystem = Schema.Literal("macos", "windows");
/** The logins machines are sent. */
export const SandboxLogin = Schema.Literal("claude", "github");

/** `hourly` is dollars while it runs; `chosen` is the size new machines get. */
export const SandboxSize = Schema.Struct({ vcpus: Schema.Int, memMiB: Schema.Int, hourly: Schema.Number, chosen: Schema.Boolean, seats: Schema.Int });

/** A machine to make besides plain Linux. With `gpu` its size, `hourly` and `seats` are for one GPU, and `counts` is how many it may have. `hours` is the least it is billed for. */
export const SandboxOffer = Schema.Struct({
  os: Schema.optional(SandboxSystem),
  gpu: Schema.optional(Schema.String),
  model: Schema.optional(Schema.String),
  gpuMemGiB: Schema.optional(Schema.Int),
  counts: Schema.optional(Schema.Array(Schema.Int)),
  vcpus: Schema.Int,
  memMiB: Schema.Int,
  diskGiB: Schema.Int,
  hourly: Schema.Number,
  hours: Schema.optional(Schema.Int),
  seats: Schema.Int,
});

/** What a machine or a session's worktree holds that is on no remote. */
export const SandboxWork = Schema.Struct({ files: Schema.Int, commits: Schema.Int });

/** One session on a machine; `requestId` is the `sandbox.start` that made it, `hostId` the linked host its machine is and `machine` that one's name. */
export const Sandbox = Schema.Struct({
  requestId: Schema.String,
  /** `deleted` is one Zoes deleted, until the user has heard and `sandbox.delete` forgets it. */
  state: Schema.Literal("starting", "failed", "started", "deleted"),
  /** Set while it starts, or where that failed. */
  step: Schema.optional(Schema.Literal("creating", "signing_in", "copying", "launching")),
  reason: Schema.optional(Schema.String),
  code: Schema.optional(Schema.String),
  hostId: Schema.optional(Schema.String),
  machine: Schema.optional(Schema.String),
  agentId: Schema.optional(Schema.String),
  project: Schema.String,
  /** The project's copy on the machine, and the worktree there the session works in. */
  folder: Schema.optional(Schema.String),
  worktree: Schema.optional(Schema.String),
  branch: Schema.optional(Schema.String),
  provider: Schema.String,
  prompt: Schema.optional(Schema.String),
  vcpus: Schema.Int,
  memMiB: Schema.Int,
  hourly: Schema.Number,
  /** When the machine began to run, in milliseconds; missing while it is paused. */
  since: Schema.optional(Schema.Int),
  /** What closing the session would lose; missing while nobody knows. */
  work: Schema.optional(SandboxWork),
  /** Its machine was idle for long enough to delete, but for this `work`. */
  kept: Schema.optional(Schema.Boolean),
});
export type Sandbox = typeof Sandbox.Type;

const ref = { id: Schema.String, requestId: Schema.NonEmptyString };

export const SandboxClient = [
  /** Answered with `sandbox.account`, as connect, disconnect, github, signout and size are. */
  Schema.Struct({ type: Schema.Literal("sandbox.status"), id: Schema.String }),
  /** `key` is the user's Instabox API key. */
  Schema.Struct({ type: Schema.Literal("sandbox.connect"), id: Schema.String, key: Schema.NonEmptyString }),
  Schema.Struct({ type: Schema.Literal("sandbox.disconnect"), id: Schema.String }),
  /** Answered with `sandbox.claude`; ends in a `sandbox.account` or an error with this id. A new one replaces the old. */
  Schema.Struct({ type: Schema.Literal("sandbox.claude"), id: Schema.String }),
  /** Answered with an ack once Claude has the code its page gave. */
  Schema.Struct({ type: Schema.Literal("sandbox.claude.code"), id: Schema.String, code: Schema.NonEmptyString }),
  Schema.Struct({ type: Schema.Literal("sandbox.claude.cancel"), id: Schema.String }),
  Schema.Struct({ type: Schema.Literal("sandbox.github"), id: Schema.String, token: Schema.NonEmptyString }),
  Schema.Struct({ type: Schema.Literal("sandbox.signout"), id: Schema.String, provider: SandboxLogin }),
  Schema.Struct({ type: Schema.Literal("sandbox.size"), id: Schema.String, vcpus: Schema.Int, memMiB: Schema.Int }),
  /** Answered with an ack; `sandbox.update` pushes follow it. `spec`'s project is a folder on this machine, and its checkout a new worktree. `machine` is the id of the one to run on; without it Zoes picks or makes a plain Linux one. */
  Schema.Struct({ type: Schema.Literal("sandbox.start"), ...ref, spec: LaunchSpec, archiveDir: Schema.optional(Schema.String), machine: Schema.optional(Schema.String) }),
  /** Goes on with a failed start from the step that failed, on another machine when its own was never made. */
  Schema.Struct({ type: Schema.Literal("sandbox.retry"), ...ref }),
  /** Answered with `sandbox.update`, its `work` looked at afresh when the sandbox is up. */
  Schema.Struct({ type: Schema.Literal("sandbox.check"), ...ref }),
  /** Closes the session and deletes its worktree, or its machine when no other session is on it. One already deleted is forgotten. */
  Schema.Struct({ type: Schema.Literal("sandbox.delete"), ...ref }),
  /** Makes a machine without a session; answered with `sandbox.machine.made`. With `gpu` and `gpus` its size comes with them, else `vcpus` and `memMiB` are needed. `wait` stands in line when none is free. */
  Schema.Struct({
    type: Schema.Literal("sandbox.machine.create"),
    id: Schema.String,
    os: Schema.optional(SandboxSystem),
    gpu: Schema.optional(Schema.String),
    gpus: Schema.optional(Schema.Int),
    vcpus: Schema.optional(Schema.Int),
    memMiB: Schema.optional(Schema.Int),
    wait: Schema.optional(Schema.Boolean),
    archiveDir: Schema.optional(Schema.String),
  }),
  /** Gives up a machine's place in line: one that ran before stays paused with its files, and one that never did goes. */
  Schema.Struct({ type: Schema.Literal("sandbox.machine.leave"), id: Schema.String, machine: Schema.NonEmptyString }),
  /** Looks afresh at a machine's `work`; answered with an ack once `sandbox.machines` says it. */
  Schema.Struct({ type: Schema.Literal("sandbox.machine.check"), id: Schema.String, machine: Schema.NonEmptyString }),
  /** Deletes a machine no session is on, one in line too. */
  Schema.Struct({ type: Schema.Literal("sandbox.machine.delete"), id: Schema.String, machine: Schema.NonEmptyString }),
  Schema.Struct({ type: Schema.Literal("host.wake"), id: Schema.String, hostId: Schema.NonEmptyString }),
  /** Answered with `host.agent_login` and its address; ends in a `host.agent_login.done` push. One per host; a new one replaces the old. */
  Schema.Struct({ type: Schema.Literal("host.agent_login"), id: Schema.String, hostId: Schema.NonEmptyString, provider: AgentLoginProvider }),
  /** Answered with an ack; the login's `host.agent_login.done` says it was cancelled. */
  Schema.Struct({ type: Schema.Literal("host.agent_login.cancel"), id: Schema.String, hostId: Schema.NonEmptyString }),
] as const;

export const SandboxServer = [
  /** `claude` says whether machines are signed in to it, and `github` to whose account; its `expires` is in milliseconds, missing for never. A `free` account pays nothing and may have one machine and none of the `offers`. Also pushed, without an id, when the account changes. */
  Schema.Struct({
    type: Schema.Literal("sandbox.account"),
    id: Schema.optional(Schema.String),
    connected: Schema.Boolean,
    name: Schema.optional(Schema.String),
    free: Schema.optional(Schema.Boolean),
    claude: Schema.optional(Schema.Boolean),
    github: Schema.optional(
      Schema.Struct({
        login: Schema.String,
        name: Schema.optional(Schema.String),
        avatar: Schema.optional(Schema.String),
        expires: Schema.optional(Schema.Int),
      }),
    ),
    sizes: Schema.Array(SandboxSize),
    offers: Schema.Array(SandboxOffer),
  }),
  /** The page to open in a browser, whose code goes back in `sandbox.claude.code`. */
  Schema.Struct({ type: Schema.Literal("sandbox.claude"), id: Schema.String, url: Schema.String }),
  /** Every sandbox: after hello, and when one goes. */
  Schema.Struct({ type: Schema.Literal("sandbox.list"), sandboxes: Schema.Array(Sandbox) }),
  Schema.Struct({ type: Schema.Literal("sandbox.update"), id: Schema.optional(Schema.String), sandbox: Sandbox }),
  /** Every machine, what the next session does, and `newName`, what one made by hand would be called: after hello, and when any changes. `id` is what the verbs call it, as a name can come back on another. `hostId` is missing while one is made, `seats` is how many agents may work on it at once. `starting` is one being made or woken, `queue` its place in line for that, and `failed` one out of reach. `stays` is one made by hand, which closing its last session doesn't delete. `work` is what deleting it would lose, missing while nobody knows, and `kept` one idle for long enough to delete that its `work` keeps. */
  Schema.Struct({
    type: Schema.Literal("sandbox.machines"),
    machines: Schema.Array(
      Schema.Struct({
        id: Schema.String,
        hostId: Schema.optional(Schema.String),
        name: Schema.String,
        os: Schema.optional(SandboxSystem),
        gpu: Schema.optional(Schema.String),
        gpus: Schema.optional(Schema.Int),
        vcpus: Schema.Int,
        memMiB: Schema.Int,
        hourly: Schema.Number,
        seats: Schema.Int,
        working: Schema.Int,
        paused: Schema.optional(Schema.Boolean),
        starting: Schema.optional(Schema.Boolean),
        failed: Schema.optional(Schema.Boolean),
        queue: Schema.optional(Schema.Int),
        stays: Schema.optional(Schema.Boolean),
        work: Schema.optional(SandboxWork),
        kept: Schema.optional(Schema.Boolean),
      }),
    ),
    next: Schema.Struct({ action: Schema.Literal("join", "wake", "make", "full"), name: Schema.String }),
    newName: Schema.String,
  }),
  /** The machine is asked for; it may still be starting or in line. */
  Schema.Struct({ type: Schema.Literal("sandbox.machine.made"), id: Schema.String, machine: Schema.String, name: Schema.String }),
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
