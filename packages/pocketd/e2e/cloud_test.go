package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	reachpkg "pocketd/internal/reach"
)

const e2eSecret = "e2e-refresh-secret-123"

type zoesAPI struct {
	*httptest.Server
	mu    sync.Mutex
	calls []string
	puts  []string
}

func newZoesAPI(t *testing.T) *zoesAPI {
	t.Helper()
	a := &zoesAPI{}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		a.calls = append(a.calls, r.Method+" "+r.URL.Path)
		if r.Method == "PUT" {
			a.puts = append(a.puts, r.Header.Get("Authorization")+" "+string(body))
		}
		a.mu.Unlock()
		switch r.URL.Path {
		case "/device/code":
			io.WriteString(w, `{"device_code":"dc","user_code":"WDJ-MJH","verification_uri":"`+a.URL+`/device","verification_uri_complete":"`+a.URL+`/device?code=WDJ-MJH","interval":1,"expires_in":600}`)
		case "/device/token":
			io.WriteString(w, `{"refresh_token":"`+e2eSecret+`","device_id":"dev-1"}`)
		case "/token":
			io.WriteString(w, `{"access_token":"access-1","expires_in":900}`)
		case "/machines":
			if r.Method == "GET" {
				io.WriteString(w, `{"machines":[{"host_id":"h1","name":"Mac","public_key":"k","addresses":["100.64.0.5"],"updated_at":"2027-01-15T08:00:00.000Z"}]}`)
			}
		}
	}))
	t.Cleanup(a.Close)
	return a
}

func (a *zoesAPI) seen() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.calls...)
}

func (a *zoesAPI) reported() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.puts)
}

func withZoesAPI(a *zoesAPI) func(*Harness) {
	return func(h *Harness) { h.Env = append(h.Env, "ZOES_API="+a.URL) }
}

// pocketdLog is what serve logs to home/logs/pocketd.log: the reporter's lines go there, not to stdout.
func pocketdLog(t *testing.T, h *Harness) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(h.Home, "logs", "pocketd.log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestASignedOutPocketdNeverCallsTheCloud(t *testing.T) {
	api := newZoesAPI(t)
	h := Start(t, withZoesAPI(api))
	time.Sleep(2 * time.Second)
	if calls := api.seen(); len(calls) != 0 {
		t.Fatalf("calls %v", calls)
	}
	if st := h.Status(); st.Cloud != nil {
		t.Fatalf("status %+v", st.Cloud)
	}
}

func TestPocketdLoginSignsInAReportsAndStatusNeverShowsTheToken(t *testing.T) {
	api := newZoesAPI(t)
	h := Start(t, withZoesAPI(api))
	out, code := h.Pocketd("login")
	if code != 0 || !strings.Contains(out, "WDJ-MJH") || !strings.Contains(out, "Signed in to "+api.URL+" as device ") || strings.Contains(out, "as device dev-1") {
		t.Fatalf("login exited %d:\n%s", code, out)
	}
	h.eventually("the machine report", func() bool { return api.reported() > 0 })
	api.mu.Lock()
	put := api.puts[0]
	api.mu.Unlock()
	if !strings.HasPrefix(put, "Bearer access-1 ") || !strings.Contains(put, `"public_key":"`) || strings.Contains(put, e2eSecret) {
		t.Fatalf("report %s", put)
	}
	st := h.Status()
	if st.Cloud == nil || !st.Cloud.SignedIn || st.Cloud.DeviceID != "dev-1" || st.Cloud.API != api.URL {
		t.Fatalf("status %+v", st.Cloud)
	}
	text, _ := h.Pocketd("status")
	asJSON, _ := h.Pocketd("status", "--json")
	if !strings.Contains(text, "signed in to "+api.URL+" as device dev-1") {
		t.Fatalf("status:\n%s", text)
	}
	if out, code := h.Pocketd("login"); code != 0 || !strings.Contains(out, "Already signed in") {
		t.Fatalf("second login exited %d:\n%s", code, out)
	}
	if code := h.Stop(rebootSignal); code != rebootExit {
		t.Fatalf("pocketd exited %d", code)
	}
	for what, got := range map[string]string{"status": text, "status --json": asJSON, "pocketd log": pocketdLog(t, h), "login output": out} {
		if strings.Contains(got, e2eSecret) {
			t.Errorf("%s has the refresh token:\n%s", what, got)
		}
	}
	h.up()
	h.eventually("the report after a restart", func() bool { return api.reported() > 1 })
	if out, code := h.Pocketd("logout"); code != 0 || !strings.Contains(out, "Signed out") {
		t.Fatalf("logout exited %d:\n%s", code, out)
	}
	if st := h.Status(); st.Cloud != nil && st.Cloud.SignedIn {
		t.Fatalf("status %+v", st.Cloud)
	}
}

