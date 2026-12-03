//go:build darwin

package sysstat

import (
	"os"
	"slices"
	"testing"
)

func TestMacPressureLevels(t *testing.T) {
	for lvl, want := range map[uint32]string{1: "normal", 2: "elevated", 4: "high", 0: "", 3: ""} {
		if got := pressureName(lvl); got != want {
			t.Errorf("%d: %q, want %q", lvl, got, want)
		}
	}
}

func TestMacNetSkipsInterfacesThatRepeatOthersTraffic(t *testing.T) {
	for name, want := range map[string]bool{"en0": false, "en5": false, "utun4": true, "tailscale0": true, "bridge100": true, "awdl0": true, "llw0": true} {
		if got := virtualIface(name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

func TestMacListsProcessesItCannotMeasureAsRestricted(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can measure everything")
	}
	st, err := Read(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range st.Procs {
		if p.Pid != 1 {
			continue
		}
		if !p.Restricted || p.CPUMs != 0 || p.RSS != 0 || p.Name != "launchd" || p.User != "root" || p.Ppid != 0 || p.Start == 0 || p.Cmd == "" {
			t.Fatalf("%+v", p)
		}
		return
	}
	t.Fatal("launchd is not listed")
}

func TestMacReadsCPUSplitGPUBatteryAndEnergy(t *testing.T) {
	st, err := Read(true)
	if err != nil {
		t.Fatal(err)
	}
	if split := st.CPU.User + st.CPU.System; split == 0 || split > st.CPU.Busy {
		t.Errorf("user %d + system %d of busy %d", st.CPU.User, st.CPU.System, st.CPU.Busy)
	}
	if g := st.GPU; g == nil {
		t.Log("no accelerator statistics on this machine")
	} else if g.Name == "" || g.Util < 0 || g.Util > 100 {
		t.Errorf("%+v", *g)
	}
	if b := st.Battery; b != nil && (b.Pct < 0 || b.Pct > 100 || b.Health < 0 || b.Health > 100) {
		t.Errorf("%+v", *b)
	}
	// A VM, like CI's, counts no energy for any process.
	counted := slices.ContainsFunc(st.Procs, func(p Proc) bool { return p.EnergyNj > 0 })
	for _, p := range st.Procs {
		if p.Pid == os.Getpid() {
			if counted && p.EnergyNj == 0 {
				t.Errorf("no energy for our own process: %+v", p)
			}
			if p.Footprint == 0 {
				t.Errorf("no footprint for our own process: %+v", p)
			}
			return
		}
	}
	t.Fatal("this process is not listed")
}
