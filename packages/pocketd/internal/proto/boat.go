package proto

import (
	"maps"
	"slices"
)

// CapBoat gates the Boat account and machine verbs, for owner conns only.
const CapBoat = "boat.v1"

const (
	// CodeBoatSignin is a Boat sign-in that didn't finish, or can't start.
	CodeBoatSignin = "boat_signin"
	// CodeBoatScope is a verb that needs something the user didn't allow when signing in with Boat.
	CodeBoatScope = "boat_scope"
	// CodeNoBoat is a verb that needs the Boat account before one is connected.
	CodeNoBoat = "boat_not_connected"
	// CodeAgentLogin is a vendor login on a host that couldn't start.
	CodeAgentLogin = "agent_login"
)

// AgentLoginProviders are the agents whose own login can run on a host.
var AgentLoginProviders = []string{"claude", "codex"}

// BoatSizes are the machine sizes Boat sells; large and xlarge need a bigger plan.
var BoatSizes = []string{"small", "default", "large", "xlarge"}

var boatVerbs = map[string]verbDecoder{
	"boat.status":        func(fields, *ClientMessage) bool { return true },
	"boat.signin":        func(fields, *ClientMessage) bool { return true },
	"boat.signin.cancel": func(fields, *ClientMessage) bool { return true },
	"boat.disconnect":    func(fields, *ClientMessage) bool { return true },
	"boat.create": func(f fields, m *ClientMessage) bool {
		return f.text("name", &m.Name) && f.optionalString("size", &m.Size) && (m.Size == "" || slices.Contains(BoatSizes, m.Size)) &&
			f.optionalString("archiveDir", &m.ArchiveDir)
	},
	"host.wake":  func(f fields, m *ClientMessage) bool { return f.text("hostId", &m.HostID) },
	"host.sleep": func(f fields, m *ClientMessage) bool { return f.text("hostId", &m.HostID) },
	"host.agent_login": func(f fields, m *ClientMessage) bool {
		return f.text("hostId", &m.HostID) && f.text("provider", &m.Provider) && slices.Contains(AgentLoginProviders, m.Provider)
	},
	"host.agent_login.cancel": func(f fields, m *ClientMessage) bool { return f.text("hostId", &m.HostID) },
}

// BoatAccount answers boat.status and boat.disconnect, and is pushed when the account changes. Plan and Balance are
// set while connected, Account is its name, and Trial is Boat's free trial.
type BoatAccount struct {
	Type      string   `json:"type"`
	ID        string   `json:"id,omitempty"`
	Connected bool     `json:"connected"`
	Plan      string   `json:"plan,omitempty"`
	Balance   *float64 `json:"balance,omitempty"`
	Account   string   `json:"account,omitempty"`
	Trial     bool     `json:"trial,omitempty"`
}

func NewBoatAccount(id string, connected bool, plan string, balance *float64, account string, trial bool) BoatAccount {
	return BoatAccount{"boat.account", id, connected, plan, balance, account, trial}
}

// BoatSignin answers boat.signin: the address the user opens in a browser, which works for 15 minutes. The sign-in
// ends in a boat.account push, or an error with this request's id.
type BoatSignin struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	URL  string `json:"url"`
}

func NewBoatSignin(id, url string) BoatSignin { return BoatSignin{"boat.signin", id, url} }

// HostAgentLogin answers host.agent_login: the address that signs the provider in on the host, once the user opens it
// in a browser on this machine. It ends in host.agent_login.done.
type HostAgentLogin struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	HostID   string `json:"hostId"`
	Provider string `json:"provider"`
	URL      string `json:"url"`
}

func NewHostAgentLogin(id, hostID, provider, url string) HostAgentLogin {
	return HostAgentLogin{"host.agent_login", id, hostID, provider, url}
}

// HostAgentLoginDone is pushed when the login on a host ends; Message says why when it didn't work.
type HostAgentLoginDone struct {
	Type     string `json:"type"`
	HostID   string `json:"hostId"`
	Provider string `json:"provider"`
	OK       bool   `json:"ok"`
	Message  string `json:"message,omitempty"`
}

func NewHostAgentLoginDone(hostID, provider string, ok bool, message string) HostAgentLoginDone {
	return HostAgentLoginDone{"host.agent_login.done", hostID, provider, ok, message}
}

// BoatVerbs are the verbs boat.v1 adds, all owner only.
func BoatVerbs() []string {
	return slices.Sorted(maps.Keys(boatVerbs))
}
