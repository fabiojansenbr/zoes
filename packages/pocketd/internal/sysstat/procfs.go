package sysstat

import (
	"bufio"
	"bytes"
	"errors"
	"math"
	"path"
	"strconv"
	"strings"
)

// The parsers here read Linux's /proc and /sys text. They carry no build tag so
// their tests run on any OS.

// clockTick is USER_HZ, which is 100 on every Linux ABI that matters.
const clockTick = 100

func parseUints(fields []string) ([]uint64, error) {
	out := make([]uint64, len(fields))
	for i, f := range fields {
		n, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}

// parseStat reads the aggregate "cpu" line of /proc/stat. Guest time is already
// inside user, so only the first eight columns are summed. User is user and
// nice time; System is system, irq and softirq.
func parseStat(b []byte) (CPU, error) {
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] != "cpu" {
			continue
		}
		f = f[1:]
		if len(f) < 5 {
			return CPU{}, errors.New("short cpu line in /proc/stat")
		}
		f = f[:min(len(f), 8)]
		n, err := parseUints(f)
		if err != nil {
			return CPU{}, err
		}
		var total uint64
		for _, v := range n {
			total += v
		}
		idle := n[3] + n[4]
		cpu := CPU{Busy: total - idle, Total: total, User: n[0] + n[1], System: n[2]}
		if len(n) >= 7 {
			cpu.System += n[5] + n[6]
		}
		return cpu, nil
	}
	return CPU{}, errors.New("no cpu line in /proc/stat")
}

func parseLoadavg(b []byte) ([3]float64, error) {
	f := strings.Fields(string(b))
	var out [3]float64
	if len(f) < 3 {
		return out, errors.New("short /proc/loadavg")
	}
	for i := range out {
		v, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return out, err
		}
		out[i] = v
	}
	return out, nil
}

// parseMeminfo gives bytes by key. Lines without a kB unit (HugePages_Total) are plain counts.
func parseMeminfo(b []byte) map[string]uint64 {
	out := map[string]uint64{}
	for line := range strings.Lines(string(b)) {
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}
		if len(f) > 1 && f[1] == "kB" {
			n *= 1024
		}
		out[key] = n
	}
	return out
}

// memFromInfo splits what is in use (MemTotal - MemAvailable) into the
// kernel's own memory, zswap's pool and the rest as App. Cached is what the
// kernel can drop; Shmem sits in Cached's counters but cannot be dropped, so
// it stays in App.
func memFromInfo(info map[string]uint64) (Mem, error) {
	total := info["MemTotal"]
	if total == 0 {
		return Mem{}, errors.New("no MemTotal in /proc/meminfo")
	}
	kernel := info["SUnreclaim"] + info["KernelStack"] + info["PageTables"]
	compressed := info["Zswap"]
	app := sub(sub(sub(total, info["MemAvailable"]), kernel), compressed)
	// Under pressure the cache can outgrow MemAvailable, which already holds
	// back reserves, so it gets only what the other parts leave.
	cached := min(sub(info["Buffers"]+info["Cached"]+info["SReclaimable"], info["Shmem"]), sub(total, app+kernel+compressed))
	parts := []Part{{Name: "App", Bytes: app}, {Name: "Kernel", Bytes: kernel}}
	if compressed > 0 {
		parts = append(parts, Part{Name: "Compressed", Bytes: compressed})
	}
	parts = append(parts, Part{Name: "Cached", Bytes: cached, Cache: true})
	return Mem{
		Total:     total,
		Parts:     parts,
		SwapTotal: info["SwapTotal"],
		SwapUsed:  sub(info["SwapTotal"], info["SwapFree"]),
	}, nil
}

func sub(a, b uint64) uint64 {
	if b > a {
		return 0
	}
	return a - b
}

// parsePSI reads "some avg10" from /proc/pressure/memory.
func parsePSI(b []byte) (float64, bool) {
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "some" {
			continue
		}
		for _, kv := range f[1:] {
			if v, ok := strings.CutPrefix(kv, "avg10="); ok {
				n, err := strconv.ParseFloat(v, 64)
				return n, err == nil
			}
		}
	}
	return 0, false
}

// pressureOf grades PSI's some avg10, and is "" when the kernel has no PSI (psi is nil).
func pressureOf(psi []byte) string {
	avg10, ok := parsePSI(psi)
	switch {
	case !ok:
		return ""
	case avg10 < 10:
		return "normal"
	case avg10 < 30:
		return "elevated"
	}
	return "high"
}

