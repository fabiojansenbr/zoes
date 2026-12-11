package proto

import "testing"

var balance = 14.8

var boatServerGolden = map[string]any{
	"boat_account":              NewBoatAccount("b1", true, "plan_20", &balance, "mingo", false),
	"boat_account_trial":        NewBoatAccount("", true, "trial", &balance, "mingo", true),
	"boat_account_disconnected": NewBoatAccount("b2", false, "", nil, "", false),
	"boat_signin":               NewBoatSignin("s1", "https://boat.dev/api/boat/oauth2/authorize?response_type=code&client_id=boatapp_x&redirect_uri=http%3A%2F%2F127.0.0.1%3A52113%2Fcallback&scope=account.read+ssh&state=st&code_challenge=ch&code_challenge_method=S256"),
	"error_boat_signin":         NewErrorCode("s1", CodeBoatSignin, "Zoes isn't registered with Boat yet"),
	"host_agent_login":          NewHostAgentLogin("l1", "cloud-1", "claude", "https://claude.com/cai/oauth/authorize?code=true&redirect_uri=http%3A%2F%2Flocalhost%3A52114%2Fcallback"),
	"host_agent_login_done":     NewHostAgentLoginDone("cloud-1", "claude", true, ""),
	"host_agent_login_failed":   NewHostAgentLoginDone("cloud-1", "codex", false, "codex login ended before it signed in"),
	"host_update_asleep": NewHostUpdate("", Host{ID: "cloud-1", Name: "cloud-1", Boat: "bx_k7m2p9qa", Socket: "/Users/me/.zoes/hosts/cloud-1.sock",
		Target: HostTarget{Kind: "address", Addr: "2a01:4f8::9", Port: 22, User: "user"}, Link: HostLinkState{State: LinkAsleep}}),
	"host_update_waking": NewHostUpdate("", Host{ID: "cloud-1", Name: "cloud-1", Boat: "bx_k7m2p9qa", Socket: "/Users/me/.zoes/hosts/cloud-1.sock",
		Target: HostTarget{Kind: "address", Addr: "2a01:4f8::9", Port: 22, User: "user"}, Link: HostLinkState{State: LinkWaking}}),
}

func TestBoatCreateTakesOnlyASizeBoatSells(t *testing.T) {
	for _, raw := range []string{
		`{"type":"boat.create","id":"1"}`,
		`{"type":"boat.create","id":"1","name":""}`,
		`{"type":"boat.create","id":"1","name":"cloud-1","size":"huge"}`,
		`{"type":"boat.connect","id":"1","key":"boat_live_1"}`,
		`{"type":"host.wake","id":"1"}`,
		`{"type":"host.agent_login","id":"1","hostId":"cloud-1"}`,
		`{"type":"host.agent_login","id":"1","hostId":"cloud-1","provider":"gemini"}`,
		`{"type":"host.agent_login.cancel","id":"1"}`,
	} {
		if _, err := DecodeClient([]byte(raw)); err != ErrMalformed {
			t.Errorf("%s: got %v, want ErrMalformed", raw, err)
		}
	}
	m, err := DecodeClient([]byte(`{"type":"boat.create","id":"1","name":"cloud-1","size":"large"}`))
	if err != nil || m.Name != "cloud-1" || m.Size != "large" {
		t.Fatalf("%+v %v", m, err)
	}
}
