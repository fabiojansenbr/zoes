package proto

// CapMachines: machine.list names the machines this one is connected to, and machine.offer gets a code to pair with one.
const CapMachines = "machines.v1"

// Machine is a machine this one is connected to, as a phone sees it: nothing of how ssh reaches it.
type Machine struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// HostID is hello.ok's there, so a phone knows one it already paired with; absent while it's offline.
	HostID string `json:"hostId,omitempty"`
	Online bool   `json:"online"`
	// Tailnet is whether it runs Tailscale, which a phone needs to reach it.
	Tailnet  bool `json:"tailnet"`
	Projects int  `json:"projects"`
}

type MachineList struct {
	Type     string    `json:"type"`
	ID       string    `json:"id"`
	Machines []Machine `json:"machines"`
}

func NewMachineList(id string, machines []Machine) MachineList {
	if machines == nil {
		machines = []Machine{}
	}
	return MachineList{"machine.list", id, machines}
}

var machineVerbs = map[string]verbDecoder{
	"machine.list":  func(fields, *ClientMessage) bool { return true },
	"machine.offer": func(f fields, m *ClientMessage) bool { return f.text("machineId", &m.HostID) },
}
