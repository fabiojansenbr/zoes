package e2e

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"pocketd/internal/proto"
)

// fsReply is a message read for its fs.v1 fields.
func fsReply(t *testing.T, m Message) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(m.Raw), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAPairedPhoneBrowsesSearchesAndAttachesThroughARealPocketd(t *testing.T) {
	h := Start(t, launchReady(""))
	os.MkdirAll(filepath.Join(h.Repo, "src"), 0o755)
	os.WriteFile(filepath.Join(h.Repo, "src", "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(h.Repo, ".gitignore"), []byte("build/\n"), 0o644)
	os.MkdirAll(filepath.Join(h.Repo, "build"), 0o755)
	p := h.Paired(proto.CapFiles)
	byID := func(id string) func(Message) bool { return func(m Message) bool { return m.ID == id } }

	p.Send(map[string]any{"type": "fs.list", "id": "l", "tree": h.Repo, "dir": ""})
	list := fsReply(t, p.WaitFor("fs.list", byID("l")))
	entries, _ := list["entries"].([]any)
	if list["type"] != "fs.list" || len(entries) != 3 {
		t.Fatalf("%v", list)
	}
	first := entries[0].(map[string]any)
	if first["name"] != "build" || first["ignored"] != true || entries[1].(map[string]any)["git"] != "?" {
		t.Fatalf("%v", entries)
	}

	p.Send(map[string]any{"type": "fs.read", "id": "r", "tree": h.Repo, "path": "src/main.go"})
	if r := fsReply(t, p.WaitFor("fs.read", byID("r"))); r["kind"] != "text" || r["text"] != "package main\n" || r["language"] != "go" {
		t.Fatalf("%v", r)
	}

	p.Send(map[string]any{"type": "fs.search", "id": "s", "tree": h.Repo, "query": "mgo"})
	if s := fsReply(t, p.WaitFor("fs.search", byID("s"))); len(s["paths"].([]any)) != 1 || s["paths"].([]any)[0] != "src/main.go" {
		t.Fatalf("%v", s)
	}

	p.Send(map[string]any{"type": "fs.read", "id": "x", "tree": h.Repo, "path": "../desktop.json"})
	if e := p.WaitFor("error", byID("x")); e.Code != proto.CodeOutsideTree {
		t.Fatalf("%+v", e)
	}

	image := []byte("\x89PNG\r\n\x1a\nthe rest")
	p.Send(map[string]any{"type": "attach.put", "id": "a", "uploadId": "shot-1", "name": "IMG_0001.PNG", "index": 0,
		"data": base64.StdEncoding.EncodeToString(image), "last": true})
	done := fsReply(t, p.WaitFor("attach.done", byID("a")))
	want := filepath.Join(h.Home, "attachments", "shot-1.png")
	if done["type"] != "attach.done" || done["path"] != want {
		t.Fatalf("%v", done)
	}
	if got, err := os.ReadFile(want); err != nil || string(got) != string(image) {
		t.Fatal(err, got)
	}
}

func TestAPairedPhoneReadsAFileTheAgentsReplyLinksOutsideItsProject(t *testing.T) {
	h := Start(t, launchReady(""))
	out := t.TempDir()
	report, secret := filepath.Join(out, "Q3 report.pdf"), filepath.Join(out, "secret.bin")
	pdf := []byte("%PDF-1.4\n\x00\xff the rest")
	os.WriteFile(report, pdf, 0o644)
	os.WriteFile(secret, []byte("\x00\x01"), 0o644)
	p := h.Paired(proto.CapFiles, proto.CapLaunch)
	create(p, "r1", inRepo(h, map[string]any{"provider": "hermes", "chat": true,
		"prompt": "[Q3 report.pdf](<" + report + ">) and `cat " + secret + "`"}))
	done := reply(p, "agent.created", "error")
	if done.Type != "agent.created" {
		t.Fatalf("got %s", done.Raw)
	}
	p.WaitStatus(done.AgentID, "done")
	byID := func(id string) func(Message) bool { return func(m Message) bool { return m.ID == id } }
	read := func(id, path string, bytes bool) {
		p.Send(map[string]any{"type": "fs.read", "id": id, "tree": h.Repo, "agentId": done.AgentID, "path": path, "bytes": bytes})
	}

	read("b", report, true)
	r := fsReply(t, p.WaitFor("fs.read", byID("b")))
	data, _ := r["data"].(string)
	if got, _ := base64.StdEncoding.DecodeString(data); r["kind"] != "binary" || string(got) != string(pdf) {
		t.Fatalf("%v", r)
	}

	read("n", report, false)
	if r := fsReply(t, p.WaitFor("fs.read", byID("n"))); r["kind"] != "binary" || r["data"] != nil {
		t.Fatalf("%v", r)
	}

	read("s", secret, true)
	if e := p.WaitFor("error", byID("s")); e.Code != proto.CodeOutsideTree {
		t.Fatalf("%+v", e)
	}
}

func TestAPhoneOnTheMacReadsAFileASessionOnAHostLinks(t *testing.T) {
	mac, host := linkedHost(t)
	report := filepath.Join(t.TempDir(), "report.pdf")
	pdf := []byte("%PDF-1.4\n\x00\xff only on the host")
	os.WriteFile(report, pdf, 0o644)
	os.MkdirAll(filepath.Join(host.Repo, "out"), 0o755)
	os.WriteFile(filepath.Join(host.Repo, "out", "made.pdf"), pdf, 0o644)
	os.WriteFile(filepath.Join(host.Repo, "out", "named.pdf"), pdf, 0o644)
	there := host.Owner()
	create(there, "r1", inRepo(host, map[string]any{"provider": "hermes", "chat": true, "prompt": "[report.pdf](" + report + ") [made](out/made.pdf) `out/named.pdf`"}))
	done := reply(there, "agent.created", "error")
	if done.Type != "agent.created" {
		t.Fatalf("got %s", done.Raw)
	}
	there.WaitStatus(done.AgentID, "done")
	p := mac.Paired(proto.CapFiles)
	byID := func(id string) func(Message) bool { return func(m Message) bool { return m.ID == id } }
	read := func(id, path string) {
		p.Send(map[string]any{"type": "fs.read", "id": id, "tree": mac.Repo, "agentId": "devbox/" + done.AgentID, "path": path, "bytes": true})
	}

	read("b", report)
	r := fsReply(t, p.WaitFor("fs.read", byID("b")))
	data, _ := r["data"].(string)
	if got, _ := base64.StdEncoding.DecodeString(data); r["kind"] != "binary" || string(got) != string(pdf) || r["tree"] != mac.Repo {
		t.Fatalf("%v", r)
	}

	for id, name := range map[string]string{"r": "made.pdf", "c": "named.pdf"} {
		read(id, filepath.Join(host.Repo, "out", name))
		if r := fsReply(t, p.WaitFor("fs.read", byID(id))); r["kind"] != "binary" || r["data"] == nil {
			t.Fatalf("%s: %v", name, r)
		}
	}

	read("s", filepath.Join(host.Home, "desktop.json"))
	if e := p.WaitFor("error", byID("s")); e.Code != proto.CodeOutsideTree {
		t.Fatalf("%+v", e)
	}

	os.WriteFile(filepath.Join(host.Repo, ".env"), []byte("TOKEN=1\n"), 0o644)
	p.Send(map[string]any{"type": "fs.read", "id": "n", "tree": host.Repo, "agentId": "devbox/", "path": ".env"})
	if e := p.WaitFor("a session-less read on the host refused", byID("n")); e.Type != "error" {
		t.Fatalf("%s", e.Raw)
	}
}
