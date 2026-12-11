//go:build unix

package e2e

import (
	"encoding/json"
	"strings"
	"testing"

	"pocketd/internal/boat/boattest"
	"pocketd/internal/proto"
)

func boatAPI(srv *boattest.Server) func(*Harness) {
	return func(h *Harness) {
		h.Env = append(h.Env, "ZOES_BOAT_API="+srv.APIBase(), "ZOES_BOAT_OAUTH="+srv.OAuthBase(), "ZOES_BOAT_CLIENT_ID="+boattest.ClientID)
	}
}

// secrets are the shapes of what Boat hands out in sign-in: its code and tokens, which no frame or log may hold.
var secrets = []string{"code_1", "boat_at_", "boatrt_", "code_verifier"}

func leaks(text string) string {
	for _, s := range secrets {
		if strings.Contains(text, s) {
			return s
		}
	}
	return ""
}

// raw is the answer to request id as sent, kept in seen.
func raw(p *Phone, id string, seen *[]string) string {
	p.t.Helper()
	return p.WaitFor("the answer to "+id, func(m Message) bool {
		*seen = append(*seen, m.Raw)
		return m.ID == id
	}).Raw
}

func TestABoatMachineIsMadeLinkedSleptWokenAndDeletedAfterSigningInWithoutATokenLeaking(t *testing.T) {
	srv := boattest.New("boat_unused")
	t.Cleanup(srv.Close)
	host := Start(t, asHost)
	mac := Start(t, fakeSSH, boatAPI(srv))
	reach(t, mac, host)
	owner := mac.Owner(proto.CapHosts, proto.CapBoat)
	var seen []string

	owner.Send(map[string]any{"type": "boat.status", "id": "status"})
	if f := raw(owner, "status", &seen); !strings.Contains(f, `"connected":false`) {
		t.Fatalf("before signing in: %s", f)
	}
	owner.Send(map[string]any{"type": "boat.create", "id": "early", "name": "cloud-1"})
	if f := answer(owner, "early", &seen); f.Code != proto.CodeNoBoat {
		t.Fatalf("a machine before an account: %+v", f)
	}

	owner.Send(map[string]any{"type": "boat.signin", "id": "signin"})
	var link struct{ URL string }
	if err := json.Unmarshal([]byte(raw(owner, "signin", &seen)), &link); err != nil || link.URL == "" {
		t.Fatalf("the sign-in link: %q %v", link.URL, err)
	}
	if status, body, err := srv.Browse(link.URL); err != nil || status != 200 || !strings.Contains(body, "go back to Zoes") {
		t.Fatalf("the browser's page: %d %q %v", status, body, err)
	}
	pushed := owner.WaitFor("the signed-in account", func(m Message) bool {
		seen = append(seen, m.Raw)
		return m.Type == "boat.account" && m.ID == ""
	}).Raw
	for _, want := range []string{`"connected":true`, `"plan":"plan_20"`, `"account":"zoes-tester"`} {
		if !strings.Contains(pushed, want) {
			t.Fatalf("the account push lacks %s: %s", want, pushed)
		}
	}

	owner.Send(map[string]any{"type": "boat.create", "id": "make", "name": "cloud-1"})
	made := answer(owner, "make", &seen)
	if made.Type != "host.update" || made.Host.Boat == "" {
		t.Fatalf("made: %+v", made)
	}
	id, sandbox := made.Host.ID, made.Host.Boat
	// The host's pocketd already runs, so no install writes boat.json here; internal/hosts tests that path.
	waitLink(owner, id, proto.LinkOnline, "")

	owner.Send(map[string]any{"type": "host.sleep", "id": "sleep", "hostId": id})
	if f := answer(owner, "sleep", &seen); f.Type != "ack" {
		t.Fatalf("sleep: %+v", f)
	}
	waitLink(owner, id, proto.LinkAsleep, "")
	owner.Send(map[string]any{"type": "host.wake", "id": "wake", "hostId": id})
	if f := answer(owner, "wake", &seen); f.Type != "ack" {
		t.Fatalf("wake: %+v", f)
	}
	waitLink(owner, id, proto.LinkOnline, "")

	owner.Send(map[string]any{"type": "host.remove", "id": "remove", "hostId": id})
	if f := answer(owner, "remove", &seen); f.Type != "ack" {
		t.Fatalf("remove: %+v", f)
	}
	if _, ok := srv.Get(sandbox); ok {
		t.Fatal("the sandbox outlives its host")
	}

	owner.Send(map[string]any{"type": "boat.disconnect", "id": "out"})
	if f := raw(owner, "out", &seen); !strings.Contains(f, `"connected":false`) {
		t.Fatalf("after disconnecting: %s", f)
	}
	if !srv.Revoked() {
		t.Fatal("disconnecting leaves the login alive at Boat")
	}

	for _, raw := range seen {
		if s := leaks(raw); s != "" {
			t.Errorf("a frame holds %s: %s", s, raw)
		}
	}
	// Stopped first, so the log is read once pocketd has written its last line.
	mac.Shutdown()
	if s := leaks(mac.log.String()); s != "" {
		t.Errorf("pocketd's output holds %s: %s", s, mac.log.String())
	}
}

func TestSigningInWithBoatFailsPlainlyWhenTheUserSaysNo(t *testing.T) {
	srv := boattest.New("boat_unused")
	t.Cleanup(srv.Close)
	srv.Deny = true
	mac := Start(t, boatAPI(srv))
	owner := mac.Owner(proto.CapHosts, proto.CapBoat)
	owner.Send(map[string]any{"type": "boat.signin", "id": "signin"})
	var link struct{ URL string }
	json.Unmarshal([]byte(raw(owner, "signin", new([]string))), &link)
	if _, _, err := srv.Browse(link.URL); err != nil {
		t.Fatal(err)
	}
	refusal := owner.WaitFor("the refusal", func(m Message) bool { return m.Type == "error" && m.ID == "signin" }).Raw
	if !strings.Contains(refusal, proto.CodeBoatSignin) || strings.Contains(refusal, "access_denied") {
		t.Fatalf("refused in the browser: %s", refusal)
	}
}
