// Waits for an uploaded build to finish processing, then gives it its "What to Test", adds it to an external
// TestFlight group (made with a public link if missing) and submits it to Beta App Review, through the App Store Connect API.
// An existing internal group gets the build and no review.
// Usage: swift testflight.swift <bundle-id> <version> <build> <group> <notes-file>
// with ANYWHERE_ASC_KEY (path to a .p8), ANYWHERE_ASC_KEY_ID and ANYWHERE_ASC_ISSUER.
import CryptoKit
import Foundation

let args = CommandLine.arguments
guard args.count == 6 else { fail("usage: testflight.swift <bundle-id> <version> <build> <group> <notes-file>") }
let (bundleID, version, build, groupName) = (args[1], args[2], args[3], args[4])
let notes = try String(contentsOfFile: args[5], encoding: .utf8)
let env = ProcessInfo.processInfo.environment
let key = try P256.Signing.PrivateKey(pemRepresentation: String(contentsOfFile: env["ANYWHERE_ASC_KEY"] ?? "", encoding: .utf8))

func fail(_ message: String) -> Never {
    FileHandle.standardError.write(Data("testflight: \(message)\n".utf8))
    exit(1)
}

func base64URL(_ data: Data) -> String {
    data.base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_")
        .replacingOccurrences(of: "=", with: "")
}

// A fresh token per call: the wait for processing outlasts the 20 minutes one may live.
func token() throws -> String {
    let now = Int(Date().timeIntervalSince1970)
    let header = try JSONSerialization.data(withJSONObject: ["alg": "ES256", "kid": env["ANYWHERE_ASC_KEY_ID"] ?? "", "typ": "JWT"])
    let claims = try JSONSerialization.data(withJSONObject: [
        "iss": env["ANYWHERE_ASC_ISSUER"] ?? "", "iat": now, "exp": now + 1200, "aud": "appstoreconnect-v1",
    ])
    let signed = base64URL(header) + "." + base64URL(claims)
    return signed + "." + base64URL(try key.signature(for: Data(signed.utf8)).rawRepresentation)
}

func send(_ method: String, _ path: String, _ body: [String: Any]?) async throws -> (status: Int, data: Data) {
    var request = URLRequest(url: URL(string: "https://api.appstoreconnect.apple.com/v1/" + path)!)
    request.httpMethod = method
    request.setValue("Bearer \(try token())", forHTTPHeaderField: "Authorization")
    if let body {
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: body)
    }
    let (data, response) = try await URLSession.shared.data(for: request)
    return ((response as! HTTPURLResponse).statusCode, data)
}

@discardableResult
func api(_ method: String, _ path: String, _ body: [String: Any]? = nil) async throws -> [String: Any] {
    let (status, data) = try await send(method, path, body)
    guard (200..<300).contains(status) else { fail("\(method) \(path): \(status) \(String(decoding: data, as: UTF8.self))") }
    return data.isEmpty ? [:] : (try JSONSerialization.jsonObject(with: data) as? [String: Any] ?? [:])
}

// A group answers 404 for a build for minutes after the builds list shows it VALID.
func add(build: String, toGroup group: String) async throws {
    let path = "betaGroups/\(group)/relationships/builds"
    let attempts = 20
    for attempt in 1...attempts {
        let (status, data) = try await send("POST", path, ["data": [["type": "builds", "id": build]]])
        if (200..<300).contains(status) { return }
        guard status == 404, attempt < attempts else { fail("POST \(path): \(status) \(String(decoding: data, as: UTF8.self))") }
        try await Task.sleep(for: .seconds(30))
    }
}

func list(_ path: String) async throws -> [[String: Any]] {
    try await api("GET", path)["data"] as? [[String: Any]] ?? []
}

// Leaves the unreserved characters bare: App Store Connect's filters match "dev%2Emingo" against nothing.
func query(_ value: String) -> String {
    value.addingPercentEncoding(withAllowedCharacters: .alphanumerics.union(CharacterSet(charactersIn: "-._~"))) ?? value
}

guard let app = try await list("apps?filter[bundleId]=\(query(bundleID))").first?["id"] as? String else {
    fail("no app with bundle ID \(bundleID) in App Store Connect")
}

// The upload returns before App Store Connect lists the build, and processing takes minutes more.
var buildID: String?
for _ in 0..<90 {
    let found = try await list("builds?filter[app]=\(app)&filter[version]=\(query(build))&filter[preReleaseVersion.version]=\(query(version))")
    let attributes = found.first?["attributes"] as? [String: Any]
    switch attributes?["processingState"] as? String {
    case "VALID": buildID = found.first?["id"] as? String
    case "FAILED", "INVALID": fail("build \(version) (\(build)) failed processing")
    default: try await Task.sleep(for: .seconds(30))
    }
    if buildID != nil { break }
}
guard let buildID else { fail("build \(version) (\(build)) didn't finish processing in 45 minutes") }
let buildRef: [String: Any] = ["data": ["type": "builds", "id": buildID]]

let localizations = try await list("builds/\(buildID)/betaBuildLocalizations")
if let english = localizations.first(where: { ($0["attributes"] as? [String: Any])?["locale"] as? String == "en-US" }),
    let id = english["id"] as? String
{
    try await api("PATCH", "betaBuildLocalizations/\(id)", [
        "data": ["type": "betaBuildLocalizations", "id": id, "attributes": ["whatsNew": notes]],
    ])
} else {
    try await api("POST", "betaBuildLocalizations", [
        "data": ["type": "betaBuildLocalizations", "attributes": ["locale": "en-US", "whatsNew": notes], "relationships": ["build": buildRef]],
    ])
}

// App Store Connect's site can't make an external group before the app's first build, so the first release makes it.
let existing = try await list("betaGroups?filter[app]=\(app)&filter[name]=\(query(groupName))").first
var group = existing?["id"] as? String
if group == nil {
    let created = try await api("POST", "betaGroups", [
        "data": [
            "type": "betaGroups", "attributes": ["name": groupName, "publicLinkEnabled": true],
            "relationships": ["app": ["data": ["type": "apps", "id": app]]],
        ],
    ])
    group = (created["data"] as? [String: Any])?["id"] as? String
}
guard let group else { fail("couldn't make the TestFlight group \(groupName)") }
let groupAttributes = existing?["attributes"] as? [String: Any]
if groupAttributes?["isInternalGroup"] as? Bool == true {
    // A group with automatic distribution already has every build; adding one again is refused.
    if groupAttributes?["hasAccessToAllBuilds"] as? Bool != true {
        try await add(build: buildID, toGroup: group)
    }
    print("testflight: \(version) (\(build)) is in \(groupName)")
    exit(0)
}
try await add(build: buildID, toGroup: group)
try await api("POST", "betaAppReviewSubmissions", [
    "data": ["type": "betaAppReviewSubmissions", "relationships": ["build": buildRef]],
])
print("testflight: \(version) (\(build)) is in \(groupName) and waiting for Beta App Review")
