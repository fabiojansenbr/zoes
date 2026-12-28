// Package instaboxtest is a fake Instabox API for tests: sandboxes in memory, with the states and answers the client
// acts on.
package instaboxtest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Sandbox struct {
	ID, Name, State string
	VCPUs, MemMiB   int
	// GPU is what the create named, as "l4:2".
	GPU, Template string
	Keys          []string
	// Queue is its place in line, 0 for none, and Waits what for: "create" or "start".
	Queue   int
	Waits   string
	Started time.Time
}

type Server struct {
	*httptest.Server
	// Key is the only API key that works.
	Key string
	// Tier is the account's plan; a free one has room for one sandbox.
	Tier string
	// Host and Port are where Connect says ssh reaches a sandbox, and CA what signs the gateway's host key.
	Host string
	Port int
	CA   string

	mu        sync.Mutex
	sandboxes map[string]*Sandbox
	made      map[string]string
	hold      bool
	lost      bool
	refuse    string
	signing   string
	busy      bool
	org       string
	calls     []string
}

func New(key string) *Server {
	s := &Server{Key: key, Tier: "pro", Host: "127.0.0.1", Port: 2222, CA: "ssh-ed25519 GATEWAYCA", org: "org_1", sandboxes: map[string]*Sandbox{}, made: map[string]string{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// SetKey changes the only API key that works.
func (s *Server) SetKey(key string) { s.mu.Lock(); s.Key = key; s.mu.Unlock() }

// SetOrg changes whose the key is.
func (s *Server) SetOrg(org string) { s.mu.Lock(); s.org = org; s.mu.Unlock() }

// Refuse turns every create and resume down with a 429 of this code, without a look at its key; "" stops.
func (s *Server) Refuse(code string) { s.mu.Lock(); s.refuse = code; s.mu.Unlock() }

// Busy leaves no GPU or Mac free: a create or start that can wait stands in line.
func (s *Server) Busy(on bool) { s.mu.Lock(); s.busy = on; s.mu.Unlock() }

// Place moves a sandbox in its line; at 0 it leaves it and runs.
func (s *Server) Place(id string, at int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sandboxes[id].Queue = at; at == 0 {
		s.sandboxes[id].State = "running"
	}
}

// RefuseKeys answers every Connect with a 503 of this code; "" stops.
func (s *Server) RefuseKeys(code string) { s.mu.Lock(); s.signing = code; s.mu.Unlock() }

// LoseAnswers makes each sandbox asked for, but answers 502.
func (s *Server) LoseAnswers(on bool) { s.mu.Lock(); s.lost = on; s.mu.Unlock() }

// Hold leaves every sandbox created or resumed after it starting.
func (s *Server) Hold() { s.mu.Lock(); s.hold = true; s.mu.Unlock() }

func (s *Server) Get(id string) (Sandbox, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.sandboxes[id]
	if !ok {
		return Sandbox{}, false
	}
	return *b, true
}

func (s *Server) Count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.sandboxes) }

func (s *Server) SetState(id, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sandboxes[id].State = state
}

// Forget drops a sandbox as if it had been deleted on Instabox's own page.
func (s *Server) Forget(id string) { s.mu.Lock(); delete(s.sandboxes, id); s.mu.Unlock() }

// Calls is each call so far, as "POST start".
func (s *Server) Calls() []string { s.mu.Lock(); defer s.mu.Unlock(); return slices.Clone(s.calls) }

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]any{"error": map[string]any{"code": code, "message": code, "retryable": false}})
}

func (s *Server) wire(b *Sandbox) map[string]any {
	out := map[string]any{"id": b.ID, "name": b.Name, "state": b.State, "runtime": map[string]any{"ready": b.State == "running"},
		"spec": map[string]any{"vcpus": b.VCPUs, "memMiB": b.MemMiB, "persistentDiskGiB": 20}, "runStartedAt": b.Started}
	if kind, count, ok := strings.Cut(b.GPU, ":"); ok {
		n, _ := strconv.Atoi(count)
		out["spec"] = map[string]any{"vcpus": b.VCPUs, "memMiB": b.MemMiB, "persistentDiskGiB": 200, "gpuType": kind, "gpus": n}
	}
	if b.Queue > 0 {
		out["queue"] = map[string]any{"id": b.entry(), "kind": b.Waits, "state": "queued", "position": b.Queue}
	}
	return out
}

