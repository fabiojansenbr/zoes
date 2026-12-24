package accounts

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const agyFolder = "antigravity-cli"

func signInAgy(t *testing.T, s *Store, id, file string, login map[string]any) {
	t.Helper()
	login["token"] = map[string]any{"access_token": "ya29.x", "refresh_token": "1//x"}
	write(t, filepath.Join(s.Dir("antigravity", id), agyFolder, file), login)
}

func addAgy(t *testing.T, s *Store, email string) string {
	t.Helper()
	id, err := s.Add("antigravity")
	if err != nil {
		t.Fatal(err)
	}
	signInAgy(t, s, id, "antigravity-oauth-token", map[string]any{"id_token": jwt(map[string]any{"email": email})})
	s.Finish("antigravity", id, func() { t.Fatal("signed out a new account") })
	return id
}

func agyAccounts(s *Store) []Account {
	return slices.DeleteFunc(s.List(none), func(a Account) bool { return a.Provider != "antigravity" })
}

func TestAnAntigravityAccountRunsOnItsFolderAndMapsBack(t *testing.T) {
	s := store(t)
	dir := filepath.Join(s.Root, "antigravity", "abc")
	env := s.Env("antigravity", "abc")
	if !slices.Equal(env, []string{"ZOES_ANTIGRAVITY_DIR=" + dir, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1"}) {
		t.Fatal(env)
	}
	if got := s.Of("antigravity", env); got != "abc" {
		t.Fatalf("maps back to %q", got)
	}
	for _, c := range []struct{ argv, want []string }{
		{[]string{"agy"}, []string{"agy", "--gemini_dir", dir}},
		{[]string{"agy", "--mode", "plan"}, []string{"agy", "--gemini_dir", dir, "--mode", "plan"}},
		{[]string{"agy", "login"}, []string{"agy", "--gemini_dir", dir, "login"}},
		{[]string{"agy", "acp", "--pocketd"}, []string{"agy", "acp", "--gemini_dir", dir, "--pocketd"}},
	} {
		given := slices.Clone(c.argv)
		if got := Argv("antigravity", c.argv, env); !slices.Equal(got, c.want) || !slices.Equal(c.argv, given) {
			t.Errorf("%q became %q", given, got)
		}
	}
	if got := Argv("antigravity", []string{"agy"}, s.Env("antigravity", BuiltIn)); len(got) != 1 {
		t.Errorf("the built-in login runs %q", got)
	}
	if got := Argv("claude", []string{"claude"}, s.Env("claude", "abc")); len(got) != 1 {
		t.Errorf("claude runs %q", got)
	}
}

func TestAnAgyTooOldToKeepATokenInAFolderTakesNoMoreAccounts(t *testing.T) {
	for version, want := range map[string]error{"1.5.27": ErrAgyOld, "agy (dev build)": ErrAgyOld, "1.5.28": nil, "1.6.1": nil} {
		s, _ := agyStore(t, &fakeAgy{version: version})
		if _, err := s.Add("antigravity"); !errors.Is(err, want) {
			t.Errorf("%s: %v", version, err)
		}
	}
	if _, err := store(t).Add("antigravity"); !errors.Is(err, errAgyVersion) {
		t.Errorf("without agy: %v", err)
	}
}

func TestAnAntigravitySignInIsKeptUnderItsEmailWhereverAgyWroteIt(t *testing.T) {
	named := map[string]any{"id_token": jwt(map[string]any{"email": "a@x.com"})}
	for name, c := range map[string]struct {
		file  string
		login map[string]any
		email string
	}{
		"id token":            {"antigravity-oauth-token", named, "a@x.com"},
		"email beside it":     {"antigravity-oauth-token", map[string]any{"id_token_email": "a@x.com"}, "a@x.com"},
		"the newer file":      {"antigravity-oauth-token-unified", named, "a@x.com"},
		"no email to read it": {"antigravity-oauth-token", map[string]any{}, ""},
	} {
		s, _ := agyStore(t, &fakeAgy{version: "1.6.1"})
		id, err := s.Add("antigravity")
		if err != nil {
			t.Fatal(err)
		}
		signInAgy(t, s, id, c.file, c.login)
		if c.file != "antigravity-oauth-token" {
			write(t, filepath.Join(s.Dir("antigravity", id), agyFolder, "antigravity-oauth-token-unified-session"), "")
		}
		s.Finish("antigravity", id, func() { t.Errorf("%s: signed out", name) })
		if a, ok := find(s.List(none), id); !ok || a.Pending || !a.SignedIn || a.Email != c.email {
			t.Errorf("%s: %+v", name, a)
		}
	}
}

func TestAnAntigravitySignInThatEndsEarlyOrRepeatsAPersonIsDropped(t *testing.T) {
	s, _ := agyStore(t, &fakeAgy{version: "1.6.1"})
	addAgy(t, s, "a@x.com")
	id, _ := s.Add("antigravity")
	s.Finish("antigravity", id, func() { t.Error("signed out nobody") })
	if a, _ := find(s.List(none), id); a.Error != "Sign-in didn't finish" {
		t.Errorf("%+v", a)
	}
	again, _ := s.Add("antigravity")
	signInAgy(t, s, again, "antigravity-oauth-token", map[string]any{"id_token_email": "a@x.com"})
	out := false
	s.Finish("antigravity", again, func() { out = true })
	if a, _ := find(s.List(none), again); !out || a.Error != "a@x.com is already added" {
		t.Errorf("signed out %v, %+v", out, a)
	}
}

func TestAnAntigravityAccountSharesTheUsersConfigAndSessionsButNoLogin(t *testing.T) {
	s := store(t)
	home := filepath.Join(s.Home, ".gemini")
	for _, f := range []string{"GEMINI.md", "config/mcp_config.json", "oauth_creds.json", "antigravity-cli/settings.json", "antigravity-cli/conversations/old.db",
		"antigravity-cli/brain/old/task.md", "antigravity-cli/antigravity-oauth-token", "antigravity-cli/installation_id"} {
		write(t, filepath.Join(home, f), "user")
	}
	dir := s.Dir("antigravity", "abc")
	write(t, filepath.Join(dir, agyFolder, "conversations", "own.db"), "own")
	for range 2 {
		if err := s.Share("antigravity", "abc"); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"GEMINI.md", "config/mcp_config.json", "antigravity-cli/settings.json", "antigravity-cli/conversations/old.db", "antigravity-cli/brain/old/task.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
	for _, f := range []string{"oauth_creds.json", "antigravity-cli/antigravity-oauth-token", "antigravity-cli/installation_id"} {
		if _, err := os.Lstat(filepath.Join(dir, f)); err == nil {
			t.Errorf("shared %s", f)
		}
	}
	if _, err := os.Stat(filepath.Join(home, agyFolder, "conversations", "own.db")); err != nil {
		t.Errorf("a session from before sharing can't resume elsewhere: %v", err)
	}
}

func TestEachAntigravityAccountIsAskedForItsOwnUsage(t *testing.T) {
	f := &fakeAgy{version: "1.6.1", usage: agyRun{out: report(t)}}
	s, _ := agyStore(t, f)
	id := addAgy(t, s, "a@x.com")
	f.runs, f.envs = nil, nil
	refresh(s)
	dir := s.Dir("antigravity", id)
	own := slices.IndexFunc(f.runs, func(r []string) bool { return r[0] == "--gemini_dir" && r[1] == dir && r[2] == "--print" })
	if own < 0 || !slices.Contains(f.envs[own], agyFileToken) || f.count("--print") != 1 {
		t.Fatalf("ran %q", f.runs)
	}
	for _, a := range agyAccounts(s) {
		if !a.SignedIn || a.Usage == nil || a.Usage.Week == nil {
			t.Errorf("%+v", a)
		}
	}
	f.set(agyRun{signIn: true}, nil)
	s.agyOf(id).forget()
	refresh(s)
	if a, _ := find(s.List(none), id); a.SignedIn {
		t.Error("an account agy asks to sign in still reads as signed in")
	}
	if !agyRow(t, s).SignedIn {
		t.Error("the built-in login was signed out with it")
	}
	s.Finish("antigravity", id, func() {})
	if a, _ := find(s.List(none), id); !a.SignedIn {
		t.Error("signed in again, it still reads as signed out")
	}
}

func TestSigningOutOfAntigravityShowsAtOnce(t *testing.T) {
	f := &fakeAgy{version: "1.6.1", usage: agyRun{out: report(t)}}
	s, _ := agyStore(t, f)
	refresh(s)
	s.SignedOut("antigravity", BuiltIn)
	if agyRow(t, s).SignedIn {
		t.Fatal("still signed in")
	}
	refresh(s)
	if !agyRow(t, s).SignedIn {
		t.Fatal("the next check didn't ask agy")
	}
}

func TestANewSessionKeepsTheChosenAntigravityAccountBeforeAgyIsAsked(t *testing.T) {
	f := &fakeAgy{version: "1.6.1", usage: agyRun{signIn: true}}
	s, _ := agyStore(t, f)
	id := addAgy(t, s, "a@x.com")
	picks := func(want string) {
		t.Helper()
		if got, err := s.Pick("antigravity", "", ""); err != nil || got != want {
			t.Fatalf("picks %q, %v, want %q", got, err, want)
		}
	}
	picks(BuiltIn)
	if err := s.SetDefault("antigravity", id); err != nil {
		t.Fatal(err)
	}
	picks(id)
	s.SetDefault("antigravity", BuiltIn)
	s.agy.probe(t.Context(), s, BuiltIn)
	picks(id)
}
