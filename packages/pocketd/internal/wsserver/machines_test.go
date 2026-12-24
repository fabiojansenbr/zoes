package wsserver

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"pocketd/internal/devices"
	"pocketd/internal/hosts"
	"pocketd/internal/peer"
	"pocketd/internal/statedb/dbtest"
)

func withMachine(t *testing.T, name string) func(*Server) {
	manager, err := hosts.Open(dbtest.Open(t, filepath.Join(t.TempDir(), "pocketd.db")), hosts.Paths{Home: t.TempDir()}, os.Environ, "1.0.0", "Mac")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Add(hosts.Target{Kind: hosts.KindAddress, Addr: "10.0.4.12", Port: 22, User: "lena", KeyFile: "~/.ssh/k"}, name); err != nil {
		t.Fatal(err)
	}
	return func(s *Server) { s.Hosts = &Hosts{Manager: manager} }
}

func TestAPhoneSeesTheMachinesWithNothingOfHowSSHReachesThem(t *testing.T) {
	phone := peer.FromDevice(devices.Device{ID: "d1", Scopes: devices.PhoneScopes})
	_, _, p := local(t, phone, withMachine(t, "build-box"))
	helloAs(p)
	p.send(`{"type":"machine.list","id":"m1"}`)
	m := p.recv()
	machines, _ := m["machines"].([]any)
	if m["type"] != "machine.list" || m["id"] != "m1" || len(machines) != 1 {
		t.Fatalf("%v", m)
	}
	id := machines[0].(map[string]any)["id"]
	if want := map[string]any{"id": id, "name": "build-box", "online": false, "tailnet": false, "projects": 0.0}; !reflect.DeepEqual(machines[0], want) {
		t.Fatalf("got %v", machines[0])
	}
	p.send(`{"type":"machine.offer","id":"m2","machineId":"gone"}`)
	if m := p.recv(); m["type"] != "error" || m["id"] != "m2" || m["code"] != "unknown_host" {
		t.Fatalf("%v", m)
	}
}

func TestAPhoneThatCantStartSessionsGetsNoCodeForAnotherMachine(t *testing.T) {
	_, _, p := local(t, peer.FromDevice(devices.Device{ID: "d1", Scopes: devices.LegacyScopes}), withMachine(t, "build-box"))
	helloAs(p)
	p.send(`{"type":"machine.offer","id":"m1","machineId":"build-box"}`)
	if m := p.recv(); m["code"] != "scope_denied" {
		t.Fatalf("%v", m)
	}
}

func TestAMachineNamedByItsAddressKeepsTheAddressFromAPhone(t *testing.T) {
	_, _, p := local(t, peer.FromDevice(devices.Device{ID: "d1", Scopes: devices.PhoneScopes}), withMachine(t, ""))
	helloAs(p)
	p.send(`{"type":"machine.list","id":"m1"}`)
	list := p.recv()
	id := list["machines"].([]any)[0].(map[string]any)["id"].(string)
	p.send(`{"type":"machine.offer","id":"m2","machineId":"` + id + `"}`)
	refusal := p.recv()
	if refusal["type"] != "error" || refusal["code"] == "unknown_host" {
		t.Fatalf("%v", refusal)
	}
	for _, m := range []map[string]any{list, refusal} {
		if s := fmt.Sprint(m); strings.Contains(s, "10.0.4.12") || strings.Contains(s, "10-0-4-12") {
			t.Fatalf("names the address: %s", s)
		}
	}
}

func TestADeviceWithoutEveryPhoneScopeGetsNoCode(t *testing.T) {
	_, _, p := local(t, peer.FromDevice(devices.Device{ID: "d1", Scopes: []devices.Scope{"spawn"}}), withMachine(t, "build-box"))
	helloAs(p)
	p.send(`{"type":"machine.offer","id":"m1","machineId":"x"}`)
	if m := p.recv(); m["code"] != "scope_denied" {
		t.Fatalf("%v", m)
	}
}
