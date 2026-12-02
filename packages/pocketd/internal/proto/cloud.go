package proto

import (
	"slices"

	"pocketd/internal/cloud"
)

// CapCloud: the owner's cloud.status, cloud.login, cloud.cancel, cloud.logout, cloud.machines and cloud.token verbs,
// the cloud.status push, and a cloud device's cloud.token refresh on the TLS port.
const CapCloud = "cloud.v1"

// CloudPending is a login waiting for the user to approve its code. ExpiresAt is Unix milliseconds.
type CloudPending struct {
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	// VerificationURIComplete has the code filled in; absent when the api sends none.
	VerificationURIComplete string `json:"verificationUriComplete,omitempty"`
	ExpiresAt               int64  `json:"expiresAt"`
}

// CloudPendingOf is the wire form of a login the cloud service is waiting on.
func CloudPendingOf(p cloud.Pending) CloudPending {
	return CloudPending{UserCode: p.UserCode, VerificationURI: p.VerificationURI, VerificationURIComplete: p.VerificationURIComplete, ExpiresAt: p.ExpiresAt}
}

// CloudStatus answers cloud.status, cloud.cancel and cloud.logout, and without an id is pushed to an owner whenever it
// changes. It never holds a token. Error is why the last login ended without signing in.
type CloudStatus struct {
	Type     string        `json:"type"`
	ID       string        `json:"id,omitempty"`
	SignedIn bool          `json:"signedIn"`
	APIURL   string        `json:"apiUrl"`
	DeviceID string        `json:"deviceId"`
	Pending  *CloudPending `json:"pending,omitempty"`
	Error    string        `json:"error,omitempty"`
}

func NewCloudStatus(id string, signedIn bool, apiURL, deviceID string, pending *CloudPending, errText string) CloudStatus {
	return CloudStatus{"cloud.status", id, signedIn, apiURL, deviceID, pending, errText}
}

// CloudLogin answers cloud.login with the code to show the user; a login already pending answers with its code.
// The status pushes that follow say when it is approved, expires or fails.
type CloudLogin struct {
	Type            string `json:"type"`
	ID              string `json:"id"`
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	// VerificationURIComplete has the code filled in; absent when the api sends none.
	VerificationURIComplete string `json:"verificationUriComplete,omitempty"`
	ExpiresAt               int64  `json:"expiresAt"`
}

func NewCloudLogin(id string, p CloudPending) CloudLogin {
	return CloudLogin{"cloud.login", id, p.UserCode, p.VerificationURI, p.VerificationURIComplete, p.ExpiresAt}
}

type CloudMachine struct {
	HostID    string   `json:"hostId"`
	Name      string   `json:"name"`
	PublicKey string   `json:"publicKey"`
	Addresses []string `json:"addresses"`
	// UpdatedAt is Unix milliseconds.
	UpdatedAt int64 `json:"updatedAt"`
}

// CloudMachines answers cloud.machines with the account's machines.
type CloudMachines struct {
	Type     string         `json:"type"`
	ID       string         `json:"id"`
	Machines []CloudMachine `json:"machines"`
}

func NewCloudMachines(id string, machines []CloudMachine) CloudMachines {
	if machines == nil {
		machines = []CloudMachine{}
	}
	return CloudMachines{"cloud.machines", id, machines}
}

// CloudToken answers cloud.token. A mint, cloud.token {hostId} from the owner, carries the access token and when it
// expires; a refresh, cloud.token {token} on the TLS port, carries only the new expiry. ExpiresAt is Unix milliseconds.
type CloudToken struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Token     string `json:"token,omitempty"`
	ExpiresAt int64  `json:"expiresAt"`
}

func NewCloudToken(id, token string, expiresAt int64) CloudToken {
	return CloudToken{"cloud.token", id, token, expiresAt}
}

func NewCloudTokenRefreshed(id string, expiresAt int64) CloudToken {
	return CloudToken{"cloud.token", id, "", expiresAt}
}

const (
	maxHostID = 128
	maxToken  = 4096
)

// decodeCloudToken takes exactly one of hostId (mint a token for that machine) or token (refresh this connection's).
func decodeCloudToken(f fields, m *ClientMessage) bool {
	return f.optionalString("hostId", &m.HostID) && f.optionalString("token", &m.Token) &&
		(m.HostID == "") != (m.Token == "") && len(m.HostID) <= maxHostID && len(m.Token) <= maxToken
}

var cloudVerbs = map[string]verbDecoder{
	"cloud.status":   func(fields, *ClientMessage) bool { return true },
	"cloud.login":    func(f fields, m *ClientMessage) bool { return f.optionalString("api", &m.API) },
	"cloud.cancel":   func(fields, *ClientMessage) bool { return true },
	"cloud.logout":   func(fields, *ClientMessage) bool { return true },
	"cloud.machines": func(fields, *ClientMessage) bool { return true },
	"cloud.token":    decodeCloudToken,
}

func CloudVerbs() []string {
	verbs := make([]string, 0, len(cloudVerbs))
	for verb := range cloudVerbs {
		verbs = append(verbs, verb)
	}
	slices.Sort(verbs)
	return verbs
}
