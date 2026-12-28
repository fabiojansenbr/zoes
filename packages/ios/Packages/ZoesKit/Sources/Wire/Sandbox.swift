extension ClientMessage {
    /// `key` is the user's Instabox API key.
    public struct SandboxConnect: Codable, Hashable, Sendable {
        public var key: String
        public init(key: String) {
            self.key = key
        }
    }

    /// The code Claude's page gave.
    public struct SandboxClaudeCode: Codable, Hashable, Sendable {
        public var code: String
        public init(code: String) {
            self.code = code
        }
    }

    public struct SandboxGitHubToken: Codable, Hashable, Sendable {
        public var token: String
        public init(token: String) {
            self.token = token
        }
    }

    /// `provider` is claude or github.
    public struct SandboxSignOut: Codable, Hashable, Sendable {
        public var provider: String
        public init(provider: String) {
            self.provider = provider
        }
    }

    public struct SandboxSizeSet: Codable, Hashable, Sendable {
        public var vcpus: Int
        public var memMiB: Int
        public init(vcpus: Int, memMiB: Int) {
            self.vcpus = vcpus
            self.memMiB = memMiB
        }
    }

    /// `spec`'s project is a folder on the machine asked, and its checkout a new worktree.
    public struct SandboxStart: Codable, Hashable, Sendable {
        public var requestId: String
        public var spec: LaunchSpec
        public var archiveDir: String?
        /// The machine to run on, by name; without it Zoes picks or makes a plain Linux one.
        public var machine: String?
        public init(requestId: String, spec: LaunchSpec, archiveDir: String? = nil, machine: String? = nil) {
            self.requestId = requestId
            self.spec = spec
            self.archiveDir = archiveDir
            self.machine = machine
        }
    }

    /// A machine to make without a session: with `gpu` and `gpus` its size comes with them.
    public struct SandboxMachineCreate: Codable, Hashable, Sendable {
        public var os: String?
        public var gpu: String?
        public var gpus: Int?
        public var vcpus: Int?
        public var memMiB: Int?
        public var wait: Bool?
        public var archiveDir: String?
        public init(os: String? = nil, gpu: String? = nil, gpus: Int? = nil, vcpus: Int? = nil, memMiB: Int? = nil, wait: Bool? = nil, archiveDir: String? = nil) {
            self.os = os
            self.gpu = gpu
            self.gpus = gpus
            self.vcpus = vcpus
            self.memMiB = memMiB
            self.wait = wait
            self.archiveDir = archiveDir
        }
    }

    /// A machine, by id.
    public struct SandboxMachineRef: Codable, Hashable, Sendable {
        public var machine: String
        public init(machine: String) {
            self.machine = machine
        }
    }

    public struct SandboxRef: Codable, Hashable, Sendable {
        public var requestId: String
        public init(requestId: String) {
            self.requestId = requestId
        }
    }
}

/// A size the account may make: `hourly` is dollars while it runs, `chosen` the one new machines get.
public struct SandboxSize: Codable, Hashable, Sendable {
    public var vcpus: Int
    public var memMiB: Int
    public var hourly: Double
    public var chosen: Bool
    public var seats: Int
    public init(vcpus: Int, memMiB: Int, hourly: Double, chosen: Bool, seats: Int) {
        self.vcpus = vcpus
        self.memMiB = memMiB
        self.hourly = hourly
        self.chosen = chosen
        self.seats = seats
    }
}

/// A machine to make besides plain Linux. With `gpu` its size, `hourly` and `seats` are for one GPU; `hours` is the least it is billed for.
public struct SandboxOffer: Codable, Hashable, Sendable {
    public var os: String?
    public var gpu: String?
    public var model: String?
    public var gpuMemGiB: Int?
    public var counts: [Int]?
    public var vcpus: Int
    public var memMiB: Int
    public var diskGiB: Int
    public var hourly: Double
    public var hours: Int?
    public var seats: Int
    public init(os: String? = nil, gpu: String? = nil, model: String? = nil, gpuMemGiB: Int? = nil, counts: [Int]? = nil, vcpus: Int, memMiB: Int, diskGiB: Int, hourly: Double, hours: Int? = nil, seats: Int) {
        self.os = os
        self.gpu = gpu
        self.model = model
        self.gpuMemGiB = gpuMemGiB
        self.counts = counts
        self.vcpus = vcpus
        self.memMiB = memMiB
        self.diskGiB = diskGiB
        self.hourly = hourly
        self.hours = hours
        self.seats = seats
    }
}

/// Whose token machines are sent. `expires` is in milliseconds, missing for never.
public struct SandboxGitHub: Codable, Hashable, Sendable {
    public var login: String
    public var name: String?
    public var avatar: String?
    public var expires: Int64?
    public init(login: String, name: String? = nil, avatar: String? = nil, expires: Int64? = nil) {
        self.login = login
        self.name = name
        self.avatar = avatar
        self.expires = expires
    }
}

/// `sandbox.account`: `claude` says whether machines are signed in to it, and `github` to whose account.
public struct SandboxAccount: Codable, Hashable, Sendable {
    public var connected: Bool
    public var name: String?
    public var free: Bool?
    public var claude: Bool?
    public var github: SandboxGitHub?
    public var sizes: [SandboxSize]
    public var offers: [SandboxOffer]
    public init(connected: Bool, name: String? = nil, free: Bool? = nil, claude: Bool? = nil, github: SandboxGitHub? = nil, sizes: [SandboxSize], offers: [SandboxOffer]) {
        self.connected = connected
        self.name = name
        self.free = free
        self.claude = claude
        self.github = github
        self.sizes = sizes
        self.offers = offers
    }
}

