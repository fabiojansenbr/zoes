package main

import (
	"testing"

	"pocketd/internal/hosts"
	"pocketd/internal/statedb"
)

func TestAgentsAreOfferedASandboxLikeAnyLinkedHost(t *testing.T) {
	home := t.TempDir()
	db, err := statedb.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	on := func(id string) hosts.Host {
		return hosts.Host{ID: id, Name: id, Target: hosts.Target{Kind: hosts.KindAddress, Addr: id, Port: 22}}
	}
	sandbox := on("zoes-1")
	sandbox.Sandbox = hosts.Sandbox{Provider: hosts.ProviderInstabox, ID: "m1"}
	if err := hosts.Save(db, nil, []hosts.Host{on("devbox"), sandbox}); err != nil {
		t.Fatal(err)
	}
	m, err := hosts.Open(db, hosts.Paths{Home: home}, func() []string { return nil }, "1.0.0", "Mac")
	if err != nil {
		t.Fatal(err)
	}
	if got := (environments{m: m}).List(); len(got) != 2 || got[0].ID != "devbox" || got[1].ID != "zoes-1" {
		t.Fatalf("offered %+v", got)
	}
}
