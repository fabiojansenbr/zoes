package cloud

import (
	"errors"
	"strings"
	"testing"
	"time"

	"pocketd/internal/cloud/cloudtest"
)

type verifyEnv struct {
	sg    *cloudtest.Signer
	store *Store
	clk   *clock
	v     *Verifier
}

func newVerifyEnv(t *testing.T) *verifyEnv {
	t.Helper()
	e := &verifyEnv{sg: cloudtest.NewSigner(t), store: newStore(t), clk: newClock()}
	e.sg.Now = e.clk.Clock().Now
	if err := e.store.SaveLogin(e.sg.URL, "dev-1", secret); err != nil {
		t.Fatal(err)
	}
	if err := e.store.SetUser("dev-1", "user-1"); err != nil {
		t.Fatal(err)
	}
	e.v = &Verifier{Store: e.store, Clock: e.clk.Clock(), HostID: "host-abc"}
	return e
}

func (e *verifyEnv) claims(mod map[string]any) map[string]any {
	now := e.clk.Clock().Now()
	c := map[string]any{"iss": e.sg.URL, "sub": "user-1", "dev": "dev-9", "kind": "desktop", "aud": "host-abc", "iat": now.Unix(), "exp": now.Add(15 * time.Minute).Unix()}
	for k, v := range mod {
		if v == nil {
			delete(c, k)
		} else {
			c[k] = v
		}
	}
	return c
}

func TestADesktopAndAPhoneTokenForThisMachineAndAccountPass(t *testing.T) {
	e := newVerifyEnv(t)
	for _, kind := range []string{"desktop", "phone"} {
		got, err := e.v.Verify(t.Context(), e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"kind": kind})))
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if string(got.Kind) != kind || got.Device != "dev-9" || got.Subject != "user-1" || got.Expires.Unix() != e.clk.Clock().Now().Add(15*time.Minute).Unix() {
			t.Fatalf("%s: %+v", kind, got)
		}
	}
}

func TestATokenIsRefusedForEachWayItCanBeWrong(t *testing.T) {
	e := newVerifyEnv(t)
	e.sg.AddKey("k2", false)
	other := cloudtest.NewSigner(t)
	for name, token := range map[string]string{
		"another hostId":        e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"aud": "host-other"})),
		"the api audience":      e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"aud": "api"})),
		"another account":       e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"sub": "user-2"})),
		"expired":               e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"exp": e.clk.Clock().Now().Add(-time.Second).Unix()})),
		"no expiry":             e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"exp": nil})),
		"alg none":              e.sg.Sign("k1", "none", e.claims(nil)),
		"alg HS256":             e.sg.Sign("k1", "HS256", e.claims(nil)),
		"alg ES256":             e.sg.Sign("k1", "ES256", e.claims(nil)),
		"alg in lower case":     e.sg.Sign("k1", "eddsa", e.claims(nil)),
		"an unknown kid":        e.sg.Sign("k2", "EdDSA", e.claims(nil)),
		"another issuer":        e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"iss": "https://api.evil.example"})),
		"the issuer with path":  e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"iss": e.sg.URL + "/x"})),
		"no kind":               e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"kind": nil})),
		"a kind of its own":     e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"kind": "root"})),
		"no device":             e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"dev": nil})),
		"an audience list":      e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"aud": []string{"host-abc"}})),
		"another signer's key":  other.Sign("k1", "EdDSA", e.claims(nil)),
		"not a token":           "abc",
		"four parts":            "a.b.c.d",
		"empty":                 "",
		"a flipped signature":   flip(e.sg.Sign("k1", "EdDSA", e.claims(nil))),
		"a header that isn't a": "e30.e30.AAAA",
	} {
		if _, err := e.v.Verify(t.Context(), token); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func flip(token string) string {
	i := strings.LastIndex(token, ".") + 1
	c := byte('A')
	if token[i] == 'A' {
		c = 'B'
	}
	return token[:i] + string(c) + token[i+1:]
}

func TestATokenFromBeforeALoginOrBeforeTheAccountIsKnownIsRefused(t *testing.T) {
	e := newVerifyEnv(t)
	token := e.sg.Sign("k1", "EdDSA", e.claims(nil))

	e.store.SaveLogin(e.sg.URL, "dev-1", secret)
	if _, err := e.v.Verify(t.Context(), token); !errors.Is(err, ErrRefused) {
		t.Fatalf("no user_id yet: %v", err)
	}
	if _, err := e.v.Verify(t.Context(), e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"sub": ""}))); !errors.Is(err, ErrRefused) {
		t.Fatalf("an empty sub matched an unknown account: %v", err)
	}
	e.store.SetUser("dev-1", "user-1")
	if _, err := e.v.Verify(t.Context(), token); err != nil {
		t.Fatalf("user_id known: %v", err)
	}
	e.store.ClearRefresh("dev-1")
	if _, err := e.v.Verify(t.Context(), token); !errors.Is(err, ErrRefused) {
		t.Fatalf("signed out: %v", err)
	}
	if row, _ := e.store.Get(); row.UserID != "" {
		t.Fatalf("a signed-out row keeps user_id %q", row.UserID)
	}
}

