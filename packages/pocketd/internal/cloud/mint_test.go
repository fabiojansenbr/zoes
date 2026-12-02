package cloud

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"pocketd/internal/cloud/cloudtest"
)

func TestMintingATokenAsksTheApiForTheMachineAndReturnsItsExpiry(t *testing.T) {
	api := newStub(t)
	sg := cloudtest.NewSigner(t)
	want := sg.Access("user-1", "dev-1", "desktop", "host-b", 15*time.Minute)
	api.token = stubReply{200, `{"access_token":"` + want + `","expires_in":900}`}
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)

	token, expires, err := s.MintToken(context.Background(), "host-b")
	if err != nil {
		t.Fatal(err)
	}
	if token != want || time.Until(expires) < 14*time.Minute || time.Until(expires) > 15*time.Minute {
		t.Fatalf("token %q expires %v", token, expires)
	}
	if body := jsonBody(t, api.last("/token").Body); body["audience"] != "host-b" || body["refresh_token"] != secret {
		t.Fatalf("token body %v", body)
	}
}

func TestMintingForAMachineTheAccountDoesntOwnIsRefused(t *testing.T) {
	api := newStub(t)
	api.token = stubReply{403, `{"error":"unknown_audience"}`}
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	if _, _, err := s.MintToken(context.Background(), "host-x"); !errors.Is(err, ErrUnknownMachine) {
		t.Fatalf("err %v", err)
	}
	if row, _ := store.Get(); !row.SignedIn() {
		t.Fatal("a refused machine signed the device out")
	}
}

func TestMintingWhileSignedOutOrAfterTheApiSignedTheDeviceOutFails(t *testing.T) {
	api := newStub(t)
	s, store, _ := newService(t, api)
	if _, _, err := s.MintToken(context.Background(), "host-b"); !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("signed out: %v", err)
	}
	api.token = stubReply{401, `{"error":"invalid_grant"}`}
	store.SaveLogin(api.URL, "dev-1", secret)
	if _, _, err := s.MintToken(context.Background(), "host-b"); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("revoked: %v", err)
	}
	if row, _ := store.Get(); row.SignedIn() {
		t.Fatal("token kept")
	}
}

func TestMintingRefusesAnAnswerWithoutAToken(t *testing.T) {
	api := newStub(t)
	api.token = stubReply{200, `{"expires_in":900}`}
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	_, _, err := s.MintToken(context.Background(), "host-b")
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("err %v", err)
	}
}

func TestMintingNeverAsksForAnApiToken(t *testing.T) {
	api := newStub(t)
	s, store, _ := newService(t, api)
	store.SaveLogin(api.URL, "dev-1", secret)
	for _, host := range []string{"api", ""} {
		if _, _, err := s.MintToken(context.Background(), host); !errors.Is(err, ErrUnknownMachine) {
			t.Fatalf("%q: %v", host, err)
		}
	}
	if len(api.paths()) != 0 {
		t.Fatalf("the api was asked: %v", api.paths())
	}
}
