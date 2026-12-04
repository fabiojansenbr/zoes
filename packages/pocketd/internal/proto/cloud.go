package proto

import (
	"slices"

	"pocketd/internal/cloud"
)

// CapCloud: the owner's cloud.status, cloud.login, cloud.cancel, cloud.logout, cloud.machines, cloud.route,
// cloud.deleteAccount, cloud.devices, cloud.revoke and cloud.token verbs, the cloud.status push, and a cloud device's
// cloud.token refresh on the TLS port.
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

// CloudAccount is who is signed in. Since is Unix milliseconds.
type CloudAccount struct {
	Login    string `json:"login"`
	Provider string `json:"provider"`
	Since    int64  `json:"since"`
}

// CloudSignedOut is the notice that another device signed this one out: By is its name, null when the api named none.
// At is Unix milliseconds.
type CloudSignedOut struct {
	By *string `json:"by"`
	At int64   `json:"at"`
}

// CloudStatus answers cloud.status, cloud.cancel, cloud.logout and cloud.deleteAccount, and without an id is pushed
// to an owner whenever it changes. It never holds a token. DeviceName is what this device calls itself to the api.
// Error is why the last login ended without signing in: an expired code is no error, and the status is just signed
// out.
type CloudStatus struct {
	Type       string          `json:"type"`
	ID         string          `json:"id,omitempty"`
	SignedIn   bool            `json:"signedIn"`
	APIURL     string          `json:"apiUrl"`
	DeviceID   string          `json:"deviceId"`
	DeviceName string          `json:"deviceName"`
	Pending    *CloudPending   `json:"pending,omitempty"`
	Error      string          `json:"error,omitempty"`
	Account    *CloudAccount   `json:"account,omitempty"`
	SignedOut  *CloudSignedOut `json:"signedOut,omitempty"`
}

func NewCloudStatus(id string, signedIn bool, apiURL, deviceID, deviceName string, pending *CloudPending, errText string, account *CloudAccount, signedOut *CloudSignedOut) CloudStatus {
	return CloudStatus{"cloud.status", id, signedIn, apiURL, deviceID, deviceName, pending, errText, account, signedOut}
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
	// UpdatedAt and LastSeenAt are Unix milliseconds; LastSeenAt and OS are absent when unknown.
	UpdatedAt  int64  `json:"updatedAt"`
	OS         string `json:"os,omitempty"`
	LastSeenAt int64  `json:"lastSeenAt,omitempty"`
	// Route is "network", "relay", or null while none is chosen.
	Route *string `json:"route"`
}

// RefusedRelayFull is a cloud.machines' Refused when no relay slot was free.
const RefusedRelayFull = "relay_full"

// CloudRelay is how many of the account's relay slots are taken.
type CloudRelay struct {
	Used  int `json:"used"`
	Limit int `json:"limit"`
}

// CloudMachines answers cloud.machines and cloud.route with the account's machines. Refused is "relay_full" when a
// cloud.route asked for a relay slot none was free for; the list is then the current one.
type CloudMachines struct {
	Type     string         `json:"type"`
	ID       string         `json:"id"`
	Machines []CloudMachine `json:"machines"`
	Relay    CloudRelay     `json:"relay"`
	Refused  string         `json:"refused,omitempty"`
}

func NewCloudMachines(id string, machines []CloudMachine, relay CloudRelay, refused string) CloudMachines {
	if machines == nil {
		machines = []CloudMachine{}
	}
	return CloudMachines{"cloud.machines", id, machines, relay, refused}
}

// CloudDevice is a device signed in to the account. LastSeenAt is Unix milliseconds.
type CloudDevice struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	LastSeenAt int64  `json:"lastSeenAt"`
	Current    bool   `json:"current"`
}

// CloudDevices answers cloud.devices and cloud.revoke.
type CloudDevices struct {
	Type    string        `json:"type"`
	ID      string        `json:"id"`
	Devices []CloudDevice `json:"devices"`
}

func NewCloudDevices(id string, devices []CloudDevice) CloudDevices {
	if devices == nil {
		devices = []CloudDevice{}
	}
	return CloudDevices{"cloud.devices", id, devices}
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
	"cloud.route": func(f fields, m *ClientMessage) bool {
		return f.text("hostId", &m.HostID) && f.text("route", &m.Route) && (m.Route == "network" || m.Route == "relay") && f.optionalString("from", &m.From)
	},
	"cloud.deleteAccount": func(fields, *ClientMessage) bool { return true },
	"cloud.devices":       func(fields, *ClientMessage) bool { return true },
	"cloud.revoke":        func(f fields, m *ClientMessage) bool { return f.text("deviceId", &m.DeviceID) },
}

func CloudVerbs() []string {
	verbs := make([]string, 0, len(cloudVerbs))
	for verb := range cloudVerbs {
		verbs = append(verbs, verb)
	}
	slices.Sort(verbs)
	return verbs
}
