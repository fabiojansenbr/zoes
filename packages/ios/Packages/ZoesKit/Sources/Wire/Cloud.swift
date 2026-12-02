/// A sign-in waiting for its code to be approved; `cloud.login` answers with one.
public struct CloudPending: Codable, Hashable, Sendable {
    public var userCode: String
    public var verificationUri: String
    /// The link with the code filled in; absent when the api sends none.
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

/// `cloud.status`: this Mac's Zoes Cloud account, pushed to its own desktop whenever it changes. It never holds a token.
public struct CloudStatus: Codable, Hashable, Sendable {
    public var signedIn: Bool
    public var apiUrl: String
    public var deviceId: String
    public var pending: CloudPending?
    /// Why the last sign-in ended without signing in.
    public var error: String?
    public init(signedIn: Bool, apiUrl: String, deviceId: String, pending: CloudPending? = nil, error: String? = nil) {
        self.signedIn = signedIn
        self.apiUrl = apiUrl
        self.deviceId = deviceId
        self.pending = pending
        self.error = error
    }
}

public struct CloudMachine: Codable, Hashable, Sendable {
    public var hostId: String
    public var name: String
    public var publicKey: String
    public var addresses: [String]
    /// Unix milliseconds.
    public var updatedAt: Int
    public init(hostId: String, name: String, publicKey: String, addresses: [String], updatedAt: Int) {
        self.hostId = hostId
        self.name = name
        self.publicKey = publicKey
        self.addresses = addresses
        self.updatedAt = updatedAt
    }
}

/// `cloud.machines`: the account's machines.
public struct CloudMachines: Codable, Hashable, Sendable {
    public var machines: [CloudMachine]
    public init(machines: [CloudMachine]) { self.machines = machines }
}

extension ClientMessage {
    /// `cloud.login`; `api` points pocketd at another Zoes Cloud.
    public struct CloudLogin: Codable, Hashable, Sendable {
        public var api: String?
        public init(api: String? = nil) { self.api = api }
    }
}