// skipDevice is a block device that is not a disk: loop, ram, zram, device-mapper, md, optical, floppy, nbd.
func skipDevice(name string) bool {
	for _, p := range []string{"loop", "ram", "zram", "dm-", "md", "sr", "fd", "nbd"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// parseDiskstats sums sectors read and written over whole physical disks.
// whole says whether /sys/block lists the name, which leaves out partitions.
func parseDiskstats(b []byte, whole func(name string) bool) (read, written uint64) {
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 10 || skipDevice(f[2]) || !whole(f[2]) {
			continue
		}
		r, err1 := strconv.ParseUint(f[5], 10, 64)
		w, err2 := strconv.ParseUint(f[9], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		read += r * 512
		written += w * 512
	}
	return read, written
}

type mount struct{ dev, point, fs string }

var localFS = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true, "zfs": true,
	"f2fs": true, "vfat": true, "exfat": true, "ntfs": true, "ntfs3": true, "apfs": true,
	"hfsplus": true, "reiserfs": true, "jfs": true, "bcachefs": true,
}

// parseMounts keeps real local filesystems, once per device: a bind mount or a
// btrfs subvolume shares its device's space, so the first mount stands for it.
func parseMounts(b []byte) []mount {
	var out []mount
	seen := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 || !localFS[f[2]] || seen[f[0]] {
			continue
		}
		seen[f[0]] = true
		out = append(out, mount{dev: f[0], point: unescapeMount(f[1]), fs: f[2]})
	}
	return out
}

// unescapeMount undoes the kernel's octal escapes (\040 for a space) in a mount point.
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				sb.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func volumeName(point string) string {
	if point == "/" {
		return "root"
	}
	return path.Base(point)
}

// parseDefaultRoute names the interface of the default route with the lowest
// metric, or "" when there is none.
func parseDefaultRoute(b []byte) string {
	var iface string
	best := uint64(math.MaxUint64)
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		if m, err := strconv.ParseUint(f[6], 10, 64); err == nil && m < best {
			iface, best = f[0], m
		}
	}
	return iface
}

// parseNetDev reads the bytes of one interface: primary if it is listed,
// otherwise the busiest one that is not loopback.
func parseNetDev(b []byte, primary string) (iface string, rx, tx uint64) {
	for line := range strings.Lines(string(b)) {
		name, rest, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "lo" {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 9 {
			continue
		}
		r, err1 := strconv.ParseUint(f[0], 10, 64)
		t, err2 := strconv.ParseUint(f[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		if name == primary {
			return name, r, t
		}
		if iface == "" || r+t > rx+tx {
			iface, rx, tx = name, r, t
		}
	}
	return iface, rx, tx
}

// procStat is what /proc/<pid>/stat holds that a Proc needs.
type procStat struct {
	name string
	ppid int
	// ticks is utime+stime; start is when the process began, in ticks after boot.
	ticks, start uint64
}

// parseProcStat finds the name between the first "(" and the last ")": a
// process may call itself anything, spaces and parentheses included.
func parseProcStat(b []byte) (procStat, error) {
	s := string(b)
	open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return procStat{}, errors.New("no comm in stat")
	}
	f := strings.Fields(s[end+1:])
	// After the name: state, ppid, ... utime is the 12th field, stime the 13th, starttime the 20th.
	if len(f) < 20 {
		return procStat{}, errors.New("short stat")
	}
	ppid, err := strconv.Atoi(f[1])
	if err != nil {
		return procStat{}, err
	}
	t, err := parseUints(f[11:13])
	if err != nil {
		return procStat{}, err
	}
	start, err := strconv.ParseUint(f[19], 10, 64)
	if err != nil {
		return procStat{}, err
	}
	return procStat{name: s[open+1 : end], ppid: ppid, ticks: t[0] + t[1], start: start}, nil
}

// parseBtime gives the boot time, in Unix seconds, from /proc/stat.
func parseBtime(b []byte) (int64, error) {
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		}
	}
	return 0, errors.New("no btime in /proc/stat")
}

func ticksToMs(ticks uint64) uint64 { return ticks * 1000 / clockTick }

// parseStatusUID gives the real uid from /proc/<pid>/status.
func parseStatusUID(b []byte) (uint32, error) {
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "Uid:"); ok {
			f := strings.Fields(v)
			if len(f) == 0 {
				break
			}
			n, err := strconv.ParseUint(f[0], 10, 32)
			return uint32(n), err
		}
	}
	return 0, errors.New("no Uid in status")
}

// parseCmdline joins argv; a kernel thread has none, so it shows as [name].
func parseCmdline(b []byte, name string) string {
	b = bytes.TrimRight(b, "\x00")
	if len(b) == 0 {
		return "[" + name + "]"
	}
	return string(bytes.ReplaceAll(b, []byte{0}, []byte{' '}))
}

// parseStatmPages gives resident pages from /proc/<pid>/statm.
func parseStatmPages(b []byte) (uint64, error) {
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return 0, errors.New("short statm")
	}
	return strconv.ParseUint(f[1], 10, 64)
}

func parseCPUModel(b []byte) string {
	for line := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "model name" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parsePrettyName(b []byte) string {
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
			return unquote(v)
		}
	}
	return ""
}

func unquote(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return strings.Trim(s, `"'`)
}
