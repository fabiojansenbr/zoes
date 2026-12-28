package statedb

import (
	"database/sql"
	"io/fs"
	"testing"
	"testing/fstest"

	"pocketd/internal/sqlmigrate"
)

func TestUpgradingExistingHostsStartsAtAskAndThisMachineAtNothing(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	previous := fstest.MapFS{}
	files, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Name() >= "017_machine_policy.sql" {
			continue
		}
		raw, err := fs.ReadFile(migrations, "migrations/"+f.Name())
		if err != nil {
			t.Fatal(err)
		}
		previous["migrations/"+f.Name()] = &fstest.MapFile{Data: raw}
	}
	if err := sqlmigrate.Run(db, previous); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO hosts(id,name,target,position) VALUES('vps','User name','{}',0)`); err != nil {
		t.Fatal(err)
	}
	if err := sqlmigrate.Run(db, migrations); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"vps": "ask", "": "nothing"} {
		var policy, access string
		if err := db.QueryRow(`SELECT agents_from_others,highest_access FROM machine_policy WHERE machine_id=?`, id).Scan(&policy, &access); err != nil || policy != want || access != "ask" {
			t.Fatalf("%s: %s %s %v", id, policy, access, err)
		}
	}
}

func TestASandboxTakesWhatItsCallerMayDoUnlessTheUserSaidOtherwise(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	previous := fstest.MapFS{}
	files, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Name() >= "054" {
			continue
		}
		raw, err := fs.ReadFile(migrations, "migrations/"+f.Name())
		if err != nil {
			t.Fatal(err)
		}
		previous["migrations/"+f.Name()] = &fstest.MapFile{Data: raw}
	}
	if err := sqlmigrate.Run(db, previous); err != nil {
		t.Fatal(err)
	}
	add := func(id, sandbox string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO hosts(id,name,target,position,sandbox_id) VALUES(?1,?1,'{}',0,?2)`, id, sandbox); err != nil {
			t.Fatal(err)
		}
	}
	add("vps", "")
	add("old", "sb-1")
	add("chosen", "sb-2")
	if _, err := db.Exec(`UPDATE machine_policy SET highest_access='edits', allowed_by='owner' WHERE machine_id='chosen'`); err != nil {
		t.Fatal(err)
	}
	if err := sqlmigrate.Run(db, migrations); err != nil {
		t.Fatal(err)
	}
	add("new", "sb-3")
	add("vps2", "")
	for id, want := range map[string]string{"vps": "ask", "vps2": "ask", "old": "full", "new": "full", "chosen": "edits"} {
		var agents, access string
		if err := db.QueryRow(`SELECT agents_from_others,highest_access FROM machine_policy WHERE machine_id=?`, id).Scan(&agents, &access); err != nil || agents != "ask" || access != want {
			t.Errorf("%s: %s %s %v, want access %s", id, agents, access, err, want)
		}
	}
}