// entry is the id of its place in line: Macs have a line of their own.
func (b *Sandbox) entry() string {
	if b.GPU != "" {
		return "gq_" + b.ID
	}
	return "mq_" + b.ID
}

// leaveLine ends the wait of the entry called id, as Instabox does: one never made is deleted.
func (s *Server) leaveLine(w http.ResponseWriter, id string) {
	for _, b := range s.sandboxes {
		if b.entry() != id {
			continue
		}
		if b.Queue == 0 {
			fail(w, http.StatusConflict, "operation_conflict")
			return
		}
		if b.Queue = 0; b.Waits == "create" {
			delete(s.sandboxes, b.ID)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	fail(w, http.StatusNotFound, "not_found")
}

// templates is what Instabox answered on 2026-12-28, cut to what the client reads.
const templates = `{"templates":[
{"id":"agent-browser","os":"linux","latest":true,"default":true,"defaultSpec":{"vcpus":4,"memMiB":8192,"persistentDiskGiB":20}},
{"id":"gpu","os":"linux","latest":false,"gpu":true,"defaultSpec":{"vcpus":4,"memMiB":8192,"persistentDiskGiB":20},"gpuTypes":[{"type":"k80","model":"Old","memGiB":12,"sizes":[{"vcpus":4,"memMiB":8192}],"counts":[1],"hourUSD":0.1,"default":true}]},
{"id":"gpu","os":"linux","latest":true,"gpu":true,"defaultSpec":{"vcpus":4,"memMiB":8192,"persistentDiskGiB":20},"gpuTypes":[
 {"type":"l4","model":"NVIDIA L4","memGiB":24,"sizes":[{"vcpus":11,"memMiB":36864,"persistentDiskGiB":200}],"counts":[1,2],"hourUSD":0.64,"default":true},
 {"type":"pro6000","model":"NVIDIA RTX PRO 6000 Blackwell Server Edition","memGiB":96,"sizes":[{"vcpus":28,"memMiB":147456,"persistentDiskGiB":200},{"vcpus":44,"memMiB":147456,"persistentDiskGiB":200}],"counts":[1],"hourUSD":2.69,"default":true}]},
{"id":"gpu-inference","os":"linux","latest":true,"gpu":true,"defaultSpec":{"vcpus":4,"memMiB":8192,"persistentDiskGiB":20},"gpuTypes":[{"type":"l4","model":"NVIDIA L4","memGiB":24,"sizes":[{"vcpus":11,"memMiB":36864,"persistentDiskGiB":200}],"counts":[1,2],"hourUSD":0.64}]},
{"id":"gpu-metal","os":"linux","latest":true,"gpu":true,"gpuMode":"metal","defaultSpec":{"vcpus":4,"memMiB":8192,"persistentDiskGiB":20},"gpuTypes":[{"type":"rtx4090","model":"NVIDIA GeForce RTX 4090","memGiB":24,"sizes":[{"vcpus":12,"memMiB":24576,"persistentDiskGiB":200}],"counts":[1],"hourUSD":0.59,"default":true}]},
{"id":"macos","os":"macos","latest":true,"pool":"mac","defaultSpec":{"vcpus":12,"memMiB":24576,"persistentDiskGiB":256},"minimumLease":{"hours":24,"hourUSD":0.5,"minimumUSD":12}},
{"id":"windows","os":"windows","latest":true,"pool":"win","defaultSpec":{"vcpus":4,"memMiB":8192,"persistentDiskGiB":64},"sizes":[{"vcpus":8,"memMiB":16384,"persistentDiskGiB":64},{"vcpus":16,"memMiB":32768,"persistentDiskGiB":64}],"licenseVCPUHourUSD":0.04}]}`

// kind sets what b is from a create's body, or is the code Instabox refuses it with.
func (s *Server) kind(b *Sandbox, in map[string]any) (status int, code string) {
	b.GPU, _ = in["gpu"].(string)
	b.Template, _ = in["templateId"].(string)
	_, sized := in["vcpus"]
	_, waits := in["queue"]
	scarce := b.GPU != "" || b.Template == "macos"
	switch {
	case waits && (in["failFast"] == true || !scarce):
		return http.StatusBadRequest, "bad_request"
	case s.Tier == "free" && (scarce || b.Template != ""):
		return http.StatusForbidden, "template_not_allowed"
	case b.Template == "macos" && in["acceptMinimumLease"] != true:
		return http.StatusBadRequest, "minimum_lease_required"
	case sized && scarce:
		return http.StatusBadRequest, "spec_not_allowed"
	case scarce && s.busy && !waits:
		return http.StatusServiceUnavailable, "no_capacity"
	}
	switch b.GPU {
	case "l4:1", "l4:2":
		n := int(b.GPU[3] - '0')
		b.VCPUs, b.MemMiB = 11*n, 36864*n
	case "rtx4090:1":
		b.VCPUs, b.MemMiB = 12, 24576
	case "":
	default:
		return http.StatusBadRequest, "bad_request"
	}
	if b.Template == "macos" {
		b.VCPUs, b.MemMiB = 12, 24576
	}
	if scarce && s.busy {
		b.State, b.Queue, b.Waits = "stopped", 2, "create"
	}
	return 0, ""
}

// fields are the ones each call takes; Instabox refuses any other.
var fields = map[string][]string{
	"machines":    {"name", "vcpus", "memMiB", "metadata", "failFast", "gpu", "templateId", "acceptMinimumLease", "queue"},
	"start":       {"queue", "acceptMinimumLease"},
	"connections": {"publicKey", "ttlSeconds"},
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Header.Get("X-API-Key") != s.Key {
		fail(w, http.StatusUnauthorized, "invalid_key")
		return
	}
	if r.Method != http.MethodGet && r.Header.Get("Idempotency-Key") == "" {
		fail(w, http.StatusBadRequest, "idempotency_key_required")
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	last := parts[len(parts)-1]
	s.calls = append(s.calls, r.Method+" "+last)
	in := map[string]any{}
	json.NewDecoder(r.Body).Decode(&in)
	for k := range in {
		if !slices.Contains(fields[last], k) {
			fail(w, http.StatusBadRequest, "unknown_field")
			return
		}
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/v1/me":
		specs := []map[string]any{{"vcpus": 4, "memMiB": 8192, "persistentDiskGiB": 20}}
		if s.Tier != "free" {
			specs = append(specs, map[string]any{"vcpus": 2, "memMiB": 4096, "persistentDiskGiB": 20}, map[string]any{"vcpus": 8, "memMiB": 16384, "persistentDiskGiB": 20},
				map[string]any{"vcpus": 8, "memMiB": 32768, "persistentDiskGiB": 20, "gpus": 1, "gpuType": "l4"})
		}
		reply(w, 200, map[string]any{"login": "zoes-tester", "userId": 1, "allowedSpecs": specs, "org": map[string]any{"id": s.org, "kind": "personal", "name": "Tester", "tier": s.Tier}})
	case r.Method == "GET" && r.URL.Path == "/v1/templates":
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, templates)
	case r.Method == "POST" && r.URL.Path == "/v1/machines":
		if s.refuse != "" {
			fail(w, http.StatusTooManyRequests, s.refuse)
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if id, again := s.made[key]; again {
			reply(w, 202, map[string]any{"id": "op_" + id, "machineId": id, "state": "running"})
			return
		}
		if s.Tier == "free" && len(s.sandboxes) > 0 {
			fail(w, http.StatusTooManyRequests, "quota_exceeded")
			return
		}
		b := &Sandbox{ID: fmt.Sprintf("m_%08d", len(s.made)+1), State: s.started(), VCPUs: 4, MemMiB: 8192, Started: time.Now()}
		b.Name, _ = in["name"].(string)
		if v, ok := in["vcpus"].(float64); ok {
			b.VCPUs = int(v)
		}
		if v, ok := in["memMiB"].(float64); ok {
			b.MemMiB = int(v)
		}
		if status, code := s.kind(b, in); code != "" {
			fail(w, status, code)
			return
		}
		s.sandboxes[b.ID], s.made[key] = b, b.ID
		if s.lost {
			fail(w, http.StatusBadGateway, "bad_gateway")
			return
		}
		reply(w, 202, map[string]any{"id": "op_" + b.ID, "machineId": b.ID, "state": "running"})
	case r.Method == "DELETE" && len(parts) == 3 && (parts[1] == "gpu-queue" && strings.HasPrefix(last, "gq_") || parts[1] == "mac-queue" && strings.HasPrefix(last, "mq_")):
		s.leaveLine(w, last)
	case len(parts) >= 3 && parts[1] == "machines":
		b, ok := s.sandboxes[parts[2]]
		if !ok {
			fail(w, http.StatusNotFound, "machine_not_found")
			return
		}
		s.machine(w, r, b, parts[3:], in)
	default:
		fail(w, http.StatusNotFound, "not_found")
	}
}

func (s *Server) machine(w http.ResponseWriter, r *http.Request, b *Sandbox, rest []string, in map[string]any) {
	switch call := r.Method + " " + strings.Join(rest, "/"); call {
	case "GET ":
		reply(w, 200, s.wire(b))
	case "DELETE ":
		if r.Header.Get("X-Confirm-Delete") != b.ID {
			fail(w, http.StatusBadRequest, "confirm_delete")
			return
		}
		delete(s.sandboxes, b.ID)
		reply(w, 202, map[string]any{"id": "op_d", "machineId": b.ID, "state": "running"})
	case "POST connections":
		if s.signing != "" {
			fail(w, http.StatusServiceUnavailable, s.signing)
			return
		}
		if b.State != "running" {
			fail(w, http.StatusConflict, "machine_not_running")
			return
		}
		key, _ := in["publicKey"].(string)
		b.Keys = append(b.Keys, key)
		reply(w, 201, map[string]any{"id": "cn_1", "machineId": b.ID, "transport": "ssh", "host": s.Host, "port": s.Port, "username": b.ID,
			"certificate": "ssh-ed25519-cert-v01@openssh.com CERT" + b.ID, "expiresAt": time.Now().Add(time.Hour), "hostTrust": map[string]any{"type": "ca", "publicKey": s.CA, "principals": []string{s.Host}}})
	case "POST suspend":
		if b.Template == "macos" || strings.HasPrefix(b.GPU, "rtx") {
			fail(w, http.StatusConflict, "suspend_unavailable")
			return
		}
		b.State = "suspended"
		reply(w, 202, map[string]any{"id": "op_s", "machineId": b.ID, "state": "running"})
	case "POST stop":
		b.State = "stopped"
		reply(w, 202, map[string]any{"id": "op_t", "machineId": b.ID, "state": "running"})
	case "POST start":
		if s.refuse != "" {
			fail(w, http.StatusTooManyRequests, s.refuse)
			return
		}
		if b.GPU != "" && s.busy {
			if _, waits := in["queue"]; !waits || b.State != "stopped" {
				fail(w, http.StatusServiceUnavailable, "no_capacity")
				return
			}
			b.Queue, b.Waits = 2, "start"
		} else {
			b.State, b.Started = s.started(), time.Now()
		}
		reply(w, 202, map[string]any{"id": "op_r", "machineId": b.ID, "state": "running"})
	default:
		fail(w, http.StatusNotFound, "not_found")
	}
}

func (s *Server) started() string {
	if s.hold {
		return "creating"
	}
	return "running"
}
