public struct CloudPending: Codable, Hashable, Sendable {
    public var userCode: String
    public var verificationUri: String
    public var verificationUriComplete: String?
    /// Unix milliseconds.
    public var expiresAt: Int
    public init(userCode: String, verificationUri: String, verificationUriComplete: String? = nil, expiresAt: Int) {
        self.userCode = userCode
        self.verificationUri = verificationUri
        self.verificationUriComplete = verificationUriComplete
        self.expiresAt = expiresAt
    }
}

/// Who is signed in.
public struct DaemonCloudAccount: Codable, Hashable, Sendable {
    public var login: String
    public var provider: String
    /// Unix milliseconds.
    public var since: Int
    public init(login: String, provider: String, since: Int) {
        self.login = login
        self.provider = provider
        self.since = since
    }
}

/// Another device signed this one out.
public struct CloudSignedOut: Codable, Hashable, Sendable {
    /// The device that did it; nil when this device signed itself out.
    public var by: String?
    /// Unix milliseconds.
    public var at: Int
    public init(by: String?, at: Int) {
        self.by = by
        self.at = at
    }

    private enum CodingKeys: String, CodingKey { case by, at }

    /// pocketd always sends `by`, null included.
    public func encode(to encoder: any Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(by, forKey: .by)
        try c.encode(at, forKey: .at)
    }
}

public struct CloudStatus: Codable, Hashable, Sendable {
    public var signedIn: Bool
    public var apiUrl: String
    public var deviceId: String
    /// What this device calls itself to the cloud.
    public var deviceName: String
    public var pending: CloudPending?
    /// Why the last sign-in ended without signing in; an expired code is none.
    public var error: String?
    public var account: DaemonCloudAccount?
    public var signedOut: CloudSignedOut?
    public init(
        signedIn: Bool, apiUrl: String, deviceId: String, deviceName: String, pending: CloudPending? = nil, error: String? = nil,
        account: DaemonCloudAccount? = nil, signedOut: CloudSignedOut? = nil
    ) {
        self.signedIn = signedIn
        self.apiUrl = apiUrl
        self.deviceId = deviceId
        self.deviceName = deviceName
        self.pending = pending
        self.error = error
        self.account = account
        self.signedOut = signedOut
    }
}

public enum DaemonCloudRoute: String, Codable, Hashable, Sendable {
    case network, relay
}

public struct DaemonCloudMachine: Codable, Hashable, Sendable {
    public var hostId: String
    public var name: String
    public var publicKey: String
    public var addresses: [String]
    /// Unix milliseconds.
    public var updatedAt: Int
    public var os: String?
    /// Unix milliseconds.
    public var lastSeenAt: Int?
    /// Nil until one is chosen.
    public var route: DaemonCloudRoute?
    public init(
        hostId: String, name: String, publicKey: String, addresses: [String], updatedAt: Int, os: String? = nil, lastSeenAt: Int? = nil,
        route: DaemonCloudRoute? = nil
    ) {
        self.hostId = hostId
        self.name = name
        self.publicKey = publicKey
        self.addresses = addresses
        self.updatedAt = updatedAt
        self.os = os
        self.lastSeenAt = lastSeenAt
        self.route = route
    }

    private enum CodingKeys: String, CodingKey { case hostId, name, publicKey, addresses, updatedAt, os, lastSeenAt, route }

    /// pocketd always sends `route`, null included.
    public func encode(to encoder: any Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(hostId, forKey: .hostId)
        try c.encode(name, forKey: .name)
        try c.encode(publicKey, forKey: .publicKey)
        try c.encode(addresses, forKey: .addresses)
        try c.encode(updatedAt, forKey: .updatedAt)
        try c.encodeIfPresent(os, forKey: .os)
        try c.encodeIfPresent(lastSeenAt, forKey: .lastSeenAt)
        try c.encode(route, forKey: .route)
    }
}

public struct CloudRelay: Codable, Hashable, Sendable {
    public var used: Int
    public var limit: Int
    public init(used: Int, limit: Int) {
        self.used = used
        self.limit = limit
    }
}

/// Answers cloud.machines and cloud.route; `refused` is "relay_full" when a route asked for a slot none was free for.
public struct DaemonCloudMachines: Codable, Hashable, Sendable {
    public var machines: [DaemonCloudMachine]
    public var relay: CloudRelay
    public var refused: String?
    public init(machines: [DaemonCloudMachine], relay: CloudRelay, refused: String? = nil) {
        self.machines = machines
        self.relay = relay
        self.refused = refused
    }
}

/// A device signed in to the account.
public struct CloudDevice: Codable, Hashable, Sendable {
    public var id: String
    /// "desktop" or "phone".
    public var kind: String
    public var name: String
    /// Unix milliseconds.
    public var lastSeenAt: Int
    public var current: Bool
    public init(id: String, kind: String, name: String, lastSeenAt: Int, current: Bool) {
        self.id = id
        self.kind = kind
        self.name = name
        self.lastSeenAt = lastSeenAt
        self.current = current
    }
}

/// Answers cloud.devices and cloud.revoke.
public struct CloudDevices: Codable, Hashable, Sendable {
    public var devices: [CloudDevice]
    public init(devices: [CloudDevice]) { self.devices = devices }
}

extension ClientMessage {
    public struct CloudLogin: Codable, Hashable, Sendable {
        public var api: String?
        public init(api: String? = nil) { self.api = api }
    }

    public struct CloudRouteSet: Codable, Hashable, Sendable {
        public var hostId: String
        public var route: DaemonCloudRoute
        /// The machine whose relay slot moves here.
        public var from: String?
        public init(hostId: String, route: DaemonCloudRoute, from: String? = nil) {
            self.hostId = hostId
            self.route = route
            self.from = from
        }
    }

    public struct CloudRevoke: Codable, Hashable, Sendable {
        public var deviceId: String
        public init(deviceId: String) { self.deviceId = deviceId }
    }
}
