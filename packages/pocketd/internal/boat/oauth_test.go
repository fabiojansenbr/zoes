package boat_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pocketd/internal/boat"
	"pocketd/internal/boat/boattest"
	"pocketd/internal/statedb/dbtest"
)

// account is a signed-out Boat account on a fake Boat, with a clock the tests move.
type account struct {
	srv    *boattest.Server
	oauth  boat.OAuth
	store  *boat.Store
	source *boat.Source
	client *boat.Client
	now    time.Time
	mu     sync.Mutex
}

func newAccount(t *testing.T) *account {
	t.Helper()
	srv := boattest.New("boat_unused")
	t.Cleanup(srv.Close)
	a := &account{srv: srv, oauth: boat.NewOAuth(srv.OAuthBase()), now: time.Now()}
	a.oauth.ClientID = boattest.ClientID
	a.store = boat.NewStore(dbtest.Open(t, filepath.Join(t.TempDir(), "pocketd.db")))
	a.source = &boat.Source{Store: a.store, OAuth: a.oauth, Now: func() time.Time { a.mu.Lock(); defer a.mu.Unlock(); return a.now }}
	a.client = boat.New(srv.APIBase(), a.source)
	return a
}

func (a *account) advance(d time.Duration) { a.mu.Lock(); a.now = a.now.Add(d); a.mu.Unlock() }

