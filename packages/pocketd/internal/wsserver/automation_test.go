package wsserver

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"pocketd/internal/automation"
	"pocketd/internal/board"
	"pocketd/internal/peer"
	"pocketd/internal/proto"
	"pocketd/internal/registry"
	"pocketd/internal/statedb/dbtest"
)

func TestAStoresRefusalOfAFolderInNoProjectAnswersTheUnknownProjectCode(t *testing.T) {
	for name, e := range map[string]proto.Error{
		"board":       boardError("b", fmt.Errorf("save: %w", registry.ErrUnknownProject)),
		"automations": automationError("a", fmt.Errorf("save: %w", registry.ErrUnknownProject)),
	} {
		if e.Code != proto.CodeUnknownProject {
			t.Errorf("%s answered %q", name, e.Code)
		}
	}
}

const helloWithBoardAndAutomations = `{"type":"hello","id":"h","token":"tok","clientId":"c","protocolVersion":3,"caps":["board.v1","automations.v1"]}`

// answer is the reply to the request id, after whatever else the server sent.
func (p *phone) answer(id string) map[string]any {
	p.t.Helper()
	for {
		if m := p.recv(); m["id"] == id && m["type"] != "hello.ok" {
			return m
		}
	}
}

func TestSavingATicketOrAnAutomationInNoProjectAnswersTheUnknownProjectCodeAndSavesNothing(t *testing.T) {
	var db *sql.DB
	var tickets *board.Store
	var autos *automation.Store
	project := t.TempDir()
	_, _, p := local(t, peer.OwnerOf(1), func(s *Server) {
		db = dbtest.Open(t, filepath.Join(t.TempDir(), "pocketd.db"))
		reg, err := registry.Open(db)
		if err != nil {
			t.Fatal(err)
		}
		if err := reg.AddProject(project, nil); err != nil {
			t.Fatal(err)
		}
		if tickets, err = board.Open(db, reg.Load); err != nil {
			t.Fatal(err)
		}
		if autos, err = automation.Open(db, reg.Load); err != nil {
			t.Fatal(err)
		}
		s.Board, s.Automations, s.Registry = tickets, autos, reg
		s.Scheduler = &automation.Scheduler{Store: autos, Now: time.Now}
		s.Projects = func() []proto.Project { return []proto.Project{{Path: project}} }
	})
	p.send(helloWithBoardAndAutomations)
	elsewhere := t.TempDir()
	ticket := `"provider":"claude","title":"t","prompt":"p","folder":`
	auto := `"provider":"claude","name":"a","prompt":"p","enabled":true,"schedule":{"kind":"interval","everyMin":60},"folder":`
	for id, raw := range map[string]string{
		"b1": `{"type":"board.save","id":"b1","ticket":{` + ticket + q(elsewhere) + `}}`,
		"a1": `{"type":"automation.save","id":"a1","automation":{` + auto + q(elsewhere) + `}}`,
	} {
		p.send(raw)
		if m := p.answer(id); m["type"] != "error" || m["code"] != "unknown_project" {
			t.Errorf("%s: %v", id, m)
		}
	}
	p.send(`{"type":"board.save","id":"b2","ticket":{` + ticket + q(project) + `}}`)
	p.send(`{"type":"automation.save","id":"a2","automation":{` + auto + q(project) + `}}`)
	for _, id := range []string{"b2", "a2"} {
		if m := p.answer(id); m["type"] != "ack" {
			t.Errorf("%s: %v", id, m)
		}
	}
	ts, _ := tickets.Snapshot()
	as, _ := autos.Snapshot()
	if len(ts) != 1 || len(as) != 1 {
		t.Fatalf("saved %+v %+v", ts, as)
	}
}