func TestANewLoginForgetsTheOldAccount(t *testing.T) {
	e := newVerifyEnv(t)
	e.store.SaveLogin(e.sg.URL, "dev-2", secret)
	if row, _ := e.store.Get(); row.UserID != "" {
		t.Fatalf("user_id %q survived a login", row.UserID)
	}
	e.store.SetUser("dev-1", "user-1")
	if row, _ := e.store.Get(); row.UserID != "" {
		t.Fatalf("a stale device set user_id %q", row.UserID)
	}
}

func TestAnUnknownKidRefetchesTheKeysAtMostOnceAMinute(t *testing.T) {
	e := newVerifyEnv(t)
	e.sg.AddKey("k2", false)
	good := e.sg.Sign("k1", "EdDSA", e.claims(nil))
	rotated := e.sg.Sign("k2", "EdDSA", e.claims(nil))

	if _, err := e.v.Verify(t.Context(), good); err != nil {
		t.Fatal(err)
	}
	if _, err := e.v.Verify(t.Context(), good); err != nil || e.sg.Fetches.Load() != 1 {
		t.Fatalf("a known kid fetched %d times, err %v", e.sg.Fetches.Load(), err)
	}
	for range 5 {
		e.v.Verify(t.Context(), rotated)
	}
	if got := e.sg.Fetches.Load(); got != 1 {
		t.Fatalf("an unknown kid within a minute fetched %d times", got)
	}
	e.sg.Publish("k2")
	e.clk.advance(30 * time.Second)
	if _, err := e.v.Verify(t.Context(), rotated); !errors.Is(err, ErrRefused) || e.sg.Fetches.Load() != 1 {
		t.Fatalf("30s later: %v, %d fetches", err, e.sg.Fetches.Load())
	}
	e.clk.advance(31 * time.Second)
	fresh := e.sg.Sign("k2", "EdDSA", e.claims(nil))
	if _, err := e.v.Verify(t.Context(), fresh); err != nil || e.sg.Fetches.Load() != 2 {
		t.Fatalf("after a minute: %v, %d fetches", err, e.sg.Fetches.Load())
	}
}

func TestAFailedKeyFetchCountsAgainstTheMinute(t *testing.T) {
	e := newVerifyEnv(t)
	e.sg.Close()
	for range 3 {
		e.v.Verify(t.Context(), e.sg.Sign("k1", "EdDSA", e.claims(nil)))
	}
	e.sg.Close()
	if got := e.v.fetches; got != 1 {
		t.Fatalf("%d fetch attempts in one minute", got)
	}
}

func TestARefusalNeverHoldsTheToken(t *testing.T) {
	e := newVerifyEnv(t)
	token := e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"aud": "host-other"}))
	_, err := e.v.Verify(t.Context(), token)
	for _, part := range strings.Split(token, ".") {
		if strings.Contains(err.Error(), part) {
			t.Fatalf("the refusal %q holds part of the token", err)
		}
	}
}

func TestKeysFetchedForOneApiAreNotTrustedForAnother(t *testing.T) {
	e := newVerifyEnv(t)
	if _, err := e.v.Verify(t.Context(), e.sg.Sign("k1", "EdDSA", e.claims(nil))); err != nil {
		t.Fatal(err)
	}
	second := cloudtest.NewSigner(t)
	e.store.SaveLogin(second.URL, "dev-1", secret)
	e.store.SetUser("dev-1", "user-1")
	forged := e.sg.Sign("k1", "EdDSA", e.claims(map[string]any{"iss": second.URL}))
	if _, err := e.v.Verify(t.Context(), forged); !errors.Is(err, ErrRefused) {
		t.Fatalf("the old api's key passed: %v", err)
	}
}

