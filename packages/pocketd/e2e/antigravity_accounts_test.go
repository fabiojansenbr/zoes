//go:build unix

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pocketd/internal/accounts"
	"pocketd/internal/ops"
)

// agyWithLogins installs a fake agy that signs in as <code>@x.com, chats as the fake ACP agent and logs its args to calls. A calls.version file changes its version, from the second time it is asked while calls.once is there, and a calls.stuck file fails its logout.
func agyWithLogins(calls string) func(*Harness) {
	return func(h *Harness) {
		bin := h.t.TempDir()
		script := `#!/bin/sh
echo "$* [$AGY_CLI_FORCE_FILE_TOKEN_STORAGE]" >> '` + calls + `'
case "$1" in --version) rm '` + calls + `.once' 2>/dev/null && echo 1.6.1 && exit; cat '` + calls + `.version' 2>/dev/null || echo 1.6.1; exit ;; acp) exec '` + filepath.Join(binDir, "fake", "agy") + `' "$@" ;; esac
[ "$1" = --gemini_dir ] || { echo "Authentication required" >&2; exit 1; }
dir=$2/antigravity-cli
case "$3" in
login)
	echo "Paste the authorization code (or full callback URL) and press Enter:"
	read -r code
	mkdir -p "$dir"
	echo '{"token":{"refresh_token":"1//x"},"id_token_email":"'"$code"'@x.com"}' > "$dir/antigravity-oauth-token" ;;
logout) [ ! -e '` + calls + `.stuck' ] && rm "$dir/antigravity-oauth-token" ;;
esac
`
		if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(script), 0o755); err != nil {
			h.t.Fatal(err)
		}
		onLoginPath(bin)(h)
		h.resume = true
	}
}

func (h *Harness) account(id string) (found accounts.Account) {
	h.t.Helper()
	c := h.Ops()
	c.Send(ops.Msg{Op: "accounts"})
	m, err := c.Recv()
	if err != nil {
		h.t.Fatal(err)
	}
	if i := slices.IndexFunc(m.Accounts, func(a accounts.Account) bool { return a.Provider == "antigravity" && a.ID == id }); i >= 0 {
		found = m.Accounts[i]
	}
	return found
}

func (h *Harness) signInAntigravity(code string) string {
	h.t.Helper()
	c := h.Ops()
	c.Send(ops.Msg{Op: "accounts.signin", Key: "antigravity"})
	r, err := c.Recv()
	if err != nil || r.Ev != "spawned" || r.Text == "" {
		h.t.Fatalf("signin: %+v %v", r, err)
	}
	h.WaitScreen(r.ID, "Paste the authorization code")
	c.Send(ops.Msg{Op: "input", ID: r.ID, Data: []byte(code + "\r")})
	h.eventually(code+" kept", func() bool { a := h.account(r.Text); return a.SignedIn && !a.Pending && a.Email == code+"@x.com" })
	return r.Text
}

func TestAntigravityAccountsRunSideBySideEachInItsOwnFolder(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	h := Start(t, launchReady(""), agyWithLogins(calls))
	work, home := h.signInAntigravity("work"), h.signInAntigravity("home")
	ran := func(id string) bool {
		raw, _ := os.ReadFile(calls)
		return strings.Contains(string(raw), "acp --gemini_dir "+filepath.Join(h.Home, ".zoes", "accounts", "antigravity", id)+" ") &&
			!strings.Contains(string(raw), "acp [")
	}

	phone := h.Owner()
	var terms, agents []string
	for _, id := range []string{work, home} {
		h.setDefault("antigravity", id)
		create(phone, "r-"+id, inRepo(h, map[string]any{"provider": "antigravity", "chat": true}))
		done := reply(phone, "agent.created", "error")
		if done.Type != "agent.created" {
			t.Fatalf("got %s", done.Raw)
		}
		h.WaitScreen(done.TerminalID, "session: ")
		if !ran(id) {
			raw, _ := os.ReadFile(calls)
			t.Fatalf("agy ran with\n%s", raw)
		}
		terms, agents = append(terms, done.TerminalID), append(agents, done.AgentID)
	}
	for _, id := range []string{work, home} {
		h.eventually("a session on "+id, func() bool { return h.account(id).Running == 1 })
	}

	phone.Prompt(agents[0], "marker")
	h.WaitScreen(terms[0], "marker")
	phone.WaitFor("the turn to end", between(agents[0]))
	h.accountsOp(ops.Msg{Op: "accounts.switch", Key: "antigravity", ID: home, Text: agents[0]})
	h.eventually("both sessions on home", func() bool { return h.account(home).Running == 2 && h.account(work).Running == 0 })

	h.accountsOp(ops.Msg{Op: "accounts.signout", Key: "antigravity", ID: work})
	if h.account(work).SignedIn || !h.account(home).SignedIn {
		t.Fatalf("after signing out of work: %+v %+v", h.account(work), h.account(home))
	}
	h.accountsOp(ops.Msg{Op: "accounts.remove", Key: "antigravity", ID: work})
	if _, err := os.Stat(filepath.Join(h.Home, ".zoes", "accounts", "antigravity", work)); err == nil || h.account(work).ID != "" {
		t.Fatal("work is still there")
	}
}

func TestAnAntigravityAccountStaysSignedInWhenItsLogoutFails(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	h := Start(t, launchReady(""), agyWithLogins(calls))
	work := h.signInAntigravity("work")
	os.WriteFile(calls+".stuck", nil, 0o600)
	h.accountsOp(ops.Msg{Op: "accounts.signout", Key: "antigravity", ID: work})
	if !h.account(work).SignedIn {
		t.Fatal("its token is still there, and it reads as signed out")
	}
}

func TestAnAgyTooOldForAccountsSignsInOnlyItsBuiltInLogin(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	h := Start(t, launchReady(""), agyWithLogins(calls))
	work := h.signInAntigravity("work")
	os.WriteFile(calls+".version", []byte("1.5.27\n"), 0o600)
	c := h.Ops()
	for _, m := range []ops.Msg{{Op: "accounts.signin", ID: work}, {Op: "accounts.signin"}, {Op: "accounts.signout", ID: work}, {Op: "accounts.signout", ID: accounts.BuiltIn}} {
		m.Key = "antigravity"
		c.Send(m)
		if r, err := c.Recv(); err != nil || r.Error != accounts.ErrAgyOld.Error() {
			t.Errorf("%s %q: %+v %v", m.Op, m.ID, r, err)
		}
	}
	os.WriteFile(calls+".once", nil, 0o600)
	c.Send(ops.Msg{Op: "accounts.signin", Key: "antigravity"})
	if r, err := c.Recv(); err != nil || r.Ev != "spawned" {
		t.Errorf("an account added just before agy changed: %+v %v", r, err)
	}
	c.Send(ops.Msg{Op: "accounts.signin", Key: "antigravity", ID: accounts.BuiltIn})
	if r, err := c.Recv(); err != nil || r.Ev != "spawned" {
		t.Fatalf("%+v %v", r, err)
	}
	h.eventually("a bare agy", func() bool { raw, _ := os.ReadFile(calls); return strings.Contains(string(raw), "\n []\n") })
}