func TestTheOwnerTurningAnAutomationOnIsRecordedAndASaveKeepsWhen(t *testing.T) {
	var autos *automation.Store
	var first proto.Automation
	project := t.TempDir()
	every := proto.Schedule{Kind: "interval", EveryMin: 60}
	_, _, p := local(t, peer.OwnerOf(1), func(s *Server) {
		db := dbtest.Open(t, filepath.Join(t.TempDir(), "pocketd.db"))
		reg, err := registry.Open(db)
		if err != nil {
			t.Fatal(err)
		}
		if err := reg.AddProject(project, nil); err != nil {
			t.Fatal(err)
		}
		tickets, err := board.Open(db, reg.Load)
		if err != nil {
			t.Fatal(err)
		}
		if autos, err = automation.Open(db, reg.Load); err != nil {
			t.Fatal(err)
		}
		first, err = autos.Save(proto.Automation{Name: "Nightly", Prompt: "p", Provider: "claude", Folder: project, Schedule: every}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		s.Board, s.Automations, s.Registry = tickets, autos, reg
		s.Scheduler = &automation.Scheduler{Store: autos, Now: time.Now}
		s.Projects = func() []proto.Project { return []proto.Project{{Path: project}} }
	})
	p.send(helloWithBoardAndAutomations)
	p.send(`{"type":"automation.enable","id":"e1","automationId":` + q(first.ID) + `,"enabled":true}`)
	if m := p.answer("e1"); m["type"] != "ack" {
		t.Fatalf("enable: %v", m)
	}
	on, _ := autos.Automation(first.ID)
	if !on.Enabled || on.EnabledAt == 0 {
		t.Fatalf("enabled: %+v", on)
	}
	form := `"provider":"claude","name":"Renamed","prompt":"p","enabled":true,"schedule":{"kind":"interval","everyMin":60},"folder":` + q(project)
	p.send(`{"type":"automation.save","id":"s1","automation":{"id":` + q(first.ID) + `,` + form + `}}`)
	if m := p.answer("s1"); m["type"] != "ack" {
		t.Fatalf("save: %v", m)
	}
	saved, _ := autos.Automation(first.ID)
	if saved.Name != "Renamed" || saved.EnabledAt != on.EnabledAt {
		t.Fatalf("saved: %+v", saved)
	}
	p.send(`{"type":"automation.save","id":"s2","automation":{` + form + `}}`)
	if m := p.answer("s2"); m["type"] != "ack" {
		t.Fatalf("new: %v", m)
	}
	all, _ := autos.Snapshot()
	i := slices.IndexFunc(all, func(a proto.Automation) bool { return a.ID != first.ID })
	if i < 0 || all[i].EnabledAt == 0 {
		t.Fatalf("new: %+v", all)
	}
}

// The owner adds a webhook automation from the desktop: the form can't say it is one, so a new schedule of kind webhook makes it.
func TestANewWebhookAutomationGetsItsAddressAndAnEditKeepsIt(t *testing.T) {
	var autos *automation.Store
	project := t.TempDir()
	_, _, p := local(t, peer.OwnerOf(1), func(s *Server) {
		db := dbtest.Open(t, filepath.Join(t.TempDir(), "pocketd.db"))
		reg, err := registry.Open(db)
		if err != nil {
			t.Fatal(err)
		}
		if err := reg.AddProject(project, nil); err != nil {
			t.Fatal(err)
		}
		tickets, err := board.Open(db, reg.Load)
		if err != nil {
			t.Fatal(err)
		}
		if autos, err = automation.Open(db, reg.Load); err != nil {
			t.Fatal(err)
		}
		s.Board, s.Automations, s.Registry = tickets, autos, reg
		s.Scheduler = &automation.Scheduler{Store: autos, Now: time.Now}
		s.Projects = func() []proto.Project { return []proto.Project{{Path: project}} }
	})
	p.send(helloWithBoardAndAutomations)
	form := `"provider":"claude","name":"Webhook","prompt":"Check CI.","enabled":true,"schedule":{"kind":"webhook"},"folder":` + q(project)
	p.send(`{"type":"automation.save","id":"w1","automation":{` + form + `}}`)
	if m := p.answer("w1"); m["type"] != "ack" {
		t.Fatalf("save: %v", m)
	}
	all, _ := autos.Snapshot()
	if len(all) != 1 || !all[0].Webhook || all[0].WebhookToken == "" {
		t.Fatalf("automations = %+v, want one webhook automation with its token", all)
	}
	token := all[0].WebhookToken
	p.send(`{"type":"automation.save","id":"w2","automation":{"id":` + q(all[0].ID) + `,` + form + `}}`)
	if m := p.answer("w2"); m["type"] != "ack" {
		t.Fatalf("edit: %v", m)
	}
	if edited, _ := autos.Automation(all[0].ID); !edited.Webhook || edited.WebhookToken != token {
		t.Fatalf("an edit changed the webhook: %+v", edited)
	}
}