func TestARemovedKeyStopsVerifyingOnceTheCacheIsTenMinutesOld(t *testing.T) {
	e := newVerifyEnv(t)
	good := e.sg.Sign("k1", "EdDSA", e.claims(nil))
	if _, err := e.v.Verify(t.Context(), good); err != nil {
		t.Fatal(err)
	}
	e.sg.AddKey("k2", true)
	e.sg.Unpublish("k1")
	e.clk.advance(9 * time.Minute)
	if _, err := e.v.Verify(t.Context(), good); err != nil || e.sg.Fetches.Load() != 1 {
		t.Fatalf("9 minutes in: %v, %d fetches", err, e.sg.Fetches.Load())
	}
	e.clk.advance(2 * time.Minute)
	if _, err := e.v.Verify(t.Context(), good); !errors.Is(err, ErrRefused) || e.sg.Fetches.Load() != 2 {
		t.Fatalf("11 minutes in: %v, %d fetches", err, e.sg.Fetches.Load())
	}
}

func TestKeysThatCantBeRefreshedStopVerifyingOnceStale(t *testing.T) {
	e := newVerifyEnv(t)
	good := e.sg.Sign("k1", "EdDSA", e.claims(nil))
	if _, err := e.v.Verify(t.Context(), good); err != nil {
		t.Fatal(err)
	}
	e.clk.advance(11 * time.Minute)
	e.sg.Close()
	if _, err := e.v.Verify(t.Context(), good); !errors.Is(err, ErrKeysUnavailable) {
		t.Fatalf("stale keys and an unreachable api: %v", err)
	}
}

func TestAnUnreachableApiIsKeysUnavailableNotAnUnknownKid(t *testing.T) {
	e := newVerifyEnv(t)
	e.sg.Close()
	token := e.sg.Sign("k1", "EdDSA", e.claims(nil))
	for range 2 {
		if _, err := e.v.Verify(t.Context(), token); !errors.Is(err, ErrKeysUnavailable) || !errors.Is(err, ErrRefused) {
			t.Fatalf("%v", err)
		}
	}
	e.sg = cloudtest.NewSigner(t)
	e.store.SaveLogin(e.sg.URL, "dev-1", secret)
	e.store.SetUser("dev-1", "user-1")
	e.sg.AddKey("k2", false)
	if _, err := e.v.Verify(t.Context(), e.sg.Sign("k2", "EdDSA", e.claims(map[string]any{"iss": e.sg.URL}))); errors.Is(err, ErrKeysUnavailable) || !errors.Is(err, ErrRefused) {
		t.Fatalf("an unknown kid at a reachable api: %v", err)
	}
}

func TestASlowKeyFetchDoesNotStallTheVerificationOfACachedKid(t *testing.T) {
	e := newVerifyEnv(t)
	good := e.sg.Sign("k1", "EdDSA", e.claims(nil))
	if _, err := e.v.Verify(t.Context(), good); err != nil {
		t.Fatal(err)
	}
	e.sg.AddKey("k2", true)
	e.clk.advance(2 * time.Minute)
	release := e.sg.Hold()
	defer release()
	slow := make(chan error, 1)
	go func() {
		_, err := e.v.Verify(t.Context(), e.sg.Sign("k2", "EdDSA", e.claims(nil)))
		slow <- err
	}()
	waitFetches(t, e.sg, 2)
	fast := make(chan error, 1)
	go func() {
		_, err := e.v.Verify(t.Context(), good)
		fast <- err
	}()
	select {
	case err := <-fast:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a cached kid waited on another token's key fetch")
	}
	release()
	if err := <-slow; err != nil {
		t.Fatal(err)
	}
}

func TestTokensWithTheSameUnknownKidShareOneFetch(t *testing.T) {
	e := newVerifyEnv(t)
	e.sg.AddKey("k2", true)
	release := e.sg.Hold()
	defer release()
	token := e.sg.Sign("k2", "EdDSA", e.claims(nil))
	errs := make(chan error, 3)
	for range 3 {
		go func() {
			_, err := e.v.Verify(t.Context(), token)
			errs <- err
		}()
		waitFetches(t, e.sg, 1)
	}
	time.Sleep(100 * time.Millisecond)
	release()
	for range 3 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if got := e.sg.Fetches.Load(); got != 1 {
		t.Fatalf("%d fetches", got)
	}
}

func waitFetches(t *testing.T, sg *cloudtest.Signer, n int64) {
	t.Helper()
	for range 500 {
		if sg.Fetches.Load() >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("fewer than %d fetches", n)
}
