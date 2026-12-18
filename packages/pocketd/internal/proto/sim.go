package proto

// CapSim gates sim.open: pocketd shows this machine's Simulators and emulators, and its hosts', on a page it serves.
const CapSim = "sim.v1"

// CapSimShow gates sim.show, so only a client that can put the page beside a chat hears of it.
const CapSimShow = "sim.show.v1"

var simVerbs = map[string]verbDecoder{
	"sim.open": func(fields, *ClientMessage) bool { return true },
}

// SimOpened answers sim.open with the page that shows and drives the devices. Its URL carries the token the page's
// requests need, so it is only for the peer that asked.
type SimOpened struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	URL  string `json:"url"`
}

func NewSimOpened(id, url string) SimOpened { return SimOpened{"sim.opened", id, url} }

// SimShow says agentId started using a device, for a client showing that chat to show the device too. HostID is "" for a
// device of the machine that sends this, else the id that machine knows its host by.
type SimShow struct {
	Type    string `json:"type"`
	AgentID string `json:"agentId"`
	HostID  string `json:"hostId"`
	UDID    string `json:"udid"`
}

func NewSimShow(agent, host, udid string) SimShow { return SimShow{"sim.show", agent, host, udid} }