// signIn goes through the browser flow and waits for it to finish.
func (a *account) signIn(t *testing.T) {
	t.Helper()
	done := make(chan error, 1)
	flow, err := a.oauth.Begin(time.Minute, func(tok boat.Tokens, err error) error {
		if err == nil {
			err = a.source.SignIn(tok)
		}
		done <- err
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if status, body, err := a.srv.Browse(flow.URL); err != nil || status != 200 {
		t.Fatalf("the browser's page: %d %q %v", status, body, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestSigningInExchangesTheCodeWithPKCEAndSavesTheTokensAndTheGrantedScope(t *testing.T) {
	a := newAccount(t)
	a.srv.Grant = "account.read sandbox.read"
	a.signIn(t)
	s := a.store.Load()
	if !strings.HasPrefix(s.Refresh, "boatrt_") || !strings.HasPrefix(s.Access, "boat_at_") || s.Scope != "account.read sandbox.read" || !s.Expires.After(time.Now()) {
		t.Fatalf("session = %+v", s)
	}
	if name, err := a.client.Name(context.Background()); err != nil || name != "zoes-tester" {
		t.Fatalf("name = %q, %v", name, err)
	}
	if got := boat.Missing(s.Scope, boat.Scopes...); len(got) != 5 || got[0] != "sandbox.create" {
		t.Fatalf("missing = %v", got)
	}
}

func TestTheAuthorizeLinkAsksForPKCEAndTheScopesOnALoopbackRedirect(t *testing.T) {
	a := newAccount(t)
	flow, err := a.oauth.Begin(time.Minute, func(boat.Tokens, error) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(flow.Cancel)
	u, _ := url.Parse(flow.URL)
	q := u.Query()
	redirect, _ := url.Parse(q.Get("redirect_uri"))
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" ||
		q.Get("scope") != strings.Join(boat.Scopes, " ") || redirect.Hostname() != "localhost" || redirect.Path != "/callback" || redirect.Port() == "" {
		t.Fatalf("authorize url = %s", flow.URL)
	}
	if strings.Contains(flow.URL, "verifier") {
		t.Fatal("the verifier is in the link")
	}
}

func TestTheAccessTokenIsRefreshedAheadOfItsEndAndTheRotatedRefreshTokenSaved(t *testing.T) {
	a := newAccount(t)
	a.signIn(t)
	ctx := context.Background()
	first := a.store.Load()
	if tok, err := a.source.Token(ctx); err != nil || tok != first.Access {
		t.Fatalf("a fresh token is reused: %q %v", tok, err)
	}
	a.advance(56 * time.Minute)
	tok, err := a.source.Token(ctx)
	next := a.store.Load()
	if err != nil || tok == first.Access || tok != next.Access || next.Refresh == first.Refresh || next.Scope != first.Scope {
		t.Fatalf("refreshed %q, %v: %+v after %+v", tok, err, next, first)
	}
	if _, err := a.client.Account(ctx); err != nil {
		t.Fatalf("the new token works: %v", err)
	}
	if a.srv.Reused != 0 {
		t.Fatalf("an old refresh token was used again %d times", a.srv.Reused)
	}
}

func TestCallersAtTheSameTimeRefreshOnlyOnce(t *testing.T) {
	a := newAccount(t)
	a.signIn(t)
	a.advance(time.Hour)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := a.client.Account(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	refreshes := 0
	for _, c := range a.srv.OAuthCalls {
		if c == "refresh_token" {
			refreshes++
		}
	}
	if refreshes != 1 || a.srv.Reused != 0 {
		t.Fatalf("refreshes = %d, reused = %d", refreshes, a.srv.Reused)
	}
}

func TestARefusedRefreshTokenSignsOutButAnUnreachableBoatDoesNot(t *testing.T) {
	a := newAccount(t)
	a.signIn(t)
	a.advance(time.Hour)

	unreachable := boattest.New("x")
	unreachable.Close()
	offline := &boat.Source{Store: a.store, OAuth: boat.OAuth{ClientID: boattest.ClientID, Base: unreachable.OAuthBase(), HTTP: http.DefaultClient}, Now: a.source.Now}
	if _, err := offline.Token(context.Background()); err == nil || errors.Is(err, boat.ErrSignedOut) || !a.store.Connected() {
		t.Fatalf("offline: %v, connected %v", err, a.store.Connected())
	}

	if err := a.oauth.Revoke(context.Background(), a.store.Load().Refresh); err != nil {
		t.Fatal(err)
	}
	if _, err := a.source.Token(context.Background()); !errors.Is(err, boat.ErrSignedOut) || a.store.Connected() {
		t.Fatalf("refused: %v, connected %v", err, a.store.Connected())
	}
	if !boat.Unauthorized(boat.ErrSignedOut) {
		t.Fatal("signed out isn't unauthorized")
	}
}

func TestSigningOutRevokesTheRefreshTokenThenForgetsIt(t *testing.T) {
	a := newAccount(t)
	a.signIn(t)
	if err := a.source.SignOut(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !a.srv.Revoked() || a.store.Connected() || a.store.Load() != (boat.Session{}) {
		t.Fatalf("revoked %v, session %+v", a.srv.Revoked(), a.store.Load())
	}
}

func TestACallOutsideTheGrantedScopeIsForbidden(t *testing.T) {
	a := newAccount(t)
	a.srv.Grant = "account.read sandbox.read"
	a.signIn(t)
	_, err := a.client.Create(context.Background(), "cloud-1", "")
	if !boat.Forbidden(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestAnAccountOnTheTrialSaysSoAndOneWithoutAWalletHasNoBalance(t *testing.T) {
	a := newAccount(t)
	a.srv.Trial = true
	a.signIn(t)
	got, err := a.client.Account(context.Background())
	if err != nil || !got.Trial() || got.Plan != "trial" || got.Balance() == nil {
		t.Fatalf("account = %+v, %v", got, err)
	}
	var none boat.Account
	json.Unmarshal([]byte(`{"sandboxPlanKey":"plan_20","wallet":null,"billingStatus":"trialing"}`), &none)
	if none.Balance() != nil || !none.Trial() {
		t.Fatalf("account = %+v", none)
	}
}

func TestADeniedRedirectEndsTheSigninWithoutTokens(t *testing.T) {
	a := newAccount(t)
	a.srv.Deny = true
	got := make(chan error, 1)
	flow, _ := a.oauth.Begin(time.Minute, func(_ boat.Tokens, err error) error { got <- err; return err })
	status, _, _ := a.srv.Browse(flow.URL)
	if err := <-got; !errors.Is(err, boat.ErrDenied) || status == 200 || a.store.Connected() {
		t.Fatalf("err = %v, status %d", err, status)
	}
}

func TestARedirectWithAnotherStateIsIgnoredAndTheSigninGoesOn(t *testing.T) {
	a := newAccount(t)
	got := make(chan error, 1)
	flow, _ := a.oauth.Begin(time.Minute, func(tok boat.Tokens, err error) error { got <- err; return err })
	u, _ := url.Parse(flow.URL)
	redirect, _ := url.Parse(u.Query().Get("redirect_uri"))
	resp, err := http.Get(redirect.String() + "?state=other&code=stolen")
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("forged redirect: %v %v", resp, err)
	}
	resp.Body.Close()
	select {
	case err := <-got:
		t.Fatalf("finished by a forged redirect: %v", err)
	default:
	}
	if status, _, _ := a.srv.Browse(flow.URL); status != 200 {
		t.Fatalf("the real redirect: %d", status)
	}
	if err := <-got; err != nil {
		t.Fatal(err)
	}
}

func TestACancelledSigninNeverFinishesAndFreesItsPort(t *testing.T) {
	a := newAccount(t)
	flow, _ := a.oauth.Begin(time.Minute, func(boat.Tokens, error) error { t.Error("finished"); return nil })
	u, _ := url.Parse(flow.URL)
	redirect, _ := url.Parse(u.Query().Get("redirect_uri"))
	flow.Cancel()
	if resp, err := http.Get(redirect.String() + "?state=x"); err == nil {
		resp.Body.Close()
		t.Fatal("the listener outlives the cancel")
	}
}

func TestASigninThatIsntFollowedTimesOut(t *testing.T) {
	a := newAccount(t)
	got := make(chan error, 1)
	if _, err := a.oauth.Begin(20*time.Millisecond, func(_ boat.Tokens, err error) error { got <- err; return err }); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-got:
		if !errors.Is(err, boat.ErrTimedOut) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no timeout")
	}
}
