package ports

import (
	"maps"
	"os"
	"strconv"
	"strings"
)

// userHZ is the unit of /proc/<pid>/stat's times, 100 on every Linux ABI.
const userHZ = 100

func listeners(pids []int) []listener {
	sockets := map[string]listener{}
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, _ := os.ReadFile(f)
		maps.Copy(sockets, parseTCP(b))
	}
	if len(sockets) == 0 {
		return nil
	}
	var out []listener
	for _, pid := range pids {
		dir := "/proc/" + strconv.Itoa(pid) + "/fd/"
		fds, _ := os.ReadDir(dir)
		for _, fd := range fds {
			link, _ := os.Readlink(dir + fd.Name())
			inode, ok := strings.CutPrefix(link, "socket:[")
			if l, held := sockets[strings.TrimSuffix(inode, "]")]; ok && held {
				l.pid = pid
				out = append(out, l)
			}
		}
	}
	return out
}

func describe(pid int) (cwd string, startedAt int64, ok bool) {
	dir := "/proc/" + strconv.Itoa(pid) + "/"
	cwd, err := os.Readlink(dir + "cwd")
	stat, serr := os.ReadFile(dir + "stat")
	boot, berr := os.ReadFile("/proc/stat")
	if err != nil || serr != nil || berr != nil {
		return "", 0, false
	}
	ticks, tok := startTicks(stat)
	btime, bok := bootTime(boot)
	return cwd, btime + ticks/userHZ, tok && bok
}
