//go:build unix

package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"pocketd/internal/instabox/instaboxtest"
	"pocketd/internal/proto"
)

const (
	instaboxKey = "ibk_e2e_secret"
	githubToken = "github_pat_e2e_secret"
)

// sandboxAPIs points pocketd at srv and at a GitHub that knows githubToken.
func sandboxAPIs(t *testing.T, srv *instaboxtest.Server) func(*Harness) {
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+githubToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"login":"ada"}`))
	}))
	t.Cleanup(github.Close)
	return func(h *Harness) {
		h.Env = append(h.Env, "ZOES_INSTABOX_API="+srv.URL, "ZOES_GITHUB_API="+github.URL)
	}
}

// sandboxAnswer sends a verb and is its answer as sent, kept in seen.
func sandboxAnswer(p *Phone, id string, m map[string]any, seen *[]string) string {
	p.t.Helper()
	m["id"] = id
	p.Send(m)
	return p.WaitFor("the answer to "+id, func(m Message) bool {
		*seen = append(*seen, m.Raw)
		return m.ID == id
	}).Raw
}

func sandboxOf(raw string) proto.Sandbox {
	var m struct{ Sandbox proto.Sandbox }
	json.Unmarshal([]byte(raw), &m)
	return m.Sandbox
}

func TestTwoSessionsShareAMachineThatGoesWithTheLastAndNoSecretLeaks(t *testing.T) {
	srv := instaboxtest.New(instaboxKey)
	t.Cleanup(srv.Close)
	host := Start(t, launchReady(""), asHost)
	mac := Start(t, fakeSSH, sandboxAPIs(t, srv))
	reach(t, mac, host)
	// The harness's own project there sits where the worktrees of one called "repo" go.
	there := host.Owner(proto.CapRegistryV2)
	there.Send(map[string]any{"type": "project.remove", "id": "c-own", "path": host.Repo})
	reply(there, "ack")
	owner := mac.Owner(proto.CapHosts, proto.CapSandbox)
	var seen []string
	want := func(raw string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(raw, part) {
				t.Fatalf("lacks %s: %s", part, raw)
			}
		}
	}
	start := func(id string) map[string]any {
		return map[string]any{"type": "sandbox.start", "requestId": id, "spec": inRepo(mac, map[string]any{"checkout": map[string]any{"new": map[string]any{"name": "fix-" + id}}, "provider": "codex", "prompt": "hello"})}
	}
	started := func(id string) proto.Sandbox {
		t.Helper()
		want(sandboxAnswer(owner, "start "+id, start(id), &seen), `"ack"`)
		return sandboxOf(owner.WaitFor("the session "+id, func(m Message) bool {
			seen = append(seen, m.Raw)
			sb := sandboxOf(m.Raw)
			if m.Type != "sandbox.update" || sb.RequestID != id {
				return false
			}
			if sb.State == proto.SandboxFailed {
				t.Fatalf("the start failed: %s", m.Raw)
			}
			return sb.State == proto.SandboxStarted
		}).Raw)
	}
	checkout := func(id string) string {
		out, _ := exec.Command("find", host.UserHome(), "-maxdepth", "6", "-type", "d", "-name", "fix-"+id).Output()
		return strings.TrimSpace(string(out))
	}

	want(sandboxAnswer(owner, "status", map[string]any{"type": "sandbox.status"}, &seen), `"connected":false`)
	want(sandboxAnswer(owner, "early", start("r1"), &seen), proto.CodeNoSandboxAccount)
	want(sandboxAnswer(owner, "wrong", map[string]any{"type": "sandbox.connect", "key": "ibk_other"}, &seen), proto.CodeNoSandboxAccount)
	want(sandboxAnswer(owner, "connect", map[string]any{"type": "sandbox.connect", "key": instaboxKey}, &seen), `"connected":true`, `"name":"zoes-tester"`, `"hourly":0.034`)

	want(sandboxAnswer(owner, "typo", map[string]any{"type": "sandbox.github", "token": "github_pat_typo"}, &seen), proto.CodeSandboxSignin)
	want(sandboxAnswer(owner, "github", map[string]any{"type": "sandbox.github", "token": githubToken}, &seen), `"login":"ada"`)

	first, second := started("r1"), started("r2")
	if first.AgentID == "" || first.HostID == "" || first.HostID != second.HostID || first.AgentID == second.AgentID || srv.Count() != 1 {
		t.Fatalf("started %+v and %+v on %d machines", first, second, srv.Count())
	}
	if b, _ := os.ReadFile(filepath.Join(host.UserHome(), ".git-credentials")); !strings.Contains(string(b), githubToken) {
		t.Fatalf("the machine wasn't sent the token: %q", b)
	}
	want(sandboxAnswer(owner, "check", map[string]any{"type": "sandbox.check", "requestId": "r1"}, &seen), `"work":{`)

	if checkout("r1") == "" || checkout("r2") == "" {
		t.Fatalf("worktrees %q and %q", checkout("r1"), checkout("r2"))
	}
	want(sandboxAnswer(owner, "close r1", map[string]any{"type": "sandbox.delete", "requestId": "r1"}, &seen), `"ack"`)
	if checkout("r1") != "" || checkout("r2") == "" || srv.Count() != 1 {
		t.Fatalf("after r1: worktrees %q and %q, %d machines", checkout("r1"), checkout("r2"), srv.Count())
	}
	want(sandboxAnswer(owner, "close r2", map[string]any{"type": "sandbox.delete", "requestId": "r2"}, &seen), `"ack"`)
	if srv.Count() != 0 {
		t.Fatal("the machine outlives its last session")
	}
	want(sandboxAnswer(owner, "out", map[string]any{"type": "sandbox.disconnect"}, &seen), `"connected":false`)

	// Stopped first, so the log is read once pocketd has written its last line.
	mac.Shutdown()
	for _, raw := range append(seen, mac.log.String()) {
		if strings.Contains(raw, instaboxKey) || strings.Contains(raw, githubToken) {
			t.Errorf("a frame or pocketd's log holds a secret: %s", raw)
		}
	}
}

// sandboxed is a Mac with one session on a sandbox, host its machine there, and a Claude chat on the Mac.
func sandboxed(t *testing.T, access string) (mac *Harness, srv *instaboxtest.Server, host string, owner, phone *Phone, parent string) {
	t.Helper()
	srv = instaboxtest.New(instaboxKey)
	t.Cleanup(srv.Close)
	there := Start(t, launchReady(""), asHost)
	mac = Start(t, fakeSSH, sandboxAPIs(t, srv))
	reach(t, mac, there)
	t.Cleanup(func() {
		if t.Failed() {
			for _, h := range []*Harness{mac, there} {
				b, _ := os.ReadFile(filepath.Join(h.Home, "logs", "pocketd.log"))
				t.Log(string(b))
			}
		}
	})
	// The harness's own project there sits where the worktrees of one called "repo" go.
	theirs := there.Owner(proto.CapRegistryV2)
	theirs.Send(map[string]any{"type": "project.remove", "id": "c-own", "path": there.Repo})
	reply(theirs, "ack")
	owner = mac.Owner(proto.CapHosts, proto.CapSandbox, proto.CapMachinePolicy)
	var seen []string
	sandboxAnswer(owner, "connect", map[string]any{"type": "sandbox.connect", "key": instaboxKey}, &seen)
	raw := sandboxAnswer(owner, "start", map[string]any{"type": "sandbox.start", "requestId": "r1", "spec": inRepo(mac, map[string]any{"checkout": map[string]any{"new": map[string]any{"name": "fix-r1"}}, "provider": "codex", "prompt": "hello"})}, &seen)
	if !strings.Contains(raw, `"ack"`) {
		t.Fatal(raw)
	}
	host = sandboxOf(owner.WaitFor("the session on the sandbox", func(m Message) bool {
		sb := sandboxOf(m.Raw)
		if sb.State == proto.SandboxFailed {
			t.Fatal(m.Raw)
		}
		return m.Type == "sandbox.update" && sb.State == proto.SandboxStarted
	}).Raw).HostID
	// What a sign-in to Claude in Settings › Sandboxes leaves there.
	if err := os.WriteFile(filepath.Join(there.Home, "claude.token"), []byte("tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	phone, parent = chatOn(t, mac, mac.Paired(proto.CapLaunch, proto.CapOrchestrator, proto.CapMachinePolicy), map[string]any{"chat": true, "access": access})
	return mac, srv, host, owner, phone, parent
}

func TestAChatOnTheMacSendsTasksToASandboxThatOutlivesItsSessionsWhileTheyWork(t *testing.T) {
	mac, srv, host, owner, phone, parent := sandboxed(t, "edits")
	var seen []string
	allow := func(action string) {
		t.Helper()
		card := machineCard(owner, action)
		if card.Machine.MachineID != host || card.Machine.Access != "edits" {
			t.Fatalf("not the sandbox with its parent's access: %+v", card.Machine)
		}
		answerMachine(owner, card, "allow")
	}
	shut := func(id string) string {
		return sandboxAnswer(owner, id, map[string]any{"type": "sandbox.delete", "requestId": "r1"}, &seen)
	}

	phone.Prompt(parent, `mcp delegate_task {"task":"hang","title":"Named","target":{"environmentId":"`+host+`"}}`)
	allow("run")
	named := hostTask(mac, phone, parent, 1, "working")
	if raw := shut("early"); !strings.Contains(raw, "still working") || srv.Count() != 1 {
		t.Fatalf("closed under a task: %d machines, %s", srv.Count(), raw)
	}
	phone.Prompt(parent, `mcp task_cancel {"taskId":"`+named.TaskID+`"}`)
	allow("remove")
	hostTask(mac, phone, parent, 1, "cancelled")

	phone.Prompt(parent, `mcp delegate_task {"task":"say hi","title":"Fails","target":{"environmentId":"`+host+`","agent":"codex","model":"bogus"}}`)
	allow("run")
	if failed := hostTask(mac, phone, parent, 2, "failed"); !strings.Contains(failed.Error, "'bogus' model is not supported") {
		t.Fatalf("its parent isn't told why: %+v", failed)
	}

	mac.eventually("the session closed with its machine", func() bool { return strings.Contains(shut("late"), `"ack"`) })
	if srv.Count() != 0 {
		t.Fatal("the machine outlives its last session")
	}
}

func TestAnyMachineMayBeASandboxSignedInToClaudeFromTheMac(t *testing.T) {
	mac, _, host, owner, phone, parent := sandboxed(t, "ask")
	owner.Send(map[string]any{"type": "machine.policy.set", "id": "policy", "policy": proto.MachinePolicy{MachineID: host, AgentsFromOthers: "run", HighestAccess: "full"}})
	owner.WaitFor("policy saved", func(m Message) bool { return m.Type == "ack" && m.ID == "policy" })
	// The Mac isn't signed in to Claude, so the sandbox is the one machine that is.
	phone.Prompt(parent, `mcp delegate_task {"task":"say hi","target":{"environmentId":"auto"}}`)
	if task := hostTask(mac, phone, parent, 1, "completed"); task.EnvironmentID != host {
		t.Fatalf("placed on %q: %+v", task.EnvironmentID, task)
	}
}

func TestAGPUMachineMadeByHandTakesASessionAndStaysUntilItIsDeleted(t *testing.T) {
	srv := instaboxtest.New(instaboxKey)
	t.Cleanup(srv.Close)
	there := Start(t, launchReady(""), asHost)
	mac := Start(t, fakeSSH, sandboxAPIs(t, srv))
	reach(t, mac, there)
	theirs := there.Owner(proto.CapRegistryV2)
	theirs.Send(map[string]any{"type": "project.remove", "id": "c-own", "path": there.Repo})
	reply(theirs, "ack")
	owner := mac.Owner(proto.CapHosts, proto.CapSandbox)
	var seen []string
	want := func(raw string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(raw, part) {
				t.Fatalf("lacks %s: %s", part, raw)
			}
		}
	}
	order := map[string]any{"type": "sandbox.machine.create", "gpu": "l4", "gpus": 1, "vcpus": 11, "memMiB": 36864}

	want(sandboxAnswer(owner, "connect", map[string]any{"type": "sandbox.connect", "key": instaboxKey}, &seen), `"connected":true`, `"gpu":"l4"`)
	srv.Busy(true)
	want(sandboxAnswer(owner, "busy", order, &seen), proto.CodeSandboxNoCapacity)
	srv.Busy(false)
	made := sandboxAnswer(owner, "make", order, &seen)
	want(made, `"sandbox.machine.made"`, `"name":"zoes-1"`)
	var machine struct{ Machine string }
	json.Unmarshal([]byte(made), &machine)
	want(sandboxAnswer(owner, "start", map[string]any{"type": "sandbox.start", "requestId": "r1", "machine": machine.Machine, "spec": inRepo(mac, map[string]any{"checkout": map[string]any{"new": map[string]any{"name": "fix-r1"}}, "provider": "codex", "prompt": "hello"})}, &seen), `"ack"`)
	owner.WaitFor("the session on it", func(m Message) bool {
		sb := sandboxOf(m.Raw)
		if sb.State == proto.SandboxFailed {
			t.Fatal(m.Raw)
		}
		return m.Type == "sandbox.update" && sb.State == proto.SandboxStarted && sb.Machine == "zoes-1"
	})
	want(sandboxAnswer(owner, "in use", map[string]any{"type": "sandbox.machine.delete", "machine": machine.Machine}, &seen), `"error"`)
	want(sandboxAnswer(owner, "close", map[string]any{"type": "sandbox.delete", "requestId": "r1"}, &seen), `"ack"`)
	if srv.Count() != 1 {
		t.Fatal("a machine made by hand went with its last session")
	}
	want(sandboxAnswer(owner, "look", map[string]any{"type": "sandbox.machine.check", "machine": machine.Machine}, &seen), `"ack"`)
	want(sandboxAnswer(owner, "leave", map[string]any{"type": "sandbox.machine.leave", "machine": machine.Machine}, &seen), `"error"`, "in line")
	want(sandboxAnswer(owner, "delete", map[string]any{"type": "sandbox.machine.delete", "machine": machine.Machine}, &seen), `"ack"`)
	if srv.Count() != 0 {
		t.Fatal("the machine wasn't deleted")
	}
}
