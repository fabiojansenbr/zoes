package ports

/*
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include <libproc.h>
#include <sys/proc_info.h>
#include <arpa/inet.h>

typedef struct { int port; int v6; uint8_t addr[16]; } listening;

static int listening_sockets(int pid, listening *out, int cap) {
	int size = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, NULL, 0);
	if (size <= 0) return 0;
	struct proc_fdinfo *fds = malloc(size);
	if (!fds) return 0;
	size = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, fds, size);
	int n = 0;
	for (int i = 0; i < size / (int)PROC_PIDLISTFD_SIZE && n < cap; i++) {
		if (fds[i].proc_fdtype != PROX_FDTYPE_SOCKET) continue;
		struct socket_fdinfo si;
		if (proc_pidfdinfo(pid, fds[i].proc_fd, PROC_PIDFDSOCKETINFO, &si, sizeof si) < (int)sizeof si) continue;
		if (si.psi.soi_kind != SOCKINFO_TCP || si.psi.soi_proto.pri_tcp.tcpsi_state != TSI_S_LISTEN) continue;
		struct in_sockinfo *in = &si.psi.soi_proto.pri_tcp.tcpsi_ini;
		out[n].port = ntohs((uint16_t)in->insi_lport);
		out[n].v6 = (in->insi_vflag & INI_IPV6) != 0;
		if (out[n].v6) memcpy(out[n].addr, &in->insi_laddr.ina_6, 16);
		else memcpy(out[n].addr, &in->insi_laddr.ina_46.i46a_addr4, 4);
		n++;
	}
	free(fds);
	return n;
}

static int describe(int pid, char *cwd, int cap, uint64_t *started) {
	struct proc_vnodepathinfo v;
	struct proc_bsdinfo b;
	if (proc_pidinfo(pid, PROC_PIDVNODEPATHINFO, 0, &v, sizeof v) < (int)sizeof v) return 0;
	if (proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &b, sizeof b) < (int)sizeof b) return 0;
	strlcpy(cwd, v.pvi_cdir.vip_path, cap);
	*started = b.pbi_start_tvsec;
	return 1;
}
*/
import "C"

import (
	"net/netip"
	"unsafe"
)

// maxListening is more ports than one process serves.
const maxListening = 64

func listeners(pids []int) []listener {
	var out []listener
	var found [maxListening]C.listening
	for _, pid := range pids {
		n := C.listening_sockets(C.int(pid), &found[0], maxListening)
		for _, f := range found[:n] {
			b := C.GoBytes(unsafe.Pointer(&f.addr[0]), 16)
			if f.v6 == 0 {
				b = b[:4]
			}
			addr, _ := netip.AddrFromSlice(b)
			out = append(out, listener{pid, int(f.port), addr.Unmap()})
		}
	}
	return out
}

func describe(pid int) (cwd string, startedAt int64, ok bool) {
	var path [C.PROC_PIDPATHINFO_MAXSIZE]C.char
	var started C.uint64_t
	if C.describe(C.int(pid), &path[0], C.int(len(path)), &started) == 0 {
		return "", 0, false
	}
	return C.GoString(&path[0]), int64(started), true
}