/// `sandbox.claude`: the page to open in a browser, whose code goes back in `sandbox.claude.code`.
public struct SandboxClaude: Codable, Hashable, Sendable {
    public var url: String
    public init(url: String) {
        self.url = url
    }
}

/// What a machine or a session's worktree holds that is on no remote.
public struct SandboxWork: Codable, Hashable, Sendable {
    public var files: Int
    public var commits: Int
    public init(files: Int, commits: Int) {
        self.files = files
        self.commits = commits
    }
}

/// One session on a cloud machine, which others may share.
public struct Sandbox: Codable, Hashable, Sendable {
    public var requestId: String
    /// starting, failed, started or deleted.
    public var state: String
    /// creating, signing_in, copying or launching, while starting or failed.
    public var step: String?
    public var reason: String?
    public var code: String?
    public var hostId: String?
    /// The machine's name.
    public var machine: String?
    public var agentId: String?
    public var project: String
    /// The project's copy on the machine.
    public var folder: String?
    /// Where the session works on the machine.
    public var worktree: String?
    public var branch: String?
    public var provider: String
    public var prompt: String?
    public var vcpus: Int
    public var memMiB: Int
    public var hourly: Double
    /// When the machine began to run, in milliseconds; missing while paused.
    public var since: Int64?
    /// What closing the session would lose; missing while nobody knows.
    public var work: SandboxWork?
    /// Its machine was idle for long enough to delete, but for this `work`.
    public var kept: Bool?
    public init(requestId: String, state: String, step: String? = nil, reason: String? = nil, code: String? = nil, hostId: String? = nil, machine: String? = nil, agentId: String? = nil, project: String, folder: String? = nil, worktree: String? = nil, branch: String? = nil, provider: String, prompt: String? = nil, vcpus: Int, memMiB: Int, hourly: Double, since: Int64? = nil, work: SandboxWork? = nil, kept: Bool? = nil) {
        self.requestId = requestId
        self.state = state
        self.step = step
        self.reason = reason
        self.code = code
        self.hostId = hostId
        self.machine = machine
        self.agentId = agentId
        self.project = project
        self.folder = folder
        self.worktree = worktree
        self.branch = branch
        self.provider = provider
        self.prompt = prompt
        self.vcpus = vcpus
        self.memMiB = memMiB
        self.hourly = hourly
        self.since = since
        self.work = work
        self.kept = kept
    }
}

/// `sandbox.list`: every sandbox.
public struct SandboxList: Codable, Hashable, Sendable {
    public var sandboxes: [Sandbox]
    public init(sandboxes: [Sandbox]) {
        self.sandboxes = sandboxes
    }
}

/// `sandbox.update`: one sandbox after it changed.
public struct SandboxUpdate: Codable, Hashable, Sendable {
    public var sandbox: Sandbox
    public init(sandbox: Sandbox) {
        self.sandbox = sandbox
    }
}

/// A machine sessions share. `id` is what messages call it, as a name can come back on another. `hostId` is missing while it is made; `seats` is how many agents may work on it at once. `queue` is its place in line, and `stays` one that closing its last session doesn't delete. `work` is what deleting it would lose, and `kept` one that its `work` keeps past its time.
public struct SandboxMachine: Codable, Hashable, Sendable {
    public var id: String
    public var hostId: String?
    public var name: String
    public var os: String?
    public var gpu: String?
    public var gpus: Int?
    public var vcpus: Int
    public var memMiB: Int
    public var hourly: Double
    public var seats: Int
    public var working: Int
    public var paused: Bool?
    public var starting: Bool?
    public var failed: Bool?
    public var queue: Int?
    public var stays: Bool?
    public var work: SandboxWork?
    public var kept: Bool?
    public init(id: String, hostId: String? = nil, name: String, os: String? = nil, gpu: String? = nil, gpus: Int? = nil, vcpus: Int, memMiB: Int, hourly: Double, seats: Int, working: Int, paused: Bool? = nil, starting: Bool? = nil, failed: Bool? = nil, queue: Int? = nil, stays: Bool? = nil, work: SandboxWork? = nil, kept: Bool? = nil) {
        self.id = id
        self.hostId = hostId
        self.name = name
        self.os = os
        self.gpu = gpu
        self.gpus = gpus
        self.vcpus = vcpus
        self.memMiB = memMiB
        self.hourly = hourly
        self.seats = seats
        self.working = working
        self.paused = paused
        self.starting = starting
        self.failed = failed
        self.queue = queue
        self.stays = stays
        self.work = work
        self.kept = kept
    }
}

/// `sandbox.machine.made`: the new machine's id and name.
public struct SandboxMade: Codable, Hashable, Sendable {
    public var machine: String
    public var name: String
    public init(machine: String, name: String) {
        self.machine = machine
        self.name = name
    }
}

/// Where the next session goes: `action` is join, wake, make or full.
public struct SandboxNext: Codable, Hashable, Sendable {
    public var action: String
    public var name: String
    public init(action: String, name: String) {
        self.action = action
        self.name = name
    }
}

/// `sandbox.machines`: every machine, and where the next session goes.
public struct SandboxMachines: Codable, Hashable, Sendable {
    public var machines: [SandboxMachine]
    public var next: SandboxNext
    /// What a machine made by hand would be called.
    public var newName: String
    public init(machines: [SandboxMachine], next: SandboxNext, newName: String) {
        self.machines = machines
        self.next = next
        self.newName = newName
    }
}
