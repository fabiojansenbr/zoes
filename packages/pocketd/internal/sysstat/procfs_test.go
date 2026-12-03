package sysstat

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func sample(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCPUBusyIsEverythingButIdleAndIowait(t *testing.T) {
	c, err := parseStat(sample(t, "stat.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if c != (CPU{Busy: 8125, Total: 8009325, User: 4855, System: 3240}) {
		t.Fatalf("%+v", c)
	}
}

func TestBootTimeComesFromBtime(t *testing.T) {
	if got, err := parseBtime(sample(t, "stat.txt")); err != nil || got != 1764400000 {
		t.Fatalf("%d %v", got, err)
	}
}

func TestLoadAverages(t *testing.T) {
	got, err := parseLoadavg(sample(t, "loadavg.txt"))
	if err != nil || got != [3]float64{0.52, 0.48, 0.40} {
		t.Fatalf("%v %v", got, err)
	}
}

func parts(m Mem) map[string]uint64 {
	out := map[string]uint64{}
	for _, p := range m.Parts {
		out[p.Name] = p.Bytes
	}
	return out
}

func TestMemoryPartsAddUpToWhatIsInUse(t *testing.T) {
	m, err := memFromInfo(parseMeminfo(sample(t, "meminfo.txt")))
	if err != nil {
		t.Fatal(err)
	}
	const kb = 1024
	want := map[string]uint64{"App": 7024000 * kb, "Kernel": 360000 * kb, "Cached": 6500000 * kb}
	if got := parts(m); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	var used uint64
	for _, p := range m.Parts {
		if !p.Cache {
			used += p.Bytes
		}
	}
	if m.Total != 16384000*kb || used != (16384000-9000000)*kb {
		t.Fatalf("total %d used %d", m.Total, used)
	}
	if m.Parts[len(m.Parts)-1].Name != "Cached" || !m.Parts[len(m.Parts)-1].Cache {
		t.Fatalf("Cached must be the cache part: %+v", m.Parts)
	}
	if m.SwapTotal != 2097152*kb || m.SwapUsed != 97152*kb {
		t.Fatalf("swap %d/%d", m.SwapUsed, m.SwapTotal)
	}
}

func TestZswapIsItsOwnPartOnlyWhenItHoldsPages(t *testing.T) {
	const kb = 1024
	m, err := memFromInfo(parseMeminfo(sample(t, "meminfo_zswap.txt")))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]uint64{"App": 6874000 * kb, "Kernel": 360000 * kb, "Compressed": 150000 * kb, "Cached": 6500000 * kb}
	if got := parts(m); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	for _, f := range []string{"meminfo.txt", "meminfo_zswap_empty.txt"} {
		m, _ := memFromInfo(parseMeminfo(sample(t, f)))
		if _, ok := parts(m)["Compressed"]; ok {
			t.Errorf("%s has a Compressed part", f)
		}
	}
}

func TestMeminfoWithoutATotalIsAnError(t *testing.T) {
	if _, err := memFromInfo(parseMeminfo([]byte("MemFree: 1 kB\n"))); err == nil {
		t.Fatal("no error")
	}
}

func TestPressureGradesTheSomeLineNotFull(t *testing.T) {
	psi := sample(t, "pressure_memory.txt")
	if got := pressureOf(psi); got != "elevated" {
		t.Fatalf("some avg10=12.34 with full avg10=40: %q", got)
	}
	for avg, want := range map[string]string{"0.00": "normal", "9.99": "normal", "10.00": "elevated", "29.99": "elevated", "30.00": "high", "88.00": "high"} {
		if got := pressureOf([]byte("some avg10=" + avg + " avg60=0 avg300=0 total=1\n")); got != want {
			t.Errorf("avg10=%s: %q, want %q", avg, got, want)
		}
	}
}

func TestPressureIsEmptyWithoutPSI(t *testing.T) {
	if got := pressureOf(nil); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestDiskCountsWholePhysicalDisksOnly(t *testing.T) {
	whole := map[string]bool{"loop0": true, "sda": true, "nvme0n1": true, "dm-0": true, "md0": true, "ram0": true, "sr0": true}
	r, w := parseDiskstats(sample(t, "diskstats.txt"), func(n string) bool { return whole[n] })
	if r != (2000+10000)*512 || w != (4000+20000)*512 {
		t.Fatalf("read %d written %d", r, w)
	}
}

func TestMountsKeepRealLocalFilesystemsOncePerDevice(t *testing.T) {
	got := parseMounts(sample(t, "mounts.txt"))
	want := []mount{
		{"/dev/nvme0n1p2", "/", "ext4"},
		{"/dev/nvme0n1p1", "/boot/efi", "vfat"},
		{"/dev/sdb1", "/mnt/my disk", "xfs"},
		{"/dev/sdc1", "/home", "btrfs"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestVolumesAreNamedByTheirLastPathElement(t *testing.T) {
	for in, want := range map[string]string{"/": "root", "/boot/efi": "efi", "/mnt/my disk": "my disk"} {
		if got := volumeName(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestNetUsesThePrimaryInterfaceNotASum(t *testing.T) {
	b := sample(t, "netdev.txt")
	for primary, want := range map[string][3]any{
		"eth0":       {"eth0", uint64(9000000), uint64(1000000)},
		"tailscale0": {"tailscale0", uint64(3000000), uint64(4000000)},
		"":           {"eth0", uint64(9000000), uint64(1000000)},
		"wlan9":      {"eth0", uint64(9000000), uint64(1000000)},
	} {
		iface, rx, tx := parseNetDev(b, primary)
		if got := [3]any{iface, rx, tx}; got != want {
			t.Errorf("primary %q: %v, want %v", primary, got, want)
		}
	}
}

func TestNetNeverPicksLoopback(t *testing.T) {
	iface, _, _ := parseNetDev([]byte("    lo: 9 1 0 0 0 0 0 0 9 1 0 0 0 0 0 0\n"), "lo")
	if iface != "" {
		t.Fatalf("%q", iface)
	}
}

func TestDefaultRouteIsTheLowestMetric(t *testing.T) {
	if got := parseDefaultRoute(sample(t, "route.txt")); got != "eth0" {
		t.Fatalf("%q", got)
	}
	if got := parseDefaultRoute([]byte("Iface\tDestination\n")); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestProcStatSurvivesANameWithParentheses(t *testing.T) {
	ps, err := parseProcStat(sample(t, "proc_stat_awkward.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if ps != (procStat{name: "tmux: server) (x", ppid: 1, ticks: 200, start: 5000}) {
		t.Fatalf("%+v", ps)
	}
	if ticksToMs(ps.ticks) != 2000 {
		t.Fatalf("%d ms", ticksToMs(ps.ticks))
	}
}

func TestProcStatOfAKernelThread(t *testing.T) {
	ps, err := parseProcStat(sample(t, "proc_stat_kthread.txt"))
	if err != nil || ps.name != "kthreadd" || ps.ppid != 0 || ps.ticks != 3 || ps.start != 2 {
		t.Fatalf("%+v %v", ps, err)
	}
}

func TestProcStatWithoutAnyNameIsRefused(t *testing.T) {
	if _, err := parseProcStat([]byte("42 S 1 2 3")); err == nil {
		t.Fatal("no error")
	}
	if _, err := parseProcStat([]byte("42 (x) S 1")); err == nil {
		t.Fatal("no error for a short line")
	}
}

func TestCmdlineJoinsArgvAndNamesKernelThreads(t *testing.T) {
	if got := parseCmdline(sample(t, "proc_cmdline.bin"), "tmux: server"); got != "/usr/bin/tmux -L work" {
		t.Fatalf("%q", got)
	}
	if got := parseCmdline(nil, "kthreadd"); got != "[kthreadd]" {
		t.Fatalf("%q", got)
	}
}

func TestStatusUIDIsTheRealOne(t *testing.T) {
	if got, err := parseStatusUID(sample(t, "proc_status.txt")); err != nil || got != 1000 {
		t.Fatalf("%d %v", got, err)
	}
}

func TestStatmResidentPages(t *testing.T) {
	if got, err := parseStatmPages(sample(t, "proc_statm.txt")); err != nil || got != 900 {
		t.Fatalf("%d %v", got, err)
	}
}

func TestMachineAndSystemNames(t *testing.T) {
	if got := parseCPUModel(sample(t, "cpuinfo.txt")); got != "Intel(R) Core(TM) i7-8550U CPU @ 1.80GHz" {
		t.Fatalf("%q", got)
	}
	if got := parseCPUModel(sample(t, "cpuinfo_arm.txt")); got != "" {
		t.Fatalf("%q", got)
	}
	if got := parsePrettyName(sample(t, "os-release.txt")); got != "Ubuntu 24.04.1 LTS" {
		t.Fatalf("%q", got)
	}
}

func TestMountEscapesAreUndone(t *testing.T) {
	for in, want := range map[string]string{`/mnt/a\040b`: "/mnt/a b", `/x\134y`: `/x\y`, `/plain`: "/plain", `/trail\04`: `/trail\04`} {
		if got := unescapeMount(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestMemoryPartsNeverAddUpToMoreThanTheMachineHas(t *testing.T) {
	m, err := memFromInfo(parseMeminfo([]byte("MemTotal: 1000 kB\nMemAvailable: 100 kB\nCached: 800 kB\nSUnreclaim: 50 kB\n")))
	if err != nil {
		t.Fatal(err)
	}
	var sum uint64
	for _, p := range m.Parts {
		sum += p.Bytes
	}
	if sum > m.Total {
		t.Fatalf("parts add up to %d, over the %d total: %+v", sum, m.Total, m.Parts)
	}
}