func TestTheDesktopSignsInThroughPocketdAndAPhoneCantTouchIt(t *testing.T) {
	api := newZoesAPI(t)
	h := Start(t, withZoesAPI(api))
	owner := h.Owner("registry.v2", "cloud.v1")
	owner.WaitFor("the status on hello", func(m Message) bool { return m.Type == "cloud.status" && strings.Contains(m.Raw, `"signedIn":false`) })
	owner.Send(map[string]any{"type": "cloud.login", "id": "l1"})
	m := owner.WaitFor("the code", func(m Message) bool { return m.Type == "cloud.login" && m.ID == "l1" })
	var login struct{ UserCode, VerificationURI string }
	json.Unmarshal([]byte(m.Raw), &login)
	if login.UserCode != "WDJ-MJH" || login.VerificationURI != api.URL+"/device" {
		t.Fatalf("%s", m.Raw)
	}
	owner.WaitFor("the pushed sign-in", func(m Message) bool {
		return m.Type == "cloud.status" && m.ID == "" && strings.Contains(m.Raw, `"signedIn":true`) && strings.Contains(m.Raw, `"deviceId":"dev-1"`)
	})
	owner.Send(map[string]any{"type": "cloud.machines", "id": "m1"})
	machines := owner.WaitFor("the machines", func(m Message) bool { return m.Type == "cloud.machines" })
	if !strings.Contains(machines.Raw, `"hostId":"h1"`) {
		t.Fatalf("%s", machines.Raw)
	}
	phone := h.Paired("cloud.v1")
	for _, verb := range []string{"cloud.status", "cloud.login", "cloud.logout", "cloud.machines"} {
		phone.Send(map[string]any{"type": verb, "id": "p-" + verb})
		phone.WaitFor(verb+" refused", func(m Message) bool { return m.Type == "error" && m.ID == "p-"+verb && m.Code == "scope_denied" })
	}
	if st := h.Status(); st.Cloud == nil || !st.Cloud.SignedIn {
		t.Fatalf("a phone signed the machine out: %+v", st.Cloud)
	}
	owner.Send(map[string]any{"type": "cloud.logout", "id": "o1"})
	owner.WaitFor("the signed-out status", func(m Message) bool {
		return m.Type == "cloud.status" && m.ID == "o1" && strings.Contains(m.Raw, `"signedIn":false`)
	})
}

func TestTheFirstReportAfterARestartNamesTheTLSPort(t *testing.T) {
	if len(reachpkg.SystemReportAddrs()) == 0 {
		t.Skip("no tailnet or LAN address to report")
	}
	api := newZoesAPI(t)
	h := Start(t, withZoesAPI(api))
	port := freePort(t)
	for _, kv := range [][2]string{{"listen", "auto"}, {"cloud.port", strconv.Itoa(port)}} {
		if out, code := h.Pocketd("config", "set", kv[0], kv[1]); code != 0 {
			t.Fatalf("config set %s: %s", kv[0], out)
		}
	}
	if out, code := h.Pocketd("login"); code != 0 {
		t.Fatalf("login exited %d:\n%s", code, out)
	}
	h.eventually("the report after login", func() bool { return api.reported() > 0 })
	before := api.reported()
	if code := h.Stop(rebootSignal); code != rebootExit {
		t.Fatalf("pocketd exited %d", code)
	}
	h.up()
	h.eventually("the report after a restart", func() bool { return api.reported() > before })
	api.mu.Lock()
	put := api.puts[before]
	api.mu.Unlock()
	var body struct{ Addresses []string }
	if i := strings.Index(put, "{"); i < 0 || json.Unmarshal([]byte(put[i:]), &body) != nil || len(body.Addresses) == 0 {
		t.Fatalf("the first report after a restart named no address: %s", put)
	}
	for _, addr := range body.Addresses {
		if !strings.HasSuffix(addr, ":"+strconv.Itoa(port)) {
			t.Fatalf("address %q isn't of the TLS port %d", addr, port)
		}
	}
}
